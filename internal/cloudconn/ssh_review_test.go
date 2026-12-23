package cloudconn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
	"weak"

	"golang.org/x/crypto/ssh"

	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh"
	"minedeck/internal/cloudssh/sshtest"
)

// 12-19 Carbon 复审：静默重连撞上主机密钥变了，用户亲手核对确认以后接着连上，这算一次新的人工连接，
// 之后再意外断线时应当又有一次静默重来的机会，而不是直接报「自动重连失败」。
func TestSSHManualStepRestoresSilentRetry(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	ch := cloudEvents(id)

	// 服务器重装：断线后的静默重连停在「主机密钥变了」
	_, next := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	peer.NextHost.Store(&next)
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, HostKeyChanged)

	// 用户核对后确认，用内存里这次的凭据接着连上
	s, err := m.AcceptHostKey(t.Context(), id, m.Status()[0].SeenHostKey)
	if err != nil || s.State != Connected {
		t.Fatalf("确认新主机密钥后应连上，得到 %s（%T）", s.State, err)
	}
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Connected)

	// 再断一次：静默重来一次，连上
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Connected)
}

// 12-19 GPT 复审：贴令牌那一处也要有用例。静默重连读不到令牌，用户贴进来连上以后，
// 再断线能静默重来一次；又断一次才停在连不上。
func TestSSHPasteTokenRestoresSilentRetry(t *testing.T) {
	r := newSSHRemote(t, false)
	var execFails atomic.Bool
	peer := r.serveSSH(t, sshtest.Options{Exec: func() sshtest.ExecResult {
		if execFails.Load() {
			return sshtest.ExecResult{Code: 1, Stderr: "sudo: a password is required"}
		}
		return sshtest.ExecResult{Stdout: r.line + "\n"}
	}})
	m, _ := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	ch := cloudEvents(id)

	// 断线后静默重连读不到令牌，停在 needToken（这一次静默机会已经用掉）
	execFails.Store(true)
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, NeedToken)

	// 用户贴令牌，连上
	s, err := m.PasteToken(t.Context(), id, r.line)
	if err != nil || s.State != Connected {
		t.Fatalf("贴令牌后应连上，得到 %s（%T）", s.State, err)
	}
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Connected)

	// 再断：静默重来一次（用存下的贴过的令牌），连上
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Connected)

	// 又断（不到一分钟）：停在连不上
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Unreachable)
	if s := m.Status()[0]; !strings.Contains(s.Message, "接连断开") || s.Command != "" {
		t.Fatal("一分钟内再次断线应停止自动重连，不带命令")
	}
}

func sshClock(m *Manager) func(time.Duration) {
	var now atomic.Int64
	now.Store(time.Unix(1800000000, 0).UnixNano())
	m.now = func() time.Time { return time.Unix(0, now.Load()) }
	return func(d time.Duration) { now.Add(int64(d)) }
}

// 12-19 真机：静默重来的机会按时间算。上一次静默重来超过一分钟以后再断，还能再静默重来；
// 一分钟之内又断才停下（防止断了连、连了断地兜圈子）。
func TestSSHSilentRetryWindow(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, peer)
	advance := sshClock(m)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	ch := cloudEvents(id)

	// 等不到事件时，在清理连接前看客户端有没有察觉这次断线。
	var last *cloudssh.Client
	defer func() {
		if !t.Failed() || last == nil {
			return
		}
		select {
		case <-last.Done():
			t.Logf("断线前的 SSH 客户端已退出，累计拨号 %d 次", peer.Accepts.Load())
		default:
			t.Logf("断线前的 SSH 客户端尚未退出，累计拨号 %d 次", peer.Accepts.Load())
		}
	}()
	for i := range 3 {
		if i > 0 {
			advance(61 * time.Second)
		}
		last = currentSSH(m)
		peer.Disconnect()
		expectSSHEvent(t, ch, id, Connecting)
		expectSSHEvent(t, ch, id, Connected)
	}
	advance(59 * time.Second)
	last = currentSSH(m)
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Unreachable)
	s := m.Status()[0]
	if s.State != Unreachable || s.Command != "" || !strings.Contains(s.Message, "接连断开") || peer.Accepts.Load() != 4 || peer.Execs.Load() != 4 {
		t.Fatalf("59 秒后再断应停下，拨号 %d 次，读令牌 %d 次", peer.Accepts.Load(), peer.Execs.Load())
	}
}

