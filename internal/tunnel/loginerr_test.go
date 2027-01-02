package tunnel

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

// 登录节点（frps）失败时，具体原因可能在报错的下一行。卡片上只有这一句，丢了原因就只剩「server said」半句（issue #281）。

const (
	loginHalf   = "login to server failed: server said"
	loginStamp  = "2026/12/31 10:00:00 [E] [游戏] "
	loginReason = "模拟第二行原因"
)

// pumpLines 把几行输出照真的读法喂进去，返回卡片上的原因和控制台里的各行。
func pumpLines(t *testing.T, provider, eol, cred string, lines ...string) (string, []string, *runState) {
	t.Helper()
	m, tun := newBareTunnel(t, provider)
	rs := &runState{stdin: bufio.NewWriter(&bytes.Buffer{})}
	con := m.Console(tun.ID)
	m.pumpOutput(tun, rs, con, strings.NewReader(strings.Join(lines, eol)+eol), credMasker(cred))
	return m.lastError(tun.ID), con.Lines(), rs
}

func TestLoginFailureKeepsFollowingLines(t *testing.T) {
	for name, c := range map[string]struct {
		provider string
		lines    []string
		want     string
	}{
		"没有日志前缀、第一行没说完":   {"natfrp", []string{loginHalf, loginReason}, "登录樱花穿透节点失败：" + loginHalf + " " + loginReason},
		"带日志前缀":           {"natfrp", []string{loginStamp + loginHalf, loginReason}, "登录樱花穿透节点失败：[游戏] " + loginHalf + " " + loginReason},
		"带颜色码":            {"natfrp", []string{"\x1b[31m" + loginStamp + loginHalf, loginReason + "\x1b[0m"}, "登录樱花穿透节点失败：[游戏] " + loginHalf + " " + loginReason},
		"说明本身带错误字样":       {"natfrp", []string{loginHalf, "访问密钥错误"}, "登录樱花穿透节点失败：" + loginHalf + " 访问密钥错误"},
		"中间隔着空行":          {"natfrp", []string{loginHalf, "", loginReason}, "登录樱花穿透节点失败：" + loginHalf + " " + loginReason},
		"同一条日志里的几行":       {"natfrp", []string{loginStamp + loginHalf, "第一点", "第二点"}, "登录樱花穿透节点失败：[游戏] " + loginHalf + " 第一点 第二点"},
		"OpenFrp":         {"openfrp", []string{loginHalf, loginReason}, "登录 OpenFrp 节点失败：" + loginHalf + " " + loginReason},
		"自建 frps":         {"custom", []string{loginHalf, loginReason}, "连接或登录自建 frps 失败：" + loginHalf + " " + loginReason},
		"自建 frps，断线重连时被拒": {"custom", []string{lineLostFrps[:strings.Index(lineLostFrps, "dial")] + "server said", loginReason}, "连接或登录自建 frps 失败：connect to server error: server said " + loginReason},
		"樱花的中文说法，结论不重复一遍": {"natfrp", []string{loginStamp + "登录节点失败, 请检查网络连接: server said", loginReason}, "[游戏] 登录节点失败, 请检查网络连接: server said " + loginReason},
	} {
		t.Run(name, func(t *testing.T) {
			for eolName, eol := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
				got, con, _ := pumpLines(t, c.provider, eol, "", c.lines...)
				if got != c.want {
					t.Errorf("%s：卡片上的原因\n得到 %q\n应为 %q", eolName, got, c.want)
				}
				if strings.Join(con, "\n") != strings.Join(c.lines, "\n") {
					t.Errorf("%s：控制台应逐行保留原文，得到 %q", eolName, con)
				}
			}
		})
	}
}

func TestLoginFailureSingleLine(t *testing.T) {
	for name, c := range map[string]struct{ line, want string }{
		"一行说完":        {"login to server failed: i/o timeout", "登录樱花穿透节点失败：login to server failed: i/o timeout"},
		"没说完、也没有后续说明": {loginHalf, "登录樱花穿透节点失败：" + loginHalf + "（frpc 未给出原因）"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _, _ := pumpLines(t, "natfrp", "\n", "", c.line); got != c.want {
				t.Errorf("得到 %q，应为 %q", got, c.want)
			}
		})
	}
}

// 不属于这条报错的输出不能拼进去。
func TestLoginFailureSkipsUnrelatedLines(t *testing.T) {
	const half = "登录樱花穿透节点失败：" + loginHalf + "（frpc 未给出原因）"
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"下一行是新的一条日志":       {[]string{loginHalf, "2026/12/31 10:00:01 [I] 正在重试"}, half},
		"下一行只有级别和源码位置":     {[]string{loginHalf, "[I] [client/service.go:287] retry"}, half},
		"隔着别的日志":           {[]string{loginHalf, "2026/12/31 10:00:01 [I] 正在重试", "普通输出"}, half},
		"没有日志前缀、第一行已经说完":   {[]string{"login to server failed: i/o timeout", "普通输出"}, "登录樱花穿透节点失败：login to server failed: i/o timeout"},
		"空行以后不再算":          {[]string{loginHalf, loginReason, "", "普通输出"}, "登录樱花穿透节点失败：" + loginHalf + " " + loginReason},
		"最多带三行":            {[]string{loginHalf, "一", "二", "三", "四"}, "登录樱花穿透节点失败：" + loginHalf + " 一 二 三"},
		"重试又失败，只留最近这一次的原因": {[]string{loginHalf, "旧原因", loginHalf, "新原因"}, "登录樱花穿透节点失败：" + loginHalf + " 新原因"},
		"之后报了别的错":          {[]string{loginHalf, loginReason, "2026/12/31 10:00:01 [E] start error: port already used"}, "start error: port already used"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _, _ := pumpLines(t, "natfrp", "\n", "", c.lines...); got != c.want {
				t.Errorf("得到 %q\n应为 %q", got, c.want)
			}
		})
	}
}

