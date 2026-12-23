package dl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// jsonSite 一个总是回 200 和 body 的下载站，记下被请求了几次。
func jsonSite(t *testing.T, body string) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

type jsonDoc struct {
	ID    string   `json:"id"`
	Extra string   `json:"extra"`
	Libs  []string `json:"libs"`
}

// 镜像回了 200、内容却是截断的、是网页、或者类型对不上：都接着试下一个地址，结果里不混进前一个地址解出来的一半。
func TestFetchJSONTriesNextOnBadContent(t *testing.T) {
	resetRouteState()
	t.Cleanup(resetRouteState)
	const good = `{"id":"1.21.1","libs":["a","b"]}`
	want := jsonDoc{ID: "1.21.1", Libs: []string{"a", "b"}}
	for name, bad := range map[string]string{
		"截断":      good[:len(good)-5],
		"空的":      "",
		"网页":      "<html>502</html>",
		"类型对不上":   `{"id":"坏的","extra":"坏的","libs":"不是数组"}`,
		"整个是错误信息": `["不是对象"]`,
	} {
		t.Run(name, func(t *testing.T) {
			badURL, badHits := jsonSite(t, bad)
			goodURL, goodHits := jsonSite(t, good)
			var got jsonDoc
			if err := FetchJSON(context.Background(), []string{badURL, goodURL}, &got); err != nil {
				t.Fatalf("第二个地址是好的，应取到：%v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("取到的是 %+v，应为 %+v", got, want)
			}
			if badHits.Load() != 1 || goodHits.Load() != 1 {
				t.Errorf("各地址应各请求一次：坏的 %d、好的 %d", badHits.Load(), goodHits.Load())
			}
		})
	}
}

// 第一个地址就是好的：不去打扰后面的地址。
func TestFetchJSONStopsAtFirstGood(t *testing.T) {
	resetRouteState()
	t.Cleanup(resetRouteState)
	first, _ := jsonSite(t, `{"id":"a"}`)
	second, hits := jsonSite(t, `{"id":"b"}`)
	var got jsonDoc
	if err := FetchJSON(context.Background(), []string{first, second}, &got); err != nil || got.ID != "a" || hits.Load() != 0 {
		t.Fatalf("应只用第一个地址：%+v %v，第二个地址被请求 %d 次", got, err, hits.Load())
	}
}

// 每个地址的内容都解析不了：报解析的错（错误链认得出），out 保持原样。
func TestFetchJSONAllBad(t *testing.T) {
	resetRouteState()
	t.Cleanup(resetRouteState)
	a, _ := jsonSite(t, `{"id":"坏的","libs":1}`)
	b, _ := jsonSite(t, `{"id":"1.21`)
	got := jsonDoc{ID: "原来的"}
	err := FetchJSON(context.Background(), []string{a, b}, &got)
	var syn *json.SyntaxError
	if err == nil || !errors.As(err, &syn) || !strings.Contains(err.Error(), "解析不了") {
		t.Fatalf("应报解析不了：%v", err)
	}
	if got.ID != "原来的" || got.Libs != nil {
		t.Errorf("失败时不应改动 out：%+v", got)
	}
}