func TestSSHAlternatingFailures(t *testing.T) {
	for _, tc := range []struct {
		name         string
		first401     bool
		after        time.Duration
		want         string
		dials, reads int32
	}{
		{"disconnect-401-59s", false, 59 * time.Second, NeedToken, 2, 2},
		{"disconnect-401-60s", false, 60 * time.Second, Connected, 2, 3},
		{"disconnect-401-61s", false, 61 * time.Second, Connected, 2, 3},
		{"401-disconnect-59s", true, 59 * time.Second, Unreachable, 1, 2},
		{"401-disconnect-60s", true, 60 * time.Second, Connected, 2, 3},
		{"401-disconnect-61s", true, 61 * time.Second, Connected, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newSSHRemote(t, false)
			peer := r.serveSSH(t, sshtest.Options{})
			m, _ := trustedSSH(t, peer)
			advance := sshClock(m)
			id := addSSH(t, sshSettings(peer))
			sshConnect(t, m, id, sshPasswordInput(), Connected)
			ch := cloudEvents(id)
			fail := func(unauthorized bool, want string) {
				t.Helper()
				if unauthorized {
					base, cookie := openFrame(t, entry(t, m, id))
					request(base+"/expired", "same-origin", cookie)
				} else {
					peer.Disconnect()
				}
				if want == Connected {
					expectSSHEvent(t, ch, id, Connecting)
				}
				expectSSHEvent(t, ch, id, want)
			}
			fail(tc.first401, Connected)
			advance(tc.after)
			fail(!tc.first401, tc.want)
			s := m.Status()[0]
			checkSSHPublic(t, id, tc.want, s)
			if tc.want == Unreachable && (s.Command != "" || !strings.Contains(s.Message, "接连断开")) {
				t.Fatal("401 后很快断线应停下，不提示查服务")
			}
			if peer.Accepts.Load() != tc.dials || peer.Execs.Load() != tc.reads || r.checks.Load() != tc.reads {
				t.Fatalf("拨号 %d 次，读令牌 %d 次，核对 %d 次", peer.Accepts.Load(), peer.Execs.Load(), r.checks.Load())
			}
		})
	}
}

func TestSSHUnauthorizedReleasesOldRelays(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, peer)
	advance := sshClock(m)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	client := currentSSH(m)
	ch := cloudEvents(id)
	var old []weak.Pointer[cloudrelay.Relay]
	for range 5 {
		advance(61 * time.Second)
		m.mu.Lock()
		old = append(old, weak.Make(m.active.relay))
		done := m.active.relay.Done()
		m.mu.Unlock()
		base, cookie := openFrame(t, entry(t, m, id))
		request(base+"/expired", "same-origin", cookie)
		expectSSHEvent(t, ch, id, Connecting)
		expectSSHEvent(t, ch, id, Connected)
		select {
		case <-done:
		default:
			t.Fatal("旧中转口未关闭")
		}
		if currentSSH(m) != client {
			t.Fatal("401 恢复必须复用 SSH 客户端")
		}
	}
	// 断线监听必须持有 relay 做身份校验。只要还有旧监听卡在 client.Done，
	// 对应的旧中转口就无法回收。用弱引用检查，不依赖整个进程的协程数。
	deadline := time.Now().Add(3 * time.Second)
	for {
		runtime.GC()
		live := 0
		for _, ref := range old {
			if ref.Value() != nil {
				live++
			}
		}
		if live == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("复用客户端时仍有 %d 个旧中转口被引用", live)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 当前中转口仍须监听断线，且只处理一次。
	advance(61 * time.Second)
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Connected)
	if peer.Accepts.Load() != 2 || peer.Execs.Load() != 7 || r.checks.Load() != 7 || currentSSH(m) == client {
		t.Fatal("多轮 401 后断线应只重拨一次并重新核对")
	}
}

