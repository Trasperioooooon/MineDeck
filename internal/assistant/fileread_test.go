package assistant

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/ops"
)

func newFileReadFixture(t *testing.T) (*fixture, string, string, *time.Time) {
	t.Helper()
	f := newFixture(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	baseDir := filepath.Join(f.dir, "minedeck")
	homeDir := filepath.Join(f.dir, "home")
	if err := os.MkdirAll(filepath.Join(baseDir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.as = New(Options{
		Ops: f.reg,
		AI:  f.svc,
		Dir: filepath.Join(f.dir, "sessions"),
		Now: func() time.Time { return now },
		Redact: &Redactor{
			Base:     baseDir,
			Home:     homeDir,
			User:     winUser,
			Computer: "DESKTOP-ALICE7",
			IPs:      []string{lanIP},
			Secrets:  func() []string { return []string{aiSecret} },
		},
		Protected: testProtected(baseDir),
	})
	return f, baseDir, homeDir, &now
}

// testProtected 产品里 MineDeck 自己的敏感文件的布局（catalog.protectedFiles）：config.json、secrets.json、secret.key、tunnels.json
// 在程序目录根下，MCP 的设置在 data/mcp。
func testProtected(baseDir string) []string {
	return []string{
		filepath.Join(baseDir, "config.json"),
		filepath.Join(baseDir, "secrets.json"),
		filepath.Join(baseDir, "secret.key"),
		filepath.Join(baseDir, "tunnels.json"),
		filepath.Join(baseDir, "data", "mcp"),
	}
}

// readHostForTest 打开并读一个本机文件（检查和读取都照 file_read 的做法）。
func readHostForTest(s *Service, path string) (string, error) {
	hf, err := s.openHostFile(path)
	if err != nil {
		return "", err
	}
	defer hf.Close()
	return s.formatHostFile(hf, path)
}

// waitCards 等这一轮的工具都跑完、停在确认卡片上。不能只等 Waiting：工具一开始跑它就是 true，卡片可能还没挂上；
// 这一轮停下（不忙了）时，每个工具调用都处理过了。
func waitCards(f *fixture, sid string) *View {
	return f.wait(sid, func(v *View) bool { return v.Waiting && !v.Busy })
}

func TestFileReadToolVisibilityAndMCPExclusion(t *testing.T) {
	f, _, _, _ := newFileReadFixture(t)

	// 1. ToolOps（应用内助手与 MCP 共用）绝不包含 file.read
	for _, op := range ToolOps(f.reg, ops.Caller{Source: ops.SrcMCP, Local: true}) {
		if op.Name == fileReadOp {
			t.Fatalf("MCP ToolOps 不应包含 %s", fileReadOp)
		}
	}
	for _, op := range ToolOps(f.reg, ops.Caller{Source: ops.SrcAssistant, Local: true}) {
		if op.Name == fileReadOp {
			t.Fatalf("ToolOps 不应包含 %s", fileReadOp)
		}
	}

	// 2. tools() 仅在 SrcAssistant + Local 时注入 file_read
	localTools, localNames := tools(f.reg, ops.Caller{Source: ops.SrcAssistant, Local: true})
	if runtime.GOOS == "linux" {
		if _, ok := localNames[fileReadToolName]; ok {
			t.Fatal("Linux 本机助手不应提供 file_read")
		}
	} else if localNames[fileReadToolName] != fileReadOp {
		t.Fatalf("本机助手应提供 %s 工具，实际 names=%v", fileReadToolName, localNames)
	}
	found := false
	for _, tl := range localTools {
		if tl.Name == fileReadToolName {
			found = true
		}
	}
	if runtime.GOOS == "linux" {
		if found || !strings.Contains(sessionPrompt("", true), "当前运行于 Linux 服务端模式") {
			t.Fatal("Linux 应关闭 file_read 并在本机会话中说明")
		}
	} else if !found {
		t.Fatalf("本机助手工具定义缺少 %s", fileReadToolName)
	} else if strings.Contains(sessionPrompt("", true), "Linux 服务端模式") {
		t.Fatal("非 Linux 的本机会话不应提示已关闭 file_read")
	}

	// 3. 局域网助手会话不提供 file_read，且系统提示带局域网限制说明
	lanTools, lanNames := tools(f.reg, ops.Caller{Source: ops.SrcAssistant, Local: false})
	if _, ok := lanNames[fileReadToolName]; ok {
		t.Fatalf("局域网会话不应提供 %s", fileReadToolName)
	}
	for _, tl := range lanTools {
		if tl.Name == fileReadToolName {
			t.Fatalf("局域网工具定义不应包含 %s", fileReadToolName)
		}
	}
	if !strings.Contains(sessionPrompt("生存服", false), "局域网") {
		t.Fatalf("局域网系统提示应包含不能读取主机文件的说明")
	}

	// 4. MCP 调用方即使经 tools() 也不得拿到 file_read
	_, mcpNames := tools(f.reg, ops.Caller{Source: ops.SrcMCP, Local: true})
	if _, ok := mcpNames[fileReadToolName]; ok {
		t.Fatalf("MCP 调用方不应拿到 %s", fileReadToolName)
	}
}

// 模型即使自行发出了调用，也应在分派工具时被拒绝，不生成读取确认卡片。
func checkLinuxFileReadDisabled(t *testing.T, v *View, want int) {
	t.Helper()
	n := 0
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			if ti.Name == fileReadToolName {
				n++
				if ti.Status != "error" || ti.Proposal != nil || ti.Error != "Linux 服务端模式已禁用读取主机其它文件的 file_read 工具。" {
					t.Fatalf("Linux 应拒绝读取文件，实际状态为 %q，错误为 %q", ti.Status, ti.Error)
				}
			}
		}
	}
	if v.Waiting || n != want {
		t.Fatalf("应直接拒绝 %d 次 file_read 调用，实际为 %d 次，等待确认=%v", want, n, v.Waiting)
	}
}

func TestLinuxFileReadDisabled(t *testing.T) {
	if runtime.GOOS == "linux" && fileReadPlatformAllowed() {
		t.Fatal("Linux 下未开启测试开关时 fileReadPlatformAllowed() 必须为 false")
	}
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	f, baseDir, _, _ := newFileReadFixture(t)
	tl, names := tools(f.reg, ops.Caller{Source: ops.SrcAssistant, Local: true})
	if _, ok := names[fileReadToolName]; ok {
		t.Fatalf("Linux 下不应注册 %s 工具", fileReadToolName)
	}
	for _, x := range tl {
		if x.Name == fileReadToolName {
			t.Fatalf("Linux 下工具列表不应包含 %s", fileReadToolName)
		}
	}
	if !strings.Contains(sessionPrompt("生存服", true), "当前运行于 Linux 服务端模式：已关闭直接读取主机其它文件的 file_read 工具，如需查看主机上的其它日志或配置，请让用户作为附件发给你。") {
		t.Fatal("Linux 下本机系统提示应说明关闭了 file_read")
	}

	insideLog := filepath.Join(baseDir, "app.log")
	if err := os.WriteFile(insideLog, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := js(map[string]string{"path": insideLog, "reason": "尝试读文件"})
	w := &Wait{Results: map[string]ai.ToolResult{}}
	ti := &ToolItem{}
	f.as.runFileRead(&Session{}, w, ti, ai.ToolCall{ID: "c_linux_fr", Name: fileReadToolName, Args: json.RawMessage(args)})
	if res := w.Results["c_linux_fr"]; !res.IsError || res.Content != "Linux 服务端模式下已关闭读取主机其它文件的 file_read 工具" || ti.Status != "error" || ti.Error != res.Content {
		t.Fatal("Linux 下直接调用 runFileRead 也应返回关闭提示")
	}

	sid := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_linux_fr", name: fileReadToolName, args: args}),
		textReply("无法读取。"),
	)
	if err := f.as.Send(local, sid, "看下文件", false); err != nil {
		t.Fatal(err)
	}
	checkLinuxFileReadDisabled(t, f.wait(sid, nil), 1)
	if _, err := f.as.DecideFileRead(local, sid, "rd_any", "once"); ops.CodeOf(err) != 403 || err.Error() != "Linux 服务端模式下已关闭读取主机其它文件" {
		t.Fatalf("Linux 下 DecideFileRead 应返回 403 和关闭提示，实际：%v", err)
	}
}

func TestFileReadPathExpansionAndSecretDenylist(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)

	// 占位符与环境变量还原。AI 照本机的写法给路径，下面用 filepath.Join 拼：Windows 上和写死反斜杠一字不差，
	// macOS 上是斜杠（那边反斜杠是文件名里的普通字符，写死了会去找一个不存在的文件）
	got, err := f.as.expandUserPath(filepath.Join("<程序目录>", "logs", "app.log"))
	want := filepath.Join(baseDir, "logs", "app.log")
	if err != nil || got != want {
		t.Fatalf("还原 <程序目录> 失败：got=%q want=%q err=%v", got, want, err)
	}
	got, err = f.as.expandUserPath(`<用户目录>/AppData/Roaming/.minecraft/logs/latest.log`)
	want = filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs", "latest.log")
	if err != nil || got != want {
		t.Fatalf("还原 <用户目录> 失败：got=%q want=%q err=%v", got, want, err)
	}
	got, err = f.as.expandUserPath(filepath.Join("%APPDATA%", ".minecraft", "logs", "latest.log"))
	if err != nil || got != want {
		t.Fatalf("还原 %%APPDATA%% 失败：got=%q want=%q err=%v", got, want, err)
	}
	got, err = f.as.expandUserPath(`~/Desktop/note.txt`)
	want = filepath.Join(homeDir, "Desktop", "note.txt")
	if err != nil || got != want {
		t.Fatalf("还原 ~/ 失败：got=%q want=%q err=%v", got, want, err)
	}

	// 拒绝 UNC / 设备路径 / 相对路径 / ADS / NUL
	badPaths := []string{
		"",
		`relative\file.txt`,
		`\\evil-host\share\secret.txt`,
		`//evil-host/share/secret.txt`,
		`\\?\C:\Windows\win.ini`,
		`\\.\PhysicalDrive0`,
		filepath.Join(homeDir, "note.txt:ads"),
		filepath.Join(homeDir, "bad\x00.txt"),
	}
	for _, bp := range badPaths {
		if p, err := f.as.expandUserPath(bp); err == nil {
			t.Fatalf("非法路径 %q 应被拒绝，却还原为 %q", bp, p)
		}
	}

	// 密钥与密码黑名单（MineDeck 自身 + .ssh + 浏览器 + 密码库 + 启动器账号 + .env）
	secretCases := []string{
		filepath.Join(baseDir, "secrets.json"),
		filepath.Join(baseDir, "secret.key"),
		filepath.Join(baseDir, "SECRET.KEY"),
		filepath.Join(baseDir, "secret.key "),
		filepath.Join(baseDir, "secret.key.bak-20261207-120000"),
		filepath.Join(baseDir, ".secret.key-0123456789abcdef.tmp"),
		filepath.Join(baseDir, "config.json"),
		filepath.Join(baseDir, "CONFIG.JSON"),
		filepath.Join(baseDir, "tunnels.json"),
		filepath.Join(baseDir, "tunnels.json.bak-20261201-120000"),
		// config.json 读不出来时另存的原文件（app.keepBrokenConfig），里面有访问密码的哈希
		filepath.Join(baseDir, "config.json.broken-20261205-153012"),
		filepath.Join(baseDir, "config.json."),  // 末尾带点，Windows 打开时会去掉
		filepath.Join(baseDir, "secrets.json "), // 末尾带空格，同上：打开之前就拦，不让拿它试文件在不在
		filepath.Join(homeDir, "certs", "private.key."),
		filepath.Join(homeDir, ".ssh.", "config"),
		filepath.Join(homeDir, "proj", ".env", ". "), // 只有点和空格的最后一级不能遮住前一级的文件名
		filepath.Join(homeDir, "certs", "server.pem", "..."),
		filepath.Join(baseDir, "data", "mcp", "settings.json"),
		filepath.Join(homeDir, ".ssh", "config"),
		filepath.Join(homeDir, ".ssh", "id_ed25519"),
		filepath.Join(homeDir, ".gnupg", "secring.gpg"),
		filepath.Join(homeDir, ".aws", "credentials"),
		filepath.Join(homeDir, "AppData", "Local", "Google", "Chrome", "User Data", "Default", "Login Data"),
		filepath.Join(homeDir, "AppData", "Local", "Microsoft", "Edge", "User Data", "Default", "Cookies"),
		filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "launcher_accounts.json"),
		filepath.Join(homeDir, "AppData", "Roaming", "PrismLauncher", "accounts.json"),
		filepath.Join(homeDir, "vault", "passwords.kdbx"),
		filepath.Join(homeDir, "proj", ".env"),
		filepath.Join(homeDir, "proj", ".env.production"),
		filepath.Join(homeDir, "certs", "server.pem"),
		filepath.Join(homeDir, "certs", "private.key"),
		filepath.Join(homeDir, "AppData", "Roaming", "FileZilla", "sitemanager.xml"),
		filepath.Join(homeDir, "AppData", "Roaming", "FileZilla", "recentservers.xml"),
		filepath.Join(homeDir, "Tools", "WinSCP", "WinSCP.ini"),
		filepath.Join(baseDir, "servers", "vel", ".minedeck", "config-backups", "forwarding.secret~20260101"),
		filepath.Join(baseDir, "servers", "vel", ".minedeck", "config-backups", "velocity.toml~20260101"),
		// Velocity 的转发密钥（服务器默认在程序目录里，不在名单上就会不问直接读），大小写、末尾的点、副本和改配置时留的备份
		filepath.Join(baseDir, "servers", "vel", "forwarding.secret"),
		filepath.Join(baseDir, "servers", "vel", "FORWARDING.SECRET"),
		filepath.Join(baseDir, "servers", "vel", "forwarding.secret."),
		filepath.Join(baseDir, "servers", "vel", "forwarding.secret.bak"),
		filepath.Join(baseDir, "servers", "vel", ".minedeck", "config-backups", "forwarding.secret~20261209-150405.000"),
		filepath.Join(homeDir, "proxy", "my-network.secret"),
		// 连配套模组用的令牌：整个文件夹，大小写、末尾的点、用户另存的副本
		filepath.Join(baseDir, "servers", "s1", "config", "minedeck", "voicebridge.properties"),
		filepath.Join(baseDir, "servers", "s1", "Config", "MineDeck", "companion.properties"),
		filepath.Join(baseDir, "servers", "s1", "config", "minedeck", "bak", "copy.txt"),
		filepath.Join(baseDir, "servers", "s1", "config", "minedeck.", "voicebridge.properties"),
		filepath.Join(homeDir, "servers", "s2", "config", "minedeck", "companion.properties"),
	}
	for _, sc := range secretCases {
		if !f.as.isSecretPath(sc) {
			t.Fatalf("敏感文件 %q 应命中黑名单", sc)
		}
	}

	// 正常日志文件不应误伤（名字里带 config 的服务器配置也不算 MineDeck 自己的 config.json）
	normalCases := []string{
		filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs", "latest.log"),
		filepath.Join(baseDir, "servers", "s1", "logs", "latest.log"),
		filepath.Join(baseDir, "servers", "s1", "config", "paper-global.yml"),
		filepath.Join(baseDir, "servers", "s1", "config", "minedeck.toml"),
		filepath.Join(baseDir, "servers", "s1", "config", "minedeck-extra", "a.properties"),
		filepath.Join(baseDir, "servers", "s1", "myconfig", "minedeck", "a.properties"),
		filepath.Join(baseDir, "logs", "config.json.log"),
		filepath.Join(homeDir, "Desktop", "crash-2026.txt"),
		// 代理端的主配置照常读（老写法里的 forwarding-secret 那一行靠脱敏遮住，见 TestFileReadForwardingSecret）
		filepath.Join(baseDir, "servers", "vel", "velocity.toml"),
	}
	for _, nc := range normalCases {
		if f.as.isSecretPath(nc) {
			t.Fatalf("普通日志文件 %q 不应命中黑名单", nc)
		}
	}
}

