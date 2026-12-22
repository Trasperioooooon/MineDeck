package cloudconn

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"minedeck/internal/app"
	"minedeck/internal/cloudssh/sshtest"
	"minedeck/internal/events"
)

const fixturePassphrase = "fixture-key-phrase"

type sshRemote struct {
	*httptest.Server
	token, line, staleLine string
	checks                 atomic.Int32
}

func newSSHRemote(t *testing.T, tls bool) *sshRemote {
	t.Helper()
	r := &sshRemote{token: strings.Repeat("ab", 32)}
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/auth/me" {
			r.checks.Add(1)
		}
		if req.Header.Get("X-Token") != r.token || req.URL.Path == "/expired" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.URL.Path == "/api/auth/me" {
			io.WriteString(w, `{"ok":true,"data":{"local":true}}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if tls {
		r.Server = httptest.NewTLSServer(h)
	} else {
		r.Server = httptest.NewServer(h)
	}
	t.Cleanup(r.Close)
	r.line = r.URL + "/next/#token=" + r.token
	r.staleLine = r.URL + "/next/#token=" + strings.Repeat("c", 32)
	return r
}

func (r *sshRemote) serveSSH(t *testing.T, opts sshtest.Options) *sshtest.Server {
	t.Helper()
	opts.Target = r.Listener.Addr().String()
	if opts.Key == nil {
		opts.Password = sshtest.TestPassword
	}
	if opts.Exec == nil {
		opts.Exec = func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: r.line + "\n"} }
	}
	return sshtest.New(t, opts)
}

func trustedSSH(t *testing.T, peers ...*sshtest.Server) (*Manager, *memoryStore) {
	t.Helper()
	var lines []string
	for _, peer := range peers {
		lines = append(lines, knownhosts.Line([]string{peer.Listener.Addr().String()}, peer.Hosts[0].PublicKey()))
	}
	return setupWithKnownHosts(t, sshtest.FixtureFile(t, []byte(strings.Join(lines, "\n"))))
}

func sshSettings(peer *sshtest.Server) app.CloudServerInput {
	return app.CloudServerInput{
		Name: "甲", Method: app.CloudMethodSSH, SSHHost: "127.0.0.1", SSHPort: peer.Port(),
		SSHUser: "ops", SSHAuth: "password",
	}
}

func addSSH(t *testing.T, in app.CloudServerInput) string {
	t.Helper()
	s, err := app.AddCloudServer(in)
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func sshPasswordInput() ConnectInput {
	pw := sshtest.TestPassword
	return ConnectInput{SSHPassword: &pw}
}

func checkStored(t *testing.T, store *memoryStore, id, field, want string) {
	t.Helper()
	got, err := store.Get("cloud." + id + "." + field)
	if err != nil || got != want {
		t.Fatalf("凭据 %s 的保存或清除不符合预期", field)
	}
}

// 直接核对给界面的 JSON，防止零值字段、网址连法的字段或未约定的内容混进来。
func checkSSHPublic(t *testing.T, id, want string, v any, hidden ...string) {
	t.Helper()
	raw, err := json.Marshal(v)
	var data map[string]string
	if err != nil || json.Unmarshal(raw, &data) != nil || data["id"] != id || data["state"] != want || data["message"] == "" {
		t.Fatalf("%s 状态的公共字段不符，实际 %s", want, data["state"])
	}
	if at, err := time.Parse(time.RFC3339Nano, data["changedAt"]); err != nil || at.IsZero() {
		t.Fatal("状态缺少有效的 changedAt")
	}
	var extra []string
	switch want {
	case "idle", "connected", "needSSHPassword", "needKeyPassphrase", "badKeyPassphrase":
	case "connecting":
		if !strings.Contains(data["message"], "SSH") {
			t.Fatal("正在连接时应使用 SSH 文案")
		}
	case "hostKeyUnknown":
		extra = []string{"seenHostKey"}
	case "hostKeyChanged":
		extra = []string{"seenHostKey", "savedHostKey"}
	case "sshAuthFailed", "keyError", "forwardingDisabled":
		extra = []string{"detail"}
	case "needToken":
		extra = []string{"command", "detail"}
		if data["command"] != "sudo -u minedeck minedeck url" {
			t.Fatal("手贴令牌的命令不符")
		}
	case "unreachable":
		if data["detail"] != "" {
			extra = append(extra, "detail")
		}
		// SSH 连上了、MineDeck 不通时带一条查服务状态的命令（12-19 真机）
		const serviceMessage = "SSH 已连接，但服务器上的 MineDeck 未运行或端口有误"
		if data["command"] != "" || data["message"] == serviceMessage {
			if data["command"] != "sudo systemctl status minedeck" || data["message"] != serviceMessage {
				t.Fatal("查服务状态的命令只能用于 SSH 已连上但 MineDeck 不通的提示")
			}
			extra = append(extra, "command")
		}
	default:
		t.Fatal("未约定的 SSH 状态")
	}
	if len(data) != 4+len(extra) {
		t.Fatalf("%s 的字段数量不符", want)
	}
	for _, key := range extra {
		if data[key] == "" {
			t.Fatalf("%s 缺少 %s", want, key)
		}
	}
	if detail := data["detail"]; utf8.RuneCountInString(detail) > 300 || strings.IndexFunc(detail, unicode.IsControl) >= 0 {
		t.Fatal("SSH 错误详情未清洗")
	}
	for _, secret := range hidden {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("%s 含有敏感内容", want)
		}
	}
}

func sshConnect(t *testing.T, m *Manager, id string, in ConnectInput, want string) State {
	t.Helper()
	s, err := m.ConnectWith(t.Context(), id, in)
	if err != nil || s.State != want {
		t.Fatalf("期望 %s，得到 %s（错误类型 %T）", want, s.State, err)
	}
	checkSSHPublic(t, id, want, s)
	return s
}

func cloudEvents(id string) <-chan events.Event {
	ch := make(chan events.Event, 32)
	events.Subscribe(func(e events.Event) {
		if e.Type == "cloud.state" && e.Data["id"] == id {
			select {
			case ch <- e:
			default:
			}
		}
	})
	return ch
}

func expectSSHEvent(t *testing.T, ch <-chan events.Event, id, want string, hidden ...string) {
	t.Helper()
	select {
	case e := <-ch:
		checkSSHPublic(t, id, want, e.Data, hidden...)
	case <-time.After(5 * time.Second):
		t.Fatalf("没有收到 %s 事件", want)
	}
}

func TestSSHHostKeyConfirmation(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, store := setup(t)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, ConnectInput{}, NeedSSHPassword)
	if peer.Accepts.Load() != 0 {
		t.Fatal("没有密码不应拨号")
	}
	s := sshConnect(t, m, id, sshPasswordInput(), HostKeyUnknown)
	if s.SeenHostKey != peer.HostKey() || peer.Auths.Load() != 0 || peer.Accepts.Load() != 1 {
		t.Fatal("未知主机密钥必须在认证前中止握手")
	}
	checkStored(t, store, id, "sshpw", "")
	if _, err := m.AcceptHostKey(t.Context(), id, s.SeenHostKey+"x"); !errors.Is(err, errHostKey) ||
		app.ListCloudServers()[0].SSHHostKey != "" || peer.Accepts.Load() != 1 {
		t.Fatal("不匹配的确认不应写配置或重新握手")
	}
	s, err := m.AcceptHostKey(t.Context(), id, s.SeenHostKey)
	if err != nil || peer.Passwords.Load() != 1 || peer.Accepts.Load() != 2 {
		t.Fatal("确认后应使用暂存的输入重新认证一次")
	}
	checkSSHPublic(t, id, Connected, s)
	checkStored(t, store, id, "sshpw", sshtest.TestPassword)
	raw, err := os.ReadFile(app.ConfigFile())
	if err != nil || !strings.Contains(string(raw), peer.HostKey()) || strings.Contains(string(raw), sshtest.TestPassword) || strings.Contains(string(raw), r.token) {
		t.Fatal("临时配置没有保存主机密钥或包含明文凭据")
	}
	if _, err := m.AcceptHostKey(t.Context(), id, peer.HostKey()); !errors.Is(err, errHostKey) {
		t.Fatal("不能重复确认已处理的握手")
	}

	auths := peer.Auths.Load()
	_, next := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	peer.NextHost.Store(&next)
	s = sshConnect(t, m, id, ConnectInput{}, HostKeyChanged)
	if s.SeenHostKey != sshtest.Fingerprint(next) || s.SavedHostKey != peer.HostKey() || peer.Auths.Load() != auths {
		t.Fatal("密钥变更时应展示新旧指纹且不认证")
	}
	if _, err := m.AcceptHostKey(t.Context(), id, s.SavedHostKey); !errors.Is(err, errHostKey) || app.ListCloudServers()[0].SSHHostKey != peer.HostKey() {
		t.Fatal("不能用旧指纹确认新密钥")
	}
	s, err = m.AcceptHostKey(t.Context(), id, s.SeenHostKey)
	if err != nil || app.ListCloudServers()[0].SSHHostKey != sshtest.Fingerprint(next) || peer.Passwords.Load() != 2 {
		t.Fatal("确认后应更新指纹并用保存的密码连接")
	}
	checkSSHPublic(t, id, Connected, s)
}

func TestSSHKnownHostsAndPassword(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, store := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	in := sshPasswordInput()
	no, yes := false, true
	in.Remember = &no
	sshConnect(t, m, id, in, Connected)
	if peer.Accepts.Load() != 1 || app.ListCloudServers()[0].SSHHostKey != peer.HostKey() {
		t.Fatal("known_hosts 精确命中应当免确认并写回指纹")
	}
	checkStored(t, store, id, "sshpw", "")
	sshConnect(t, m, id, ConnectInput{}, NeedSSHPassword)
	in.Remember = &yes
	sshConnect(t, m, id, in, Connected)
	checkStored(t, store, id, "sshpw", sshtest.TestPassword)
	peer.DenyPassword.Store(true)
	before := peer.Passwords.Load()
	sshConnect(t, m, id, ConnectInput{}, SSHAuthFailed)
	checkStored(t, store, id, "sshpw", "")
	sshConnect(t, m, id, ConnectInput{}, NeedSSHPassword)
	if peer.Passwords.Load() != before+1 {
		t.Fatal("保存的密码被拒后不应自动重试或继续使用")
	}
}

func TestSSHKeyPassphrase(t *testing.T) {
	key, signer := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{Key: signer.PublicKey()})
	m, store := trustedSSH(t, peer)
	in := sshSettings(peer)
	in.SSHAuth, in.SSHKeyPath = "key", sshtest.KeyFile(t, key, fixturePassphrase)
	id := addSSH(t, in)
	sshConnect(t, m, id, ConnectInput{}, NeedKeyPassphrase)
	bad, good := "wrong-phrase", fixturePassphrase
	sshConnect(t, m, id, ConnectInput{KeyPassphrase: &bad}, BadKeyPassphrase)
	store.Set("cloud."+id+".keypass", bad)
	sshConnect(t, m, id, ConnectInput{}, BadKeyPassphrase)
	checkStored(t, store, id, "keypass", "")
	if peer.Accepts.Load() != 0 {
		t.Fatal("缺少口令或解密失败时不应连服务器")
	}
	sshConnect(t, m, id, ConnectInput{KeyPassphrase: &good}, Connected)
	checkStored(t, store, id, "keypass", good)
	checkStored(t, store, id, "sshpw", "")
	no := false
	sshConnect(t, m, id, ConnectInput{Remember: &no}, Connected)
	checkStored(t, store, id, "keypass", "")
	sshConnect(t, m, id, ConnectInput{}, NeedKeyPassphrase)
	in.SSHKeyPath = sshtest.FixtureFile(t, []byte("PuTTY-User-Key-File-3: ssh-ed25519"))
	if _, err := m.UpdateServer(id, in); err != nil {
		t.Fatal(err)
	}
	s := sshConnect(t, m, id, ConnectInput{}, KeyError)
	if !strings.Contains(s.Detail, "PuTTYgen") || peer.Accepts.Load() != 2 {
		t.Fatal("私钥错误应在本机给出转换提示")
	}
}

func TestSSHPasteTokenAndPrivacy(t *testing.T) {
	for _, auth := range []string{"password", "key"} {
		t.Run(auth, func(t *testing.T) {
			r := newSSHRemote(t, true)
			no := false
			secret, path := sshtest.TestPassword, ""
			input := ConnectInput{Remember: &no, SSHPassword: &secret}
			opts := sshtest.Options{}
			if auth == "key" {
				key, signer := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
				secret, path = fixturePassphrase, sshtest.KeyFile(t, key, fixturePassphrase)
				input = ConnectInput{Remember: &no, KeyPassphrase: &secret}
				opts.Key = signer.PublicKey()
			}
			opts.Exec = func() sshtest.ExecResult {
				return sshtest.ExecResult{Code: 1, Stderr: "sudo:\r\n" + secret + " " + r.line}
			}
			peer := r.serveSSH(t, opts)
			m, store := trustedSSH(t, peer)
			in := sshSettings(peer)
			in.SSHAuth, in.SSHKeyPath = auth, path
			id := addSSH(t, in)
			ch := cloudEvents(id)
			need := sshConnect(t, m, id, input, NeedToken)
			if currentSSH(m) != nil {
				t.Fatal("等贴令牌时必须关闭 SSH 连接")
			}
			invalid := r.line + "-invalid"
			if _, err := m.PasteToken(t.Context(), id, invalid); err == nil || strings.Contains(err.Error(), r.token) || !strings.Contains(err.Error(), "整行") {
				t.Fatal("格式错误应提示贴整行且不能回显输入")
			}
			checkStored(t, store, id, "token", "")
			if peer.Accepts.Load() != 1 {
				t.Fatal("格式错误不能触发重连")
			}
			rejected, err := m.PasteToken(t.Context(), id, r.staleLine)
			if err != nil || rejected.State != NeedToken || currentSSH(m) != nil {
				t.Fatal("手贴令牌核对失败应关连接并再次等待输入")
			}
			checkStored(t, store, id, "token", "")
			connected, err := m.PasteToken(t.Context(), id, "  "+r.line+"\r\n")
			if err != nil || connected.State != Connected || peer.Accepts.Load() != 3 || peer.Execs.Load() != 1 || r.checks.Load() != 2 {
				t.Fatal("手贴后应使用内存凭据重连并核对，不再运行命令")
			}
			checkStored(t, store, id, "token", r.line)
			checkStored(t, store, id, "sshpw", "")
			checkStored(t, store, id, "keypass", "")
			if _, err := m.PasteToken(t.Context(), id, r.staleLine); err == nil {
				t.Fatal("已连接时不能提交令牌")
			}
			url := entry(t, m, id)
			base, cookie := openFrame(t, url)
			hidden := []string{secret, r.token, r.line, r.staleLine, strings.Repeat("c", 32), invalid, url, "/__entry/", strings.TrimPrefix(base, "http://127.0.0.1")}
			checkSSHPublic(t, id, NeedToken, need, hidden...)
			checkSSHPublic(t, id, NeedToken, rejected, hidden...)
			checkSSHPublic(t, id, Connected, connected, hidden...)
			checkSSHPublic(t, id, Connected, m.Status()[0], hidden...)
			request(base+"/expired", "same-origin", cookie)
			waitFor(t, m, NeedToken)
			checkSSHPublic(t, id, NeedToken, m.Status()[0], hidden...)
			checkStored(t, store, id, "token", "")
			if peer.Accepts.Load() != 3 || peer.Execs.Load() != 1 || currentSSH(m) != nil {
				t.Fatal("中转口拒绝手贴令牌后不能静默重试")
			}
			if err := m.Disconnect(id); err != nil {
				t.Fatal(err)
			}
			for _, state := range []string{Connecting, NeedToken, Connecting, NeedToken, Connecting, Connected, NeedToken, Idle} {
				expectSSHEvent(t, ch, id, state, hidden...)
			}
		})
	}
}

func TestSSHAutoTokenReread(t *testing.T) {
	for _, want := range []string{Connected, NeedToken} {
		t.Run(want, func(t *testing.T) {
			r := newSSHRemote(t, false)
			var reads atomic.Int32
			peer := r.serveSSH(t, sshtest.Options{Exec: func() sshtest.ExecResult {
				if reads.Add(1) == 1 || want == NeedToken {
					return sshtest.ExecResult{Stdout: r.staleLine}
				}
				return sshtest.ExecResult{Stdout: r.line}
			}})
			m, store := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			sshConnect(t, m, id, sshPasswordInput(), want)
			if peer.Execs.Load() != 2 || r.checks.Load() != 2 || peer.Accepts.Load() != 1 {
				t.Fatal("自动令牌被拒应只在原通道重读、核对一次")
			}
			checkStored(t, store, id, "token", "")
			if want == Connected {
				openFrame(t, entry(t, m, id))
			}
		})
	}
}

func TestSSHForwardingErrors(t *testing.T) {
	for _, tc := range []struct {
		reason ssh.RejectionReason
		want   string
	}{
		{ssh.Prohibited, ForwardingDisabled},
		{ssh.ConnectionFailed, Unreachable},
	} {
		t.Run(tc.want, func(t *testing.T) {
			r := newSSHRemote(t, false)
			peer := r.serveSSH(t, sshtest.Options{Reject: tc.reason, RejectText: "refused\r\n" + strings.Repeat("字", 330)})
			m, _ := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			s := sshConnect(t, m, id, sshPasswordInput(), tc.want)
			if s.Detail == "" || peer.Forwards.Load() != 1 || r.checks.Load() != 0 || currentSSH(m) != nil {
				t.Fatal("打不开通道时不应启动中转或保留 SSH")
			}
			if tc.want == Unreachable && (!strings.Contains(s.Message, "MineDeck 未运行") || s.Command != "sudo systemctl status minedeck") {
				t.Fatal("远端端口无服务应与 SSH 连接失败区分，并给出查服务状态的命令")
			}
		})
	}
}
