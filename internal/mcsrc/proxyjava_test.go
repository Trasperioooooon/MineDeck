package mcsrc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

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
		{CoreVelocity, "4.3.2-SNAPSHOT", 25, "需要 Java 25 或更高（来自 PaperMC"},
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
		got, err := ProxyJava(context.Background(), c.core, c.ver, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) })
		if err != nil || got != c.want || !strings.Contains(log.String(), c.log) || (c.log == "" && log.Len() > 0) {
			t.Errorf("%s %s：Java %d（应为 %d），日志 %q（应含 %q）", c.core, c.ver, got, c.want, log.String(), c.log)
		}
	}
	for _, p := range *asked {
		if !strings.HasPrefix(p, "velocity/") {
			t.Errorf("只该问 Velocity 的：%s", p)
		}
	}
}

// 版本真的要求的最低 Java：PaperMC 写多少是多少，不和 MineDeck 的默认取大；问不到先用问到过的，再按版本号推；Waterfall 不知道。
func TestProxyNeedJava(t *testing.T) {
	replies := map[string]string{
		"velocity/versions/4.3.2-SNAPSHOT": fillVer("4.3.2-SNAPSHOT", 25),
		"velocity/versions/3.4.0":          fillVer("3.4.0", 17),
		"velocity/versions/5.0.0":          fillVer("5.0.0", 29),
		"waterfall/versions/1.21":          fillVer("1.21", 8),
	}
	stubFill(t, replies)
	ask := func(core Core, ver string) int {
		t.Helper()
		n, err := ProxyNeedJava(context.Background(), core, ver, func(string, ...any) {})
		if err != nil {
			t.Errorf("%s %s：%v", core, ver, err)
		}
		if c := ProxyNeedJavaCached(core, ver); c != n {
			t.Errorf("%s %s：问完以后不联网的应一样，%d 和 %d", core, ver, c, n)
		}
		return n
	}
	for _, c := range []struct {
		core Core
		ver  string
		want int
	}{
		{CoreVelocity, "4.3.2-SNAPSHOT", 25}, {CoreVelocity, "3.4.0", 17}, {CoreVelocity, "5.0.0", 29},
		// 下面几个问不到，按版本号推
		{CoreVelocity, "4.9.0", 25}, {CoreVelocity, "3.6.0-SNAPSHOT", 21}, {CoreVelocity, "3.5.9", 21}, {CoreVelocity, "3.3.0-SNAPSHOT", 17},
		{CoreVelocity, "3.1.1", 11}, {CoreVelocity, "3.0.0-dev", 0}, {CoreVelocity, "1.1.9", 0}, {CoreVelocity, "认不出的版本", 0},
		{CoreWaterfall, "1.21", 0}, {CorePaper, "1.21.4", 0},
	} {
		if got := ask(c.core, c.ver); got != c.want {
			t.Errorf("%s %s：要 Java %d，应为 %d", c.core, c.ver, got, c.want)
		}
	}
	delete(replies, "velocity/versions/5.0.0")
	if got := ask(CoreVelocity, "5.0.0"); got != 29 {
		t.Errorf("这次问不到，应用本次运行里问到过的 29：%d", got)
	}
}

// 调用方取消了（或到了总时限）要报出来，不能当成「没问到」接着走；只是问 PaperMC 自己的时限到了才走备用规则。
func TestProxyJavaCancelled(t *testing.T) {
	stubFill(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		return nil, r.Context().Err()
	})
	var log strings.Builder
	n, err := ProxyJava(ctx, CoreVelocity, "4.3.2", func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) })
	if !errors.Is(err, context.Canceled) || n != 0 || log.Len() > 0 {
		t.Errorf("取消了应报出来：%d %v %q", n, err, log.String())
	}

	old := proxyJavaTimeout
	proxyJavaTimeout = 20 * time.Millisecond
	defer func() { proxyJavaTimeout = old }()
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if n, err := ProxyJava(context.Background(), CoreVelocity, "4.3.2", func(string, ...any) {}); err != nil || n != 25 {
		t.Errorf("只是问 PaperMC 超时，应按版本号推：%d %v", n, err)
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
