package web

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"minedeck/internal/cloudconn"
	"minedeck/internal/cloudssh/sshtest"
)

// SSH 连法连真的 MineDeck：服务器那一端不用手写的假回答，而是这个包真的网页服务（同一套路由、
// 鉴权中间件和 writeJSON 信封）。12-19 Carbon 复审查出核对本机身份时漏看了 {"ok":true,"data":{...}} 这一层，
// 各包的测试都用手写的假回答，所以没发现；这条用例让服务器那一端的回答格式和真的一致。
func TestCloudSSHAgainstRealServer(t *testing.T) {
	store := cloudTestStore{}
	m := cloudconn.New(cloudconn.Options{Port: 27333, KnownHosts: new(string), Secrets: store})
	h := cloudWebWithManager(t, m)
	token, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	// VPS 上的 MineDeck：只听回环，SSH 通道的 direct-tcpip 转到这里，进来的连接来自 127.0.0.1（同真机上 sshd 转发）
	vps := httptest.NewServer(h)
	t.Cleanup(vps.Close)
	port := vps.Listener.Addr().(*net.TCPAddr).Port
	var line atomic.Pointer[string] // 服务器上 minedeck url 打出来的那一行
	good := fmt.Sprintf("http://127.0.0.1:%d/next/#token=%s", port, token)
	line.Store(&good)
	peer := sshtest.New(t, sshtest.Options{
		Password: sshtest.TestPassword, Target: vps.Listener.Addr().String(),
		Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: *line.Load() + "\n"} },
	})

	const servers = "/api/cloud/servers"
	in, _ := json.Marshal(map[string]any{
		"name": "真机", "method": "ssh", "sshHost": "127.0.0.1", "sshPort": peer.Port(), "sshUser": "ops", "sshAuth": "password",
	})
	id := cloudData(t, cloudReq(t, h, "POST", servers, string(in), false))["server"].(map[string]any)["id"].(string)
	base := servers + "/" + id
	post := func(path string, args map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(args)
		rec := cloudReq(t, h, "POST", path, string(raw), false)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 回了 HTTP %d", path, rec.Code)
		}
		return cloudData(t, rec)
	}
	s := post(base+"/connect", map[string]any{"sshPassword": sshtest.TestPassword, "remember": false})
	if s["state"] != "hostKeyUnknown" {
		t.Fatalf("第一次连应先核对主机密钥，实际 %v", s["state"])
	}
	s = post(base+"/hostkey", map[string]any{"hostKey": s["seenHostKey"]})
	if s["state"] != "connected" {
		t.Fatalf("自动读到令牌、经通道问真的 /api/auth/me 以后应连上，实际 %v（%v）", s["state"], s["detail"])
	}
	if peer.Execs.Load() != 1 || peer.Forwards.Load() < 1 {
		t.Fatal("应在服务器上读一次令牌、经通道核对一次")
	}

	// 令牌不对时真服务器回 401：自动读的令牌被拒，重读一次还是被拒，进 needToken。
	// 读不到地址也会进 needToken，所以另外核对：服务器上跑了两次命令、经通道问了两次、原因是令牌被拒
	m.Disconnect(id)
	bad := fmt.Sprintf("http://127.0.0.1:%d/next/#token=%s", port, "0123456789abcdef0123456789abcdef")
	line.Store(&bad)
	execs, forwards := peer.Execs.Load(), peer.Forwards.Load()
	s = post(base+"/connect", map[string]any{"sshPassword": sshtest.TestPassword, "remember": false})
	if s["state"] != "needToken" {
		t.Fatalf("真服务器拒绝令牌时应进 needToken，实际 %v", s["state"])
	}
	if peer.Execs.Load()-execs != 2 || peer.Forwards.Load()-forwards != 2 {
		t.Fatalf("应读两次令牌、经通道问两次，实际 %d、%d", peer.Execs.Load()-execs, peer.Forwards.Load()-forwards)
	}
	if detail, _ := s["detail"].(string); !strings.Contains(detail, "拒绝了本机令牌") {
		t.Fatalf("原因应是令牌被拒：%q", detail)
	}
}
