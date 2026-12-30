package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/ops"
)

const (
	sessionsFilename        = "sessions.json"
	sessionCookieHTTPS      = "__Host-minedeck_session"
	sessionCookieHTTP       = "amh_session"
	sessionIdleExpiry       = 7 * 24 * time.Hour
	sessionAbsoluteExpiry   = 30 * 24 * time.Hour
	sessionMaxActive        = 20
	sessionTouchSaveGap     = 5 * time.Minute
	sessionCurrentPwMaxFail = 5
)

// SessionRecord 持久化在 sessions.json 中的单设备会话元数据（绝不存原始令牌明文）。
type SessionRecord struct {
	ID              string    `json:"id"`
	TokenHash       string    `json:"tokenHash"` // 32 字节会话令牌的 SHA-256 hex
	CSRFToken       string    `json:"csrfToken"` // 绑定该会话的 CSRF 令牌
	CreatedAt       time.Time `json:"createdAt"`
	LastActiveAt    time.Time `json:"lastActiveAt"`
	ExpiresAt       time.Time `json:"expiresAt"` // CreatedAt + 30 天绝对上限
	CreatedIP       string    `json:"createdIp"`
	LastIP          string    `json:"lastIp"`
	Device          string    `json:"device"`
	WeakPassword    bool      `json:"weakPassword,omitempty"`
	FailedCurrentPw int       `json:"-"` // 内存计次：连续 5 次输错当前密码即吊销
}

type sessionsDisk struct {
	Version            int              `json:"version"`
	PasswordHashDigest string           `json:"passwordHashDigest,omitempty"`
	Sessions           []*SessionRecord `json:"sessions"`
}

type activeSSE struct {
	sessionID string
	local     bool
	cancel    func()
}

type sessionManager struct {
	mu       sync.Mutex
	nowFn    func() time.Time
	loadedAt string // 按当前 app.Base 区分已加载的数据目录
	byHash   map[string]*SessionRecord
	byID     map[string]*SessionRecord
	lastSave time.Time

	worldUploads map[string]func() // 每个会话共用一个清理函数，按上传归属清理

	lastCfgHash   string
	lastCfgRemote bool
	webPwChanging int

	sseMu   sync.Mutex
	sseSeq  uint64
	sseMap  map[uint64]activeSSE
	sseByID map[string]map[uint64]func()
}

var sessions = newSessionManager()

func newSessionManager() *sessionManager {
	return &sessionManager{
		nowFn:   time.Now,
		byHash:  make(map[string]*SessionRecord),
		byID:    make(map[string]*SessionRecord),
		sseMap:  make(map[uint64]activeSSE),
		sseByID: make(map[string]map[uint64]func()),
	}
}

