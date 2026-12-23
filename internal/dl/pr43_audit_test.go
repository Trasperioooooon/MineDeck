package dl

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPR43Audit_Verified_DownloadAddressAndRedirect(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::ffff:127.0.0.1", "169.254.169.254", "100.100.100.200", "fd00:ec2::254", "64:ff9b::1", "2002::1"} {
		if controlPublic("tcp", net.JoinHostPort(ip, "443"), nil) == nil {
			t.Errorf("unexpected public classification: %s", ip)
		}
	}
	if err := controlPublic("tcp", "1.1.1.1:443", nil); err != nil {
		t.Fatal(err)
	}
	// 只替换传输，跳转规则来自正式 GuardedClient，两个 URL 都指向当前回环测试服务。
	var hits atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "http://"+r.Host+"/sentinel.txt", http.StatusFound)
	}))
	defer s.Close()
	c := GuardedClient(nil)
	c.Transport = s.Client().Transport
	resp, err := c.Get(s.URL)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusFound || hits.Load() != 1 {
		t.Fatalf("HTTPS downgrade handling: err=%v hits=%d", err, hits.Load())
	}
}
