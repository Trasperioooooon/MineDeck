package cloudrelay

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestApplyUpdateTransport(t *testing.T) {
	s := start(t, func(http.ResponseWriter, *http.Request) {})
	dial := func(context.Context, int) (net.Conn, error) { return nil, net.ErrClosed }
	tun, err := StartTunnel("http", s.Port(), "test", dial, Options{ParentOrigin: parent})
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	api, err := OpenAPI(s.session.target, s.session)
	if err != nil {
		t.Fatal(err)
	}
	defer api.CloseIdleConnections()
	nativeTunnel, err := OpenTunnelAPI("http", s.Port(), "test", dial)
	if err != nil {
		t.Fatal(err)
	}
	defer nativeTunnel.CloseIdleConnections()
	apply := httptest.NewRequest("POST", "/api/update/apply", nil)
	for _, tr := range []*apiTransport{s.apiTransport, tun.apiTransport} {
		got := tr.transportFor(apply)
		// 停服最多 40 秒，预下载失效时旧版调用还要先下载更新，下载期限 10 分钟。
		if got == tr.transport || got.ResponseHeaderTimeout <= 10*time.Minute+40*time.Second || !got.DisableKeepAlives {
			t.Errorf("应用更新应使用单独的请求时限并在响应后断开连接：%v", got.ResponseHeaderTimeout)
		}
		if tr.transport.ResponseHeaderTimeout != 30*time.Second || tr.transport.DisableKeepAlives {
			t.Error("不应改变共享连接池")
		}
		for _, r := range []*http.Request{httptest.NewRequest("GET", "/api/update/apply", nil), httptest.NewRequest("POST", "/api/update/check", nil)} {
			if tr.transportFor(r) != tr.transport {
				t.Errorf("普通请求不应更换传输配置：%s %s", r.Method, r.URL.Path)
			}
		}
	}
	long := &apiTransport{transport: &http.Transport{ResponseHeaderTimeout: 20 * time.Minute}}
	if long.transportFor(apply) != long.transport {
		t.Error("不应缩短更长的等待期限")
	}
	for _, tr := range []*apiTransport{api.apiTransport, nativeTunnel.apiTransport} {
		if tr.transportFor(apply) != tr.transport || tr.transport.ResponseHeaderTimeout != 0 {
			t.Error("原生客户端只使用调用方的期限")
		}
	}
}

// 在应用更新仍等待响应头时并发查询。请求经过真实的中转监听端口。
func TestApplyUpdateWaitsForShutdown(t *testing.T) {
	entered := make(chan bool, 1)
	release := make(chan struct{})
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/update/apply" {
			entered <- r.Close
			select {
			case <-release:
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
			}
			return
		}
		<-r.Context().Done()
	})
	s.transport.ResponseHeaderTimeout = 150 * time.Millisecond
	cookie := enter(t, s)
	origin := "http://" + s.host
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	post := func(path string) int {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, nil)
		if err != nil {
			t.Error(err)
			return 0
		}
		req.AddCookie(cookie)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", origin)
		res, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	result := make(chan int, 1)
	go func() { result <- post("/api/update/apply") }()
	select {
	case single := <-entered:
		if !single {
			t.Error("上游应收到关闭连接的要求")
		}
	case code := <-result:
		t.Fatalf("应用更新提前结束：%d", code)
	case <-ctx.Done():
		t.Fatal("请求未送达")
	}
	if code := post("/api/update/check"); code != http.StatusBadGateway {
		t.Errorf("普通查询应按原期限超时，收到 %d", code)
	}
	close(release)
	if code := <-result; code != http.StatusNoContent {
		t.Fatalf("应用更新应继续等待，收到 %d", code)
	}
}