// 重试连上以后不留登录失败的原因，之后的普通输出也不会再拼成报错；地址和条款应答照常识别。
func TestLoginFailureClearedByRetry(t *testing.T) {
	const banner = "使用 >>frp-abc.natfrp.cloud:12345<< 连接你的隧道"
	for name, lines := range map[string][]string{
		"带日志前缀":  {loginStamp + loginHalf, loginReason, "2026/12/31 10:00:05 [I] [游戏] TCP 隧道启动成功", banner, "普通输出"},
		"没有日志前缀": {loginHalf, "TCP 隧道启动成功", banner, "普通输出"},
	} {
		t.Run(name, func(t *testing.T) {
			m, tun := newBareTunnel(t, "natfrp")
			rs := &runState{}
			m.pumpOutput(tun, rs, m.Console(tun.ID), strings.NewReader(strings.Join(lines, "\n")), credMasker(""))
			if got := m.lastError(tun.ID); got != "" || !rs.online || tun.PublicAddr != "frp-abc.natfrp.cloud:12345" {
				t.Errorf("连上以后：原因 %q，在线 %v，地址 %q", got, rs.online, tun.PublicAddr)
			}
		})
	}
	t.Run("条款照常应答", func(t *testing.T) {
		m, tun := newBareTunnel(t, "natfrp")
		var replies bytes.Buffer
		rs := &runState{stdin: bufio.NewWriter(&replies)}
		m.pumpOutput(tun, rs, m.Console(tun.ID), strings.NewReader(loginHalf+"\n是否同意服务条款，请输入 y/n\n"), credMasker(""))
		if replies.String() != "y\n" || strings.Contains(m.lastError(tun.ID), "条款") {
			t.Errorf("应答 %q，原因 %q", replies.String(), m.lastError(tun.ID))
		}
	})
}

// 登录失败的报错里常带节点地址，不是给朋友连的公网地址，也不说明隧道连上了。
func TestLoginFailureAddrIsNotPublicAddr(t *testing.T) {
	for name, lines := range map[string][]string{
		"在报错那一行": {loginStamp + "登录节点失败, 请检查网络连接: dial tcp 203.0.113.10:7000: i/o timeout"},
		"在后续说明里": {loginHalf, "节点 203.0.113.10:7000 拒绝连接"},
	} {
		t.Run(name, func(t *testing.T) {
			m, tun := newBareTunnel(t, "natfrp")
			rs := &runState{}
			m.pumpOutput(tun, rs, m.Console(tun.ID), strings.NewReader(strings.Join(lines, "\n")), credMasker(""))
			if got := m.lastError(tun.ID); rs.online || tun.PublicAddr != "" || !strings.Contains(got, "203.0.113.10:7000") {
				t.Errorf("在线 %v，地址 %q，原因 %q", rs.online, tun.PublicAddr, got)
			}
		})
	}
}

// 凭据出现在后续说明里也要遮掉。短凭据命中的整行隐藏。
func TestLoginFailureMasksFollowingLines(t *testing.T) {
	const long = "example-placeholder"
	got, con, _ := pumpLines(t, "natfrp", "\r\n", long, loginHalf, "访问密钥 "+long+" 无效")
	if want := "登录樱花穿透节点失败：" + loginHalf + " 访问密钥 *** 无效"; got != want {
		t.Errorf("得到 %q，应为 %q", got, want)
	}
	if all := strings.Join(con, "\n"); strings.Contains(all, long) || !strings.Contains(all, "访问密钥 *** 无效") {
		t.Errorf("控制台应逐行脱敏：%q", all)
	}
	for _, cred := range []string{"k9", "登录", "server", "一 二"} {
		got, con, _ := pumpLines(t, "natfrp", "\n", cred, loginHalf, "密钥 "+cred+" 无效", "一", "二")
		if got == "" || strings.Contains(got, cred) || strings.Contains(strings.Join(con, "\n"), cred) {
			t.Errorf("凭据 %q：卡片 %q，控制台 %q", cred, got, con)
		}
	}
}

// frpc 登录失败以后自己退出：卡片上留着完整的原因，不换成「意外退出」；日志还能从头看。
func TestLoginFailureSurvivesExit(t *testing.T) {
	m, id := runFakeFrpc(t, "[W] [client/service.go:298] "+loginHalf, loginReason, "exit")
	st := waitStatus(t, m, "frpc 自己退出", func(st Status) bool { return !st.Running })
	if want := "连接或登录自建 frps 失败：" + loginHalf + " " + loginReason; !strings.Contains(st.LastError, loginReason) || !strings.HasPrefix(st.LastError, "连接或登录自建 frps 失败：") {
		t.Errorf("得到 %q，应当像 %q", st.LastError, want)
	}
	log := strings.Join(m.Console(id).Lines(), "\n")
	for _, want := range []string{loginHalf, loginReason, "frpc 意外退出"} {
		if !strings.Contains(log, want) {
			t.Errorf("退出以后日志里应当还有 %q：\n%s", want, log)
		}
	}
}
