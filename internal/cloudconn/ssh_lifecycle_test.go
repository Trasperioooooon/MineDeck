package cloudconn

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"minedeck/internal/app"
	"minedeck/internal/cloudssh"
	"minedeck/internal/cloudssh/sshtest"
)

func currentSSH(m *Manager) *cloudssh.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil || m.active.ssh == nil {
		return nil
	}
	return m.active.ssh.client
}

func checkSSHClosed(t *testing.T, client *cloudssh.Client) {
	t.Helper()
	select {
	case <-client.Done():
	default:
		t.Fatal("旧 SSH 连接没有关闭")
	}
}

func TestSSHUnauthorizedDoesNotBlock(t *testing.T) {
	// Close 会直接关掉浏览器的 socket，单测客户端读到 EOF 不能证明处理协程已经返回。
	// 另按 OnUnauthorized 的持锁方式直接测回调，两个用例都让第二次读令牌停在闸门上。
	for _, via := range []string{"request", "callback"} {
		t.Run(via, func(t *testing.T) {
			r := newSSHRemote(t, false)
			reading, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			var reads atomic.Int32
			peer := r.serveSSH(t, sshtest.Options{Exec: func() sshtest.ExecResult {
				if reads.Add(1) == 2 {
					close(reading)
					<-release
				}
				return sshtest.ExecResult{Stdout: r.line}
			}})
			m, store := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			first := sshConnect(t, m, id, sshPasswordInput(), Connected)
			client := currentSSH(m)
			base, cookie := openFrame(t, entry(t, m, id))
			req, err := http.NewRequestWithContext(t.Context(), "GET", base+"/expired", nil)
			if err != nil {
				t.Fatal("无法创建中转请求")
			}
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.AddCookie(cookie)
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				if via == "callback" {
					m.mu.Lock()
					defer m.mu.Unlock()
					m.sshLostLocked(m.active, true, false)
					return
				}
				if resp, err := http.DefaultClient.Do(req); err == nil {
					resp.Body.Close()
				}
			}()
			select {
			case <-reading:
			case <-time.After(5 * time.Second):
				t.Fatal("401 没有触发重读令牌")
			}
			select {
			case <-returned:
			case <-time.After(2 * time.Second):
				t.Fatal("401 请求或回调在等待读取令牌")
			}
			checkSSHPublic(t, id, Connecting, m.Status()[0])
			if _, err := m.Entry(id); err == nil {
				t.Fatal("重读期间不应签发旧中转口的入口")
			}
			resume()
			waitFor(t, m, Connected)
			if !m.Status()[0].ChangedAt.After(first.ChangedAt) || currentSSH(m) != client || r.checks.Load() != 2 {
				t.Fatal("应复用 SSH 核对令牌，成功后更新 changedAt")
			}
			checkStored(t, store, id, "token", "")
			base, cookie = openFrame(t, entry(t, m, id))
			request(base+"/expired", "same-origin", cookie)
			waitFor(t, m, NeedToken)
			checkSSHClosed(t, client)
			if peer.Accepts.Load() != 1 || peer.Execs.Load() != 2 || r.checks.Load() != 2 {
				t.Fatal("再收到 401 不应循环重试")
			}
		})
	}
}

