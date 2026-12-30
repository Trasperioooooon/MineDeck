package web

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
	"minedeck/internal/serverprops"
	"minedeck/internal/tunnel"
)

// fullEnv 一套完整的后端，离线可跑：临时程序目录里两个停止的实例（vanilla 核心：搜索 / 安装模组在联网之前就会被拒；
// 没有 Java：启动在起进程之前就会失败）、一条樱花隧道（测试里不连外网，启动时查樱花的 frpc 下载信息就会失败）；
// 设好了 CurseForge Key、访问密码（开着局域网访问）和 Webhook。AI 接入层用一拨号就报错的 HTTP 客户端，
// 记下它想连的地址；Key 用真的 DPAPI 存进 secrets.json。
type fullEnv struct {
	h         http.Handler
	mgr       *inst.Manager
	secrets   []string // 任何响应里都不能出现的东西
	tunID     string
	dials     *noDial
	asst      *assistant.Service
	mcp       *mcp.Service // MCP 接口（默认关着）
	lanCookie *http.Cookie
	lanCSRF   string
}

// noDial 一拨号就报错，记下想连的地址：用来证明没配置 AI 时没有任何对外连接。
type noDial struct {
	mu    sync.Mutex
	addrs []string
	allow string // 这个地址照常连：本机的假 AI 服务（第三阶段的测试用）
}

func (d *noDial) client() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		d.mu.Lock()
		if d.allow != "" && addr == d.allow {
			d.mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		d.addrs = append(d.addrs, addr)
		d.mu.Unlock()
		return nil, errors.New("测试里不许联网")
	}}}
}

func (d *noDial) list() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.addrs...)
}

const (
	aiKey     = "sk-ai-secret-key-8e1b"
	cfKey     = "cf-secret-key-4f8a"
	lanPass   = "lan-secret-pw-9c1d"
	sakuraKey = "sakura-secret-key-7b2e"
	frpsToken = "frps-secret-token-3a6f"
	hookToken = "webhook-secret-token-5d0c"
)

