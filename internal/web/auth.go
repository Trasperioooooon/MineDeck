package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/mcp"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
)

const localMediaCookieName = "amh_local_media"

var (
	tokenMu sync.RWMutex
	// Token 本机访问令牌；桌面端按每次启动随机生成，Linux 服务版经 LoadOrCreateLocalToken 持久存于 data/local.token。
	Token = newRandomHex(32)
)

func getLocalToken() string {
	tokenMu.RLock()
	t := Token
	tokenMu.RUnlock()
	return t
}

// CurrentLocalToken 并发安全地返回当前生效的本机访问令牌（供运行期脱敏器动态读取，兼容 token-reset 轮换）。
func CurrentLocalToken() string {
	return getLocalToken()
}

func init() {
	app.SetLocalTokenProvider(CurrentLocalToken)
}

func setLocalToken(tok string) {
	tokenMu.Lock()
	Token = tok
	tokenMu.Unlock()
}

func isValidLocalTokenHex(s string) bool {
	if len(s) != 64 && len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// LocalTokenFile 返回持久化本机令牌文件路径。
func LocalTokenFile() string {
	return filepath.Join(app.DataDir(), "local.token")
}

// LoadOrCreateLocalToken 读取并 Fstat 核验 <datadir>/data/local.token（0600）；缺失或权限/属主异常则重建。
func LoadOrCreateLocalToken() (string, error) {
	if _, err := app.EnsureDataDir(); err != nil {
		return "", err
	}
	p := LocalTokenFile()
	if f, err := openTokenFileChecked(p); err == nil {
		var buf [256]byte
		n, rerr := f.Read(buf[:])
		_ = f.Close()
		if rerr == nil {
			tok := strings.TrimSpace(string(buf[:n]))
			if len(tok) == 64 && isValidLocalTokenHex(tok) {
				setLocalToken(tok)
				return tok, nil
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		// 权限过宽、属主不对或符号链接：移除不安全条目并按 0600 重建
		_ = os.Remove(p)
	}
	return ResetLocalToken()
}

// ResetLocalToken 生成新的 32 字节本机令牌并以 0600 原子写入 <datadir>/data/local.token，同时断开旧本机 SSE 流。
func ResetLocalToken() (string, error) {
	if _, err := app.EnsureDataDir(); err != nil {
		return "", err
	}
	tok := newRandomHex(32)
	if err := atomicfile.Write(LocalTokenFile(), []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	setLocalToken(tok)
	sessions.closeAllLocalSSE()
	return tok, nil
}

// ReadLocalTokenForCLI 在不修改文件的前提下只读校验 data/local.token（供 url / CLI 调 local.sock 用）。
func ReadLocalTokenForCLI(dataRoot string) (string, error) {
	p := filepath.Join(dataRoot, "data", "local.token")
	f, err := openTokenFileChecked(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var buf [256]byte
	n, err := f.Read(buf[:])
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(buf[:n]))
	if len(tok) != 64 || !isValidLocalTokenHex(tok) {
		return "", errors.New("local.token 内容无效")
	}
	return tok, nil
}

// hasToken 仅从 X-Token 请求头校验本机令牌，已全面废除 /api/* 查询串 ?token=。
func hasToken(r *http.Request) bool {
	tok := r.Header.Get("X-Token")
	cur := getLocalToken()
	return tok != "" && cur != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(cur)) == 1
}

func localMediaCookieValue(tok string) string {
	mac := hmac.New(sha256.New, []byte(tok))
	mac.Write([]byte("minedeck-local-media-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func localMediaCookieNameFor(r *http.Request) string {
	if r != nil {
		_, port, err := splitHostPort(strings.TrimSpace(r.Host))
		if err == nil && port != "" {
			return localMediaCookieName + "_" + port
		}
		if lp := app.RuntimeLocalPort; lp > 0 {
			return localMediaCookieName + "_" + strconv.Itoa(lp)
		}
		if r.TLS != nil {
			return localMediaCookieName + "_443"
		}
	}
	return localMediaCookieName + "_80"
}

func validLocalMediaCookie(r *http.Request) bool {
	c, err := r.Cookie(localMediaCookieNameFor(r))
	if err != nil || c.Value == "" {
		return false
	}
	want := localMediaCookieValue(getLocalToken())
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) == 1
}

func issueLocalMediaCookieIfNeeded(w http.ResponseWriter, r *http.Request, isHTTPS bool) {
	if validLocalMediaCookie(r) {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     localMediaCookieNameFor(r),
		Value:    localMediaCookieValue(getLocalToken()),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
}

func splitRouteSegments(path string) ([]string, bool) {
	if strings.ContainsRune(path, '\\') {
		return nil, false
	}
	trimmed := strings.TrimPrefix(path, "/")
	if trimmed == "" || strings.HasSuffix(trimmed, "/") {
		return nil, false
	}
	parts := strings.Split(trimmed, "/")
	for _, s := range parts {
		if s == "" || s == "." || s == ".." {
			return nil, false
		}
	}
	return parts, true
}

// isMediaOrDownloadRoute 判断路径是否属于只读媒体、流式下载或 SSE 白名单路由（用于 Sec-Fetch-Site 检查）。
func isMediaOrDownloadRoute(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	segs, ok := splitRouteSegments(r.URL.Path)
	if !ok {
		return false
	}
	switch {
	case len(segs) == 2 && segs[0] == "bg":
		return true
	case len(segs) == 4 && segs[0] == "api" && segs[1] == "instances" && segs[3] == "icon":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "instances" && segs[3] == "backups" && segs[4] == "download":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "instances" && segs[3] == "console" && segs[4] == "text":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "toolbox" && segs[2] == "skin-pack" && segs[3] == "download":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "toolbox" && segs[2] == "mrpack" && segs[3] == "download":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "toolbox" && segs[2] == "serverpack" && segs[4] == "download":
		return true
	case len(segs) == 4 && segs[0] == "api" && segs[1] == "transfer" && segs[2] == "download":
		return true
	case len(segs) == 4 && segs[0] == "api" && segs[1] == "instances" && segs[3] == "console":
		return true
	case len(segs) == 4 && segs[0] == "api" && segs[1] == "tunnels" && segs[3] == "console":
		return true
	case len(segs) == 3 && segs[0] == "api" && segs[1] == "mcp" && segs[2] == "events":
		return true
	case len(segs) == 5 && segs[0] == "api" && segs[1] == "assistant" && segs[2] == "sessions" && segs[4] == "events":
		return true
	default:
		return false
	}
}

// isLocalMediaStream 本机只读流判定函数：
// 仅限非代理直连回环上的白名单 GET/HEAD 媒体/下载/SSE 路由，凭 X-Token 或 amh_local_media Cookie，
// 且 Sec-Fetch-Site 仅放行空值、same-origin 或 none（cross-site 与 same-site 一律拒绝）。
func isLocalMediaStream(r *http.Request, directLocal bool) bool {
	if !directLocal || !isMediaOrDownloadRoute(r) {
		return false
	}
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	return hasToken(r) || validLocalMediaCookie(r)
}

func verifyAccessPasswordHash(hash, password string) bool {
	if strings.HasPrefix(hash, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
	sum := sha256.Sum256([]byte(password))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(hash)) == 1
}

func verifyCurrentPasswordWithPool(ctx context.Context, sessionID, pw string, addr netip.Addr, ua string) error {
	rel, ok := loginLimiter.AcquireBcryptPool(ctx, addr)
	if !ok {
		return ops.Wrap(http.StatusTooManyRequests, errors.New("密码验证请求过于频繁，请稍后再试"))
	}
	defer rel()
	return sessions.VerifyCurrentPassword(sessionID, pw, addr.Unmap().String(), ua)
}

const loginMaxBody = 4 << 10

// loginAfterVerifyHook 仅单测注入：在 handleLogin 完成密码校验且释放 bcrypt 池后、建会话前触发，用于确定性复现并发改密竞态。
var loginAfterVerifyHook func()

// 登录前只告知密码登录是否可用，和 handleLogin 共用判断，不发送监听或密码配置。
func addLoginOptions(body map[string]any) {
	if app.IsLinuxHeadless() {
		body["headless"] = true
		body["passwordLogin"] = remoteAccessEnabled(app.GetConfig())
	}
}

func (s *Server) handleAuthProbe(w http.ResponseWriter, r *http.Request) {
	info, _ := authInfoOf(r)
	needLogin := !info.TokenAuth && !info.LocalMedia && info.Session == nil
	body := map[string]any{
		"needLogin": needLogin,
		"https":     info.IsHTTPS,
	}
	addLoginOptions(body)
	writeJSON(w, body)
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	info, _ := authInfoOf(r)
	if info.DirectLocal && (info.TokenAuth || info.LocalMedia) {
		writeJSON(w, map[string]any{
			"authMode": "token",
			"local":    true,
			"https":    info.IsHTTPS,
		})
		return
	}
	if info.Session != nil {
		writeJSON(w, map[string]any{
			"authMode":     "session",
			"local":        false,
			"remoteAdmin":  isRemoteAdminPlatformAllowed(),
			"sessionId":    info.Session.ID,
			"csrfToken":    info.Session.CSRFToken,
			"device":       info.Session.Device,
			"ip":           info.Session.LastIP,
			"weakPassword": app.IsLinuxHeadless() && info.Session.WeakPassword,
			"https":        info.IsHTTPS,
		})
		return
	}
	writeErr(w, http.StatusUnauthorized, msg.Errorf("login.server.required", nil, "需要登录"))
}

// handleLogin 远程访问密码登录（防爆破分桶限流 + 按设备会话）。
// errPasswordLoginOff 眼下不能用访问密码登录的原因。Linux 无界面版的 setup 在三种监听模式下都会先设密码，仅本机时
// 密码留给以后开放访问或接同机反向代理时用，此时说「尚未设置」不对，应指向 minedeck url 给出的地址。
func errPasswordLoginOff(cfg app.Config) error {
	if !app.IsLinuxHeadless() {
		return msg.Errorf("login.server.disabled", nil, "还没有开启远程访问或尚未设置访问密码")
	}
	if cfg.EffectiveListenMode() == app.ListenModeLocal && len(cfg.TrustedProxies) == 0 {
		return msg.Errorf("login.server.localOnly", nil, "当前仅限本机访问，不能用密码登录。请在服务器终端执行 sudo minedeck url，打开输出的地址")
	}
	return msg.Errorf("login.server.unset", nil, "尚未设置访问密码，请在服务器终端执行 sudo minedeck passwd 设置")
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, loginMaxBody)
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, msg.Errorf("login.server.tooLarge", nil, "请求太大"))
			return
		}
		writeErr(w, ops.CodeOf(err), err)
		return
	}

	cfg := app.GetConfig()
	if !remoteAccessEnabled(cfg) {
		writeErr(w, http.StatusForbidden, errPasswordLoginOff(cfg))
		return
	}

	info, _ := authInfoOf(r)
	clientIP := info.ClientIP
	if !clientIP.IsValid() {
		clientIP, _ = parseRemoteIP(r.RemoteAddr)
	}

	// 进入 bcrypt 池之前先查退避/封禁表与严防网段限速
	if allowed, retryAfter, limitErr := loginLimiter.CheckBeforeBcrypt(clientIP); !allowed {
		if retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		}
		writeErr(w, http.StatusTooManyRequests, limitErr)
		return
	}

	relSource, ok := loginLimiter.AcquireSourceInflight(clientIP)
	if !ok {
		w.Header().Set("Retry-After", "2")
		writeErr(w, http.StatusTooManyRequests, msg.Errorf("login.server.rateLimit", nil, "请求太频繁，稍等几秒再试"))
		return
	}
	defer relSource()

	release, ok := loginLimiter.AcquireBcryptPool(r.Context(), clientIP)
	if !ok {
		w.Header().Set("Retry-After", "2")
		writeErr(w, http.StatusTooManyRequests, msg.Errorf("login.server.requestLimit", nil, "请求太频繁，稍等几秒再试"))
		return
	}

	start := time.Now()
	hash := cfg.AccessPasswordHash
	matched := verifyAccessPasswordHash(hash, body.Password)
	elapsed := time.Since(start)
	release()

	ua := r.UserAgent()
	rawIP := clientIP.Unmap().String()
	if !matched {
		jitterTarget, banned, retryAfter := loginLimiter.RecordFailure(clientIP, ua)
		if jitterTarget > elapsed {
			time.Sleep(jitterTarget - elapsed)
		}
		if banned {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeErr(w, http.StatusTooManyRequests, msg.Errorf("login.server.locked", nil, "密码错误次数过多，已临时限制该来源，请稍后再试"))
			return
		}
		if retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		}
		writeErr(w, http.StatusUnauthorized, msg.Errorf("login.server.incorrect", nil, "密码错误"))
		return
	}

	if loginAfterVerifyHook != nil {
		loginAfterVerifyHook()
	}

	// 旧版无盐 SHA-256 哈希登录成功后就地升级为 bcrypt (cost 12)
	expectedHash := hash
	if !strings.HasPrefix(hash, "$2") {
		if h, err := bcrypt.GenerateFromPassword([]byte(body.Password), app.AccessPasswordBcryptCost); err == nil {
			newHash := string(h)
			upgraded := false
			updatedCfg, uerr := app.UpdateConfig(func(c *app.Config) error {
				if c.AccessPasswordHash == hash {
					c.AccessPasswordHash = newHash
					upgraded = true
				}
				return nil
			})
			if uerr == nil && upgraded {
				expectedHash = newHash
				sessions.NoteHashChangedLocally(newHash, remoteAccessEnabled(updatedCfg))
			} else if cur := updatedCfg.AccessPasswordHash; cur != "" && cur != hash {
				// 没抢到升级：多半是另一台设备用同一个密码同时登录、先把旧哈希升级了。拿现在的哈希再核一次
				// （照样进 bcrypt 池），核得上就按现在的哈希建会话；核不上说明密码真被改了，照旧拒
				release2, ok := loginLimiter.AcquireBcryptPool(r.Context(), clientIP)
				if !ok {
					w.Header().Set("Retry-After", "2")
					writeErr(w, http.StatusTooManyRequests, msg.Errorf("login.server.retry", nil, "请求太频繁，稍等几秒再试"))
					return
				}
				same := verifyAccessPasswordHash(cur, body.Password)
				release2()
				if same {
					expectedHash = cur
				}
			}
		}
	}

	weakPw := app.IsLinuxHeadless() && app.ValidateAccessPassword(body.Password) != nil
	rec, rawTok, created := sessions.CreateIfPasswordHashMatches(expectedHash, rawIP, ua, weakPw)
	if !created {
		writeErr(w, http.StatusUnauthorized, msg.Errorf("login.server.expired", nil, "密码已更改，请重新登录"))
		return
	}
	loginLimiter.RecordSuccess(clientIP)
	isNewIP := recordKnownIP(rawIP)
	detail := ""
	if isNewIP {
		detail = "新地址登录成功"
	}
	appendAuthAudit(AuthAuditEvent{
		Event:     "login_success",
		IP:        rawIP,
		Device:    rec.Device,
		SessionID: rec.ID,
		Detail:    detail,
	})

	writeSessionCookie(w, r, info, rawTok, rec.ExpiresAt)
	writeJSON(w, map[string]any{
		"authMode":     "session",
		"sessionId":    rec.ID,
		"csrfToken":    rec.CSRFToken,
		"https":        info.IsHTTPS,
		"weakPassword": weakPw,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	info, _ := authInfoOf(r)
	if info.Session != nil {
		rawIP := info.ClientIP.Unmap().String()
		sessions.Revoke(info.Session.ID, rawIP, r.UserAgent(), "logout", "主动登出")
	}
	clearSessionCookies(w)
	writeJSON(w, "ok")
}

func requireHumanAuth(w http.ResponseWriter, r *http.Request) (reqAuthInfo, bool) {
	info, _ := authInfoOf(r)
	c := callerOf(r)
	if c.Source.AI() || c.Source == ops.SrcMCP {
		writeErr(w, http.StatusForbidden, errors.New("此安全管理接口只允许管理员人工操作"))
		return info, false
	}
	if !info.TokenAuth && info.Session == nil {
		writeErr(w, http.StatusUnauthorized, errors.New("需要登录"))
		return info, false
	}
	return info, true
}

func (s *Server) handleAuthSessions(w http.ResponseWriter, r *http.Request) {
	info, ok := requireHumanAuth(w, r)
	if !ok {
		return
	}
	curID := ""
	if info.Session != nil {
		curID = info.Session.ID
	}
	list := sessions.List()
	type item struct {
		ID           string    `json:"id"`
		Current      bool      `json:"current"`
		Device       string    `json:"device"`
		CreatedIP    string    `json:"createdIp"`
		LastIP       string    `json:"lastIp"`
		CreatedAt    time.Time `json:"createdAt"`
		LastActiveAt time.Time `json:"lastActiveAt"`
		ExpiresAt    time.Time `json:"expiresAt"`
	}
	out := make([]item, 0, len(list))
	for _, rec := range list {
		out = append(out, item{
			ID:           rec.ID,
			Current:      curID != "" && rec.ID == curID,
			Device:       rec.Device,
			CreatedIP:    rec.CreatedIP,
			LastIP:       rec.LastIP,
			CreatedAt:    rec.CreatedAt,
			LastActiveAt: rec.LastActiveAt,
			ExpiresAt:    rec.ExpiresAt,
		})
	}
	writeJSON(w, map[string]any{"sessions": out})
}

func (s *Server) handleAuthSessionRevoke(w http.ResponseWriter, r *http.Request) {
	info, ok := requireHumanAuth(w, r)
	if !ok {
		return
	}
	targetID := strings.TrimSpace(r.PathValue("id"))
	if targetID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("缺少会话编号"))
		return
	}
	rawIP := info.ClientIP.Unmap().String()
	if !sessions.Revoke(targetID, rawIP, r.UserAgent(), "session_kicked", "管理员踢出设备会话") {
		writeErr(w, http.StatusNotFound, errors.New("会话不存在或已过期"))
		return
	}
	if info.Session != nil && info.Session.ID == targetID {
		clearSessionCookies(w)
	}
	writeJSON(w, map[string]any{"revoked": targetID})
}