func (m *sessionManager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func sessionsFilePath() string {
	if app.Base == "" || !app.IsLinuxHeadless() {
		return ""
	}
	return filepath.Join(app.DataDir(), sessionsFilename)
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newRandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func digestPasswordHash(hash string) string {
	trimmed := strings.TrimSpace(hash)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

func (m *sessionManager) ensureLoadedLocked() {
	base := app.Base
	if m.loadedAt == base {
		return
	}
	m.byHash = make(map[string]*SessionRecord)
	m.byID = make(map[string]*SessionRecord)
	m.worldUploads = nil
	m.loadedAt = base
	m.lastSave = time.Time{}
	curCfg := app.GetConfig()
	m.lastCfgHash = curCfg.AccessPasswordHash
	m.lastCfgRemote = remoteAccessEnabled(curCfg)
	p := sessionsFilePath()
	if p == "" {
		return
	}
	lst, err := os.Lstat(p)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(p)
			m.persistLocked()
		}
		return
	}
	if lst.Mode()&os.ModeSymlink != 0 || !lst.Mode().IsRegular() || (runtime.GOOS != "windows" && lst.Mode().Perm()&0o077 != 0) {
		_ = os.Remove(p)
		m.persistLocked()
		return
	}
	f, err := os.Open(p)
	if err != nil {
		return
	}
	fst, statErr := f.Stat()
	if statErr != nil || !fst.Mode().IsRegular() || !os.SameFile(lst, fst) || (runtime.GOOS != "windows" && fst.Mode().Perm()&0o077 != 0) {
		_ = f.Close()
		_ = os.Remove(p)
		m.persistLocked()
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	_ = f.Close()
	if err != nil {
		return
	}
	var disk sessionsDisk
	if json.Unmarshal(b, &disk) != nil {
		return
	}
	wantDigest := digestPasswordHash(curCfg.AccessPasswordHash)
	if !remoteAccessEnabled(curCfg) || curCfg.AccessPasswordHash == "" || disk.PasswordHashDigest == "" || disk.PasswordHashDigest != wantDigest {
		// 离线修改或清除了密码，或旧版/不匹配的摘要文件：作废全部旧会话并重写空表。
		// 远程访问关着时同样不载入：关远程访问那次就算没清掉会话文件，以后重新打开也不会让旧会话复活
		m.persistLocked()
		return
	}
	now := m.now()
	for _, rec := range disk.Sessions {
		if rec == nil || rec.ID == "" || rec.TokenHash == "" {
			continue
		}
		if m.isExpiredLocked(rec, now) {
			continue
		}
		m.byHash[rec.TokenHash] = rec
		m.byID[rec.ID] = rec
	}
}

func (m *sessionManager) isExpiredLocked(rec *SessionRecord, now time.Time) bool {
	if rec == nil {
		return true
	}
	if now.After(rec.ExpiresAt) {
		return true
	}
	if now.Sub(rec.LastActiveAt) > sessionIdleExpiry {
		return true
	}
	return false
}

func (m *sessionManager) pruneExpiredLocked(now time.Time) (changed bool, expiredIDs []string) {
	for id, rec := range m.byID {
		if m.isExpiredLocked(rec, now) {
			delete(m.byID, id)
			delete(m.byHash, rec.TokenHash)
			expiredIDs = append(expiredIDs, id)
			changed = true
		}
	}
	return changed, expiredIDs
}

func (m *sessionManager) persistLocked() error {
	p := sessionsFilePath()
	if p == "" || !app.StorageReady() {
		return nil
	}
	if _, err := app.EnsureDataDir(); err != nil {
		return err
	}
	list := make([]*SessionRecord, 0, len(m.byID))
	for _, rec := range m.byID {
		cp := *rec
		list = append(list, &cp)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].LastActiveAt.After(list[j].LastActiveAt)
	})
	b, err := json.MarshalIndent(sessionsDisk{
		Version:            1,
		PasswordHashDigest: digestPasswordHash(app.GetConfig().AccessPasswordHash),
		Sessions:           list,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(p, b, 0o600); err != nil {
		return err
	}
	m.lastSave = m.now()
	return nil
}

// Create 生成新设备会话，返回完整会话记录及仅此次下发给 Cookie 的 32 字节原始令牌明文。
func (m *sessionManager) Create(ip, ua string, weakPw bool) (rec SessionRecord, rawToken string) {
	m.mu.Lock()
	m.ensureLoadedLocked()
	cp, raw, kicked := m.createLocked(ip, ua, weakPw)
	m.mu.Unlock()

	for _, sid := range kicked {
		m.endSession(sid)
	}
	return cp, raw
}

// CreateIfPasswordHashMatches 在持有会话锁期间复核当前配置仍启用远程访问且密码哈希未变，
// 一致才建会话并落盘；若并发期间已被改密或关闭远程访问则拒绝建会话返回 ok=false。
func (m *sessionManager) CreateIfPasswordHashMatches(expectedHash, ip, ua string, weakPw bool) (rec SessionRecord, rawToken string, ok bool) {
	m.mu.Lock()
	m.ensureLoadedLocked()
	curCfg := app.GetConfig()
	if !remoteAccessEnabled(curCfg) || expectedHash == "" || curCfg.AccessPasswordHash != expectedHash {
		m.mu.Unlock()
		return SessionRecord{}, "", false
	}
	cp, raw, kicked := m.createLocked(ip, ua, weakPw)
	m.mu.Unlock()

	for _, sid := range kicked {
		m.endSession(sid)
	}
	return cp, raw, true
}

func (m *sessionManager) createLocked(ip, ua string, weakPw bool) (rec SessionRecord, rawToken string, kicked []string) {
	rawToken = newRandomHex(32)
	id := newRandomHex(6) // 12 hex chars
	csrf := newRandomHex(32)
	now := m.now().UTC()

	_, expiredIDs := m.pruneExpiredLocked(now)
	kicked = append(kicked, expiredIDs...)
	for len(m.byID) >= sessionMaxActive {
		var oldest *SessionRecord
		for _, item := range m.byID {
			if oldest == nil || item.LastActiveAt.Before(oldest.LastActiveAt) {
				oldest = item
			}
		}
		if oldest == nil {
			break
		}
		delete(m.byID, oldest.ID)
		delete(m.byHash, oldest.TokenHash)
		kicked = append(kicked, oldest.ID)
	}

	r := &SessionRecord{
		ID:           id,
		TokenHash:    hashSessionToken(rawToken),
		CSRFToken:    csrf,
		CreatedAt:    now,
		LastActiveAt: now,
		ExpiresAt:    now.Add(sessionAbsoluteExpiry),
		CreatedIP:    ip,
		LastIP:       ip,
		Device:       deviceFromUA(ua),
		WeakPassword: weakPw,
	}
	m.byID[r.ID] = r
	m.byHash[r.TokenHash] = r
	_ = m.persistLocked()
	return *r, rawToken, kicked
}

// Authenticate 验证原始会话令牌（仅由服务端比较 SHA-256 摘要），有效则返回副本并节流刷新活跃时间。
func (m *sessionManager) Authenticate(rawToken, ip string) (*SessionRecord, bool) {
	if rawToken == "" {
		return nil, false
	}
	h := hashSessionToken(rawToken)
	now := m.now().UTC()

	m.mu.Lock()
	m.ensureLoadedLocked()
	rec := m.byHash[h]
	if rec == nil || m.isExpiredLocked(rec, now) {
		var expiredID string
		if rec != nil {
			expiredID = rec.ID
			delete(m.byHash, h)
			delete(m.byID, rec.ID)
			m.persistLocked()
		}
		m.mu.Unlock()
		if expiredID != "" {
			m.endSession(expiredID)
		}
		return nil, false
	}
	rec.LastActiveAt = now
	if ip != "" {
		rec.LastIP = ip
	}
	if m.lastSave.IsZero() || now.Sub(m.lastSave) >= sessionTouchSaveGap {
		m.persistLocked()
	}
	cp := *rec
	m.mu.Unlock()
	return &cp, true
}

// Revoke 踢出指定 sessionId 并立刻中断该会话的全部活跃 SSE 连接。
func (m *sessionManager) Revoke(sessionID, actorIP, ua, eventName, detail string) bool {
	if sessionID == "" {
		return false
	}
	m.mu.Lock()
	m.ensureLoadedLocked()
	rec := m.byID[sessionID]
	if rec == nil {
		m.mu.Unlock()
		return false
	}
	delete(m.byID, sessionID)
	delete(m.byHash, rec.TokenHash)
	m.persistLocked()
	m.mu.Unlock()

	m.endSession(sessionID)
	if eventName != "" {
		appendAuthAudit(AuthAuditEvent{
			Event:     eventName,
			IP:        actorIP,
			Device:    deviceFromUA(ua),
			SessionID: sessionID,
			Detail:    detail,
		})
	}
	return true
}

// ClearAll 清空所有设备会话并立即断开全部非本机 SSE 长连接。
func (m *sessionManager) ClearAll(actorIP, ua, detail string) int {
	n, _ := m.ClearAllStrict(actorIP, ua, detail)
	return n
}

// ClearAllStrict 清空所有设备会话、断开全部非本机 SSE 长连接，并返回会话表写盘错误（供 CLI / _local 路由准确报错）。
func (m *sessionManager) ClearAllStrict(actorIP, ua, detail string) (int, error) {
	m.mu.Lock()
	m.ensureLoadedLocked()
	n := len(m.byID)
	m.byID = make(map[string]*SessionRecord)
	m.byHash = make(map[string]*SessionRecord)
	persistErr := m.persistLocked()
	m.mu.Unlock()

	m.endRemoteSessions()
	if n > 0 && detail != "" {
		appendAuthAudit(AuthAuditEvent{
			Event:  "password_reset",
			IP:     actorIP,
			Device: deviceFromUA(ua),
			Detail: detail,
		})
	}
	return n, persistErr
}

// RotateAfterPasswordChange 网页已登录会话修改密码后：踢掉其他所有设备并断开其 SSE，同时为当前会话换发新令牌与新 CSRF 令牌（防会话固定）。
func (m *sessionManager) RotateAfterPasswordChange(curSessionID, ip, ua string) (rec SessionRecord, rawToken string, ok bool) {
	now := m.now().UTC()
	rawToken = newRandomHex(32)
	newCSRF := newRandomHex(32)

	m.mu.Lock()
	m.ensureLoadedLocked()
	cur := m.byID[curSessionID]
	if cur == nil {
		m.mu.Unlock()
		return SessionRecord{}, "", false
	}
	var revokedIDs []string
	for id := range m.byID {
		if id != curSessionID {
			revokedIDs = append(revokedIDs, id)
		}
	}
	delete(m.byHash, cur.TokenHash)
	newRec := &SessionRecord{
		ID:           cur.ID,
		TokenHash:    hashSessionToken(rawToken),
		CSRFToken:    newCSRF,
		CreatedAt:    now,
		LastActiveAt: now,
		ExpiresAt:    now.Add(sessionAbsoluteExpiry),
		CreatedIP:    ip,
		LastIP:       ip,
		Device:       deviceFromUA(ua),
		WeakPassword: false,
	}
	m.byID = map[string]*SessionRecord{newRec.ID: newRec}
	m.byHash = map[string]*SessionRecord{newRec.TokenHash: newRec}
	curCfg := app.GetConfig()
	m.lastCfgHash = curCfg.AccessPasswordHash
	m.lastCfgRemote = remoteAccessEnabled(curCfg)
	m.persistLocked()
	cp := *newRec
	m.mu.Unlock()

	for _, id := range revokedIDs {
		m.endSession(id)
	}
	appendAuthAudit(AuthAuditEvent{
		Event:     "password_reset",
		IP:        ip,
		Device:    deviceFromUA(ua),
		SessionID: newRec.ID,
		Detail:    "已修改访问密码并下线其他设备",
	})
	return cp, rawToken, true
}

// List 返回当前全部未过期会话副本。
func (m *sessionManager) List() []SessionRecord {
	now := m.now().UTC()
	m.mu.Lock()
	m.ensureLoadedLocked()
	changed, expiredIDs := m.pruneExpiredLocked(now)
	if changed {
		m.persistLocked()
	}
	out := make([]SessionRecord, 0, len(m.byID))
	for _, rec := range m.byID {
		out = append(out, *rec)
	}
	m.mu.Unlock()

	for _, id := range expiredIDs {
		m.endSession(id)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LastActiveAt.After(out[j].LastActiveAt)
	})
	return out
}

// VerifyCurrentPassword 校验当前密码；同一 sessionId 连续 5 次输错当场吊销会话、断 SSE 并记审计。
// 状态码：缺少/失效会话或第 5 次失败吊销返回 401，未设密码或前 4 次输错返回 403。
func (m *sessionManager) VerifyCurrentPassword(sessionID, currentPassword, ip, ua string) error {
	if sessionID == "" {
		return ops.Wrap(http.StatusUnauthorized, errors.New("缺少有效登录会话"))
	}
	hash := app.GetConfig().AccessPasswordHash
	if hash == "" {
		return ops.Wrap(http.StatusForbidden, errors.New("未设置访问密码"))
	}
	m.mu.Lock()
	m.ensureLoadedLocked()
	rec := m.byID[sessionID]
	if rec == nil || m.isExpiredLocked(rec, m.now().UTC()) {
		m.mu.Unlock()
		return ops.Wrap(http.StatusUnauthorized, errors.New("会话已失效，请重新登录"))
	}
	m.mu.Unlock()

	if currentPassword == "" {
		return m.recordCurrentPwFail(sessionID, ip, ua)
	}
	if checkPassword(hash, currentPassword) {
		m.mu.Lock()
		m.ensureLoadedLocked()
		rec := m.byID[sessionID]
		if rec == nil || m.isExpiredLocked(rec, m.now().UTC()) {
			m.mu.Unlock()
			return ops.Wrap(http.StatusUnauthorized, errors.New("会话已失效，请重新登录"))
		}
		rec.FailedCurrentPw = 0
		m.mu.Unlock()
		return nil
	}
	return m.recordCurrentPwFail(sessionID, ip, ua)
}

func (m *sessionManager) recordCurrentPwFail(sessionID, ip, ua string) error {
	var revokeNow bool
	m.mu.Lock()
	m.ensureLoadedLocked()
	rec := m.byID[sessionID]
	if rec == nil || m.isExpiredLocked(rec, m.now().UTC()) {
		m.mu.Unlock()
		return ops.Wrap(http.StatusUnauthorized, errors.New("会话已失效，请重新登录"))
	}
	rec.FailedCurrentPw++
	if rec.FailedCurrentPw >= sessionMaxCurrentPwFail() {
		revokeNow = true
		delete(m.byID, sessionID)
		delete(m.byHash, rec.TokenHash)
		m.persistLocked()
	}
	m.mu.Unlock()

	if revokeNow {
		m.endSession(sessionID)
		appendAuthAudit(AuthAuditEvent{
			Event:     "session_revoked",
			IP:        ip,
			Device:    deviceFromUA(ua),
			SessionID: sessionID,
			Detail:    "校验当前密码连续失败 5 次，已强制吊销该会话",
		})
		return ops.Wrap(http.StatusUnauthorized, errors.New("当前密码连续验证失败次数过多，会话已强制退出，请重新登录"))
	}
	appendAuthAudit(AuthAuditEvent{
		Event:     "login_failed",
		IP:        ip,
		Device:    deviceFromUA(ua),
		SessionID: sessionID,
		Detail:    "操作前核验当前密码失败",
	})
	return ops.Wrap(http.StatusForbidden, errors.New("当前密码错误"))
}

func sessionMaxCurrentPwFail() int { return sessionCurrentPwMaxFail }

// BeginWebPasswordChange 登记网页改密正在进行，使并发请求在 app.config.set 写入新哈希后、
// 尚未完成 RotateAfterPasswordChange 的过渡窗口内不会误将正在改密的管理员踢下线。
func (m *sessionManager) BeginWebPasswordChange() func() {
	m.mu.Lock()
	m.webPwChanging++
	m.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			if m.webPwChanging > 0 {
				m.webPwChanging--
			}
			m.mu.Unlock()
			m.SyncConfig(app.GetConfig())
		})
	}
}