func newFullEnv(t *testing.T) *fullEnv {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	resetLoginLimiterForTest()
	oldKeyDir := secret.KeyDir()
	t.Cleanup(func() {
		resetLoginLimiterForTest()
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, dir := range map[string]string{"生存服": "s1", "删除测试": "s2"} {
		d := filepath.Join(app.ServersDir, dir)
		s, _ := json.Marshal(inst.Settings{Name: name, Core: "vanilla", MC: "1.21.1", JavaMajor: 21, JavaPath: filepath.Join(app.Base, "no-java.exe"),
			XmxMB: 2048, XmsMB: 1024, LaunchTarget: "jar:server.jar"})
		write(filepath.Join(d, "instance.json"), string(s))
		write(filepath.Join(d, "server.properties"), "motd=hello\nmax-players=20\nonline-mode=false\nserver-port=25565\n")
		write(filepath.Join(d, "world", "level.dat"), "level")
	}
	write(filepath.Join(app.Base, "bg", "x.png"), "png")
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	tt, err := tun.Add(tunnel.Tunnel{Provider: "natfrp", Name: "樱花", Credential: sakuraKey, ProxyID: "9", LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetCFKey(cfKey); err != nil {
		t.Fatal(err)
	}
	nd := &noDial{}
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(app.Base, "data", "ai"), Keys: app.Secrets(), HTTP: nd.client(), Mirrors: dl.PriceMirrors})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	asst := catalog.NewAssistant(reg, aiSvc, Token)
	mcpSvc := catalog.NewMCP(reg, Token, aiSvc, mcp.Links{})
	mcpSvc.Start(27333, 27333)
	e := &fullEnv{h: New(mgr, tun, reg, asst, WithMCP(mcpSvc)), mgr: mgr, tunID: tt.ID, dials: nd, asst: asst, mcp: mcpSvc}
	e.call(t, "PUT", "/api/config", `{"lanPassword":"`+lanPass+`","listenLan":true,"webhookUrl":"https://hook.example/x?access_token=`+hookToken+`"}`, 200)
	e.secrets = []string{cfKey, lanPass, sakuraKey, frpsToken, app.GetConfig().AccessPasswordHash}
	loginRec := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP || c.Name == sessionCookieHTTPS {
			e.lanCookie = c
		}
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &lr)
	e.lanCSRF = lr.Data.CSRFToken
	return e
}

type reqOpt func(*http.Request)

var (
	fromUI  reqOpt = func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-origin") }
	fromLAN reqOpt = func(r *http.Request) { r.RemoteAddr = "192.168.1.23:52000" }
	noToken reqOpt = func(r *http.Request) { r.Header.Del("X-Token") }
)

// call 发一个请求（默认本机、带令牌），检查状态码，返回响应。
func (e *fullEnv) call(t *testing.T, method, path, body string, want int, opts ...reqOpt) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52000"
	req.Header.Set("X-Token", Token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, o := range opts {
		o(req)
	}
	// 如果调用方仅切到了局域网地址、未主动删掉令牌也没另带 Cookie，自动代发已登录的局域网会话 Cookie + CSRF，以符合新安全模型下非本机仅凭会话鉴权的约定。
	if req.RemoteAddr != "127.0.0.1:52000" && req.Header.Get("X-Token") == Token && len(req.Cookies()) == 0 && e.lanCookie != nil {
		req.Header.Del("X-Token")
		req.AddCookie(e.lanCookie)
		if e.lanCSRF != "" {
			req.Header.Set("X-CSRF-Token", e.lanCSRF)
		}
	}
	if strings.HasSuffix(path, "/console") { // SSE 一直开着：请求的上下文先取消，回放完就返回
		ctx, cancel := context.WithCancel(req.Context())
		cancel()
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Errorf("%s %s：HTTP %d，应为 %d：%s", method, path, rec.Code, want, rec.Body)
	}
	return rec
}

// pattern 把具体路径还原成路由表里的写法：实例名换成 {name}，隧道、任务编号换成 {id}，去掉查询串。
func pattern(path string) string {
	parts := strings.Split(strings.Split(path, "?")[0], "/")
	if len(parts) > 3 && parts[1] == "api" {
		switch parts[2] {
		case "instances":
			parts[3] = "{name}"
		case "tunnels", "tasks":
			parts[3] = "{id}"
		}
	}
	if len(parts) == 3 && parts[1] == "bg" {
		parts[2] = "{name}"
	}
	return strings.Join(parts, "/")
}

// 现有 47 个接口的路径、方法和语义不变：逐个调一遍，状态码、错误信息和原来一致，响应仍是 {"ok":…,"data"/"error":…}。
// 会联网或起进程的接口都挑了在那之前就会返回的参数。
func TestRoutesKeepPathsAndSemantics(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D" // 生存服
	rootDir := `C:\\`
	updateApplyErr := "未配置更新仓库"
	tunnelStartErr := "没能向樱花穿透查到 frpc 的版本和下载地址"
	if runtime.GOOS != "windows" {
		rootDir = "/"
		if runtime.GOOS != "linux" {
			// Mac 版暂不支持程序内自动更新，保留平台门禁提示
			updateApplyErr = "未配置更新仓库|不能在程序里自动更新"
		} else if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
			updateApplyErr = "未配置更新仓库|暂不支持程序内自动更新"
		}
		if runtime.GOOS != "linux" {
			tunnelStartErr = "没能向樱花穿透查到 frpc 的版本和下载地址|内网穿透目前只支持 Windows"
		}
	}
	openPathLocalErr := "文件夹不存在"
	ollamaCode := 200
	if runtime.GOOS == "linux" {
		openPathLocalErr = "Linux 无界面服务端模式不支持「打开文件夹」"
		ollamaCode = 400
	}
	remoteAdminAllowed := isRemoteAdminPlatformAllowed()
	// 下面三条在 Linux 上走 remoteAdminAllowed 那一支（远程管理员放行），「仅本机」的说法只在别的系统上查
	javasRemoveRemoteCode, javasRemoveRemoteErr := 403, "仅支持在本机操作"
	leftoversRemoteCode := 403
	leftoversDiscardRemoteCode, leftoversDiscardRemoteErr := 403, "仅支持在本机操作"
	pendingRemoteCode, pendingRemoteErr := 403, "仅支持在本机操作"
	adoptRemoteErr := "接管已有服务器仅支持在本机操作"
	aiProviderRemoteCode := 403
	if remoteAdminAllowed {
		javasRemoveRemoteCode, javasRemoveRemoteErr = 400, "没有安装 Java 21 的便携运行时"
		leftoversRemoteCode = 200
		leftoversDiscardRemoteCode, leftoversDiscardRemoteErr = 400, "没有这一项"
		pendingRemoteCode, pendingRemoteErr = 404, "任务不存在"
		adoptRemoteErr = "只允许扫描和接管 imports 文件夹下的一级子文件夹"
		aiProviderRemoteCode = 200
	}
	cases := []struct {
		method, path, body string
		code               int
		errHas             string // 失败时 error 里应有的文字
		opts               []reqOpt
	}{
		{"GET", "/api/app", "", 200, "", nil},
		{"GET", "/api/bg", "", 200, "", nil},
		{"POST", "/api/pickdir", "", 403, unsupportedOnLinux("文件夹选择仅支持在本机操作（远程管理时请手动填写路径）", "选择文件夹"), []reqOpt{fromLAN}},
		{"POST", "/api/openpath", `{"path":"C:\\"}`, 403, unsupportedOnLinux("打开文件夹仅支持在本机操作", "打开文件夹"), []reqOpt{fromLAN}},
		{"POST", "/api/openpath", `{"path":"` + strings.ReplaceAll(filepath.Join(app.Base, "nope"), `\`, `\\`) + `"}`, 400, openPathLocalErr, nil},
		{"POST", "/api/login", `{"password":"wrong"}`, 401, "密码错误", []reqOpt{fromLAN, noToken}},
		{"POST", "/api/shutdown", "", 200, "", nil},
		{"PUT", "/api/config", `{"backupKeep":5000}`, 200, "", nil},
		{"PUT", "/api/config", `{"scheduledBackupKeep":5000}`, 200, "", nil},
		{"PUT", "/api/config", `{"serversDir":""}`, 403, localOnlyWant("存放文件夹仅支持在本机修改", "存放文件夹仅支持在经 SSH 转发打开的管理页里修改"), []reqOpt{fromLAN}},
		{"PUT", "/api/config", `{"webhookUrl":"ftp://x"}`, 400, "Webhook 地址需以 http(s):// 开头", nil},
		{"PUT", "/api/config", `{"webhookUrl":"https://"}`, 400, "Webhook 地址的格式不对", nil},
		{"PUT", "/api/config", `{"webhookUrl":"https:///robot/send?token=x"}`, 400, "Webhook 地址的格式不对", nil},
		{"PUT", "/api/config", `{"webhookUrl":"https://exa mple.com/x"}`, 400, "Webhook 地址的格式不对", nil},
		{"PUT", "/api/config", ``, 400, "EOF", nil},
		{"POST", "/api/update/check", "", 502, "未配置更新仓库", nil},
		{"POST", "/api/update/apply", "", 502, updateApplyErr, nil},
		{"GET", ip + "/resources/search?q=jei", "", 400, "该核心不支持安装模组/插件", nil},
		{"GET", "/api/instances/nope/resources/search?q=jei", "", 404, "服务器「nope」不存在", nil},
		{"POST", ip + "/resources/install", `{}`, 400, "缺少项目 ID", nil},
		{"POST", ip + "/resources/install", `{"projectId":"abc"}`, 400, "该核心不支持安装模组/插件", nil},
		{"GET", "/api/cores", "", 200, "", nil},
		{"GET", "/api/mcversions?core=bogus", "", 400, "未知核心: bogus", nil},
		{"GET", "/api/builds?core=paper", "", 400, "参数缺失", nil},
		{"GET", "/api/javas", "", 200, "", nil},
		{"POST", "/api/javas/scan", "", 200, "", nil},
		{"POST", "/api/javas/add", `{"path":"C:\\java.exe"}`, 403, localOnlyWant("添加本机 Java 仅支持在本机操作", "添加本机 Java 仅支持在经 SSH 转发打开的管理页里操作"), []reqOpt{fromLAN}},
		{"POST", "/api/javas/remove", `{"major":21,"confirm":true}`, 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"POST", "/api/javas/remove", `{"major":21,"confirm":true}`, javasRemoveRemoteCode, javasRemoveRemoteErr, []reqOpt{fromLAN}},
		{"GET", "/api/creating-leftovers", "", 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"GET", "/api/creating-leftovers", "", leftoversRemoteCode, "", []reqOpt{fromLAN}},
		{"POST", "/api/creating-leftovers/discard", `{"id":"0/x","confirm":true}`, 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"POST", "/api/creating-leftovers/discard", `{"id":"0/x","confirm":true}`, leftoversDiscardRemoteCode, leftoversDiscardRemoteErr, []reqOpt{fromLAN}},
		{"GET", "/api/instances", "", 200, "", nil},
		{"POST", "/api/instances", `{"name":"","core":"paper","mc":"1.21.4","eula":true}`, 400, "服务器名称需为 1~40 个字符", nil},
		{"POST", "/api/import/modpack", "", 400, "上传解析失败", nil},
		// 处置导入的待决文件：未登录 401；远程管理员放行至任务不在 404（非 Linux 普通 LAN 403）；空动作清单 400
		{"POST", "/api/import/pending/t999", `{"items":[{"id":"p1","act":"skip"}]}`, 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"POST", "/api/import/pending/t999", `{"items":[{"id":"p1","act":"skip"}]}`, pendingRemoteCode, pendingRemoteErr, []reqOpt{fromLAN}},
		{"POST", "/api/import/pending/t999", `{"items":[]}`, 400, "没有要处理的项", nil},
		{"POST", "/api/import/pending/t999", `{"items":[{"id":"p1","act":"skip"}]}`, 404, "任务不存在", nil},
		{"POST", "/api/import/pending/t999", `{"items":[{"id":"p1","act":"毁掉"}]}`, 400, "", nil},
		// 接管已有服务器：Linux 远程管理员传非 imports/ 路径回 403（非 Linux 回仅本机 403）；本机上文件夹不对时就地说明
		{"POST", "/api/adopt/scan", `{"dir":"C:\\"}`, 403, adoptRemoteErr, []reqOpt{fromLAN}},
		{"POST", "/api/adopt", `{"dir":"C:\\srv","name":"x","core":"paper","mc":"1.21.4","launchTarget":"jar:server.jar"}`, 403, adoptRemoteErr, []reqOpt{fromLAN}},
		{"POST", "/api/adopt/scan", `{"dir":"` + rootDir + `"}`, 400, "不能选整个磁盘", nil},
		{"POST", "/api/adopt/scan", `{}`, 400, "", nil},
		{"POST", "/api/adopt", `{"dir":"relative","name":"x","core":"paper","mc":"1.21.4","launchTarget":"jar:server.jar"}`, 400, "请填完整的路径", nil},
		{"GET", "/api/tasks", "", 200, "", nil},
		{"GET", "/api/tasks", "", 200, "", []reqOpt{fromLAN}}, // 只读，局域网设备也能看
		{"GET", "/api/tasks/t999", "", 404, "任务不存在", nil},
		{"GET", ip + "/backups", "", 200, "", nil},
		{"POST", ip + "/backups", "", 200, "", nil}, // 请求体可省略
		{"POST", ip + "/backups", `{"label":"定时"}`, 400, "标签「定时」留给定时任务做的备份使用", nil},
		{"POST", ip + "/backups/restore", `{}`, 400, "缺少备份文件名", nil},
		{"DELETE", ip + "/backups", "", 400, "缺少备份文件名", nil},
		{"DELETE", ip + "/backups?file=nope.zip", "", 400, "备份文件不存在", nil},
		{"GET", ip + "/players", "", 200, "", nil},
		{"POST", ip + "/players", `{"action":"whitelist-add","player":"Steve"}`, 200, "", nil},
		{"POST", ip + "/players", `{"action":"fly","player":"Steve"}`, 400, "未知操作: fly", nil},
		{"POST", ip + "/players", `{"action":"op","player":"bad name"}`, 400, "玩家名不合法", nil},
		// 白名单开关：写文件和通知服务器由后端一次完成。没给 on 不当成关；局域网设备和加减白名单一样可以操作
		{"PUT", ip + "/whitelist", `{"on":true}`, 200, "", nil},
		{"PUT", ip + "/whitelist", `{"on":false}`, 200, "", []reqOpt{fromLAN}},
		{"PUT", ip + "/whitelist", `{}`, 400, "", nil},
		{"PUT", ip + "/whitelist", `{"on":"yes"}`, 400, "", nil},
		{"PUT", ip + "/whitelist", `{"on":true}`, 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"PUT", "/api/instances/nope/whitelist", `{"on":true}`, 404, "服务器「nope」不存在", nil},
		{"GET", ip + "/policies", "", 200, "", nil},
		{"PUT", ip + "/policies", `{"crashRestart":true,"schedules":[{"type":"backup","at":"04:00"}]}`, 200, "", nil},
		{"PUT", ip + "/policies", `{"schedules":[{"type":"dance","at":"04:00"}]}`, 400, "未知任务类型: dance", nil},
		{"GET", "/api/tunnels", "", 200, "", nil},
		{"POST", "/api/tunnels", `{"provider":"custom","name":"自建","credential":"` + frpsToken + `","serverAddr":"1.2.3.4","serverPort":7000,"remotePort":25566,"localPort":25565}`, 200, "", nil},
		{"POST", "/api/tunnels", `{"provider":"bogus","name":"x"}`, 400, "未知服务商", nil},
		{"PUT", "/api/tunnels/" + e.tunID, `{"provider":"natfrp","name":"樱花 2","proxyId":"9","credential":"` + sakuraKey + `","localPort":25565}`, 200, "", nil},
		// 界面上的「编辑」（可用性走查 R12）：凭据留空，沿用存着的那份，只改名称、绑定和跟随；换服务商照旧要重填
		{"PUT", "/api/tunnels/" + e.tunID, `{"provider":"natfrp","name":"樱花 2","proxyId":"9","boundInstance":"S1","autoStart":false}`, 200, "", nil},
		{"PUT", "/api/tunnels/" + e.tunID, `{"provider":"openfrp","name":"樱花 2","proxyId":"9"}`, 400, "重新填一次凭据", nil},
		// 清除凭据要明说（clearCredential），而且只有自定义 frps 能清；上面新增的自定义 frps 是 tun2
		{"PUT", "/api/tunnels/" + e.tunID, `{"provider":"natfrp","name":"樱花 2","proxyId":"9","clearCredential":true}`, 400, "只有自定义 frps 的隧道能清除凭据", nil},
		{"PUT", "/api/tunnels/tun2", `{"provider":"custom","name":"自建","serverAddr":"5.6.7.8","serverPort":7000,"remotePort":25566,"localPort":25565,"clearCredential":true}`, 200, "", nil},
		// OpenFrp、樱花的隧道 ID 只收数字（A60）：新增和修改都回 400
		{"POST", "/api/tunnels", `{"provider":"natfrp","name":"樱花 3","credential":"` + sakuraKey + `","proxyId":"8,9"}`, 400, "隧道 ID 只能是数字", nil},
		{"PUT", "/api/tunnels/" + e.tunID, `{"proxyId":"8,9"}`, 400, "隧道 ID 只能是数字", nil},
		{"DELETE", "/api/tunnels/tun999", "", 400, "隧道不存在", nil},
		{"POST", "/api/tunnels/" + e.tunID + "/start", "", 400, tunnelStartErr, nil},
		{"POST", "/api/tunnels/" + e.tunID + "/stop", "", 400, "隧道未在运行", nil},
		{"GET", "/api/tunnels/" + e.tunID + "/console", "", 200, "", nil},
		{"POST", ip + "/start", "", 400, "找不到这台服务器用的 Java", nil},
		{"POST", ip + "/stop", "", 400, "服务器未在运行", nil},
		{"POST", ip + "/kill", "", 400, "服务器未在运行", nil},
		{"POST", ip + "/opendir?sub=mods", "", 403, unsupportedOnLinux("打开文件夹仅支持在本机操作（远程管理时请在主机上操作）", "打开服务器文件夹"), []reqOpt{fromLAN}},
		{"POST", ip + "/command", `{"cmd":"say hi"}`, 400, "服务器未在运行", nil},
		{"GET", ip + "/console", "", 200, "", nil},
		{"GET", ip + "/properties", "", 200, "", nil},
		{"GET", "/api/instances/nope/properties", "", 404, "服务器「nope」不存在", nil},
		{"PUT", ip + "/properties", `{"pairs":[{"key":"max-players","value":"10"}]}`, 200, "", nil},
		{"PUT", ip + "/settings", `{"xmxMb":3072,"xmsMb":1024,"consoleEncoding":"utf-8"}`, 200, "", nil},
		{"PUT", ip + "/settings", `{"consoleEncoding":"big5"}`, 400, "不支持的控制台编码", nil},
		// 关掉详情页头的 MCDR 提示（instance.mcdrnotice.dismiss）：单独一步，服务器不存在照常 404
		{"DELETE", ip + "/mcdr-notice", "", 200, "", nil},
		{"DELETE", "/api/instances/nope/mcdr-notice", "", 404, "服务器「nope」不存在", nil},
		{"DELETE", "/api/instances/%E5%88%A0%E9%99%A4%E6%B5%8B%E8%AF%95", "", 200, "", nil}, // 删除测试
		{"GET", "/api/ops/log", "", 200, "", nil},
		// AI 设置（第二阶段新增）：修改类的仅本机；没配置时测试连接、刷新价格报「未启用」
		{"GET", "/api/ai/settings", "", 200, "", nil},
		{"POST", "/api/ai/test", "", 400, "AI 未启用", nil},
		{"POST", "/api/ai/prices/refresh", "", 400, "AI 未启用", nil},
		{"POST", "/api/ai/models", `{}`, 400, "先选择服务商", nil},
		{"PUT", "/api/ai/quota", `{"assistant":200000}`, 200, "", nil},
		{"PUT", "/api/ai/prices", `{"prices":[{"model":"deepseek-v4-flash","currency":"CNY","input":2,"output":8}]}`, 200, "", nil},
		{"PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek"}`, 401, "需要登录", []reqOpt{fromLAN, noToken}},
		{"PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek"}`, aiProviderRemoteCode, "", []reqOpt{fromLAN}},
		{"PUT", "/api/ai/profiles", `{"activate":true,"preset":"ollama","model":"qwen3:8b"}`, ollamaCode, "", nil},
		{"POST", "/api/ai/profiles/missing/use", "", 404, "", nil},
		{"DELETE", "/api/ai/profiles/missing", "", 404, "", nil},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		rec := e.call(t, c.method, c.path, c.body, c.code, c.opts...)
		seen[c.method+" "+pattern(c.path)] = true
		if strings.HasSuffix(c.path, "/console") {
			if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
				t.Errorf("%s 应为 SSE：%q", c.path, rec.Header().Get("Content-Type"))
			}
			continue
		}
		var resp struct {
			OK    bool            `json:"ok"`
			Data  json.RawMessage `json:"data"`
			Error string          `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Errorf("%s %s：响应不是 JSON：%s", c.method, c.path, rec.Body)
			continue
		}
		if resp.OK != (c.code == 200) || (c.code == 200 && len(resp.Data) == 0) {
			t.Errorf("%s %s：响应结构不对：%s", c.method, c.path, rec.Body)
		}
		if c.errHas != "" {
			matched := false
			for _, want := range strings.Split(c.errHas, "|") {
				if strings.Contains(resp.Error, want) {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("%s %s：错误「%s」里应有「%s」", c.method, c.path, resp.Error, c.errHas)
			}
		}
	}
	// 壁纸图片（本机直连凭 X-Token 握手后的 amh_local_media，非本机未登录禁止读取）
	reqUnauthBG := httptest.NewRequest("GET", "/bg/x.png", nil)
	reqUnauthBG.Host = "192.168.1.10:27333"
	reqUnauthBG.RemoteAddr = "192.168.1.23:52000"
	recUnauthBG := httptest.NewRecorder()
	e.h.ServeHTTP(recUnauthBG, reqUnauthBG)
	if recUnauthBG.Code != http.StatusUnauthorized {
		t.Errorf("非本机未登录访问 GET /bg/x.png 应返回 401，实际 %d", recUnauthBG.Code)
	}

	req := httptest.NewRequest("GET", "/bg/x.png", nil)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52000"
	req.Header.Set("X-Token", Token)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("GET /bg/x.png：HTTP %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	seen["GET "+pattern("/bg/x.png")] = true
	if n := len(seen); n != 47+1+9+2+1+3+1+1+1 { // 47 个旧接口 + /api/ops/log + 9 个 /api/ai/* + 接管已有服务器的 2 个 /api/adopt* + 导入待决处置 + 卸载便携 Java 和没建完文件夹的查看、删除 + 后台任务列表 + 关掉 MCDR 提示 + 白名单开关
		t.Errorf("覆盖了 %d 个接口，应为 66", n)
	}
	if d := e.dials.list(); len(d) != 0 {
		t.Errorf("只配了 Ollama，不该有任何对外连接：%v", d)
	}

	// 改动确实生效了（只看几处）
	var props struct {
		Data struct {
			Pairs []serverprops.KV `json:"pairs"`
		} `json:"data"`
	}
	_ = json.Unmarshal(e.call(t, "GET", ip+"/properties", "", 200).Body.Bytes(), &props)
	if !strings.Contains(strings.ReplaceAll(func() string { b, _ := json.Marshal(props.Data.Pairs); return string(b) }(), " ", ""), `{"key":"max-players","value":"10"}`) {
		t.Errorf("server.properties 没改上：%+v", props.Data.Pairs)
	}
	if app.GetConfig().BackupKeep != 1000 {
		t.Errorf("backupKeep 超出范围应按 1000 算：%d", app.GetConfig().BackupKeep)
	}
	if app.GetConfig().ScheduledBackupKeep != 1000 {
		t.Errorf("scheduledBackupKeep 超出范围应按 1000 算：%d", app.GetConfig().ScheduledBackupKeep)
	}
	if b, _ := os.ReadFile(filepath.Join(app.ServersDir, "s1", "whitelist.json")); !strings.Contains(string(b), `"Steve"`) {
		t.Errorf("白名单没写上：%s", b)
	}
}

// 后台任务列表：一个任务都没有时 data 是 []（不是 null）；有了以后新建的在前，每项是列表摘要。
func TestTaskListRoute(t *testing.T) {
	e := newFullEnv(t)
	type item struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Kind  string `json:"kind"`
		Ended bool   `json:"ended"`
		Err   string `json:"error"`
	}
	get := func() (raw string, items []item) {
		t.Helper()
		var resp struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(e.call(t, "GET", "/api/tasks", "", 200).Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(resp.Data, &items); err != nil {
			t.Fatal(err)
		}
		return string(resp.Data), items
	}
	if raw, _ := get(); raw != "[]" {
		t.Fatalf("没有任务时 data 应是 []：%s", raw)
	}
	old, _ := e.mgr.Tasks.New("创建服务器 测试服（paper 1.21.4）", nil)
	old.Fail(errors.New("下载失败"))
	cur, _ := e.mgr.Tasks.New("导出交接包 生存服（vanilla 1.21.1）", []string{"收集清单"})
	cur.SetKind("transfer-out")
	raw, items := get()
	if len(items) != 2 || items[0] != (item{ID: cur.ID(), Title: "导出交接包 生存服（vanilla 1.21.1）", Kind: "transfer-out"}) ||
		items[1] != (item{ID: old.ID(), Title: "创建服务器 测试服（paper 1.21.4）", Ended: true, Err: "下载失败"}) {
		t.Fatalf("任务列表：%s", raw)
	}
	if strings.Contains(raw, `"log"`) || strings.Contains(raw, `"steps"`) {
		t.Fatalf("列表里不该带日志和步骤：%s", raw)
	}
}

// 各接口的响应里搜不到 Key：CurseForge Key、AI 的 Key、访问密码（明文和哈希）、穿透凭据；
// config.json、tunnels.json、AI 的设置文件、secrets.json 和操作记录里也搜不到明文（操作记录里 Webhook 的令牌也要写成 ***）。
func TestResponsesNeverLeakSecrets(t *testing.T) {
	e := newFullEnv(t)
	e.secrets = append(e.secrets, aiKey)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D"
	var bodies []string
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek","key":"` + aiKey + `"}`}, {"GET", "/api/ai/settings", ""},
		{"PUT", "/api/ai/profiles", `{"id":"{id}","model":"deepseek-v4-pro"}`}, {"PUT", "/api/ai/quota", `{"gamechat":1000}`},
		{"GET", "/api/app", ""}, {"PUT", "/api/config", `{"cfApiKey":"` + cfKey + `","lanPassword":"` + lanPass + `"}`},
		{"GET", "/api/instances", ""}, {"GET", ip + "/properties", ""}, {"GET", ip + "/players", ""},
		{"GET", ip + "/policies", ""}, {"GET", ip + "/backups", ""}, {"GET", "/api/javas", ""},
		{"GET", "/api/cores", ""}, {"GET", "/api/bg", ""}, {"GET", "/api/tunnels", ""},
		{"POST", "/api/tunnels", `{"provider":"custom","name":"自建","credential":"` + frpsToken + `","serverAddr":"1.2.3.4","serverPort":7000,"remotePort":25566,"localPort":25565}`},
		{"PUT", "/api/tunnels/" + e.tunID, `{"provider":"natfrp","name":"樱花","proxyId":"9","credential":"` + sakuraKey + `","localPort":25565}`},
		{"GET", "/api/tunnels", ""}, {"GET", "/api/tunnels/" + e.tunID + "/console", ""}, {"GET", "/api/ops/log", ""},
	} {
		if strings.Contains(c.body, "{id}") {
			c.body = strings.Replace(c.body, "{id}", e.aiSettings(t).Data.Active, 1)
		}
		bodies = append(bodies, c.method+" "+c.path+" → "+e.call(t, c.method, c.path, c.body, 200).Body.String())
	}
	for _, b := range bodies {
		for _, s := range e.secrets {
			if strings.Contains(b, s) {
				t.Errorf("响应里有密钥 %q：%s", s[:6], b)
			}
		}
	}
	files := []string{filepath.Join(app.Base, "config.json"), filepath.Join(app.Base, "tunnels.json"),
		filepath.Join(app.Base, "data", "ai", "settings.json"), filepath.Join(app.Base, "secrets.json")}
	logs, _ := filepath.Glob(filepath.Join(app.Base, "logs", "ops", "*.jsonl"))
	if len(logs) == 0 {
		t.Fatal("没有写操作记录")
	}
	for _, f := range append(files, logs...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range append(e.secrets, hookToken) {
			if strings.Contains(string(b), s) && !(strings.HasSuffix(f, "config.json") && s == hookToken) {
				t.Errorf("%s 里有密钥 %q", filepath.Base(f), s[:6])
			}
		}
	}
}

