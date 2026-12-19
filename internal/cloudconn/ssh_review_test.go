package cloudconn

import (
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
