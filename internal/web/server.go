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
	"html"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/msg"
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
	if app.RuntimeLocalPort > 0 {
		app.SetLocalAdminPort(app.RuntimeLocalPort)
	}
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
	// 旧地址 /next/…：界面原来放在 ui/next/ 下，地址带着这一层；2026-12-24 文件挪到了 ui 根下，这一层留作同一套文件的另一个入口。
	// 不做成跳转：minedeck url 打出来的地址仍是 …/next/#token=…（那一行的格式是和 Windows 版云服务器约好的，
	// 见 internal/cloudssh/localurl.go），登录框开着时把它贴进同一个标签页，要只变 # 后面、不重新载入页面
	// （ui/js/core/api.js 的 hashchange），页面就得也在 /next/ 下；老书签、更新以前就开着的页面也还在这个地址上取脚本。
	mux.Handle("GET /next/", http.StripPrefix("/next", noCache(fileServer)))
	mux.Handle("GET /next/fonts/", http.StripPrefix("/next", revalidate(sub, fileServer)))
	// 不带末尾斜杠的 /next：照文件服务对文件夹的做法 301 到 next/、带着查询串（next 还是文件夹的时候就是这样回的）
	mux.Handle("GET /next", noCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := "next/"
		if q := r.URL.RawQuery; q != "" {
			target += "?" + q
		}
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusMovedPermanently)
	})))
	mux.HandleFunc("GET /bg/{name}", s.handleBGImage) // 用户壁纸（程序旁 bg/ 目录），免 token 供 CSS url() 引用

	mux.HandleFunc("GET /api/app", s.handleApp)
	mux.HandleFunc("GET /api/bg", s.handleBGList)
	mux.HandleFunc("POST /api/pickdir", s.handlePickDir)
	mux.HandleFunc("POST /api/openpath", s.handleOpenPath)
	mux.HandleFunc("GET /api/auth/probe", s.handleAuthProbe)
	mux.HandleFunc("GET /api/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/sessions", s.handleAuthSessions)
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.handleAuthSessionRevoke)
	mux.HandleFunc("GET /api/auth/audit", s.handleAuthAudit)
	mux.HandleFunc("POST /api/auth/audit/seen", s.handleAuthAuditSeen)
	mux.HandleFunc("POST /_local/passwd", s.handleLocalPasswd)
	mux.HandleFunc("POST /_local/auth-unban", s.handleLocalAuthUnban)
	mux.HandleFunc("POST /_local/token-reset", s.handleLocalTokenReset)
	mux.HandleFunc("POST /_local/config", s.handleLocalConfigUpdate)
	mux.HandleFunc("POST /_local/tls-regen", s.handleLocalTLSRegen)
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
	mux.HandleFunc("PUT /api/ai/profiles", s.handleAIProfileSave)
	mux.HandleFunc("POST /api/ai/profiles/{id}/use", s.handleAIProfileUse)
	mux.HandleFunc("DELETE /api/ai/profiles/{id}", s.handleAIProfileRemove)
	mux.HandleFunc("POST /api/ai/models", s.handleAIModels)
	mux.HandleFunc("POST /api/ai/test", s.handleAITest)
	mux.HandleFunc("PUT /api/ai/quota", s.handleAIQuota)
	mux.HandleFunc("PUT /api/ai/prices", s.handleAIPrices)
	mux.HandleFunc("POST /api/ai/prices/refresh", s.handleAIPricesRefresh)

	// 第三阶段：应用内 AI 助手、提案的确认接口、排错和修复用的实例接口（见 assistant.go）
	s.assistantRoutes(mux)
	s.troubleshootRoutes(mux)
	s.mcpRoutes(mux) // MCP 接口，见 mcp.go

	// v3.3.0 阶段 3 到 6 并行开发：每个阶段的新路由登记在自己的文件里（routes_create_import.go、routes_inst_detail.go、routes_settings.go、routes_assistant_toolbox.go），
	// 不往上面这张表里加（docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节）
	s.stage3Routes(mux)
	s.stage4Routes(mux)
	s.stage5Routes(mux)
	s.stage6Routes(mux)
	s.filesRoutes(mux) // 详情页「文件」（文件管理，2026-12-16）
	s.cloudRoutes(mux) // 「云服务器」列表（2026-12-15 草图，见 cloud.go）
	s.newsRoutes(mux)  // 资讯，见 news.go

	return guardUploads(guardRequestBody(secure(s, readSmallBody(mux))))
}