// 操作记录接口：记下谁做了什么（本机界面 / 本机程序 / 局域网设备），按实例、来源过滤，新的在前；局域网会话也能看。
func TestOpLogAPI(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D"
	e.call(t, "PUT", ip+"/properties", `{"pairs":[{"key":"motd","value":"from ui"}]}`, 200, fromUI)
	e.call(t, "PUT", ip+"/policies", `{"crashRestart":true}`, 200)
	e.call(t, "POST", ip+"/players", `{"action":"whitelist-add","player":"Alex"}`, 200, fromLAN)
	e.call(t, "GET", ip+"/properties", "", 200) // 读操作不记
	e.call(t, "POST", ip+"/stop", "", 400)      // 失败的也记
	type rec struct {
		Op    string          `json:"op"`
		Src   ops.Source      `json:"src"`
		Actor string          `json:"actor"`
		Inst  string          `json:"inst"`
		Args  json.RawMessage `json:"args"`
		OK    bool            `json:"ok"`
		Err   string          `json:"err"`
	}
	query := func(q string, opts ...reqOpt) []rec {
		t.Helper()
		var resp struct {
			Data []rec `json:"data"`
		}
		if err := json.Unmarshal(e.call(t, "GET", "/api/ops/log"+q, "", 200, opts...).Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	all := query("")
	var got []string
	for _, r := range all {
		got = append(got, r.Op+"|"+string(r.Src)+"|"+r.Actor)
	}
	want := []string{
		"instance.stop|api|本机",
		"instance.whitelist.add|lan|192.168.1.23",
		"instance.policies.set|api|本机",
		"instance.props.set|ui|本机",
		"app.config.set|api|本机", // newFullEnv 里设访问密码那一下
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("操作记录：\n%v\n应为：\n%v", got, want)
	}
	if r := all[0]; r.OK || !strings.Contains(r.Err, "服务器未在运行") || r.Inst != "生存服" {
		t.Errorf("失败的停服记录：%+v", r)
	}
	if r := all[1]; string(r.Args) != `{"player":"Alex"}` || r.Inst != "生存服" {
		t.Errorf("白名单记录：%+v", r)
	}
	if r := all[4]; !strings.Contains(string(r.Args), `"lanPassword":"***"`) || !strings.Contains(string(r.Args), `"webhookUrl":"***"`) {
		t.Errorf("设置的记录应脱敏：%s", r.Args)
	}
	if l := query("?src=lan"); len(l) != 1 || l[0].Op != "instance.whitelist.add" {
		t.Errorf("按来源过滤：%+v", l)
	}
	if l := query("?inst=%E7%94%9F%E5%AD%98%E6%9C%8D&limit=2"); len(l) != 2 || l[0].Op != "instance.stop" {
		t.Errorf("按实例过滤并限两条：%+v", l)
	}
	// 局域网会话（用密码登录拿到的 Cookie，不带令牌）也能看
	login := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	cookie := login.Result().Cookies()
	if len(cookie) == 0 {
		t.Fatal("登录没有下发 Cookie")
	}
	if l := query("", fromLAN, noToken, func(r *http.Request) { r.AddCookie(cookie[0]) }); len(l) != len(all) {
		t.Errorf("局域网会话看到 %d 条，应为 %d", len(l), len(all))
	}
}

// 关掉局域网访问后不重启，程序仍监听在 0.0.0.0 上：局域网来的请求即使自己填了 Host: 127.0.0.1、带着登录拿到的会话，
// 也一律拒绝，登录接口也不给猜（独立评审发现）；本机照常。
func TestLANOffRejectsRemoteEvenWithLocalHost(t *testing.T) {
	e := newFullEnv(t)
	login := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	cookie := login.Result().Cookies()
	if len(cookie) == 0 {
		t.Fatal("登录没有下发 Cookie")
	}
	withCookie := func(r *http.Request) { r.AddCookie(cookie[0]) }
	e.call(t, "GET", "/api/app", "", 200, fromLAN, noToken, withCookie)
	e.call(t, "PUT", "/api/config", `{"listenLan":false}`, 200)
	e.call(t, "GET", "/api/app", "", 403, fromLAN, noToken, withCookie)
	e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 403, fromLAN, noToken)
	e.call(t, "GET", "/api/app", "", 200)
}

// 关掉局域网访问再打开（中间不重启）、或者换了访问密码：之前登录的设备要重新登录，旧 Cookie 不再有效；重新登录照常（独立评审发现）。
func TestLANSessionRotates(t *testing.T) {
	e := newFullEnv(t)
	login := func() reqOpt {
		t.Helper()
		c := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken).Result().Cookies()
		if len(c) == 0 {
			t.Fatal("登录没有下发 Cookie")
		}
		return func(r *http.Request) { r.AddCookie(c[0]) }
	}
	old := login()
	e.call(t, "GET", "/api/app", "", 200, fromLAN, noToken, old)
	e.call(t, "PUT", "/api/config", `{"listenLan":false}`, 200)
	e.call(t, "PUT", "/api/config", `{"listenLan":true}`, 200)
	e.call(t, "GET", "/api/app", "", 401, fromLAN, noToken, old)
	cur := login()
	e.call(t, "GET", "/api/app", "", 200, fromLAN, noToken, cur)
	e.call(t, "PUT", "/api/config", `{"lanPassword":"another-pass-123"}`, 200)
	e.call(t, "GET", "/api/app", "", 401, fromLAN, noToken, cur)
	e.call(t, "GET", "/api/app", "", 200) // 本机用令牌，不受影响
}

// unsupportedOnLinux Linux 上压根做不了的「仅本机」操作（选文件夹、打开文件夹），从别的设备调时的说法同本机调时
// （catalog 的 unsupportedOnLinuxMsg）；别的系统原样。
func unsupportedOnLinux(win, feature string) string {
	if runtime.GOOS == "linux" {
		return "Linux 无界面服务端模式不支持「" + feature + "」"
	}
	return win
}

// localOnlyWant 「仅本机」的提示，两个平台的完整文字都写死在调用处（不调 ops.LocalOnlyMsg 算期望：平台分派写反了也查得出来）。
func localOnlyWant(windows, linux string) string {
	if runtime.GOOS == "linux" {
		return linux
	}
	return windows
}
