package web

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"minedeck/internal/cloudssh/sshtest"
	"minedeck/internal/fakeserver"
	"minedeck/internal/inst"
	"minedeck/internal/mobile"
)

// 直接调用手机端的 JSON 入口，验证真实的会话、权限、操作目录和日志流。
// 只用现有测试环境里的临时存档和假游戏进程。
type phoneTest struct {
	bridge mobile.Bridge
	id     int64
}

type phoneResult struct {
	OK          bool            `json:"ok"`
	Code        string          `json:"code"`
	Fingerprint string          `json:"fingerprint"`
	Data        json.RawMessage `json:"data"`
}

func (p *phoneTest) do(t *testing.T, op string, params map[string]any, want string) phoneResult {
	t.Helper()
	args := map[string]any{"op": op, "id": p.id, "server": "生存服"}
	for k, v := range params {
		args[k] = v
	}
	in, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	s := p.bridge.Call(string(in))
	var r phoneResult
	if json.Unmarshal([]byte(s), &r) != nil || r.OK != (want == "") || r.Code != want {
		t.Fatalf("%s: ok=%v, code=%q, want %q", op, r.OK, r.Code, want)
	}
	if op == "new" {
		if err := json.Unmarshal(r.Data, &p.id); err != nil {
			t.Fatal(err)
		}
		id := p.id
		t.Cleanup(func() { p.bridge.Call(fmt.Sprintf(`{"op":"close","id":%d}`, id)) })
	}
	return r
}

func TestMobileHTTPSManagement(t *testing.T) {
	e := newFullEnv(t)
	srv := httptest.NewTLSServer(e.h)
	t.Cleanup(srv.Close)
	var phone phoneTest
	phone.do(t, "new", nil, "")
	opts := map[string]any{"kind": "https", "address": srv.URL, "password": lanPass}
	args := map[string]any{"connection": opts}
	first := phone.do(t, "open", args, "trustCert")
	if len(first.Fingerprint) != 64 {
		t.Fatal("missing certificate fingerprint")
	}
	opts["pin"] = strings.Repeat("0", 64)
	phone.do(t, "open", args, "pinChanged")
	opts["pin"] = first.Fingerprint
	var auth struct{ Session string }
	// 没有选择保存登录状态时，会话不交给手机端。
	once := phone.do(t, "open", args, "")
	if json.Unmarshal(once.Data, &auth) != nil || auth.Session != "" {
		t.Fatal("session exported without consent")
	}
	phone.do(t, "logout", nil, "")
	phone.do(t, "close", nil, "")
	phone.do(t, "new", nil, "")
	opts["keep"] = true
	opened := phone.do(t, "open", args, "")
	if json.Unmarshal(opened.Data, &auth) != nil || auth.Session == "" {
		t.Fatal("no saved HTTPS session")
	}
	list := phone.do(t, "instances", nil, "")
	if !strings.Contains(string(list.Data), "生存服") {
		t.Fatal("server list")
	}
	metadata := phone.do(t, "addresses", nil, "")
	if strings.Contains(string(metadata.Data), "config") || strings.Contains(string(metadata.Data), "csrf") {
		t.Fatal("unexpected configuration")
	}
	phone.do(t, "players", nil, "")
	phone.do(t, "whitelist", map[string]any{"value": "MobileTest"}, "")
	if !strings.Contains(string(phone.do(t, "players", nil, "").Data), "MobileTest") {
		t.Fatal("whitelist")
	}
	phone.do(t, "backup", map[string]any{"value": "mobile"}, "")
	if !strings.Contains(string(phone.do(t, "backups", nil, "").Data), "mobile") {
		t.Fatal("backup")
	}
	phone.do(t, "close", nil, "")
	phone.do(t, "new", nil, "")
	delete(opts, "password")
	opts["session"] = auth.Session
	phone.do(t, "open", args, "")
	phone.do(t, "logout", nil, "")
	phone.do(t, "instances", nil, "expired")
	phone.do(t, "close", nil, "")
	phone.do(t, "new", nil, "")
	phone.do(t, "open", args, "expired")
}

func TestMobileSSHManagement(t *testing.T) {
	e := newFullEnv(t)
	token, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	vps := httptest.NewServer(e.h)
	t.Cleanup(vps.Close)
	line := fmt.Sprintf("http://127.0.0.1:%d/next/#token=%s", vps.Listener.Addr().(*net.TCPAddr).Port, token)
	peer := sshtest.New(t, sshtest.Options{Password: sshtest.TestPassword, Target: vps.Listener.Addr().String(),
		Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: line + "\n"} }})
	var phone phoneTest
	phone.do(t, "new", nil, "")
	opts := map[string]any{"kind": "ssh", "address": "127.0.0.1", "user": "ops", "port": peer.Port(), "password": sshtest.TestPassword}
	args := map[string]any{"connection": opts}
	r := phone.do(t, "open", args, "trustHost")
	if r.Fingerprint != peer.HostKey() || peer.Passwords.Load() != 0 {
		t.Fatal("host key must be confirmed before authentication")
	}
	opts["pin"] = r.Fingerprint
	phone.do(t, "open", args, "")
	phone.do(t, "instances", nil, "")
	phone.do(t, "addresses", nil, "")

	t.Setenv(fakeserver.Env, "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = e.mgr.SetJava("生存服", 21, exe); err != nil {
		t.Fatal(err)
	}
	restore := inst.SetPortProbesForTest(map[int]string{}, nil)
	t.Cleanup(restore)
	game, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	wait := func(state string) {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for game.Status() != state {
			if time.Now().After(deadline) {
				t.Fatalf("server %s, want %s", game.Status(), state)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	t.Cleanup(func() {
		if game.Status() != "stopped" {
			_ = e.mgr.Kill(game.Name)
			wait("stopped")
		}
	})
	phone.do(t, "start", nil, "")
	wait("running")
	stream := phone.do(t, "watch", nil, "")
	sub := map[string]any{"stream": stream.Data}
	phone.do(t, "command", map[string]any{"value": "save-all flush"}, "")
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(string(phone.do(t, "read", sub, "").Data), "Saved the game") {
		if time.Now().After(deadline) {
			t.Fatal("no console output")
		}
	}
	phone.do(t, "unwatch", sub, "")
	phone.do(t, "restart", nil, "")
	wait("running")
	phone.do(t, "stop", nil, "")
	wait("stopped")
	phone.do(t, "close", nil, "")
	phone.do(t, "start", nil, "closed")
}
