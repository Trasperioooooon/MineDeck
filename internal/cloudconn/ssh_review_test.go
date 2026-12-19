package cloudconn

import (
	"strings"
	"sync/atomic"
	"testing"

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

	// 又断：机会已经用掉，停在连不上
	peer.Disconnect()
	expectSSHEvent(t, ch, id, Unreachable)
	if !strings.Contains(m.Status()[0].Message, "重连失败") {
		t.Fatalf("第二次断线应报告重连失败：%s", m.Status()[0].Message)
	}
}