var nonUploadBodyReadTimeout = 30 * time.Second

type bodyEOFTracker struct {
	io.ReadCloser
	eof atomic.Bool
}

func (b *bodyEOFTracker) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.eof.Store(true)
	}
	return n, err
}

// guardRequestBody 为非上传的带请求体请求（JSON/表单 POST 等）设置读取超时，并在未读到 EOF 就提前拒绝时立刻终止读流；
// 无请求体的 GET 与 SSE 长连接完全不设置任何读期限。
func guardRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uploadOf(r) != nil || (r.ContentLength == 0 && len(r.TransferEncoding) == 0) || r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		ctrl := http.NewResponseController(w)
		_ = ctrl.SetReadDeadline(time.Now().Add(nonUploadBodyReadTimeout))
		tr := &bodyEOFTracker{ReadCloser: r.Body}
		r.Body = tr
		defer func() {
			if tr.eof.Load() {
				_ = ctrl.SetReadDeadline(time.Time{})
			} else {
				_ = ctrl.SetReadDeadline(time.Now())
			}
		}()
		next.ServeHTTP(w, r)
	})
}

const smallBody = 64 << 10

// readSmallBody 先把小的请求体整个读进内存，再交给处理函数。放在 secure 之后：没通过检查的请求不在这里等。
//
// 有的处理函数不看请求体（界面的 POST 都带一个 {}）。回答超过 net/http 的缓冲时，它会自己收掉剩下的请求体，
// 接着在后台盯着这条连接；guardRequestBody 不知道已经收完，把读期限设成现在，后台那次读就报超时，net/http 当作客户端断开，
// 取消的是整条连接的 Context。浏览器会重复使用连接，之后的请求一上来就是已取消，事件流一开就断。
func readSmallBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uploadOf(r) == nil && r.ContentLength > 0 && r.ContentLength <= smallBody {
			b, err := io.ReadAll(r.Body)
			var rest io.Reader = bytes.NewReader(b)
			if err != nil { // 没读全（太慢、断开）：让处理函数在读的时候照旧碰到这个错
				rest = io.MultiReader(rest, errReader{err})
			}
			r.Body = struct {
				io.Reader
				io.Closer
			}{rest, r.Body}
		}
		next.ServeHTTP(w, r)
	})
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func effectiveSecureMode(cfg app.Config, r *http.Request) string {
	if cfg.AccessPasswordHash == "" {
		return app.ListenModeLocal
	}
	m := cfg.EffectiveListenMode()
	if m == app.ListenModePublic {
		hasTLS := r.TLS != nil || cfg.HasTLS() || app.RuntimeTLS
		hasProxy := len(cfg.TrustedProxies) > 0 && hasNonEmptyStrings(cfg.AllowedHosts)
		if !hasTLS && !hasProxy {
			return app.ListenModeLAN
		}
	}
	return m
}