// 12-19 真机：贴过、存下的那一行用不了了（服务器后来换成了 HTTPS），清掉它、回到读不到令牌让用户重贴；
// 刚贴的那一行用不了也一样。原来停在 unreachable，重试还用旧地址，界面上没有地方重贴。
func TestSSHStalePastedLine(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Code: 1, Stderr: "sudo: a password is required"} }})
	m, store := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), NeedToken)
	if s, err := m.PasteToken(t.Context(), id, r.line); err != nil || s.State != Connected {
		t.Fatalf("贴对的一行应连上，得到 %s（%T）", s.State, err)
	}
	checkStored(t, store, id, "token", r.line)
	if err := m.Disconnect(id); err != nil {
		t.Fatal(err)
	}

	// 服务器换成 HTTPS 以后，存下的 http 那一行对不上了：这里反过来，把存下的改成 https，对着 http 的假服务器
	stale := strings.Replace(r.line, "http://", "https://", 1)
	store.Set(tokenKey(id), stale)
	s := sshConnect(t, m, id, sshPasswordInput(), NeedToken)
	if !strings.HasPrefix(s.Detail, "粘贴的地址无法使用") {
		t.Fatal("detail 应说明粘贴的地址无法使用")
	}
	checkStored(t, store, id, "token", "")

	// 刚贴的那一行用不了：同样回到读不到令牌、不存
	s, err := m.PasteToken(t.Context(), id, stale)
	if err != nil || s.State != NeedToken || !strings.HasPrefix(s.Detail, "粘贴的地址无法使用") {
		t.Fatalf("刚贴的一行用不了也应回到读不到令牌，得到 %s（%T）", s.State, err)
	}
	checkStored(t, store, id, "token", "")
}

func TestSSHPastedHTTPToHTTPS(t *testing.T) {
	r := newSSHRemote(t, true)
	peer := r.serveSSH(t, sshtest.Options{})
	m, store := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	line := strings.Replace(r.line, "https://", "http://", 1)
	store.Set(tokenKey(id), line)
	ch := cloudEvents(id)
	s := sshConnect(t, m, id, sshPasswordInput(), NeedToken)
	if s.Detail != "粘贴的地址无法使用：HTTP 400" || peer.Execs.Load() != 0 || peer.Forwards.Load() != 1 {
		t.Fatal("旧 HTTP 地址访问 HTTPS 端口应在 HTTP 400 后提示重贴")
	}
	checkStored(t, store, id, "token", "")
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, NeedToken, line, r.token)
}

func TestSSHWrongResponseOnlyClearsPastedLine(t *testing.T) {
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer r.Close()
	line := r.URL + "/next/#token=" + strings.Repeat("a", 32)
	peer := sshtest.New(t, sshtest.Options{
		Password: sshtest.TestPassword, Target: r.Listener.Addr().String(),
		Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: line} },
	})
	m, store := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	s := sshConnect(t, m, id, sshPasswordInput(), Unreachable)
	if s.Command != statusCommand || s.Detail != "HTTP 503" {
		t.Fatal("自动读到的地址收到 503 时应提示查服务")
	}
	store.Set(tokenKey(id), line)
	s = sshConnect(t, m, id, sshPasswordInput(), NeedToken)
	if s.Detail != "粘贴的地址无法使用：HTTP 503" || peer.Execs.Load() != 1 || peer.Forwards.Load() != 2 {
		t.Fatal("手贴地址收到 503 时应按非 200、401 的规矩提示重贴")
	}
	checkStored(t, store, id, "token", "")
}

