// Package web 提供本地 HTTP API 与内嵌 GUI 静态资源。
// 安全措施：仅绑定 127.0.0.1、Host 头校验、API 需随机 Token（防跨站请求）。
// 接口只做 HTTP 适配：解析请求 → ops.Do（操作层判断权限、校验参数、写操作记录）→ 写回响应；
// 具体的处理逻辑在 internal/ops/catalog。SSE 控制台流、整合包上传、壁纸和登录不走操作层（或只部分走）。
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net"
	"net/http"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/errhint"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

//go:embed ui
var uiFS embed.FS

type Server struct {
	mgr  *inst.Manager
	tun  *tunnel.Manager
	ops  *ops.Registry
	asst *assistant.Service
	mcp  *mcp.Service // MCP 接口；nil 时没有 /mcp 和 /api/mcp*
}

// Option New 的可选项。
type Option func(*Server)

// WithMCP 接上 MCP 接口（设计文档 §15）：/mcp 和 /api/mcp*，见 mcp.go。
func WithMCP(m *mcp.Service) Option { return func(s *Server) { s.mcp = m } }

// New 建好路由。reg 是操作层的注册表，asst 是应用内助手，都在 main 里建好：两者共用同一个注册表（提案存在里面）。
func New(mgr *inst.Manager, tun *tunnel.Manager, reg *ops.Registry, asst *assistant.Service, opts ...Option) http.Handler {
	s := &Server{mgr: mgr, tun: tun, ops: reg, asst: asst}
	for _, o := range opts {
		o(s)
	}
	mux := http.NewServeMux()

	sub, _ := fs.Sub(uiFS, "ui")
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("GET /", noCache(fileServer))
	// 内嵌字体约 1.9 MB：带 ETag 可缓存，局域网手机再次打开只需一次 304
	mux.Handle("GET /fonts/", revalidate(sub, fileServer))
	mux.HandleFunc("GET /bg/{name}", s.handleBGImage) // 用户壁纸（程序旁 bg/ 目录），免 token 供 CSS url() 引用

	mux.HandleFunc("GET /api/app", s.handleApp)
	mux.HandleFunc("GET /api/bg", s.handleBGList)
	mux.HandleFunc("POST /api/pickdir", s.handlePickDir)
	mux.HandleFunc("POST /api/openpath", s.handleOpenPath)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/shutdown", s.handleShutdown)
	mux.HandleFunc("PUT /api/config", s.handleSetConfig)
	mux.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("POST /api/update/apply", s.handleUpdateApply)
	mux.HandleFunc("GET /api/instances/{name}/resources/search", s.handleResourceSearch)
	mux.HandleFunc("POST /api/instances/{name}/resources/install", s.handleResourceInstall)
	mux.HandleFunc("GET /api/cores", s.handleCores)
	mux.HandleFunc("GET /api/mcversions", s.handleMCVersions)
	mux.HandleFunc("GET /api/builds", s.handleBuilds)
	mux.HandleFunc("GET /api/javas", s.handleJavas)
	mux.HandleFunc("POST /api/javas/scan", s.handleJavaScan)
	mux.HandleFunc("POST /api/javas/add", s.handleJavaAdd)
	mux.HandleFunc("POST /api/javas/remove", s.handleJavaRemove)
	mux.HandleFunc("GET /api/creating-leftovers", s.handleCreatingLeftovers)
	mux.HandleFunc("POST /api/creating-leftovers/discard", s.handleCreatingDiscard)

	mux.HandleFunc("GET /api/instances", s.handleListInstances)
	mux.HandleFunc("POST /api/instances", s.handleCreateInstance)
	mux.HandleFunc("POST /api/import/modpack", s.handleImportModpack)
	mux.HandleFunc("POST /api/import/pending/{taskId}", s.handleImportPending)
	mux.HandleFunc("GET /api/instances/{name}/import-pending", s.handleGetInstPending)
	mux.HandleFunc("POST /api/instances/{name}/import-pending", s.handleResolveInstPending)
	mux.HandleFunc("POST /api/adopt/scan", s.handleAdoptScan)
	mux.HandleFunc("POST /api/adopt", s.handleAdopt)
	mux.HandleFunc("GET /api/tasks", s.handleListTasks)
	mux.HandleFunc("GET /api/tasks/{id}", s.handleTask)
	mux.HandleFunc("POST /api/tasks/{id}/cancel", s.handleCancelTask)

	mux.HandleFunc("GET /api/instances/{name}/backups", s.handleListBackups)
	mux.HandleFunc("POST /api/instances/{name}/backups", s.handleCreateBackup)
	mux.HandleFunc("POST /api/instances/{name}/backups/restore", s.handleRestoreBackup)
	mux.HandleFunc("DELETE /api/instances/{name}/backups", s.handleDeleteBackup)
	mux.HandleFunc("GET /api/instances/{name}/players", s.handleGetPlayers)
	mux.HandleFunc("POST /api/instances/{name}/players", s.handlePlayerAction)
	mux.HandleFunc("GET /api/instances/{name}/policies", s.handleGetPolicies)
	mux.HandleFunc("PUT /api/instances/{name}/policies", s.handleSetPolicies)

	mux.HandleFunc("GET /api/tunnels", s.handleListTunnels)
	mux.HandleFunc("POST /api/tunnels", s.handleAddTunnel)
	mux.HandleFunc("PUT /api/tunnels/{id}", s.handleUpdateTunnel)
	mux.HandleFunc("DELETE /api/tunnels/{id}", s.handleDeleteTunnel)
	mux.HandleFunc("POST /api/tunnels/{id}/start", s.handleTunnelStart)
	mux.HandleFunc("POST /api/tunnels/{id}/stop", s.handleTunnelStop)
	mux.HandleFunc("GET /api/tunnels/{id}/console", s.handleTunnelConsole)

	s.musicRoutes(mux)     // 音乐共享（第五阶段），见 music.go
	s.voiceRoutes(mux)     // 开启远程语音（#48），见 voice.go
	s.gameChatRoutes(mux)  // 游戏内 AI（第四阶段），见 gamechat.go
	s.companionRoutes(mux) // AI 伙伴（第七阶段），见 companion.go
	s.transferRoutes(mux)  // 实例交接包（.mdpack），见 transfer.go
	s.modcartRoutes(mux)   // 自选模组 + 购物车，见 modcart.go
	s.worldRoutes(mux)     // 地图导入，见 worldimport.go
	s.toolboxRoutes(mux)   // 工具箱，见 toolbox.go
	s.accountRoutes(mux)   // 穿透平台账户（OpenFrp、樱花穿透），见 accounts.go

	mux.HandleFunc("POST /api/instances/{name}/start", s.handleInstStart)
	mux.HandleFunc("DELETE /api/instances/{name}/start-error", s.instOp("instance.starterr.clear"))
	mux.HandleFunc("DELETE /api/instances/{name}/mcdr-notice", s.instOp("instance.mcdrnotice.dismiss"))
	mux.HandleFunc("POST /api/instances/{name}/stop", s.instOp("instance.stop"))
	mux.HandleFunc("POST /api/instances/{name}/kill", s.instOp("instance.kill"))
	mux.HandleFunc("POST /api/instances/{name}/opendir", s.handleOpenDir)
	mux.HandleFunc("POST /api/instances/{name}/command", s.handleCommand)
	mux.HandleFunc("DELETE /api/instances/{name}", s.handleDelete)
	mux.HandleFunc("GET /api/instances/{name}/console", s.handleConsole)
	mux.HandleFunc("GET /api/instances/{name}/properties", s.handleGetProps)
	mux.HandleFunc("PUT /api/instances/{name}/properties", s.handleSetProps)
	mux.HandleFunc("PUT /api/instances/{name}/settings", s.handleSetSettings)
	mux.HandleFunc("POST /api/instances/{name}/settings/preview", s.handlePreviewSettings)

	mux.HandleFunc("GET /api/ops/log", s.handleOpLog)

	mux.HandleFunc("GET /api/ai/settings", s.handleAISettings)
	mux.HandleFunc("PUT /api/ai/provider", s.handleAIProvider)
	mux.HandleFunc("POST /api/ai/models", s.handleAIModels)
	mux.HandleFunc("POST /api/ai/test", s.handleAITest)
	mux.HandleFunc("PUT /api/ai/quota", s.handleAIQuota)
	mux.HandleFunc("PUT /api/ai/prices", s.handleAIPrices)
	mux.HandleFunc("POST /api/ai/prices/refresh", s.handleAIPricesRefresh)

	// 第三阶段：应用内 AI 助手、提案的确认接口、排错和修复用的实例接口（见 assistant.go）
	s.assistantRoutes(mux)
	s.troubleshootRoutes(mux)
	s.mcpRoutes(mux) // MCP 接口，见 mcp.go

	// v3.3.0 阶段 3 到 6 并行开发：每个阶段的新路由登记在自己的文件里（routes_stage3.go … routes_stage6.go），
	// 不往上面这张表里加（docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节）
	s.stage3Routes(mux)
	s.stage4Routes(mux)
	s.stage5Routes(mux)
	s.stage6Routes(mux)
	s.filesRoutes(mux) // 详情页「文件」（文件管理，2026-12-16）

	return guardUploads(secure(mux))
}

