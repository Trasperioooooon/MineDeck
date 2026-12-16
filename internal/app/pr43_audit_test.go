package app

import (
	"net"
	"net/http/httptest"
	"testing"
)

func TestPR43Audit_Verified_SwitchLockMatrix(t *testing.T) {
	old := RuntimeListenMode
	t.Cleanup(func() { RuntimeListenMode = old })
	for _, linux := range []bool{false, true} {
		restore := SetLinuxHeadlessForTest(linux)
		for _, tc := range []struct {
			config, active string
			proxy, lock    bool
		}{
			{ListenModeLocal, ListenModeLocal, false, false},
			{ListenModeLAN, ListenModeLAN, false, false},
			{ListenModeLocal, ListenModeLocal, true, true},
			{ListenModePublic, ListenModeLAN, false, true},
			{ListenModeLAN, ListenModePublic, false, true},
		} {
			RuntimeListenMode = tc.active
			cfg := Config{ListenMode: tc.config}
			if tc.proxy {
				cfg.TrustedProxies = []string{"127.0.0.1"}
			}
			if got := IsRemoteSwitchLocked(cfg); got != (linux && tc.lock) {
				t.Errorf("linux=%v config=%s runtime=%s proxy=%v locked=%v", linux, tc.config, tc.active, tc.proxy, got)
			}
		}
		restore()
	}
}

func TestPR43Audit_Verified_OutboundAddressChecks(t *testing.T) {
	// 仅向纯校验函数传入解析结果和重定向 URL，没有拨号和 DNS。
	for _, ip := range []string{"169.254.169.254", "100.100.100.200", "fd00:ec2::254", "::ffff:169.254.169.254", "64:ff9b::1", "2002::1", "fe80::1"} {
		addr := net.JoinHostPort(ip, "443")
		if ControlPublicStrict("tcp", addr, nil) == nil || ControlPublicOrLoopbackStrict("tcp", addr, nil) == nil || ControlWebhookAllowLocal("tcp", addr, nil) == nil {
			t.Errorf("unexpected dial policy for %s", ip)
		}
		req := httptest.NewRequest("GET", "https://"+addr+"/sentinel.txt", nil)
		if CheckPublicRedirect(req, nil) == nil || CheckPublicOrLoopbackRedirect(req, nil) == nil || CheckWebhookAllowLocalRedirect(req, nil) == nil {
			t.Errorf("unexpected redirect policy for %s", ip)
		}
	}
	// 每次按当前结果重新判定。放宽 Webhook 私网不会放宽 AI 私网。
	for _, addr := range []string{"1.1.1.1:443", "192.168.1.10:443"} {
		private := addr == "192.168.1.10:443"
		if (ControlPublicStrict("tcp", addr, nil) != nil) != private || (ControlPublicOrLoopbackStrict("tcp", addr, nil) != nil) != private || ControlWebhookAllowLocal("tcp", addr, nil) != nil {
			t.Errorf("unexpected address decision for %s", addr)
		}
	}
}
