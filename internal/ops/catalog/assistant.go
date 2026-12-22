package catalog

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// NewAssistant 按程序目录建应用内助手：会话存在 <程序目录>/data/ai/sessions/，和网页接口共用同一个注册表（提案存在里面）。
// token 是 MineDeck 这次启动的访问令牌：和各种 Key 一样，原样出现在要发给 AI 的内容里就换成 ***。
func NewAssistant(reg *ops.Registry, aiSvc *ai.Service, token string) *assistant.Service {
	return assistant.New(assistant.Options{Ops: reg, AI: aiSvc, Dir: filepath.Join(app.Base, "data", "ai", "sessions"), Redact: NewRedactor(token, aiSvc),
		Protected: protectedFiles()})
}

// protectedFiles MineDeck 自己存放密钥、凭据和敏感配置的文件和文件夹：助手读本机文件（file.read）时不论哪一档都不读，
// 它们的备份（原名后面接点的）也不读。从各自定义的地方取，挪了位置这里跟着变。
func protectedFiles() []string {
	return []string{
		app.ConfigFile(), app.SecretsFile(), app.SecretKeyFile(), tunnel.ListFile(), mcp.DataDir(app.Base),
		filepath.Join(app.Base, "data", "local.token"),
		filepath.Join(app.Base, "data", "sessions.json"),
		filepath.Join(app.Base, "data", "auth-audit.jsonl"),
		filepath.Join(app.Base, "data", "local.sock"),
		filepath.Join(app.Base, "data", "tls-selfsigned.key"),
		filepath.Join(app.Base, "local.token"),
		filepath.Join(app.Base, "sessions.json"),
		filepath.Join(app.Base, "auth-audit.jsonl"),
		filepath.Join(app.Base, "local.sock"),
		filepath.Join(app.Base, "tls-selfsigned.key"),
	}
}

// NewRedactor 发给 AI 之前的脱敏（设计文档 §5.3、§10.1），应用内助手、游戏内 AI 和 MCP 接口共用：路径里的 Windows 用户名、
// 程序目录、用户目录、计算机名和本机各网卡的地址换成占位符；MineDeck 的令牌（token）、CurseForge 和 AI 的 Key、
// MCP 令牌、访问密码的哈希原样出现就换成 ***。
func NewRedactor(token string, services ...*ai.Service) *assistant.Redactor {
	var svc *ai.Service
	if len(services) > 0 {
		svc = services[0]
	}
	home, _ := os.UserHomeDir()
	user, computer := redactIdentity(runtime.GOOS, os.Getenv, os.Hostname)
	return &assistant.Redactor{Base: app.Base, Home: home, User: user, Computer: computer, IPs: allIPs(),
		Secrets: func() []string {
			out := []string{token, app.CFKey(), app.GetConfig().AccessPasswordHash}
			if live := app.CurrentLocalTokenFromProvider(); live != "" && live != token {
				out = append(out, live)
			}
			if k, err := app.Secrets().Get(mcp.KeyName); err == nil {
				out = append(out, k)
			}
			return out
		},
		AIKeys: func() []string {
			// 独立构造脱敏器时也要读取最新列表，不能缓存创建时的密钥。
			current := svc
			if current == nil {
				current = NewAI()
			}
			return current.StoredKeys()
		}}
}

// redactIdentity 脱敏要认的用户名和计算机名。Windows 上照旧取 USERNAME、COMPUTERNAME。
// 别的系统上用户名取 USER（没有再看 LOGNAME），计算机名取主机名。主机名常是 ubuntu、minecraft、server 这类普通词，
// 脱敏时不分大小写按子串换会把正文换坏（net.minecraft.server、Ubuntu 22.04），所以只收带数字或连字符的
// （vps-123、VM-0-5-ubuntu、ip-172-31-1-2 这类，才认得出是哪台机器），也要带字母（纯数字的 2026 会把日志里的年份换掉），
// localhost 不收。
// User 不参与正文替换（只在读文件时把占位符换回去）：路径里的用户名只靠主目录整段换、/home/<用户>/ 和 C:\Users\<用户>\
// 的正则换，主目录以外的路径里出现的用户名（/srv/<用户>/…）不换，Windows 上也一样。
func redactIdentity(goos string, getenv func(string) string, hostname func() (string, error)) (user, computer string) {
	if goos == "windows" {
		return getenv("USERNAME"), getenv("COMPUTERNAME")
	}
	user = getenv("USER")
	if user == "" {
		user = getenv("LOGNAME")
	}
	if h, err := hostname(); err == nil && distinctHostname(h) {
		computer = h
	}
	return user, computer
}

// distinctHostname 主机名够不够特别、能拿来按子串替换：带数字或连字符，也带字母，至少 4 个字符，不是 localhost。
func distinctHostname(h string) bool {
	h = strings.TrimSpace(h)
	if len(h) < 4 || strings.HasPrefix(strings.ToLower(h), "localhost") {
		return false
	}
	return strings.ContainsAny(h, "0123456789-") && strings.IndexFunc(h, unicode.IsLetter) >= 0
}

// allIPs 本机各网卡的地址（IPv4 和 IPv6，回环除外）。
func allIPs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() {
			out = append(out, ipn.IP.String())
		}
	}
	return out
}