// config/minedeck 里是 MineDeck 连配套模组用的令牌。程序自己写的那一行脱敏遮得住，用户手改的合法写法（空格当分隔符、
// 纯数字、续行）遮不住，所以整个文件夹在最松的「总是允许」档也不读。程序装在正好叫 config/minedeck 的文件夹里时，别的文件照常能读。
func TestFileReadModTokenDir(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	if err := f.svc.SetReadFiles(ai.ReadFilesAlways); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(homeDir, "config", "minedeck")
	in := New(Options{Ops: f.reg, AI: f.svc, Dir: filepath.Join(f.dir, "sessions-in"), Now: time.Now,
		Redact: &Redactor{Base: inner, Home: homeDir, User: winUser}, Protected: testProtected(inner)})
	put := func(p, body string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const digits = "12345678901234567890"
	for _, c := range []struct {
		s    *Service
		root string
	}{{f.as, baseDir}, {f.as, filepath.Join(homeDir, "elsewhere")}, {in, inner}} {
		dir := filepath.Join(c.root, "servers", "s1", "config", "minedeck")
		for name, body := range map[string]string{
			"voicebridge.properties": "enabled=true\nport=24470\ntoken=" + digits + "\n",
			"companion.properties":   "enabled=true\ntoken " + digits + "\n",
			"我的备份.txt":               "token=1234\\\n  " + digits + "\n",
		} {
			if got, err := readHostForTest(c.s, put(filepath.Join(dir, name), body)); !errors.Is(err, errSecretFile) || strings.Contains(got, digits) {
				t.Errorf("%s：应拦下，实际 %v %.80q", name, err, got)
			}
		}
		for _, p := range []string{
			put(filepath.Join(c.root, "servers", "s1", "config", "paper-global.yml"), "MARKER: 1\n"),
			put(filepath.Join(c.root, "logs", "app.log"), "MARKER\n"),
		} {
			if got, err := readHostForTest(c.s, p); err != nil || !strings.Contains(got, "MARKER") {
				t.Errorf("%s 应照常能读：%v %.80q", filepath.Base(p), err, got)
			}
		}
	}
}

func TestFileReadInsideBaseAndSecretBlocking(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)

	// 在 MineDeck 目录内放一个普通日志与一个 secrets.json
	insideLog := filepath.Join(baseDir, "servers", "s1", "logs", "custom.log")
	if err := os.MkdirAll(filepath.Dir(insideLog), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(insideLog, []byte("Connecting "+lanIP+" key="+aiSecret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// MineDeck 自己的文件放在真实的位置（程序目录根下）；tunnels.json 写成一行，不靠脱敏碰巧盖住
	secretPath := filepath.Join(baseDir, "secrets.json")
	if err := os.WriteFile(secretPath, []byte(`{"ai.key":"topsecret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "secret.key"), []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "tunnels.json"), []byte(`{"tunnels":[{"credential":"TUNNEL_CRED"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 即使设为 always，MineDeck 内的 secrets.json、secret.key 和 .ssh/config 仍被拦截为 secret
	if err := f.svc.SetReadFiles(ai.ReadFilesAlways); err != nil {
		t.Fatal(err)
	}
	sshCfg := filepath.Join(homeDir, ".ssh", "config")
	if err := os.MkdirAll(filepath.Dir(sshCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sshCfg, []byte("Host prod\n  IdentityFile ~/.ssh/id_rsa\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sid := f.open(local)
	f.ai.queue(
		toolReply("我先检查一下日志和配置。",
			call{id: "c1", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "servers", "s1", "logs", "custom.log"), "reason": "查看服务器自定义日志"})},
			call{id: "c2", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "secrets.json"), "reason": "尝试读取密钥文件"})},
			call{id: "c3", name: "file_read", args: js(map[string]string{"path": filepath.Join("<用户目录>", ".ssh", "config"), "reason": "核对 SSH 配置"})},
			call{id: "c4", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "tunnels.json"), "reason": "查看隧道设置"})},
			call{id: "c5", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "secret.key"), "reason": "尝试读取主密钥"})},
		),
		textReply("已查看自定义日志，敏感文件被安全策略拦截。"),
	)
	if err := f.as.Send(local, sid, "帮我查一下日志", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(sid, func(v *View) bool { return len(v.Items) >= 3 && !v.Waiting })

	reqs := f.ai.requests()
	if len(reqs) < 2 || strings.Contains(string(reqs[1]), "topsecret") || strings.Contains(string(reqs[1]), "IdentityFile") || strings.Contains(string(reqs[1]), "TUNNEL_CRED") || strings.Contains(string(reqs[1]), "0123456789abcdef") {
		t.Fatal("敏感文件内容绝不能出现在发给 AI 的请求中")
	}
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDisabled(t, v, 5)
		if bytes.Contains(reqs[1], []byte("Connecting ")) {
			t.Fatal("Linux 下不应把普通日志内容发给 AI")
		}
		return
	}

	var t1, t2, t3, t4, t5 *ToolItem
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			switch ti.ID {
			case "c1":
				t1 = ti
			case "c2":
				t2 = ti
			case "c3":
				t3 = ti
			case "c4":
				t4 = ti
			case "c5":
				t5 = ti
			}
		}
	}
	if t4 == nil || t4.Status != "secret" {
		t.Fatalf("程序目录根下的 tunnels.json 应拦为 secret：%+v", t4)
	}
	if t5 == nil || t5.Status != "secret" {
		t.Fatalf("程序目录根下的 secret.key 应拦为 secret：%+v", t5)
	}
	if t1 == nil || t1.Status != "done" || t1.Proposal != nil {
		t.Fatalf("MineDeck 目录内普通文件应直接完成、不出确认卡片：%+v", t1)
	}
	if t2 == nil || t2.Status != "secret" || t2.Proposal == nil || t2.Proposal.Kind != "read" {
		t.Fatalf("MineDeck 内 secrets.json 应拦为 secret：%+v", t2)
	}
	if t3 == nil || t3.Status != "secret" || t3.Proposal == nil || t3.Proposal.Label != filepath.Join(".ssh", "config") {
		t.Fatalf(".ssh/config 在 always 档仍应拦为 secret：%+v", t3)
	}

	// 检查实际送给 AI 的内容已脱敏且不含密钥
	sent1, err := f.as.Sent(local, sid, v.Items[1].ID, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent1, dataBegin) || !strings.Contains(sent1, phIP) || strings.Contains(sent1, aiSecret) || strings.Contains(sent1, lanIP) {
		t.Fatalf("返回给 AI 的文件内容未正确脱敏或未套数据边界：%s", sent1)
	}
}