// secure 校验 Host、API Token 或局域网会话 Cookie。两样都只管「能不能进来」；进来以后算不算本机，见 callerOf。
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := app.GetConfig()
		session := syncSession(cfg)
		lan := cfg.ListenLAN && cfg.AccessPasswordHash != ""
		if !lan {
			host := r.Host
			if h, _, err := splitHostPort(host); err == nil {
				host = h
			}
			// 还要看连接真的来自本机：关掉局域网访问后不重启，程序仍监听在 0.0.0.0 上，只看 Host 头的话，
			// 局域网里自己填 Host: 127.0.0.1 的客户端（curl）照样能带着旧会话调接口、对 /api/login 猜密码（独立评审发现）
			if (host != "127.0.0.1" && host != "localhost" && host != "[::1]" && host != "::1") || !isLoopbackReq(r) {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/login" {
			if !hasToken(r) && !validSession(r, session) {
				writeErr(w, http.StatusUnauthorized, fmt.Errorf("需要登录"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// splitHostPort 拆分 Host 头，正确处理裸 IPv6（如 ::1 / [::1]，有无端口皆可），
// 避免自写 LastIndex(":") 把 IPv6 环回地址切错导致 secure() 误判 403。
func splitHostPort(hp string) (string, string, error) {
	if h, p, err := net.SplitHostPort(hp); err == nil {
		return h, p, nil
	}
	return strings.Trim(hp, "[]"), "", nil // 无端口：裸主机名或裸 IPv6，去方括号
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// staticTypes 内嵌网页文件按扩展名下发的类型，一律显式登记，不靠 Go 的内置表：内置表里没有 .woff2，
// 而且 Windows 上 Go 会拿注册表里的值盖掉内置的，结果因机器而异。脚本按模块加载（<script type="module">、import）时，
// 类型不是 JavaScript 的浏览器直接拒绝执行，样式表的类型不对也不会生效，所以这两样尤其不能交给系统决定。
var staticTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".woff2": "font/woff2",
}

func init() {
	for ext, typ := range staticTypes {
		_ = mime.AddExtensionType(ext, typ)
	}
}

// revalidate 给体积较大的内嵌静态文件（字体）加强 ETag（内容的 SHA-256）与 Cache-Control: no-cache：
// 浏览器可以缓存，但每次使用前先带 If-None-Match 询问，内容没变就回 304，不重新下载；
// 换了版本 ETag 随内容变化，不会用到旧字体。304 由 http.FileServer 按已设置的 ETag 头自动处理。
func revalidate(fsys fs.FS, next http.Handler) http.Handler {
	etags := map[string]string{}
	_ = fs.WalkDir(fsys, "fonts", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := fs.ReadFile(fsys, p); err == nil {
			sum := sha256.Sum256(b)
			etags["/"+p] = `"` + hex.EncodeToString(sum[:16]) + `"`
		}
		return nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tag, ok := etags[r.URL.Path]; ok {
			w.Header().Set("ETag", tag)
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": v})
}

// writeErr 报错：error 是完整原文。报错链上有错误另给了一句给人看的话（Hint()，例如 AI 服务商的「Key 不对或已失效」）时，
// 放进 hint：原文带着状态码和服务商的英文原话，界面的报错正文整句接不上，就接这一句（app.js 的 errSummary），原文照旧进「详情」。
// 报错链上有错误另带了几项（ErrorFields()，比如穿透平台账户「平台上已经有了」的 alreadyOnPlatform）时一并合进来，
// 界面靠它们分辨该怎么说；ok、error、hint 三项不被它盖掉。没有这几项的错误，响应和以前一字不差。
func writeErr(w http.ResponseWriter, code int, err error) {
	body := map[string]any{}
	var f interface{ ErrorFields() map[string]any }
	if errors.As(err, &f) {
		maps.Copy(body, f.ErrorFields())
	}
	body["ok"], body["error"] = false, err.Error()
	delete(body, "hint")
	if hint := errhint.FromError(err); hint != "" {
		body["hint"] = hint
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// JSON 请求体最多多大（字节）。以前不限，字段的长度要等整个请求体解析完才查，登录过的人发一个巨大的 JSON
// 就能让程序在拒绝之前先吃掉一大块内存（2026-11-14 Codex 复审第 3 条）。上传文件的几个接口另有各自的上限，不走这里。
// 做成变量是为了测试能调小。
var (
	// maxJSONBody 走 bodyArgs 的接口。里面最大的是改配置文件（instance.config.write）：全文最多 50 万字，
	// 再加 20 处查找替换各 2 万字，中文按三个字节、再留出转义的余量。
	maxJSONBody int64 = 8 << 20
	// maxSmallBody 走 readJSON 和助手接口的 body：都是几个短字段，最长的是助手的一条消息（最多两万字）。
	maxSmallBody int64 = 1 << 20
)

// limitedBody 给请求体套上字节上限。读超了返回 *http.MaxBytesError，用 bodyErr 换成 413。
func limitedBody(r *http.Request, max int64) io.Reader {
	return http.MaxBytesReader(nil, r.Body, max)
}

// bodyErr 请求体超过上限时换成 413 和一句人话；别的错误原样返回。
func bodyErr(err error) error {
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return ops.Errorf(http.StatusRequestEntityTooLarge, "请求的内容太大了（超过 %s），没有处理", fmtBodyLimit(big.Limit))
	}
	return err
}

// bodyTooLarge 这个错是不是请求体超了上限。
func bodyTooLarge(err error) bool {
	var big *http.MaxBytesError
	return errors.As(err, &big)
}

func fmtBodyLimit(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// readJSON 超过上限时原样返回 *http.MaxBytesError：登录接口自己还套着一层更小的上限，要靠它认出 413。
func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return decodeJSON(limitedBody(r, maxSmallBody), v)
}

// decodeJSON 先把限额内的整个请求读完、确认只有一个合法值，再交给调用方。
// 只 Decode 一次会接受「对象 + 垃圾／第二个值」，也不会检查尾部是否超过字节上限。
// 先验证再解码还避免旧调用方在报错后意外使用已经填入一半的字段。
func decodeJSON(r io.Reader, v any) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return io.EOF
	}
	if !json.Valid(b) {
		return errors.New("请求体不是合法的单个 JSON 值")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}

// ---------- 接到操作层 ----------

// callerOf 网页请求的调用方：连接来自本机、并且带着这次启动的令牌，才算本机（浏览器和 WebView2 里的界面发请求时带
// Sec-Fetch-Site: same-origin，记作 ui；其余本机程序记作 api）；别的一律算局域网，记下它的地址。
//
// 只看连接来自本机不够：frpc 这类转发程序也在本机，经它进来的请求地址都是 127.0.0.1。局域网登录的人建一条把公网端口
// 转到 MineDeck 网页端口的隧道，再带着局域网 Cookie 从隧道进来，「仅本机」的操作就全放行了（2026-11-14 复审 PR #13 时发现）。
// 令牌只交给本机的窗口（启动地址里的 ?token=），局域网登录拿不到它，所以只带 Cookie 的本机请求按局域网算。
func callerOf(r *http.Request) ops.Caller {
	if isLoopbackReq(r) && hasToken(r) {
		src := ops.SrcAPI
		if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
			src = ops.SrcUI
		}
		return ops.Caller{Source: src, Actor: "本机", Local: true}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return ops.Caller{Source: ops.SrcLAN, Actor: host}
}

// do 解析请求 → ops.Do → 写回响应。先判权限，再调 parse 取参数（取不到按它带的状态码报，默认 400），最后执行。
// 成功时响应仍是 {"ok":true,"data":…}（extra 可按需补顶层字段，只在鉴权与执行成功后才调）；失败时状态码取自操作层的错误。
func (s *Server) do(w http.ResponseWriter, r *http.Request, name string, parse func() (ops.Args, error), extra ...func(map[string]any)) {
	c := callerOf(r)
	if err := s.ops.Check(c, name); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	var a ops.Args
	if parse != nil {
		var err error
		if a, err = parse(); err != nil {
			writeErr(w, ops.CodeOf(err), err)
			return
		}
	}
	res, err := s.ops.Do(r.Context(), c, name, a)
	if err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	if len(extra) == 0 {
		writeJSON(w, res)
		return
	}
	body := map[string]any{"ok": true, "data": res}
	for _, fn := range extra {
		fn(body)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(body)
}

// args 固定的参数。
func args(m map[string]any) func() (ops.Args, error) {
	return func() (ops.Args, error) { return ops.ArgsOf(m), nil }
}

// instArg 只有实例名（路径里的 {name}）的参数。
func instArg(r *http.Request) func() (ops.Args, error) {
	return args(map[string]any{"inst": r.PathValue("name")})
}

// bodyArgs 请求体（JSON 对象）加上路径参数 kv（名, 值, 名, 值…）。请求体解析失败按 400 报，和原来的 readJSON 一样。
func bodyArgs(r *http.Request, kv ...string) func() (ops.Args, error) {
	return func() (ops.Args, error) {
		defer r.Body.Close()
		var m map[string]any
		if err := decodeJSON(limitedBody(r, maxJSONBody), &m); err != nil {
			return nil, bodyErr(err)
		}
		if m == nil {
			m = map[string]any{}
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return ops.ArgsOf(m), nil
	}
}
