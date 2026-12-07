package ai

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"time"

	"minedeck/internal/app"
)

var (
	// testForceLinuxSSRF 在单元测试中模拟 Linux 出站 SSRF 防护开启。
	testForceLinuxSSRF bool
	// testBypassSSRFForLocalTests 仅由同包 *_test.go 打开，避免破坏历史 httptest(127.0.0.1) 单测。
	testBypassSSRFForLocalTests bool
)

func linuxSSRFActive() bool {
	if testBypassSSRFForLocalTests {
		return false
	}
	return runtime.GOOS == "linux" || testForceLinuxSSRF
}

func strictPublicOnlyActive() bool {
	return linuxSSRFActive() && !app.AllowLocalAIURL()
}

type dynamicOutboundTransport struct {
	strict   *http.Transport
	loopback *http.Transport
	plain    *http.Transport
}

func (t dynamicOutboundTransport) pick() *http.Transport {
	if !linuxSSRFActive() {
		return t.plain
	}
	if app.AllowLocalAIURL() {
		return t.loopback
	}
	return t.strict
}

func (t dynamicOutboundTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.pick().RoundTrip(req)
}

func (t dynamicOutboundTransport) CloseIdleConnections() {
	t.strict.CloseIdleConnections()
	t.loopback.CloseIdleConnections()
	t.plain.CloseIdleConnections()
}

func isDynamicOutboundTransport(rt http.RoundTripper) bool {
	_, ok := rt.(dynamicOutboundTransport)
	return ok
}

func checkAIOutboundRedirect(req *http.Request, via []*http.Request) error {
	if !linuxSSRFActive() {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	if app.AllowLocalAIURL() {
		return app.CheckPublicOrLoopbackRedirect(req, via)
	}
	return app.CheckPublicRedirect(req, via)
}

func newDefaultHTTPClient() *http.Client {
	plainDialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	strictTransport := app.NewPublicStrictTransport(0)
	loopbackTransport := app.NewPublicOrLoopbackStrictTransport(0)
	plainTransport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           plainDialer.DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 0,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{
		Transport:     dynamicOutboundTransport{strict: strictTransport, loopback: loopbackTransport, plain: plainTransport},
		CheckRedirect: checkAIOutboundRedirect,
	}
}

func validateOutboundTarget(p Preset, baseURL string, allowCustomHTTP bool) error {
	if !linuxSSRFActive() {
		return nil
	}
	allowLoopback := app.AllowLocalAIURL()
	if !allowLoopback && p.Local {
		return errors.New("Linux 无界面模式下已默认禁用本机 Ollama 预设（仅允许连接公网 AI 服务）")
	}
	if allowCustomHTTP {
		return nil
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return err
	}
	if allowLoopback {
		if app.IsDisallowedRemoteTargetHostAllowLoopback(u.Hostname()) {
			return errors.New("Linux 无界面模式下即使允许本机 AI 地址，仍禁止将 AI 接口指向云元数据、内网私网或保留地址")
		}
		return nil
	}
	if app.IsDisallowedRemoteTargetHost(u.Hostname()) {
		return errors.New("Linux 无界面模式下禁止将 AI 接口指向本机、内网或保留地址")
	}
	return nil
}
