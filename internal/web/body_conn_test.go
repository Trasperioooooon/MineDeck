package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 处理函数不读请求体、回答又超过 net/http 的缓冲（约 2 KB）时，同一条连接上后面的请求不能一上来就是「已取消」：
// 浏览器会重复使用连接，事件流会一开就断，拉模型列表会报 context canceled。
func TestUnreadBodyKeepsConnUsable(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /big", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, strings.Repeat("x", 16<<10)) })
	mux.HandleFunc("GET /ctx", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			http.Error(w, "请求一开始就被取消", 500)
		case <-time.After(50 * time.Millisecond):
		}
	})
	srv := httptest.NewServer(guardRequestBody(readSmallBody(mux)))
	defer srv.Close()
	tr := &http.Transport{MaxConnsPerHost: 1}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	do := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(b)
	}
	for range 20 {
		if code, b := do("POST", "/big", "{}"); code != 200 || len(b) != 16<<10 {
			t.Fatalf("第一个请求：%d，%d 字节", code, len(b))
		}
		if code, b := do("GET", "/ctx", ""); code != 200 {
			t.Fatalf("同一条连接上的下一个请求：%d %s", code, b)
		}
	}
}