func (s *Server) handleAuthAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireHumanAuth(w, r); !ok {
		return
	}
	evs := readAuthAuditEvents()
	if evs == nil {
		evs = []AuthAuditEvent{}
	}
	unseen := getUnseenAlertCount()
	writeJSON(w, map[string]any{
		"items":        evs,
		"unseenAlerts": unseen,
	})
}

func (s *Server) handleAuthAuditSeen(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireHumanAuth(w, r); !ok {
		return
	}
	clearUnseenAlerts()
	writeJSON(w, map[string]any{"unseenAlerts": 0})
}

// ---------- 本机 Unix 域套接字（local.sock）单写者运维管理接口 ----------

func requireLocalSocketAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !mcp.IsLocalSocketContext(r.Context()) || !hasToken(r) {
		writeErr(w, http.StatusForbidden, errors.New("仅允许通过本机安全管理套接字执行"))
		return false
	}
	return true
}

func (s *Server) handleLocalPasswd(w http.ResponseWriter, r *http.Request) {
	if !requireLocalSocketAdmin(w, r) {
		return
	}
	var body struct {
		PasswordHash string `json:"passwordHash"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !strings.HasPrefix(body.PasswordHash, "$2") {
		writeErr(w, http.StatusBadRequest, errors.New("无效的密码哈希格式"))
		return
	}
	if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
		c.AccessPasswordHash = body.PasswordHash
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_, persistErr := sessions.ClearAllStrict("127.0.0.1", "MineDeck CLI", "命令行重置访问密码，全员下线")
	sessions.NoteHashChangedLocally(app.GetConfig().AccessPasswordHash, remoteAccessEnabled(app.GetConfig()))
	clearedBans := loginLimiter.Unban("all")
	if persistErr != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("密码已写入但清空会话文件失败：%w", persistErr))
		return
	}
	writeJSON(w, map[string]any{"ok": true, "clearedBans": clearedBans})
}

func (s *Server) handleLocalAuthUnban(w http.ResponseWriter, r *http.Request) {
	if !requireLocalSocketAdmin(w, r) {
		return
	}
	var body struct {
		Target string `json:"target"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	n := loginLimiter.Unban(body.Target)
	writeJSON(w, map[string]any{"removed": n})
}

func (s *Server) handleLocalTokenReset(w http.ResponseWriter, r *http.Request) {
	if !requireLocalSocketAdmin(w, r) {
		return
	}
	if _, err := ResetLocalToken(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleLocalConfigUpdate(w http.ResponseWriter, r *http.Request) {
	if !requireLocalSocketAdmin(w, r) {
		return
	}
	var body struct {
		ListenMode           *string   `json:"listenMode"`
		LocalPort            *int      `json:"localPort"`
		TLSCertFile          *string   `json:"tlsCertFile"`
		TLSKeyFile           *string   `json:"tlsKeyFile"`
		TrustedProxies       *[]string `json:"trustedProxies"`
		AllowedHosts         *[]string `json:"allowedHosts"`
		AddAllowedHosts      *[]string `json:"addAllowedHosts"`
		Port                 int       `json:"port"`
		PasswordHash         *string   `json:"passwordHash"`
		ServersDir           *string   `json:"serversDir"`
		BackupsDir           *string   `json:"backupsDir"`
		UpdateRepo           *string   `json:"updateRepo"`
		AllowLocalAIURL      *bool     `json:"allowLocalAiUrl"`
		AllowLocalWebhookURL *bool     `json:"allowLocalWebhookUrl"`
		AllowRemoteJavaAgent *bool     `json:"allowRemoteJavaAgent"`
		AcceptTos            *bool     `json:"tosAccepted"`
		TosVersion           *int      `json:"tosVersion"`
		Onboarded            *bool     `json:"onboarded"`
		PublicHost           *string   `json:"publicHost"` // minedeck config --public-host（只用来显示）
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.LocalPort != nil && (*body.LocalPort < 1 || *body.LocalPort > 65535) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("无效 localPort：%d（有效范围 1-65535）", *body.LocalPort))
		return
	}
	if body.AllowedHosts != nil && len(*body.AllowedHosts) > 0 {
		if err := ValidateAllowedHostEntries(*body.AllowedHosts); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.AddAllowedHosts != nil {
		if body.Port < 0 || body.Port > 65535 {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("无效端口：%d（有效范围 1-65535）", body.Port))
			return
		}
		if len(*body.AddAllowedHosts) == 0 {
			writeErr(w, http.StatusBadRequest, errors.New("addAllowedHosts 不能为空"))
			return
		}
		if err := ValidateAllowedHostEntries(*body.AddAllowedHosts); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	var publicHost string
	if body.PublicHost != nil {
		h, err := catalog.NormPublicHost(*body.PublicHost)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		publicHost = h
	}
	pwChanged := false
	updated, err := app.UpdateConfigStrict(func(c *app.Config) error {
		if body.PublicHost != nil {
			c.PublicHost = publicHost
		}
		if body.ListenMode != nil {
			m := app.NormalizeListenMode(*body.ListenMode)
			if m == "" {
				return fmt.Errorf("无效监听模式：%s", *body.ListenMode)
			}
			c.ListenMode = m
			c.ListenLAN = m != app.ListenModeLocal
		}
		if body.LocalPort != nil {
			c.LocalPort = *body.LocalPort
		}
		if body.TLSCertFile != nil {
			c.TLSCertFile = strings.TrimSpace(*body.TLSCertFile)
		}
		if body.TLSKeyFile != nil {
			c.TLSKeyFile = strings.TrimSpace(*body.TLSKeyFile)
		}
		if body.TrustedProxies != nil {
			c.TrustedProxies = append([]string(nil), (*body.TrustedProxies)...)
		}
		if body.AllowedHosts != nil {
			c.AllowedHosts = append([]string(nil), (*body.AllowedHosts)...)
		}
		if body.AddAllowedHosts != nil {
			port := body.Port
			if port <= 0 {
				port = app.DefaultWebPort
			}
			c.AllowedHosts = MergeAllowedHosts(c.AllowedHosts, *body.AddAllowedHosts, port, len(c.TrustedProxies) == 0)
		}
		if body.PasswordHash != nil {
			if !strings.HasPrefix(*body.PasswordHash, "$2") {
				return errors.New("无效的密码哈希格式")
			}
			c.AccessPasswordHash = *body.PasswordHash
			pwChanged = true
		}
		if body.ServersDir != nil {
			c.ServersDir = strings.TrimSpace(*body.ServersDir)
		}
		if body.BackupsDir != nil {
			c.BackupsDir = strings.TrimSpace(*body.BackupsDir)
		}
		if body.UpdateRepo != nil {
			c.UpdateRepo = strings.TrimSpace(*body.UpdateRepo)
		}
		if body.AllowLocalAIURL != nil {
			c.AllowLocalAIURL = *body.AllowLocalAIURL
		}
		if body.AllowLocalWebhookURL != nil {
			c.AllowLocalWebhookURL = *body.AllowLocalWebhookURL
		}
		if body.AllowRemoteJavaAgent != nil {
			c.AllowRemoteJavaAgent = *body.AllowRemoteJavaAgent
		}
		if body.AcceptTos != nil {
			c.TosAccepted = *body.AcceptTos
		}
		if body.TosVersion != nil {
			c.TosVersion = *body.TosVersion
		}
		if body.Onboarded != nil {
			c.Onboarded = *body.Onboarded
		}
		return ValidateListenConfig(*c)
	})
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, app.ErrConfigWrite) {
			code = http.StatusInternalServerError
		}
		writeErr(w, code, err)
		return
	}
	if pwChanged || !remoteAccessEnabled(updated) {
		_, persistErr := sessions.ClearAllStrict("127.0.0.1", "MineDeck CLI", "命令行更新安全配置，现有会话已下线")
		sessions.NoteHashChangedLocally(updated.AccessPasswordHash, remoteAccessEnabled(updated))
		if pwChanged {
			loginLimiter.Unban("all")
		}
		if persistErr != nil {
			writeErr(w, http.StatusInternalServerError, configWrittenError{fmt.Errorf("配置已写入但清空会话文件失败：%w", persistErr)})
			return
		}
	}
	restartRequired := body.ListenMode != nil || body.LocalPort != nil || body.TLSCertFile != nil || body.TLSKeyFile != nil || body.TrustedProxies != nil
	// setup 总会提交全部监听字段。普通本机模式没有分口，未使用的 localPort 不影响监听。
	// 磁盘配置可能已修改但尚未重启，以当前运行的监听方式为准。
	if app.RuntimeListenMode == app.ListenModeLocal && !app.RuntimeTLS && app.RuntimeLocalPort == 0 && !app.RuntimeTrustLoopbackProx &&
		updated.EffectiveListenMode() == app.ListenModeLocal && !updated.HasTLS() && len(updated.TrustedProxies) == 0 {
		restartRequired = false
	}
	writeJSON(w, map[string]any{"ok": true, "restartRequired": restartRequired})
}

// configWrittenError /_local/config 已经把配置写进 config.json、只是后面的步骤失败了。报错里多带 configWritten: true，
// 命令行凭它分清「配置已生效」和别的失败（setup 重新生成正在用的那一对自签证书时据此照样写证书，见 cmd/minedeck 的 runSetupCmd），
// 不靠比对报错文字。
type configWrittenError struct{ error }

func (e configWrittenError) Unwrap() error { return e.error }

func (configWrittenError) ErrorFields() map[string]any { return map[string]any{"configWritten": true} }

func (s *Server) handleLocalTLSRegen(w http.ResponseWriter, r *http.Request) {
	if !requireLocalSocketAdmin(w, r) {
		return
	}
	var body struct {
		Hosts []string `json:"hosts"`
		LAN   bool     `json:"lan"`
		Port  int      `json:"port"`
		Force bool     `json:"force"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Port < 0 || body.Port > 65535 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("无效端口：%d（有效范围 1-65535）", body.Port))
		return
	}
	res, err := RegenerateSelfSignedTLS(app.Base, body.Hosts, body.LAN, body.Port, body.Force)
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, ErrTLSRegenRequiresForce) || errors.Is(err, ErrTLSRegenInvalidArg) {
			code = http.StatusBadRequest
		}
		writeErr(w, code, err)
		return
	}
	writeJSON(w, res)
}