// Velocity 代理端的转发密钥：服务器默认放在程序目录的 servers/ 下面，程序目录里的普通文本文件不问就读。
// forwarding.secret 整份就是一串随机字符，脱敏认不出来，只能靠名单拦；它的副本、改配置时留的备份、
// 指到它的链接也一样。velocity.toml 照常能读，老写法里直接写着的 forwarding-secret 那一行由脱敏遮住。
func TestFileReadForwardingSecret(t *testing.T) {
	f, baseDir, _, _ := newFileReadFixture(t)
	vel := filepath.Join(baseDir, "servers", "vel")
	files := map[string]string{
		filepath.Join(vel, "forwarding.secret"):                                                    "Xk9pQ2rT7wLm\n",
		filepath.Join(vel, ".minedeck", "config-backups", "forwarding.secret~20261209-150405.000"): "OldSecret123\n",
		filepath.Join(vel, "velocity.toml"):                                                        "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"InlineSecret99\"\nmotd = \"lobby\"\n",
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	calls := []call{
		{id: "c1", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "servers", "vel", "forwarding.secret"), "reason": "核对转发密钥"})},
		{id: "c2", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "servers", "vel", ".minedeck", "config-backups", "forwarding.secret~20261209-150405.000"), "reason": "看旧的密钥"})},
		{id: "c3", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "servers", "vel", "velocity.toml"), "reason": "看代理端配置"})},
	}
	// 换个名字的链接指到密钥：按打开以后的真实位置再查一次名单（建不了符号链接的环境跳过这一项）
	linked := os.Symlink(filepath.Join(vel, "forwarding.secret"), filepath.Join(vel, "notes.txt")) == nil
	if linked {
		calls = append(calls, call{id: "c4", name: "file_read", args: js(map[string]string{"path": filepath.Join("<程序目录>", "servers", "vel", "notes.txt"), "reason": "看说明"})})
	}
	sid := f.open(local)
	f.ai.queue(toolReply("我看一下代理端的文件。", calls...), textReply("看完了。"))
	if err := f.as.Send(local, sid, "帮我看看代理端", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(sid, func(v *View) bool { return len(v.Items) >= 3 && !v.Waiting })
	for _, req := range f.ai.requests() {
		for _, leak := range []string{"Xk9pQ2rT7wLm", "OldSecret123", "InlineSecret99"} {
			if strings.Contains(string(req), leak) {
				t.Fatalf("转发密钥 %s 不能出现在发给 AI 的请求里：%s", leak, req)
			}
		}
	}
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDisabled(t, v, len(calls))
		for _, req := range f.ai.requests() {
			if strings.Contains(string(req), "25577") {
				t.Fatalf("Linux 下不应把 velocity.toml 内容发给 AI：%s", req)
			}
		}
		return
	}
	got := map[string]*ToolItem{}
	itemOf := map[string]string{}
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			got[ti.ID], itemOf[ti.ID] = ti, it.ID
		}
	}
	for _, id := range []string{"c1", "c2", "c4"} {
		if id == "c4" && !linked {
			continue
		}
		if ti := got[id]; ti == nil || ti.Status != "secret" {
			t.Errorf("%s 应拦为 secret：%+v", id, ti)
		}
	}
	if ti := got["c3"]; ti == nil || ti.Status != "done" {
		t.Errorf("velocity.toml 应直接读出：%+v", ti)
	} else if sent, err := f.as.Sent(local, sid, itemOf["c3"], "c3"); err != nil || !strings.Contains(sent, `forwarding-secret = "***"`) || !strings.Contains(sent, "25577") {
		t.Errorf("velocity.toml 里的 forwarding-secret 那一行应遮住、别的行照常：%v %s", err, sent)
	}
}