func TestSSHDisconnectAndRetry(t *testing.T) {
	for _, want := range []string{Connected, SSHAuthFailed, HostKeyChanged, Idle} {
		t.Run(want, func(t *testing.T) {
			r := newSSHRemote(t, false)
			peer := r.serveSSH(t, sshtest.Options{})
			m, store := trustedSSH(t, peer)
			// 即使时钟精度不够，换框也必须能看到不同的 changedAt。
			m.now = func() time.Time { return time.Unix(1800000000, 0) }
			id := addSSH(t, sshSettings(peer))
			input := sshPasswordInput()
			remember := want == SSHAuthFailed
			input.Remember = &remember
			first := sshConnect(t, m, id, input, Connected)
			old := currentSSH(m)
			ch := cloudEvents(id)
			switch want {
			case SSHAuthFailed:
				peer.DenyPassword.Store(true)
			case HostKeyChanged:
				_, next := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
				peer.NextHost.Store(&next)
			}
			if want == Idle {
				if err := m.Disconnect(id); err != nil {
					t.Fatal(err)
				}
			} else {
				peer.Disconnect()
				expectSSHEvent(t, ch, id, Connecting)
			}
			expectSSHEvent(t, ch, id, want)
			checkSSHClosed(t, old)
			s := m.Status()[0]
			checkSSHPublic(t, id, want, s)
			if want == Connected {
				if !s.ChangedAt.After(first.ChangedAt) || currentSSH(m) == old || peer.Execs.Load() != 2 {
					t.Fatal("静默重连应重新建通道、读令牌并更新 changedAt")
				}
				openFrame(t, entry(t, m, id))
				peer.Disconnect()
				expectSSHEvent(t, ch, id, Unreachable)
				// 时钟没动：上一次静默重来不到一分钟又断，停下，说明里讲清是接连断开
				if s := m.Status()[0]; !strings.Contains(s.Message, "接连断开") || s.Command != "" {
					t.Fatal("一分钟内再次断线应停止自动重连并说明，不带命令")
				}
			}
			accepts, passwords := int32(2), int32(2)
			if want == HostKeyChanged {
				passwords = 1
				if app.ListCloudServers()[0].SSHHostKey != peer.HostKey() {
					t.Fatal("重连时不能自动接受新指纹")
				}
			} else if want == Idle {
				accepts, passwords = 1, 1
			}
			checkStored(t, store, id, "sshpw", "")
			if currentSSH(m) != nil || peer.Accepts.Load() != accepts || peer.Passwords.Load() != passwords {
				t.Fatal("断线后的连接或认证次数不符")
			}
			select {
			case <-ch:
				t.Fatal("已停止重试却又发出了状态变化")
			case <-time.After(100 * time.Millisecond):
			}
		})
	}
}

func TestSSHCancelInFlight(t *testing.T) {
	for _, phase := range []string{"auth", "readToken"} {
		t.Run(phase, func(t *testing.T) {
			r := newSSHRemote(t, false)
			started, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			opts := sshtest.Options{}
			if phase == "auth" {
				opts.AuthStarted, opts.AuthRelease = started, release
			} else {
				opts.Exec = func() sshtest.ExecResult { return sshtest.ExecResult{Hang: true} }
			}
			peer := r.serveSSH(t, opts)
			if phase == "readToken" {
				started = peer.Started
			}
			m, store := trustedSSH(t, peer)
			id := addSSH(t, sshSettings(peer))
			done := make(chan error, 1)
			go func() {
				_, err := m.ConnectWith(t.Context(), id, sshPasswordInput())
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("未进入预期的 SSH 网络操作")
			}
			checkSSHPublic(t, id, Connecting, m.Status()[0])
			if err := m.Forget(id); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, errCanceled) {
					t.Fatal("旧连接应返回取消")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("忘记凭据没有取消网络操作")
			}
			checkStored(t, store, id, "sshpw", "")
			if phase == "auth" && app.ListCloudServers()[0].SSHHostKey != "" {
				t.Fatal("旧握手写回了主机密钥")
			}
			if _, err := m.Entry(id); err == nil || m.Status()[0].State != Idle || r.checks.Load() != 0 {
				t.Fatal("取消的连接不能继续核对或启动中转口")
			}
		})
	}
}