// SyncConfig 监听配置开关与密码哈希变动：关闭远程监听或外部修改密码时清会话与断 SSE。
// 注意：必须在持有 m.mu 后再读取最新 app.GetConfig()，防止高并发下被抢占的请求持旧快照把 lastCfgHash 回滚并误清刚轮换的新会话。
func (m *sessionManager) SyncConfig(_ app.Config) {
	m.mu.Lock()
	cfg := app.GetConfig()
	remote := remoteAccessEnabled(cfg)
	m.ensureLoadedLocked()
	if m.webPwChanging > 0 && remote && m.lastCfgHash != "" && cfg.AccessPasswordHash != m.lastCfgHash && cfg.AccessPasswordHash != "" {
		m.mu.Unlock()
		return
	}
	shouldClear := (m.lastCfgRemote && !remote) || (m.lastCfgHash != "" && cfg.AccessPasswordHash != m.lastCfgHash)
	m.lastCfgRemote = remote
	m.lastCfgHash = cfg.AccessPasswordHash
	if !shouldClear {
		m.mu.Unlock()
		return
	}
	m.byID = make(map[string]*SessionRecord)
	m.byHash = make(map[string]*SessionRecord)
	m.persistLocked()
	m.mu.Unlock()

	m.endRemoteSessions()
}

