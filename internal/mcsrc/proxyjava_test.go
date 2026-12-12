package mcsrc

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/dl"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubFill 让 Fill v3 按 replies（「/v3/projects/」后面那段 → 正文）回答，没列的回 404；返回问过哪些。看到过的最低 Java 也清空。
func stubFill(t *testing.T, replies map[string]string) *[]string {
	t.Helper()
	var asked []string
	old := dl.Client.Transport
	clear := func() { fillJavaSeen.Range(func(k, _ any) bool { fillJavaSeen.Delete(k); return true }) }
	clear()
	t.Cleanup(func() { dl.Client.Transport = old; clear() })
	var mu sync.Mutex
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		p, ok := strings.CutPrefix(r.URL.String(), fillRoot)
		if !ok {
			return nil, fmt.Errorf("测试不应联网请求：%s", r.URL)
		}
		asked = append(asked, p)
		body, ok := replies[p]
		code := 200
		if !ok {
			code, body = 404, `{"ok":false,"error":"version_not_found"}`
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &asked
}

// fillVer Fill v3 单个版本的回答，照 2026-12-13 的真实回答写（构建号删短了）。
func fillVer(id string, java int) string {
	return fmt.Sprintf(`{"version":{"id":%q,"support":{"status":"SUPPORTED"},"java":{"version":{"minimum":%d},"flags":{"recommended":[]}}},"builds":[59,58]}`, id, java)
}

func TestProxyJava(t *testing.T) {
	asked := stubFill(t, map[string]string{
		"velocity/versions/4.3.2-SNAPSHOT": fillVer("4.3.2-SNAPSHOT", 25),
		"velocity/versions/5.0.0":          fillVer("5.0.0", 29), // 以后更高的也跟着走，不用改程序
		"velocity/versions/3.5.1":          fillVer("3.5.1", 21),
		"velocity/versions/3.4.0":          fillVer("3.4.0", 17),
		"velocity/versions/4.9.0":          `{"version":{"id":"4.9.0"},"builds":[1]}`,
		"velocity/versions/4.9.1":          fillVer("4.9.1", 999),
		"waterfall/versions/1.21":          fillVer("1.21", 8),
	})
	for _, c := range []struct {
		core Core
		ver  string
		want int
		log  string
	}{
		{CoreVelocity, "4.3.2-SNAPSHOT", 25, "需要 Java 25（来自 PaperMC"},
		{CoreVelocity, "5.0.0", 29, "需要 Java 29"},
		{CoreVelocity, "3.5.1", 21, "使用 Java 21"},
		{CoreVelocity, "3.4.0", 21, "使用 Java 21"},     // 只往上加：老版本照旧 21
		{CoreVelocity, "4.9.0", 25, "没能从 PaperMC 查到"}, // 回答里没写：按版本号推
		{CoreVelocity, "4.9.1", 25, "没能从 PaperMC 查到"}, // 写的不像 Java 大版本
		{CoreVelocity, "4.1.0-dev", 25, "HTTP 404"},   // 自己编译的，Fill 里没有
		{CoreVelocity, "3.0.0-dev", 21, "HTTP 404"},
		{CoreVelocity, "认不出的版本", 21, "HTTP 404"},
		{CoreWaterfall, "1.21", 17, "使用 Java 17"},
		{CorePaper, "1.21.4", 0, ""},
	} {
		var log strings.Builder
		got := ProxyJava(context.Background(), c.core, c.ver, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) })
		if got != c.want || !strings.Contains(log.String(), c.log) || (c.log == "" && log.Len() > 0) {
			t.Errorf("%s %s：Java %d（应为 %d），日志 %q（应含 %q）", c.core, c.ver, got, c.want, log.String(), c.log)
		}
	}
	for _, p := range *asked {
		if !strings.HasPrefix(p, "velocity/") {
			t.Errorf("只该问 Velocity 的：%s", p)
		}
	}
}

// 设置页的「需要 Java 几」不能联网：列过版本或建过以后照 Fill 说的，没问过的按版本号推。
func TestMinJavaCachedProxy(t *testing.T) {
	asked := stubFill(t, map[string]string{
		"velocity/versions": `{"versions":[` + fillVer("5.0.0", 29) + `,` + fillVer("3.4.0", 17) + `]}`,
	})
	if got := MinJavaCached(CoreVelocity, "5.0.0"); got != 25 || len(*asked) != 0 {
		t.Errorf("没问过时按版本号推、不联网：Java %d，问了 %v", got, *asked)
	}
	ids, err := VelocityVersions(context.Background())
	if err != nil || len(ids) != 2 {
		t.Fatalf("版本列表 %v %v", ids, err)
	}
	for ver, want := range map[string]int{"5.0.0": 29, "3.4.0": 21, "4.0.0": 25} {
		if got := MinJavaCached(CoreVelocity, ver); got != want {
			t.Errorf("%s：Java %d，应为 %d", ver, got, want)
		}
	}
	if len(*asked) != 1 {
		t.Errorf("只该问一次版本列表：%v", *asked)
	}
}
