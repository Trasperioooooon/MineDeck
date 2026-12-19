package cloudssh

import (
	"strings"
	"testing"
	"time"
)

// 以下几条来自 12-19 Gemini 4 Carbon 的复审。

// OpenSSH 配 PAM 时，键盘交互里会夹着不带问题的信息请求：回空答案、能连上，密码只交一次；
// 服务器没完没了地发空请求时停下，而且密码一次也没交出去。
func TestKeyboardInteractiveInfoRequests(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after int
		ok            bool
		answers       int32
	}{
		{"before-and-after", 1, 1, true, 1},
		{"several", 3, 2, true, 1},
		{"too-many", maxEmptyChallenges + 1, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(t, serverOptions{
				Keyboard: testPassword, Questions: []string{"Password: "}, Echo: []bool{false},
				InfoBefore: tc.before, InfoAfter: tc.after,
			})
			if tc.ok {
				s.connect(t)
			} else {
				wantError[*SSHAuthFailedError](t, rejectDial(t, s.config(), Secret{Password: testPassword}))
			}
			if s.Answers.Load() != tc.answers {
				t.Fatalf("密码被回答了 %d 次", s.Answers.Load())
			}
		})
	}
}

// 凭据里恰好有网址、password=、32 位十六进制这类会被正则替换的片段时，服务器回显它也要整段隐藏，
// 不能被正则改掉一半、剩下一半留在 detail 里。
func TestCredentialEchoInsideSensitiveText(t *testing.T) {
	for _, password := range []string{
		"https://x.example/p q-secret-tail",
		"token=abc q-secret-tail",
		"0123456789abcdef0123456789abcdef q-secret-tail",
	} {
		s := newServer(t, serverOptions{
			Password: password,
			Commands: map[string]execResult{rootCommand: {Stderr: "error: " + password + " rejected\n", Code: 1}},
		})
		c := connect(t, s.config(), Secret{Password: password})
		_, err := c.ReadLocalURL(t.Context())
		e := wantError[*NeedTokenError](t, err)
		if e.Detail != "[已隐藏]" || strings.Contains(e.Detail, "q-secret-tail") {
			t.Fatalf("凭据回显没有整段隐藏：%q", e.Detail)
		}
	}
}

// 以下两条来自 12-19 GPT 对整改的复审。

// 超过比对范围的说明：有凭据要比对时整条隐藏（回显可能正好跨过截断处，前半截又可能被挪进显示范围）；
// 没有凭据时照常截断显示。
func TestOversizedDetail(t *testing.T) {
	const password = "q-secret-tail"
	// 前面堆满会被正则缩短的网址，凭据跨在 16 KB 截断处
	prefix := strings.Repeat("https://a.example/x ", detailScanLimit/20)
	raw := prefix[:detailScanLimit-5] + password + " rejected"
	if got := newDetailFilter(Secret{Password: password}).clean(raw); got != "[已隐藏]" {
		t.Fatalf("跨过截断处的凭据回显没有隐藏：%q", got)
	}
	if got := newDetailFilter(Secret{}).clean(raw); got == "[已隐藏]" || got == "" {
		t.Fatalf("没有凭据时应照常截断显示：%q", got)
	}
}

// 服务器明确拒绝开会话（连接还在）：直接报读不到令牌，不白等、不当成断线。
func TestReadLocalURLSessionRefused(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword, RejectSession: true})
	c := s.connect(t)
	start := time.Now()
	_, err := c.ReadLocalURL(t.Context())
	wantError[*NeedTokenError](t, err)
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Fatalf("明确拒绝时不该等，用了 %v", d)
	}
	select {
	case <-c.Done():
		t.Fatal("连接还在，不该关闭")
	default:
	}
}

// 读令牌时 SSH 连接断了，不是「读不到令牌」（那会让用户去贴令牌），而是连不上。
func TestReadLocalURLConnectionDrop(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword, Commands: map[string]execResult{rootCommand: {Drop: true}}})
	c := s.connect(t)
	_, err := c.ReadLocalURL(t.Context())
	wantError[*SSHUnreachableError](t, err)
	select {
	case <-c.Done():
	default:
		t.Fatal("连接断开后 Done 应已关闭")
	}
}