func TestSSHLeaveAndSwitch(t *testing.T) {
	r := newSSHRemote(t, false)
	a, b := r.serveSSH(t, sshtest.Options{}), r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, a, b)
	id := addSSH(t, sshSettings(a))
	other := sshSettings(b)
	other.Name = "乙"
	id2 := addSSH(t, other)
	var now time.Duration
	var fire func()
	m.afterFunc = func(d time.Duration, f func()) *time.Timer {
		if d != 10*time.Minute {
			t.Fatal("SSH 离开保留时间不是十分钟")
		}
		at := now + d
		fire = func() {
			if now >= at {
				f()
			}
		}
		return time.NewTimer(time.Hour)
	}
	leave := func(id string) {
		t.Helper()
		if err := m.Leave(id); err != nil || fire == nil {
			t.Fatal("离开没有启动计时器")
		}
	}
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	old := currentSSH(m)
	leave(id)
	now += 9 * time.Minute
	fire()
	entry(t, m, id)
	now += time.Minute
	fire() // 已经排队的旧计时回调
	if currentSSH(m) != old || m.Status()[0].State != Connected {
		t.Fatal("重新开框没有取消离开计时")
	}
	leave(id)
	sshConnect(t, m, id2, sshPasswordInput(), Connected)
	checkSSHClosed(t, old)
	now += 10 * time.Minute
	fire()
	states := m.Status()
	if _, err := m.Entry(id); err == nil || states[0].State != Idle || states[1].State != Connected {
		t.Fatal("换台后只应保留新连接，旧计时器不能影响它")
	}
	openFrame(t, entry(t, m, id2))
	second := currentSSH(m)
	leave(id2)
	now += 10 * time.Minute
	fire()
	checkSSHClosed(t, second)
	if m.Status()[1].State != Idle || a.Accepts.Load() != 1 || b.Accepts.Load() != 1 {
		t.Fatal("离开超时应断开且不重连")
	}
}

func TestSSHServerChanges(t *testing.T) {
	r := newSSHRemote(t, false)
	key, signer := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	peer := r.serveSSH(t, sshtest.Options{Key: signer.PublicKey()})
	original := sshSettings(peer)
	original.SSHAuth, original.SSHKeyPath = "key", sshtest.KeyFile(t, key, "")
	for _, action := range []string{
		"method", "sshHost", "sshPort", "sshUser", "sshAuth", "sshKeyPath",
		"name", "publicAddr", "rememberOff", "delete", "forget", "rollback",
	} {
		t.Run(action, func(t *testing.T) {
			m, store := trustedSSH(t, peer)
			id := addSSH(t, original)
			sshConnect(t, m, id, ConnectInput{}, Connected)
			client := currentSSH(m)
			old := app.ListCloudServers()[0]
			fields := []string{"password", "session", "sshpw", "keypass", "token"}
			for _, field := range fields {
				store.Set("cloud."+id+"."+field, "fixture")
			}
			in := original
			switch action {
			case "method":
				in.Method, in.URL = app.CloudMethodURL, r.URL
			case "sshHost":
				in.SSHHost = "localhost" // 只改配置，不拨号
			case "sshPort":
				in.SSHPort = in.SSHPort%65535 + 1
			case "sshUser":
				in.SSHUser = "root"
			case "sshAuth":
				in.SSHAuth = "password"
			case "sshKeyPath":
				in.SSHKeyPath += ".new"
			case "name":
				in.Name = "新名称"
			case "publicAddr":
				in.PublicAddr = "127.0.0.1:25565"
			case "rememberOff":
				in.RememberPassword = new(bool)
			case "rollback":
				in.SSHUser = "root"
				store.fail = true
			}
			var err error
			switch action {
			case "delete":
				err = m.DeleteServer(id)
			case "forget":
				err = m.Forget(id)
			default:
				_, err = m.UpdateServer(id, in)
			}
			if action == "rollback" {
				if !errors.Is(err, errCredentials) || app.ListCloudServers()[0] != old {
					t.Fatal("清理失败时不应让新目标继承旧凭据")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			keep := action == "name" || action == "publicAddr" || action == "rememberOff"
			for _, field := range fields {
				want := ""
				if action == "rollback" || keep && (action != "rememberOff" || field == "session" || field == "token") {
					want = "fixture"
				}
				checkStored(t, store, id, field, want)
			}
			if keep {
				if m.Status()[0].State != Connected || currentSSH(m) != client {
					t.Fatal("只改名称、公网地址或记住开关不应断开")
				}
				return
			}
			checkSSHClosed(t, client)
			states := m.Status()
			if action == "delete" {
				if len(states) != 0 || len(app.ListCloudServers()) != 0 {
					t.Fatal("删除后应移除配置和状态")
				}
			} else if len(states) != 1 || states[0].State != Idle {
				t.Fatal("修改连接目标或忘记凭据后应断开")
			}
		})
	}
}