// NoteHashChangedLocally 记录由网页已登录会话自身完成密码修改，避免下个请求重复全清当前会话。
func (m *sessionManager) NoteHashChangedLocally(newHash string, remote bool) {
	m.mu.Lock()
	m.lastCfgHash = newHash
	m.lastCfgRemote = remote
	m.mu.Unlock()
}

// RegisterSSE 登记活跃 SSE 流取消回调，被踢出/重置密码/token-reset 时可即时关闭。
func (m *sessionManager) RegisterSSE(sessionID string, isLocal bool, cancel func()) func() {
	m.sseMu.Lock()
	m.sseSeq++
	seq := m.sseSeq
	m.sseMap[seq] = activeSSE{sessionID: sessionID, local: isLocal, cancel: cancel}
	if sessionID != "" {
		sub := m.sseByID[sessionID]
		if sub == nil {
			sub = make(map[uint64]func())
			m.sseByID[sessionID] = sub
		}
		sub[seq] = cancel
	}
	m.sseMu.Unlock()

	if sessionID != "" {
		now := m.now().UTC()
		m.mu.Lock()
		rec := m.byID[sessionID]
		valid := rec != nil && !m.isExpiredLocked(rec, now)
		m.mu.Unlock()
		if !valid {
			m.sseMu.Lock()
			delete(m.sseMap, seq)
			if sub := m.sseByID[sessionID]; sub != nil {
				delete(sub, seq)
				if len(sub) == 0 {
					delete(m.sseByID, sessionID)
				}
			}
			m.sseMu.Unlock()
			if cancel != nil {
				cancel()
			}
			return func() {}
		}
	}

	return func() {
		m.sseMu.Lock()
		entry, ok := m.sseMap[seq]
		if ok {
			delete(m.sseMap, seq)
			if entry.sessionID != "" {
				if sub := m.sseByID[entry.sessionID]; sub != nil {
					delete(sub, seq)
					if len(sub) == 0 {
						delete(m.sseByID, entry.sessionID)
					}
				}
			}
		}
		m.sseMu.Unlock()
	}
}

