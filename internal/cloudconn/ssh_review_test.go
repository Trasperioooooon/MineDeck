package cloudconn

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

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
	ch := sshEvents(id)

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
	ch := sshEvents(id)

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
	if !strings.Contains(m.Status()[0].Message, "接连断开") {
		t.Fatalf("一分钟内再次断线应停止自动重连：%s", m.Status()[0].Message)
	}
}

// 12-19 真机：静默重来的机会按时间算。上一次静默重来超过一分钟以后再断，还能再静默重来；
// 一分钟之内又断才停下（防止断了连、连了断地兜圈子）。
func TestSSHSilentRetryWindow(t *testing.T) {
	r := newSSHRemote(t, false)
	peer := r.serveSSH(t, sshtest.Options{})
	m, _ := trustedSSH(t, peer)
	var now atomic.Int64
	now.Store(time.Unix(1800000000, 0).UnixNano())
	m.now = func() time.Time { return time.Unix(0, now.Load()) }
	id := addSSH(t, sshSettings(peer))
	sshConnect(t, m, id, sshPasswordInput(), Connected)
	ch := sshEvents(id)

	for i := range 3 {
		if i > 0 {
			now.Add(int64(silentRetryWindow + time.Second)) // 上一次静默重来过去一分钟多
		}
		peer.Disconnect()
		expectSSHEvent(t, ch, id, Connecting)
		expectSSHEvent(t, ch, id, Connected)
	}
	// 时钟不动再断：不到一分钟，停下
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Unreachable)
	if !strings.Contains(m.Status()[0].Message, "接连断开") || peer.Accepts.Load() != 4 {
		t.Fatalf("一分钟内再断应停下、不再拨号：%s，拨号 %d 次", m.Status()[0].Message, peer.Accepts.Load())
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
	if !strings.HasPrefix(s.Detail, "贴的地址用不了") {
		t.Fatalf("detail 应说明贴的地址用不了：%q", s.Detail)
	}
	checkStored(t, store, id, "token", "")

	// 刚贴的那一行用不了：同样回到读不到令牌、不存
	s, err := m.PasteToken(t.Context(), id, stale)
	if err != nil || s.State != NeedToken || !strings.HasPrefix(s.Detail, "贴的地址用不了") {
		t.Fatalf("刚贴的一行用不了也应回到读不到令牌，得到 %s（%T）%q", s.State, err, s.Detail)
	}
	checkStored(t, store, id, "token", "")
}