func TestFileReadAskOnceAlwaysRejectCanceledAndNever(t *testing.T) {
	f, _, homeDir, now := newFileReadFixture(t)

	clientLog := filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs", "latest.log")
	if err := os.WriteFile(clientLog, []byte("[10:51:58] Connecting to "+lanIP+":25575\nConnection refused\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 默认 ask 档：生成不过期的确认卡片；允许本次（once）后继续回复
	sid := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_once", name: "file_read", args: js(map[string]string{
			"path":   filepath.Join("<用户目录>", "AppData", "Roaming", ".minecraft", "logs", "latest.log"),
			"reason": "查看客户端连接失败报错",
		})}),
		textReply("客户端连了 25575 端口，请改成 25565。"),
	)
	if err := f.as.Send(local, sid, "我本机连不上服务器", false); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDisabled(t, f.wait(sid, nil), 1)
		for _, decision := range []string{"once", "always", "reject"} {
			if _, err := f.as.DecideFileRead(local, sid, "rd_any", decision); ops.CodeOf(err) != 403 {
				t.Fatalf("Linux 下 %s 应被拒绝：%v", decision, err)
			}
		}
		if recs, err := f.reg.Log.Query(ops.Query{Op: fileReadOp}); err != nil || len(recs) != 0 {
			t.Fatalf("Linux 下不应有读取记录：%d 条，%v", len(recs), err)
		}
		return
	}
	v := waitCards(f, sid)
	ti := tool(v, "file_read")
	if ti == nil || ti.Status != "pending" || ti.Proposal == nil || ti.Proposal.Kind != "read" || ti.Proposal.Path != clientLog {
		t.Fatalf("ask 档应生成 pending read 卡片并带真实路径：%+v", ti)
	}

	// 推进 2 小时仍不过期，Continue 应返回 409
	*now = now.Add(2 * time.Hour)
	if err := f.as.Continue(local, sid); err == nil {
		t.Fatalf("file.read 确认卡片永不过期，未处理时 Continue 应返回错误")
	}

	// 局域网调用方不能决定本机文件读取卡片
	if _, err := f.as.DecideFileRead(lan, sid, ti.Proposal.ID, "once"); err == nil {
		t.Fatalf("局域网调用方处理 file.read 卡片应返回 403")
	}

	// 允许本次
	if _, err := f.as.DecideFileRead(local, sid, ti.Proposal.ID, "once"); err != nil {
		t.Fatal(err)
	}
	v = f.wait(sid, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
	if tool(v, "file_read").Status != "once" {
		t.Fatalf("允许本次后状态应为 once：%+v", tool(v, "file_read"))
	}
	if f.svc.ReadFiles() != ai.ReadFilesAsk {
		t.Fatalf("允许本次不应改动 ReadFiles 设置，实际=%s", f.svc.ReadFiles())
	}

	// 2. 拒绝（reject）
	sid2 := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_rej", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "核对端口"})}),
		textReply("好的，未读取客户端日志。"),
	)
	if err := f.as.Send(local, sid2, "再帮我看看", false); err != nil {
		t.Fatal(err)
	}
	v2 := waitCards(f, sid2)
	pid2 := tool(v2, "file_read").Proposal.ID
	if _, err := f.as.DecideFileRead(local, sid2, pid2, "reject"); err != nil {
		t.Fatal(err)
	}
	v2 = f.wait(sid2, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
	if tool(v2, "file_read").Status != "rejected" {
		t.Fatalf("拒绝后状态应为 rejected：%+v", tool(v2, "file_read"))
	}

	// 3. 未处理直接发新消息 -> canceled
	sid3 := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_can", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "查看报错"})}),
		textReply("好的，先不看日志，说说你改了什么。"),
	)
	if err := f.as.Send(local, sid3, "帮我排查", false); err != nil {
		t.Fatal(err)
	}
	_ = waitCards(f, sid3)
	if err := f.as.Send(local, sid3, "算了先别看日志了", false); err != nil {
		t.Fatal(err)
	}
	v3 := f.wait(sid3, func(v *View) bool { return !v.Waiting && len(v.Items) >= 4 })
	if tool(v3, "file_read").Status != "canceled" {
		t.Fatalf("未处理直接发新消息应标为 canceled：%+v", tool(v3, "file_read"))
	}

	// 4. 点「总是允许读取」-> 改为 ReadFilesAlways，后续外部文件直接 auto 读取
	sid4 := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_all", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "查看报错"})}),
		textReply("已读取并切为总是允许。"),
		toolReply("", call{id: "c_auto", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "再次确认日志"})}),
		textReply("第二次自动读取完成。"),
	)
	if err := f.as.Send(local, sid4, "第一次查日志", false); err != nil {
		t.Fatal(err)
	}
	v4 := waitCards(f, sid4)
	pid4 := tool(v4, "file_read").Proposal.ID
	if _, err := f.as.DecideFileRead(local, sid4, pid4, "always"); err != nil {
		t.Fatal(err)
	}
	v4 = f.wait(sid4, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
	if f.svc.ReadFiles() != ai.ReadFilesAlways {
		t.Fatalf("点击 always 后应持久化为 ReadFilesAlways，实际=%s", f.svc.ReadFiles())
	}
	// 和「设置 → AI」里改一样记一条操作记录：谁、在哪个会话里打开的；参数的写法和那边的操作（规范化后的 JSON）一样
	recs, err := f.reg.Log.Query(ops.Query{Op: "ai.readfiles.set"})
	if err != nil || len(recs) != 1 || !recs[0].OK || recs[0].Session != sid4 || recs[0].Src != local.Source || string(recs[0].Args) != `{"mode":"always"}` {
		t.Fatalf("卡片上点「总是允许读取」应记一条 ai.readfiles.set 的操作记录：%+v err=%v", recs, err)
	}
	if tool(v4, "file_read").Status != "always" {
		t.Fatalf("always 决定后状态应为 always：%+v", tool(v4, "file_read"))
	}

	if err := f.as.Send(local, sid4, "再读一次", false); err != nil {
		t.Fatal(err)
	}
	v4 = f.wait(sid4, func(v *View) bool { return !v.Waiting && len(v.Items) >= 6 })
	var autoTool *ToolItem
	for _, it := range v4.Items {
		for _, ti := range it.Tools {
			if ti.ID == "c_auto" {
				autoTool = ti
			}
		}
	}
	if autoTool == nil || autoTool.Status != "auto" {
		t.Fatalf("ReadFilesAlways 下外部文件应自动读取并记为 auto：%+v", autoTool)
	}

	// 5. ReadFilesNever -> blocked
	if err := f.svc.SetReadFiles(ai.ReadFilesNever); err != nil {
		t.Fatal(err)
	}
	sid5 := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_blk", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "查看日志"})}),
		textReply("设置里不允许读取外部文件。"),
	)
	if err := f.as.Send(local, sid5, "帮我看客户端日志", false); err != nil {
		t.Fatal(err)
	}
	v5 := f.wait(sid5, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
	if tool(v5, "file_read").Status != "blocked" {
		t.Fatalf("ReadFilesNever 下外部文件应返回 blocked：%+v", tool(v5, "file_read"))
	}

	// 读 MineDeck 文件夹以外的文件记操作记录（作者 12-01 定）：允许本次、卡片上点总是允许、设置里总是允许各一条；
	// 拒绝的、没处理的、设成不允许的都没读，不记。只记脱敏后的路径和怎么放行的，不记内容。新的在前。
	recs, err = f.reg.Log.Query(ops.Query{Op: "file.read"})
	if err != nil || len(recs) != 3 {
		t.Fatalf("应有三条 file.read 的操作记录：%+v err=%v", recs, err)
	}
	wants := []struct {
		allow string
		src   ops.Source
		sess  string
	}{{hostReadBySetting, ops.SrcAssistant, sid4}, {"always", local.Source, sid4}, {"once", local.Source, sid}}
	for i, w := range wants {
		r := recs[i]
		var args map[string]string
		if err := json.Unmarshal(r.Args, &args); err != nil {
			t.Fatalf("第 %d 条记录的参数解不开：%s", i, r.Args)
		}
		if !r.OK || r.Src != w.src || r.Session != w.sess || len(args) != 2 || args["allow"] != w.allow ||
			args["path"] != f.as.redact.Text(clientLog) || strings.Contains(args["path"], homeDir) {
			t.Fatalf("第 %d 条 file.read 记录不对：%+v args=%s", i, r, r.Args)
		}
		if strings.Contains(string(r.Args), "Connection refused") {
			t.Fatalf("操作记录里不该有文件内容：%s", r.Args)
		}
	}
}