func TestSSHPastedPortRefused(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, store := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	store.Set(tokenKey(id), r.line)
	r.Close() // SSH 仍然通，回环上的 MineDeck 已停止监听。
	ch := cloudEvents(id)
	s := sshConnect(t, m, id, sshPasswordInput(), Unreachable)
	if s.Command != "sudo systemctl status minedeck" || s.Detail == "" || peer.Execs.Load() != 0 || peer.Forwards.Load() != 1 {
		t.Fatal("端口拒绝连接时应提示查服务状态")
	}
	checkStored(t, store, id, "token", r.line)
	expectSSHEvent(t, ch, id, Connecting)
	expectSSHEvent(t, ch, id, Unreachable, r.line, r.token)
}

func TestSSHPastedCheckInterrupted(t *testing.T) {
	for _, action := range []string{"cancel", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				close(started)
				<-release
			}))
			defer r.Close()
			defer close(release)
			peer := sshtest.New(t, sshtest.Options{Password: sshtest.TestPassword, Target: r.Listener.Addr().String()})
			m, store := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			line := r.URL + "/next/#token=" + strings.Repeat("a", 32)
			store.Set(tokenKey(id), line)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			go func() {
				select {
				case <-started:
					if action == "cancel" {
						cancel()
					} else {
						peer.Disconnect()
					}
				case <-ctx.Done():
				}
			}()
			s, err := m.ConnectWith(ctx, id, sshPasswordInput())
			if err != nil || ctx.Err() == context.DeadlineExceeded || peer.Forwards.Load() != 1 {
				t.Fatal("中断核对时未及时返回状态")
			}
			checkSSHPublic(t, id, Unreachable, s, line)
			checkStored(t, store, id, "token", line)
			if action == "disconnect" && s.Command != "" || action == "cancel" && s.Command != statusCommand {
				t.Fatal("核对取消与 SSH 断线时的命令应有区别")
			}
		})
	}
}

func TestSSHUnreachableWithoutCommand(t *testing.T) {
	for _, phase := range []string{"dial", "reconnect"} {
		t.Run(phase, func(t *testing.T) {
			reconnect := phase == "reconnect"
			r := newSSHRemote(t, false)
			peer := r.serveSSH(t, sshtest.Options{})
			m, _ := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			if reconnect {
				sshConnect(t, m, id, sshPasswordInput(), Connected)
			}
			ch := cloudEvents(id)
			peer.Listener.Close()
			want := "无法连接 SSH，请检查主机和端口"
			if reconnect {
				want = "SSH 连接已断开，自动重连失败"
				peer.Disconnect()
			} else {
				sshConnect(t, m, id, sshPasswordInput(), Unreachable)
			}
			expectSSHEvent(t, ch, id, Connecting)
			expectSSHEvent(t, ch, id, Unreachable)
			if s := m.Status()[0]; s.Message != want || s.Command != "" {
				t.Fatal("SSH 拨号或断线重连失败不应提示查 MineDeck 服务")
			}
		})
	}
}

func TestSSHPrefixedDetailLimit(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, peer)
	id := addSSH(t, sshSettings(peer))
	ch := cloudEvents(id)
	prefix := "贴的地址用不了："
	detail := prefix + strings.Repeat("字", 300)
	m.mu.Lock()
	s := m.sshFailureLocked(&connection{id: id, ssh: &sshConnection{}}, &cloudssh.NeedTokenError{Detail: detail})
	m.mu.Unlock()
	for _, got := range []State{s, m.Status()[0]} {
		checkSSHPublic(t, id, NeedToken, got)
		if !utf8.ValidString(got.Detail) || utf8.RuneCountInString(got.Detail) != 300 || !strings.HasPrefix(got.Detail, prefix) {
			t.Fatal("带本机前缀的详情应截到 300 个完整字符")
		}
	}
	expectSSHEvent(t, ch, id, NeedToken)
}