func hasNonEmptyStrings(list []string) bool {
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

func isNonIdempotentMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

func isRemoteAdminPlatformAllowed() bool {
	return app.IsLinuxHeadless()
}

func setSecurityResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func writeForbiddenHost(w http.ResponseWriter, r *http.Request, host, mode string) {
	trimmedHost := strings.TrimSpace(host)
	isStructured := strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/")
	if app.IsLinuxHeadless() {
		if mode == app.ListenModePublic {
			if isStructured {
				writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.unknownHost", msg.Args{"host": host, "trimmedHost": trimmedHost}, "当前访问的主机名 %q 未在允许列表中，请在服务器上执行 minedeck config --add-allowed-host %s 登记该名称后重试", host, trimmedHost))
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			escHost := html.EscapeString(host)
			escArg := html.EscapeString(trimmedHost)
			_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>无法访问 - 主机名未登记</title><style>body{font-family:system-ui,-apple-system,sans-serif;max-width:600px;margin:64px auto;padding:0 20px;line-height:1.7;color:#1f2937}code{background:#f3f4f6;padding:2px 6px;border-radius:4px}</style></head><body><h2>当前访问的主机名未在允许列表中</h2><p>你正在通过主机名 <code>%s</code> 访问 MineDeck，该名称当前未被允许。</p><p>请在服务器上通过以下命令将该名称追加到允许列表后重试：</p><p><code>minedeck config --add-allowed-host %s</code></p></body></html>`, escHost, escArg)
			return
		}
		if isStructured {
			writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.lanHost", msg.Args{"host": host, "trimmedHost": trimmedHost}, "当前访问的主机名 %q 未在允许列表中，可直接改用局域网 IP 打开，或在服务器上执行 minedeck config --add-allowed-host %s 登记该名称", host, trimmedHost))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		escHost := html.EscapeString(host)
		escArg := html.EscapeString(trimmedHost)
		_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>无法访问 - 主机名未登记</title><style>body{font-family:system-ui,-apple-system,sans-serif;max-width:600px;margin:64px auto;padding:0 20px;line-height:1.7;color:#1f2937}code{background:#f3f4f6;padding:2px 6px;border-radius:4px}</style></head><body><h2>当前访问的主机名未在允许列表中</h2><p>你正在通过主机名 <code>%s</code> 访问 MineDeck，该名称当前未被允许。</p><p>可以直接改用服务器的局域网 IP 打开，或在服务器上通过以下命令将该名称追加到允许列表后重试：</p><p><code>minedeck config --add-allowed-host %s</code></p></body></html>`, escHost, escArg)
		return
	}
	if isStructured {
		writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.blockedHost", msg.Args{"host": host}, "当前访问的主机名 %q 不在允许列表中，请直接改用这台电脑的 IP 地址打开", host))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	escHost := html.EscapeString(host)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>无法访问 - 主机名未登记</title><style>body{font-family:system-ui,-apple-system,sans-serif;max-width:600px;margin:64px auto;padding:0 20px;line-height:1.7;color:#1f2937}code{background:#f3f4f6;padding:2px 6px;border-radius:4px}</style></head><body><h2>当前访问的主机名未在允许列表中</h2><p>你正在通过主机名 <code>%s</code> 访问 MineDeck，当前未将该名称列入允许访问范围。</p><p>请改用这台电脑的 IP 地址重新打开 MineDeck。</p></body></html>`, escHost)
}

// secure 统一入口安全网关：代理头/真实 IP 解析、三档监听范围与私网门禁、Host/allowedHosts、
// /mcp 防反代穿透、严格单源 Cookie 与 amh_local_media、Origin/Sec-Fetch-Site/X-CSRF-Token 防跨站。
func secure(s *Server, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityResponseHeaders(w)
		cfg := app.GetConfig()
		sessions.SyncConfig(cfg)

		mode := effectiveSecureMode(cfg, r)
		onLocalSock := mcp.IsLocalSocketContext(r.Context())
		onLocalPort := IsLocalPort(r)

		info, status, err := ResolveClientIP(r, cfg, mode, onLocalPort, onLocalSock)

		// /mcp 在任何代理/非直连回环下直接回 403，禁止经由反代穿透
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			if err != nil || !info.DirectLocal || info.Proxied || info.OnProxyMain {
				if s != nil && s.mcp != nil {
					r = r.WithContext(mcp.WithProxyBlocked(r.Context()))
					s.mcp.ServeHTTP(w, r)
					return
				}
				writeRequestErr(w, r, http.StatusForbidden, fmt.Errorf("外部 AI（MCP）接口禁止经代理访问"))
				return
			}
		}
		if err != nil {
			writeRequestErr(w, r, status, err)
			return
		}

		// 三档监听模式与无 HTTPS 私网白名单检查
		if cfg.AccessPasswordHash == "" {
			if !info.DirectLocal {
				writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.noPassword", nil, "未设置访问密码前仅允许本机访问"))
				return
			}
		} else {
			switch mode {
			case app.ListenModeLocal:
				if !info.DirectLocal {
					if !info.FromTrustedProxy || len(cfg.TrustedProxies) == 0 {
						writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.localOnly", nil, "当前仅允许本机访问"))
						return
					}
					if !info.IsHTTPS && !IsAllowedLANClient(info.ClientIP) {
						writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.tlsRequired", nil, "未启用 HTTPS 时仅允许局域网或私有网络访问"))
						return
					}
				}
			case app.ListenModeLAN:
				if app.IsLinuxHeadless() && !info.DirectLocal && !IsAllowedLANClient(info.ClientIP) {
					writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.lanOnly", nil, "局域网模式仅允许局域网与私有网络设备访问"))
					return
				}
			case app.ListenModePublic:
				if !info.DirectLocal && !info.IsHTTPS {
					writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.publicTls", nil, "公网模式强制要求使用 HTTPS 连接"))
					return
				}
			}
		}

		// Host / X-Forwarded-Host 校验
		if !isAllowedHostValue(r.Host, cfg, mode, info.DirectLocal, info.IsHTTPS) {
			writeForbiddenHost(w, r, r.Host, mode)
			return
		}
		if info.Proxied && info.ForwardedHost != "" {
			if !isAllowedHostValue(info.ForwardedHost, cfg, mode, false, info.IsHTTPS) {
				writeForbiddenHost(w, r, info.ForwardedHost, mode)
				return
			}
		}

		// _local 管理路由严格只接受 local.sock + 有效 X-Token
		if strings.HasPrefix(r.URL.Path, "/_local/") {
			if !onLocalSock || !hasToken(r) {
				writeRequestErr(w, r, http.StatusForbidden, fmt.Errorf("forbidden"))
				return
			}
			info.TokenAuth = true
			next.ServeHTTP(w, r.WithContext(withReqAuthInfo(r.Context(), info)))
			return
		}

		// 鉴权判定：直连本机 X-Token / 本机只读媒体流 Cookie / 远程多设备会话 Cookie（严格单源读取）
		if info.DirectLocal && hasToken(r) {
			info.TokenAuth = true
			issueLocalMediaCookieIfNeeded(w, r, info.IsHTTPS)
		} else if isLocalMediaStream(r, info.DirectLocal) {
			info.LocalMedia = true
		} else if remoteAccessEnabled(cfg) {
			if rawTok := readSessionCookie(r, info, cfg); rawTok != "" {
				ipStr := info.ClientIP.Unmap().String()
				if !info.ClientIP.IsValid() {
					ipStr = r.RemoteAddr
				}
				if rec, ok := sessions.Authenticate(rawTok, ipStr); ok {
					info.Session = rec
				}
			}
		}

		r = r.WithContext(withReqAuthInfo(r.Context(), info))

		isAPI := strings.HasPrefix(r.URL.Path, "/api/")
		isBG := strings.HasPrefix(r.URL.Path, "/bg/")
		nonIdemp := isNonIdempotentMethod(r.Method)

		// 跨站 Sec-Fetch-Site 检查：API、壁纸下载及所有非幂等请求禁止 cross-site 与 same-site
		if isAPI || isBG || nonIdemp || isMediaOrDownloadRoute(r) {
			sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
			if sfs != "" && sfs != "same-origin" && sfs != "none" {
				writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.crossSite", nil, "拒绝跨站请求"))
				return
			}
		}

		// 所有非幂等请求（含 /api/login）强校验 Origin / Referer 全等同源
		if nonIdemp && r.URL.Path != "/mcp" {
			if err := CheckSameOriginNonIdempotent(r, info); err != nil {
				writeRequestErr(w, r, http.StatusForbidden, err)
				return
			}
		}

		// 未登录禁止访问私人壁纸 GET /bg/{name}
		if isBG {
			if !info.TokenAuth && !info.LocalMedia && info.Session == nil {
				writeRequestErr(w, r, http.StatusUnauthorized, msg.Errorf("request.server.needLogin", nil, "需要登录"))
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		if isAPI && r.URL.Path != "/api/login" && r.URL.Path != "/api/auth/probe" {
			if !info.TokenAuth && !info.LocalMedia && info.Session == nil {
				writeRequestErr(w, r, http.StatusUnauthorized, msg.Errorf("request.server.sessionExpired", nil, "需要登录"))
				return
			}
			// 凭 Cookie 会话调用任何非幂等接口（含 multipart 与无体 POST）必须携带匹配的 X-CSRF-Token
			if nonIdemp && !info.TokenAuth {
				if info.Session == nil {
					writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.invalidToken", nil, "缺少有效访问授权"))
					return
				}
				gotCSRF := r.Header.Get("X-CSRF-Token")
				if gotCSRF == "" || len(gotCSRF) != len(info.Session.CSRFToken) ||
					!constantTimeEqual(gotCSRF, info.Session.CSRFToken) {
					writeRequestErr(w, r, http.StatusForbidden, msg.Errorf("request.server.csrf", nil, "安全校验未通过，请刷新页面后重试"))
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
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
// 放进 hint：原文带着状态码和服务商的英文原话，界面的报错正文整句接不上，就接这一句（ui/js/kit/toast.js 的 errSummary），原文照旧进「详情」。
// 报错链上有错误另带了几项（ErrorFields()，比如穿透平台账户「平台上已经有了」的 alreadyOnPlatform）时一并合进来，
// safeSummary 对应前端优先采用的 hint 或原文。保留字段不允许附加字段覆盖。
func writeErr(w http.ResponseWriter, code int, err error) {
	writeError(w, code, err, true)
}

// 主机名与请求来源检查也覆盖 MCP，沿用原来的错误响应。
func writeRequestErr(w http.ResponseWriter, r *http.Request, code int, err error) {
	writeError(w, code, err, r.URL.Path != "/mcp" && !strings.HasPrefix(r.URL.Path, "/mcp/") && !strings.HasPrefix(r.URL.Path, "/_local/"))
}

func writeError(w http.ResponseWriter, code int, err error, messages bool) {
	body := map[string]any{}
	var f interface{ ErrorFields() map[string]any }
	if errors.As(err, &f) {
		maps.Copy(body, f.ErrorFields())
	}
	summary := err.Error()
	body["ok"], body["error"] = false, summary
	delete(body, "hint")
	delete(body, "errorMsg")
	delete(body, "hintMsg")
	if messages {
		if m := msg.FromError(err); m != nil {
			body["errorMsg"] = m
			if m.Text != "" {
				summary = m.Text
				body["error"] = summary
			}
		}
	}
	if hint := errhint.FromError(err); hint != "" {
		body["hint"] = hint
		if messages {
			if m := msg.Hint(err, hint); m != nil {
				body["hintMsg"] = m
				hint = m.Text
				body["hint"] = hint
			}
		}
		summary = hint
	}
	body["safeSummary"] = hintcheck.SafeSummary(summary)
	if code == http.StatusUnauthorized && app.IsLinuxHeadless() {
		// 还没登录时界面拿不到 /api/app，不知道对面是不是 Linux 无界面版：401 带上这一项，登录框才能说「在服务器终端执行
		// minedeck passwd」，而不是「去主机的设置页」（作者 12-18 定）。只在 Linux 上带。
		body["headless"] = true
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
		return ops.Wrap(http.StatusRequestEntityTooLarge, msg.Errorf("request.server.tooLarge", msg.Args{"maxSize": msg.Bytes{Bytes: big.Limit}}, "请求的内容太大了（超过 %s），没有处理", fmtBodyLimit(big.Limit)))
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

func checkJSONContentType(r *http.Request, allowEmpty bool) error {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	if ct == "" {
		if allowEmpty {
			return nil
		}
		return ops.Wrap(http.StatusUnsupportedMediaType, msg.Errorf("request.server.contentType", nil, "请求头 Content-Type 必须为 application/json"))
	}
	if ct != "application/json" && !strings.HasSuffix(ct, "+json") {
		return ops.Wrap(http.StatusUnsupportedMediaType, msg.Errorf("request.server.encoding", nil, "不支持的请求类型（Content-Type 必须为 application/json）"))
	}
	return nil
}

func decodeOptionalJSON(r *http.Request, limit int64, v any) error {
	if err := checkJSONContentType(r, true); err != nil {
		return err
	}
	err := decodeJSON(limitedBody(r, limit), v)
	if err != nil {
		return err
	}
	if strings.TrimSpace(r.Header.Get("Content-Type")) == "" {
		return checkJSONContentType(r, false)
	}
	return nil
}

// readJSON 超过上限时原样返回 *http.MaxBytesError：登录接口自己还套着一层更小的上限，要靠它认出 413。
func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return decodeOptionalJSON(r, maxSmallBody, v)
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
		return msg.Errorf("request.server.malformed", nil, "请求体不是合法的单个 JSON 值")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}

// ---------- 接到操作层 ----------

var populateRemoteCaller = func(c *ops.Caller, sessionID string, remoteAdmin bool, verifyCurrentPw func(string) error) {
	if c == nil {
		return
	}
	c.Local = false
	c.SessionID = sessionID
	c.RemoteAdmin = remoteAdmin
	c.VerifyCurrentPassword = verifyCurrentPw
}

// callerOf 网页请求的调用方：非代理直连本机或 local.sock 且携带有效 X-Token 请求头时才算 Local；
// 携带有效多设备会话 Cookie 时通过 populateRemoteCaller 注入 RemoteAdmin、SessionID 与密码二次校验回调。
func callerOf(r *http.Request) ops.Caller {
	if info, ok := authInfoOf(r); ok {
		if info.DirectLocal && info.TokenAuth {
			src := ops.SrcAPI
			if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "same-origin") {
				src = ops.SrcUI
			}
			return ops.Caller{Source: src, Actor: "本机", Local: true}
		}
		actor := info.ClientIP.Unmap().String()
		if !info.ClientIP.IsValid() {
			actor = r.RemoteAddr
		}
		c := ops.Caller{Source: ops.SrcLAN, Actor: actor}
		if info.Session != nil {
			sessID := info.Session.ID
			ua := r.UserAgent()
			clientIP := info.ClientIP
			populateRemoteCaller(&c, sessID, isRemoteAdminPlatformAllowed(), func(pw string) error {
				return verifyCurrentPasswordWithPool(r.Context(), sessID, pw, clientIP, ua)
			})
		}
		return c
	}

	if !HasForwardingHeaders(r) && isLoopbackReq(r) && hasToken(r) {
		src := ops.SrcAPI
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "same-origin") {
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

// callerOfStream 专供白名单本机只读流（4 条 SSE 与 6 条流式下载/图标）使用，支持 amh_local_media 认定本机直连流身份。
func callerOfStream(r *http.Request) ops.Caller {
	if info, ok := authInfoOf(r); ok && info.DirectLocal && (info.TokenAuth || info.LocalMedia) {
		src := ops.SrcAPI
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "same-origin") {
			src = ops.SrcUI
		}
		return ops.Caller{Source: src, Actor: "本机", Local: true}
	}
	return callerOf(r)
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
		if err := decodeOptionalJSON(r, maxJSONBody, &m); err != nil {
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