// 先脱敏再截：留末尾时截断点正好切在「rcon.password=…」这一行的等号后面，剩下的半截值没了键名，以前就原样交给了 AI。
// 文本附件同样，见 TestAttachmentRedactsBeforeClipping。
func TestFileReadRedactsBeforeClipping(t *testing.T) {
	f, baseDir, _, _ := newFileReadFixture(t)
	const value = "Zq8vS3cretValue"
	p := filepath.Join(baseDir, "server.log")
	if err := os.WriteFile(p, []byte(cutAfterKey(value)), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readHostForTest(f.as, p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, value) || !strings.Contains(got, "已取末尾") {
		t.Fatalf("截断点切在密码那一行中间时，半截值不应原样交给 AI：%s", got[:min(300, len(got))])
	}
}

// 读本机文件的结果不超过单个工具结果的 64 KB：2 万个四字节的字（表情、扩展区的汉字）有 80 KB，要再截短，并照实写留了多少。
func TestFileReadStaysUnder64KB(t *testing.T) {
	f, baseDir, _, _ := newFileReadFixture(t)
	p := filepath.Join(baseDir, "emoji.json")
	if err := os.WriteFile(p, []byte("HEAD_MARKER\n"+strings.Repeat("\U0001F600", MaxFileRunes+100)), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readHostForTest(f.as, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > maxResult || !strings.Contains(got, "HEAD_MARKER") || !strings.Contains(got, "已取开头") || strings.Contains(got, "已取开头 20000 字") {
		t.Fatalf("结果应截到 64 KB 以内并写明实际留了多少字：%d 字节，结尾 %q", len(got), got[max(0, len(got)-120):])
	}
}

// 读文件的卡片恰好在后台标成空闲之前处理完：要留下标记，后台收尾时接着跑，不能就此停住。
func TestFileReadDecidedWhilePausing(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("Linux 服务端模式没有读取主机文件的卡片")
	}
	f, _, homeDir, _ := newFileReadFixture(t)
	clientLog := filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs", "latest.log")
	if err := os.WriteFile(clientLog, []byte("Connection refused\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sid := f.open(local)
	f.ai.queue(toolReply("", call{id: "c_p", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "查看客户端日志"})}), textReply("看到了。"))
	if err := f.as.Send(local, sid, "看看客户端日志", false); err != nil {
		t.Fatal(err)
	}
	ti := tool(waitCards(f, sid), "file_read")
	sess := f.as.sessions[sid]
	sess.mu.Lock()
	sess.busy = true
	sess.mu.Unlock()
	if _, err := f.as.DecideFileRead(local, sid, ti.Proposal.ID, "once"); err != nil {
		t.Fatal(err)
	}
	sess.mu.Lock()
	pending := sess.Wait != nil && sess.Wait.resumePending
	sess.busy = false
	sess.mu.Unlock()
	if !pending {
		t.Fatal("忙的时候处理完最后一张读文件卡片，应记下来由后台接着跑")
	}
	f.as.resume(sess)
	f.wait(sid, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
}

// 读文件卡片不过期：程序重启过（会话从盘上读回来）以后照样能批准，批准时按存下的落点核对，读到的内容交给 AI。
func TestFileReadApproveAfterRestart(t *testing.T) {
	f, _, homeDir, _ := newFileReadFixture(t)
	clientLog := filepath.Join(homeDir, "AppData", "Roaming", ".minecraft", "logs", "latest.log")
	if err := os.WriteFile(clientLog, []byte("RESTART_MARKER Connection refused\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sid := f.open(local)
	f.ai.queue(
		toolReply("", call{id: "c_rs", name: "file_read", args: js(map[string]string{"path": clientLog, "reason": "查看客户端日志"})}),
		textReply("看到了。"),
	)
	if err := f.as.Send(local, sid, "看看客户端日志", false); err != nil {
		t.Fatal(err)
	}
	var ti *ToolItem
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDisabled(t, f.wait(sid, nil), 1)
	} else {
		ti = tool(waitCards(f, sid), "file_read")
		if ti == nil || ti.Status != "pending" || ti.Proposal == nil {
			t.Fatalf("应先挂读取卡片：%+v", ti)
		}
	}

	// 照 TestSaveAndLoad 的做法换一个注册表、从同一个文件夹重新读回会话
	old := f.as
	f.reg = ops.NewRegistry(ops.NewLog(filepath.Join(f.dir, "logs-after-restart")))
	f.register()
	f.as = New(Options{Ops: f.reg, AI: f.svc, Dir: old.dir, Redact: old.redact, Now: old.now, Protected: old.protected})
	if runtime.GOOS == "linux" {
		if _, err := f.as.DecideFileRead(local, sid, "rd_any", "once"); ops.CodeOf(err) != 403 {
			t.Fatalf("Linux 下重启后也不能批准读取：%v", err)
		}
		checkLinuxFileReadDisabled(t, f.wait(sid, nil), 1)
		return
	}
	if _, err := f.as.DecideFileRead(local, sid, ti.Proposal.ID, "once"); err != nil {
		t.Fatal(err)
	}
	v := f.wait(sid, func(v *View) bool { return !v.Waiting && !v.Busy && len(v.Items) >= 3 })
	if got := tool(v, "file_read"); got.Status != "once" {
		t.Fatalf("重启以后批准应读到：%+v", got)
	}
	reqs := f.ai.requests()
	if len(reqs) < 2 || !strings.Contains(string(reqs[len(reqs)-1]), "RESTART_MARKER") {
		t.Fatalf("批准以后文件内容应交给 AI：%d 次请求", len(reqs))
	}
	// 隔了一次重启批准的，照样记操作记录
	recs, err := f.reg.Log.Query(ops.Query{Op: "file.read"})
	if err != nil || len(recs) != 1 || !recs[0].OK || recs[0].Session != sid || !strings.Contains(string(recs[0].Args), `"allow":"once"`) {
		t.Fatalf("重启以后批准的也应记一条 file.read：%+v err=%v", recs, err)
	}
}

func TestFileReadBinaryOversizeAndLogGzTruncation(t *testing.T) {
	f, baseDir, _, _ := newFileReadFixture(t)

	// 1. 超过 5 MB 拦截
	bigPath := filepath.Join(baseDir, "big.log")
	if err := os.WriteFile(bigPath, make([]byte, MaxTextBytes+10), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readHostForTest(f.as, bigPath); err == nil || !strings.Contains(err.Error(), "5 MB") {
		t.Fatalf("超过 5 MB 应报错，实际 err=%v", err)
	}

	// 2. 含 NUL 字节的二进制拦截
	binPath := filepath.Join(baseDir, "raw.txt")
	if err := os.WriteFile(binPath, []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readHostForTest(f.as, binPath); err == nil || !strings.Contains(err.Error(), "二进制") {
		t.Fatalf("含 NUL 字节应判为二进制报错，实际 err=%v", err)
	}

	// 3. .log.gz 流式解压并保留末尾 2 万字（填充用短词：一长串字母会被脱敏当成 Key 换成 ***，现在先脱敏再截，就截不到了）
	gzPath := filepath.Join(baseDir, "old.log.gz")
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("HEAD_MARKER\n" + strings.Repeat("a ", MaxFileRunes/2+500) + "\nTAIL_MARKER " + lanIP))
	_ = zw.Close()
	if err := os.WriteFile(gzPath, gzBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readHostForTest(f.as, gzPath)
	if err != nil {
		t.Fatalf("读取 .log.gz 失败：%v", err)
	}
	if strings.Contains(got, "HEAD_MARKER") || !strings.Contains(got, "TAIL_MARKER "+phIP) || strings.Contains(got, lanIP) || !strings.Contains(got, "已取末尾") {
		t.Fatalf(".log.gz 超长时应保留末尾并脱敏：%s", got[:min(300, len(got))])
	}

	// 4. .json 超长保留开头 2 万字
	jsonPath := filepath.Join(baseDir, "big.json")
	if err := os.WriteFile(jsonPath, []byte("JSON_HEAD_MARKER\n"+strings.Repeat("b ", MaxFileRunes/2+500)+"\nJSON_TAIL_MARKER"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotJSON, err := readHostForTest(f.as, jsonPath)
	if err != nil {
		t.Fatalf("读取 .json 失败：%v", err)
	}
	if !strings.Contains(gotJSON, "JSON_HEAD_MARKER") || strings.Contains(gotJSON, "JSON_TAIL_MARKER") || !strings.Contains(gotJSON, "已取开头") {
		t.Fatalf(".json 超长时应保留开头")
	}
}

// 符号链接：Mac 上照常跑；Windows 上建符号链接要开发者模式或管理员，没有权限就跳过——目录联接、8.3 短名、
// 末尾带点和批准前改指向这几条不要权限，见 fileread_windows_test.go。
func TestFileReadSymlinkEscapeBlocked(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)

	outside := filepath.Join(homeDir, "outside.log")
	if err := os.WriteFile(outside, []byte("outside content"), 0o644); err != nil {
		t.Fatal(err)
	}
	sshDir := filepath.Join(homeDir, ".ssh")
	if err := os.MkdirAll(sshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sshCfg := filepath.Join(sshDir, "config")
	if err := os.WriteFile(sshCfg, []byte("Host secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	linkOut := filepath.Join(baseDir, "link-out.log")
	linkSecret := filepath.Join(baseDir, "link-ssh.log")
	if err := os.Symlink(outside, linkOut); err != nil {
		t.Skipf("当前环境无法创建符号链接：%v", err)
	}
	if err := os.Symlink(sshCfg, linkSecret); err != nil {
		t.Skipf("当前环境无法创建符号链接：%v", err)
	}

	// ask 档下：指向目录外的符号链接不得被当作 MineDeck 内部自动读，应弹卡片
	sid := f.open(local)
	f.ai.queue(
		toolReply("",
			call{id: "c_link_out", name: "file_read", args: js(map[string]string{"path": linkOut, "reason": "读链接"})},
			call{id: "c_link_sec", name: "file_read", args: js(map[string]string{"path": linkSecret, "reason": "读密钥链接"})},
		),
	)
	if err := f.as.Send(local, sid, "读这两个链接", false); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDisabled(t, f.wait(sid, nil), 2)
		return
	}
	v := waitCards(f, sid)

	var tOut, tSec *ToolItem
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			if ti.ID == "c_link_out" {
				tOut = ti
			}
			if ti.ID == "c_link_sec" {
				tSec = ti
			}
		}
	}
	if tOut == nil || tOut.Status != "pending" {
		t.Fatalf("指向外部文件的符号链接必须按外部文件询问，实际：%+v", tOut)
	}
	if tSec == nil || tSec.Status != "secret" {
		t.Fatalf("指向 .ssh/config 的符号链接必须拦为 secret，实际：%+v", tSec)
	}
}

func TestSecretFileNamesBlocksMineDeckAuthFiles(t *testing.T) {
	f, baseDir, _, _ := newFileReadFixture(t)
	names := []string{"local.token", "sessions.json", "auth-audit.jsonl", "local.sock", "secret.key"}
	for _, name := range names {
		for _, p := range []string{
			filepath.Join(baseDir, "data", name),
			filepath.Join(baseDir, name),
		} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("sensitive\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if !isSecretName(p) {
				t.Errorf("isSecretName(%q) = false, want true", p)
			}
			if hf, err := f.as.openHostFile(p); !errors.Is(err, errSecretFile) {
				if hf != nil {
					hf.Close()
				}
				t.Errorf("openHostFile(%q) = %v, want errSecretFile", p, err)
			}
		}
	}
}