// 检测本身可能耗时较长。登记时复查会话，避免退出登录发生在扫描结束之前。
func (m *sessionManager) watchWorldUploads(id string, discard func()) {
	m.mu.Lock()
	if rec := m.byID[id]; rec != nil && !m.isExpiredLocked(rec, m.now().UTC()) {
		if m.worldUploads == nil {
			m.worldUploads = make(map[string]func())
		}
		m.worldUploads[id] = discard
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	discard()
}

// 清理文件不能占用会话锁。清空会话后可能已经有新登录，只收走确实失效的那一批。
func (m *sessionManager) discardExpiredUploads() {
	m.mu.Lock()
	var cleanups []func()
	now := m.now().UTC()
	for id, discard := range m.worldUploads {
		if m.isExpiredLocked(m.byID[id], now) {
			cleanups = append(cleanups, discard)
			delete(m.worldUploads, id)
		}
	}
	m.mu.Unlock()
	for _, discard := range cleanups {
		discard()
	}
}

func (m *sessionManager) endSession(sessionID string) {
	defer m.discardExpiredUploads()
	if sessionID == "" {
		return
	}
	m.sseMu.Lock()
	var cancels []func()
	for _, fn := range m.sseByID[sessionID] {
		cancels = append(cancels, fn)
	}
	m.sseMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (m *sessionManager) endRemoteSessions() {
	defer m.discardExpiredUploads()
	m.sseMu.Lock()
	var cancels []func()
	for _, entry := range m.sseMap {
		if !entry.local {
			cancels = append(cancels, entry.cancel)
		}
	}
	m.sseMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (m *sessionManager) closeAllLocalSSE() {
	m.sseMu.Lock()
	var cancels []func()
	for _, entry := range m.sseMap {
		if entry.local {
			cancels = append(cancels, entry.cancel)
		}
	}
	m.sseMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

// RemoteAccessEnabled 返回当前配置是否启用了远程访问密码登录。
func RemoteAccessEnabled(cfg app.Config) bool {
	return remoteAccessEnabled(cfg)
}

func remoteAccessEnabled(cfg app.Config) bool {
	if cfg.AccessPasswordHash == "" {
		return false
	}
	mode := cfg.EffectiveListenMode()
	return mode != app.ListenModeLocal || len(cfg.TrustedProxies) > 0
}

// useHostCookieOnly 返回是否必须严格仅使用 __Host-minedeck_session 并忽略 amh_session。
// 注：仅看本次请求实际生效的运行模式 info.Mode，避免 public 降级为 lan 明文 HTTP 后登录死循环；
// 经 HTTPS 或实际生效为 public 且非直连回环的请求仍严格仅认 __Host-minedeck_session。
func useHostCookieOnly(info reqAuthInfo, _ app.Config) bool {
	if info.IsHTTPS {
		return true
	}
	return info.Mode == app.ListenModePublic && !info.DirectLocal
}

func readSessionCookie(r *http.Request, info reqAuthInfo, cfg app.Config) string {
	if useHostCookieOnly(info, cfg) {
		c, err := r.Cookie(sessionCookieHTTPS)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(c.Value)
	}
	if c, err := r.Cookie(sessionCookieHTTP); err == nil {
		if v := strings.TrimSpace(c.Value); v != "" {
			return v
		}
	}
	if info.DirectLocal {
		if c, err := r.Cookie(sessionCookieHTTPS); err == nil {
			return strings.TrimSpace(c.Value)
		}
	}
	return ""
}

func writeSessionCookie(w http.ResponseWriter, r *http.Request, info reqAuthInfo, rawToken string, expiresAt time.Time) {
	c := &http.Cookie{
		Name:     sessionCookieHTTP,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if app.IsLinuxHeadless() {
		if rem := expiresAt.Sub(sessions.now()); rem > 0 {
			c.MaxAge = int(math.Ceil(rem.Seconds()))
		}
	}
	if info.IsHTTPS {
		c.Name = sessionCookieHTTPS
		c.Secure = true
	}
	http.SetCookie(w, c)
}

func clearSessionCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieHTTP,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieHTTPS,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func checkPassword(hash, password string) bool {
	// Kept in auth.go if needed, declared in auth.go
	return verifyAccessPasswordHash(hash, password)
}
