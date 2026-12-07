package web

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

const testStrongPass = "Str0ng!Pass#2026"

type secEnv struct {
	h    http.Handler
	mgr  *inst.Manager
	tun  *tunnel.Manager
	asst *assistant.Service
	mcp  *mcp.Service
	reg  *ops.Registry
}

func newSecurityEnv(t *testing.T) *secEnv {
	t.Helper()
	oldBase, oldSrv, oldBak, oldCache, oldRt := app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir
	oldMode, oldLocalPort, oldTLS, oldLoop := app.RuntimeListenMode, app.RuntimeLocalPort, app.RuntimeTLS, app.RuntimeTrustLoopbackProx
	oldTok := getLocalToken()
	oldPopulate := populateRemoteCaller
	oldReady := app.StorageReady()
	oldCfg := app.GetConfig()

	resetLoginLimiterForTest()
	sessions = newSessionManager()
	clearUnseenAlerts()

	t.Cleanup(func() {
		resetLoginLimiterForTest()
		sessions = newSessionManager()
		clearUnseenAlerts()
		setLocalToken(oldTok)
		populateRemoteCaller = oldPopulate
		app.SetStorageReady(false)
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			*c = oldCfg
			return nil
		})
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = oldBase, oldSrv, oldBak, oldCache, oldRt
		app.RuntimeListenMode, app.RuntimeLocalPort, app.RuntimeTLS, app.RuntimeTrustLoopbackProx = oldMode, oldLocalPort, oldTLS, oldLoop
		app.SetStorageReady(oldReady)
	})

	base := t.TempDir()
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.CacheDir = filepath.Join(base, "cache")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	app.SetStorageReady(true)
	if _, err := app.EnsureDataDir(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "bg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "bg", "wall.png"), []byte("pngdata"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		*c = app.Config{Source: "auto"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	nd := &noDial{}
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(base, "data", "ai"), Keys: app.Secrets(), HTTP: nd.client(), Mirrors: dl.GHMirrors})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	asst := catalog.NewAssistant(reg, aiSvc, getLocalToken())
	mcpSvc := catalog.NewMCP(reg, getLocalToken())
	mcpSvc.Start(27333, 27333)
	t.Cleanup(func() { mcpSvc.Stop() })

	return &secEnv{
		h:    New(mgr, tun, reg, asst, WithMCP(mcpSvc)),
		mgr:  mgr,
		tun:  tun,
		asst: asst,
		mcp:  mcpSvc,
		reg:  reg,
	}
}

func makeTestCertFiles(t *testing.T, certPath, keyPath string, serial int64, mtime time.Time) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	kder, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(certPath, mtime, mtime)
	_ = os.Chtimes(keyPath, mtime, mtime)
}

func TestCertReloaderHotReloadAndTLSMinVersion(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "srv.crt")
	keyPath := filepath.Join(dir, "srv.key")
	t0 := time.Now().Add(-10 * time.Minute)
	makeTestCertFiles(t, certPath, keyPath, 101, t0)

	cr, err := NewCertReloader(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	tcfg := cr.TLSConfig()
	if tcfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion = %d, want TLS 1.2+", tcfg.MinVersion)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		TLSConfig: tcfg,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ok")
		}),
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	defer srv.Close()

	dialSerial := func() *big.Int {
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.ConnectionState().PeerCertificates[0].SerialNumber
	}

	if got := dialSerial(); got.Int64() != 101 {
		t.Fatalf("初始证书序列号 = %v, want 101", got)
	}

	// 热更新文件 mtime 并取消节流等待，验证无需重启服务端即切换到新证书
	makeTestCertFiles(t, certPath, keyPath, 202, t0.Add(time.Minute))
	cr.SetPollInterval(0)
	if got := dialSerial(); got.Int64() != 202 {
		t.Fatalf("热重载后证书序列号 = %v, want 202", got)
	}
}

func TestResolveClientIPAndTrustedProxyHardening(t *testing.T) {
	cfg := app.Config{
		ListenMode:     app.ListenModePublic,
		TrustedProxies: []string{"127.0.0.1", "10.0.0.0/8"},
		AllowedHosts:   []string{"panel.example.com"},
	}

	// 1. 从右往左剥离可信代理，防最左伪造头
	req := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	req.RemoteAddr = "127.0.0.1:4567"
	req.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.88, 10.1.2.3")
	req.Header.Set("X-Forwarded-Proto", "https")
	info, status, err := ResolveClientIP(req, cfg, app.ListenModePublic, false, false)
	if err != nil || status != 0 {
		t.Fatalf("unexpected error status=%d err=%v", status, err)
	}
	if info.ClientIP.String() != "203.0.113.88" || !info.Proxied || info.DirectLocal || !info.IsHTTPS {
		t.Fatalf("unexpected ResolveClientIP result: %+v", info)
	}

	// 2. XFF 格式非法且同时携带 X-Real-IP 时必须回 400，绝不回退读 X-Real-IP
	badXFF := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	badXFF.RemoteAddr = "127.0.0.1:4567"
	badXFF.Header.Set("X-Forwarded-For", "not-an-ip, 10.0.0.1")
	badXFF.Header.Set("X-Real-IP", "8.8.8.8")
	badXFF.Header.Set("X-Forwarded-Proto", "https")
	if _, st, _ := ResolveClientIP(badXFF, cfg, app.ListenModePublic, false, false); st != http.StatusBadRequest {
		t.Fatalf("bad XFF status = %d, want 400", st)
	}

	// 3. XFF 全部跳数均属代理时回 400，不回退 X-Real-IP
	allProxy := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	allProxy.RemoteAddr = "127.0.0.1:4567"
	allProxy.Header.Set("X-Forwarded-For", "127.0.0.1, 10.0.0.2")
	allProxy.Header.Set("X-Real-IP", "8.8.8.8")
	allProxy.Header.Set("X-Forwarded-Proto", "https")
	if _, st, _ := ResolveClientIP(allProxy, cfg, app.ListenModePublic, false, false); st != http.StatusBadRequest {
		t.Fatalf("all-trusted XFF status = %d, want 400", st)
	}

	// 4. 仅无 XFF 时读取单跳 X-Real-IP
	onlyRealIP := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	onlyRealIP.RemoteAddr = "127.0.0.1:4567"
	onlyRealIP.Header.Set("X-Real-IP", "198.51.100.7")
	onlyRealIP.Header.Set("X-Forwarded-Proto", "https")
	infoReal, stReal, _ := ResolveClientIP(onlyRealIP, cfg, app.ListenModePublic, false, false)
	if stReal != 0 || infoReal.ClientIP.String() != "198.51.100.7" {
		t.Fatalf("X-Real-IP result = %+v status=%d", infoReal, stReal)
	}

	// 5. public 代理无 X-Forwarded-Proto: https 回 403
	noHTTPSProto := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	noHTTPSProto.RemoteAddr = "127.0.0.1:4567"
	noHTTPSProto.Header.Set("X-Real-IP", "198.51.100.7")
	noHTTPSProto.Header.Set("X-Forwarded-Proto", "http")
	if _, st, _ := ResolveClientIP(noHTTPSProto, cfg, app.ListenModePublic, false, false); st != http.StatusForbidden {
		t.Fatalf("missing https proto status = %d, want 403", st)
	}

	// 6. trustedProxies 含回环时：主端口永不授 DirectLocal，而 localPort 授 DirectLocal
	cfgLoop := app.Config{ListenMode: app.ListenModeLAN, TrustedProxies: []string{"127.0.0.1"}}
	onMain := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/app", nil)
	onMain.RemoteAddr = "127.0.0.1:9999"
	infoMain, _, _ := ResolveClientIP(onMain, cfgLoop, app.ListenModeLAN, false, false)
	if infoMain.DirectLocal || !infoMain.OnProxyMain {
		t.Fatalf("proxy main port should not be DirectLocal: %+v", infoMain)
	}
	onLocal := httptest.NewRequest("GET", "http://127.0.0.1:27334/api/app", nil)
	onLocal.RemoteAddr = "127.0.0.1:9999"
	infoLocal, _, _ := ResolveClientIP(onLocal, cfgLoop, app.ListenModeLAN, true, false)
	if !infoLocal.DirectLocal || infoLocal.Proxied {
		t.Fatalf("localPort request should be DirectLocal: %+v", infoLocal)
	}
}

func TestLANPrivateFilterAndAllowedHosts(t *testing.T) {
	allowed := []string{"127.0.0.1", "10.1.2.3", "172.16.0.5", "192.168.1.9", "100.64.5.6", "fc00::1", "fe80::1"}
	for _, s := range allowed {
		if !IsAllowedLANClient(netip.MustParseAddr(s)) {
			t.Errorf("IsAllowedLANClient(%s) = false, want true", s)
		}
	}
	rejected := []string{"8.8.8.8", "100.128.0.1", "64:ff9b::1.2.3.4", "64:ff9b:1::1", "2002:c000:0204::1", "2001::1"}
	for _, s := range rejected {
		if IsAllowedLANClient(netip.MustParseAddr(s)) {
			t.Errorf("IsAllowedLANClient(%s) = true, want false", s)
		}
	}

	cfg := app.Config{
		ListenMode:   app.ListenModePublic,
		AllowedHosts: []string{"panel.example.com:8443", "direct.example.com"},
	}
	if !isAllowedHostValue("panel.example.com:8443", cfg, app.ListenModePublic, false, true) {
		t.Fatal("exact non-standard port host should be allowed")
	}
	if isAllowedHostValue("panel.example.com", cfg, app.ListenModePublic, false, true) {
		t.Fatal("port 8443 entry must not match default 443 host")
	}
	if !isAllowedHostValue("direct.example.com:443", cfg, app.ListenModePublic, false, true) {
		t.Fatal("default port host should match explicit :443")
	}
	if isAllowedHostValue("evil.example.com", cfg, app.ListenModePublic, false, true) {
		t.Fatal("unlisted public host should be rejected")
	}
}

func TestLoginLimiterProgressionStrictModeAndBuckets(t *testing.T) {
	oldBase := app.Base
	oldReady := app.StorageReady()
	base := t.TempDir()
	app.Base = base
	app.SetStorageReady(true)
	_, _ = app.EnsureDataDir()
	t.Cleanup(func() {
		app.Base = oldBase
		app.SetStorageReady(oldReady)
	})

	lim := newLoginRateLimiter()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	lim.nowFn = func() time.Time { return now }

	// IPv6 /64 归一化：同 /64 下不同主机地址共享失败计数
	v6a := netip.MustParseAddr("2001:db8:1:2::1")
	v6b := netip.MustParseAddr("2001:db8:1:2::99")
	if NormalizeSourceKey(v6a) != NormalizeSourceKey(v6b) {
		t.Fatalf("IPv6 /64 keys differ: %s vs %s", NormalizeSourceKey(v6a), NormalizeSourceKey(v6b))
	}

	j1, b1, r1 := lim.RecordFailure(v6a, "Mozilla")
	if j1 < 500*time.Millisecond || j1 > 800*time.Millisecond || b1 || r1 != 0 {
		t.Fatalf("fail 1 unexpected: j=%v b=%v r=%d", j1, b1, r1)
	}
	j2, b2, r2 := lim.RecordFailure(v6b, "Mozilla")
	if j2 < 500*time.Millisecond || j2 > 800*time.Millisecond || b2 || r2 != 0 {
		t.Fatalf("fail 2 unexpected: j=%v b=%v r=%d", j2, b2, r2)
	}
	_, _, r3 := lim.RecordFailure(v6a, "Mozilla")
	if r3 != 5 {
		t.Fatalf("fail 3 retryAfter = %d, want 5", r3)
	}
	if ok, ra, _ := lim.CheckBeforeBcrypt(v6b); ok || ra != 5 {
		t.Fatalf("expected 5s cooldown, got ok=%v ra=%d", ok, ra)
	}
	now = now.Add(6 * time.Second)
	_, _, r4 := lim.RecordFailure(v6a, "Mozilla")
	if r4 != 15 {
		t.Fatalf("fail 4 retryAfter = %d, want 15", r4)
	}
	now = now.Add(16 * time.Second)
	_, b5, r5 := lim.RecordFailure(v6a, "Mozilla")
	if !b5 || r5 != int((15*time.Minute).Seconds()) {
		t.Fatalf("fail 5 want 15m ban, got banned=%v ra=%d", b5, r5)
	}

	// 封禁期间高频访问应聚合写入摘要而不产生海量日志
	for i := 0; i < 10; i++ {
		if ok, _, _ := lim.CheckBeforeBcrypt(v6a); ok {
			t.Fatal("banned IP must be denied")
		}
	}

	// 24 小时内累计 3 次 15m 封禁升级至 2 小时
	for round := 0; round < 2; round++ {
		now = now.Add(16 * time.Minute)
		for f := 0; f < 5; f++ {
			_, _, r := lim.RecordFailure(v6a, "Mozilla")
			if round == 1 && f == 4 && r != int((2*time.Hour).Seconds()) {
				t.Fatalf("3rd 15m ban in 24h want 2h (7200s), got %d", r)
			}
			now = now.Add(20 * time.Second)
		}
	}

	// 全局严防模式（5分钟 40 次失败）：未知 /24 受限，30 天熟客网段保持正常优先级
	goodIP := netip.MustParseAddr("198.51.100.10")
	lim.RecordSuccess(goodIP)
	for i := 0; i < 40; i++ {
		attacker := netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)})
		lim.RecordFailure(attacker, "bot")
	}
	unknownA := netip.MustParseAddr("203.0.113.10")
	unknownB := netip.MustParseAddr("203.0.113.20")
	for i := 0; i < 2; i++ {
		if ok, _, _ := lim.CheckBeforeBcrypt(unknownA); !ok {
			t.Fatalf("first 2 reqs in unknown /24 failed at %d", i)
		}
	}
	if ok, _, _ := lim.CheckBeforeBcrypt(unknownB); ok {
		t.Fatal("strict mode must rate-limit /24 bucket across IPs")
	}
	if ok, _, _ := lim.CheckBeforeBcrypt(goodIP); !ok {
		t.Fatal("known-good 30d subnet must remain prioritized under strict mode")
	}

	// 检查审计日志 500 行环形封顶与 0600 权限
	for i := 0; i < 530; i++ {
		appendAuthAudit(AuthAuditEvent{Event: "login_failed", IP: "203.0.113.1", Device: "test"})
	}
	evs := readAuthAuditEvents()
	if len(evs) > authAuditMaxLines {
		t.Fatalf("audit ring size = %d, exceeds max %d", len(evs), authAuditMaxLines)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(auditLogPath())
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("auth-audit.jsonl mode = %o, want 0600", st.Mode().Perm())
		}
	}
}

func TestSessionHardeningSingleSourceCookieAndSSECancel(t *testing.T) {
	env := newSecurityEnv(t)
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = hash
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 登录并验证返回不含密码明文且 sessions.json 只存 SHA-256 哈希
	loginReq := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	loginReq.RemoteAddr = "192.168.1.50:5555"
	loginReq.Host = "192.168.1.10:27333"
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", "http://192.168.1.10:27333")
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, loginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body.String())
	}
	var httpCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			httpCookie = c
		}
	}
	if httpCookie == nil {
		t.Fatal("expected amh_session cookie on HTTP LAN")
	}

	diskBytes, err := os.ReadFile(sessionsFilePath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(diskBytes, []byte(httpCookie.Value)) {
		t.Fatal("sessions.json MUST NOT contain plaintext raw session token")
	}
	sum := sha256.Sum256([]byte(httpCookie.Value))
	if !bytes.Contains(diskBytes, []byte(hex.EncodeToString(sum[:]))) {
		t.Fatal("sessions.json must store SHA-256 hex digest of session token")
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(sessionsFilePath())
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("sessions.json perm=%o want 0600", st.Mode().Perm())
		}
	}

	// 单源 Cookie 边界：开启 public 或 HTTPS 时彻底忽略 amh_session，只认 __Host-minedeck_session
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"panel.example.com"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModePublic
	hijackReq := httptest.NewRequest("GET", "https://panel.example.com/api/app", nil)
	hijackReq.RemoteAddr = "127.0.0.1:4567"
	hijackReq.Host = "panel.example.com"
	hijackReq.Header.Set("X-Forwarded-For", "198.51.100.22")
	hijackReq.Header.Set("X-Forwarded-Proto", "https")
	hijackReq.AddCookie(httpCookie) // 带明文 amh_session 试图跨源利用
	hijackRec := httptest.NewRecorder()
	env.h.ServeHTTP(hijackRec, hijackReq)
	if hijackRec.Code != http.StatusUnauthorized {
		t.Fatalf("public HTTPS must ignore amh_session, got %d", hijackRec.Code)
	}

	// 验证 __Host-minedeck_session 在 public HTTPS 下正常鉴权
	httpsLogin := httptest.NewRequest("POST", "https://panel.example.com/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	httpsLogin.RemoteAddr = "127.0.0.1:4567"
	httpsLogin.Host = "panel.example.com"
	httpsLogin.Header.Set("X-Forwarded-For", "198.51.100.22")
	httpsLogin.Header.Set("X-Forwarded-Proto", "https")
	httpsLogin.Header.Set("Content-Type", "application/json")
	httpsLogin.Header.Set("Origin", "https://panel.example.com")
	httpsLoginRec := httptest.NewRecorder()
	env.h.ServeHTTP(httpsLoginRec, httpsLogin)
	if httpsLoginRec.Code != http.StatusOK {
		t.Fatalf("https login status=%d body=%s", httpsLoginRec.Code, httpsLoginRec.Body.String())
	}
	var hostCookie *http.Cookie
	for _, c := range httpsLoginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTPS {
			hostCookie = c
		}
	}
	if hostCookie == nil || !hostCookie.Secure {
		t.Fatalf("expected Secure __Host-minedeck_session cookie, got %+v", hostCookie)
	}
	var lr struct {
		Data struct {
			SessionID string `json:"sessionId"`
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(httpsLoginRec.Body.Bytes(), &lr)

	// 验证连续 5 次当前密码验证失败立即吊销会话并切断该会话名下所有 SSE
	var sseCancelled atomic.Bool
	unreg := sessions.RegisterSSE(lr.Data.SessionID, false, func() { sseCancelled.Store(true) })
	defer unreg()

	for i := 0; i < 4; i++ {
		if err := sessions.VerifyCurrentPassword(lr.Data.SessionID, "WrongPass!123", "198.51.100.22", "UA"); err == nil {
			t.Fatal("wrong password should error")
		}
		if sseCancelled.Load() {
			t.Fatalf("SSE should not cancel before 5th failure (step %d)", i)
		}
	}
	if err := sessions.VerifyCurrentPassword(lr.Data.SessionID, "WrongPass!123", "198.51.100.22", "UA"); err == nil {
		t.Fatal("5th wrong password should error and revoke")
	}
	if !sseCancelled.Load() {
		t.Fatal("5th bad currentPassword must immediately cancel session SSE")
	}

	// 验证踢除设备同样立即断开对应 SSE，并达到 20 设备上限淘汰最旧设备
	var hooked bool
	populateRemoteCaller = func(c *ops.Caller, sid string, remoteAdmin bool, fn func(string) error) {
		hooked = sid != "" && remoteAdmin && fn != nil
	}
	var oldestCancelled atomic.Bool
	_, tok1 := sessions.Create("198.51.100.1", "UA-1", false)
	rec1, _ := sessions.Authenticate(tok1, "198.51.100.1")
	unreg1 := sessions.RegisterSSE(rec1.ID, false, func() { oldestCancelled.Store(true) })
	defer unreg1()

	// callerOf hook 测试
	probeReq := httptest.NewRequest("GET", "https://panel.example.com/api/app", nil)
	probeReq.RemoteAddr = "127.0.0.1:4567"
	probeReq.Host = "panel.example.com"
	probeReq.Header.Set("X-Forwarded-For", "198.51.100.1")
	probeReq.Header.Set("X-Forwarded-Proto", "https")
	probeReq.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: tok1})
	probeRec := httptest.NewRecorder()
	env.h.ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK || !hooked {
		t.Fatalf("session auth / populateRemoteCaller hook failed: code=%d hooked=%v", probeRec.Code, hooked)
	}

	// 创建 20 个后续会话触发淘汰最旧会话 rec1
	for i := 0; i < sessionMaxActive; i++ {
		sessions.Create("198.51.100.2", "UA-next", false)
	}
	if !oldestCancelled.Load() {
		t.Fatal("exceeding 20 active sessions must evict oldest session and cancel its SSE")
	}
	if _, ok := sessions.Authenticate(tok1, "198.51.100.1"); ok {
		t.Fatal("evicted session should no longer authenticate")
	}

	// 审计日志绝不能泄露提交过的错误或正确密码明文
	auditBytes, _ := os.ReadFile(auditLogPath())
	if bytes.Contains(auditBytes, []byte(testStrongPass)) || bytes.Contains(auditBytes, []byte("WrongPass!123")) {
		t.Fatal("audit log leaked password plaintext")
	}
}

func TestSecurityHeadersCSRFCrossSiteOriginAndNoQueryToken(t *testing.T) {
	env := newSecurityEnv(t)
	tok := getLocalToken()

	// 1. 彻底废除 /api/* ?token=
	qReq := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/app?token="+tok, nil)
	qReq.RemoteAddr = "127.0.0.1:50001"
	qReq.Host = "127.0.0.1:27333"
	qRec := httptest.NewRecorder()
	env.h.ServeHTTP(qRec, qReq)
	if qRec.Code != http.StatusUnauthorized {
		t.Fatalf("?token= must be rejected with 401, got %d", qRec.Code)
	}

	// 2. 直连回环 X-Token 下发 amh_local_media Cookie，仅允许白名单只读流且拦截 cross-site/same-site
	xReq := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/app", nil)
	xReq.RemoteAddr = "127.0.0.1:50001"
	xReq.Host = "127.0.0.1:27333"
	xReq.Header.Set("X-Token", tok)
	xRec := httptest.NewRecorder()
	env.h.ServeHTTP(xRec, xReq)
	if xRec.Code != http.StatusOK {
		t.Fatalf("direct local X-Token expected 200, got %d", xRec.Code)
	}
	var mediaCookie *http.Cookie
	for _, c := range xRec.Result().Cookies() {
		if c.Name == localMediaCookieName {
			mediaCookie = c
		}
	}
	if mediaCookie == nil || !mediaCookie.HttpOnly || mediaCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected HttpOnly SameSite=Lax amh_local_media cookie, got %+v", mediaCookie)
	}

	// amh_local_media 不可用于普通 /api/app
	notStream := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/app", nil)
	notStream.RemoteAddr = "127.0.0.1:50001"
	notStream.Host = "127.0.0.1:27333"
	notStream.AddCookie(mediaCookie)
	notStreamRec := httptest.NewRecorder()
	env.h.ServeHTTP(notStreamRec, notStream)
	if notStreamRec.Code != http.StatusUnauthorized {
		t.Fatalf("amh_local_media must not grant access to /api/app, got %d", notStreamRec.Code)
	}

	// amh_local_media 在 cross-site 下拒绝访问 SSE /mcp/events
	crossSSE := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/mcp/events", nil)
	crossSSE.RemoteAddr = "127.0.0.1:50001"
	crossSSE.Host = "127.0.0.1:27333"
	crossSSE.AddCookie(mediaCookie)
	crossSSE.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSSERec := httptest.NewRecorder()
	env.h.ServeHTTP(crossSSERec, crossSSE)
	if crossSSERec.Code != http.StatusForbidden {
		t.Fatalf("cross-site amh_local_media SSE expected 403, got %d", crossSSERec.Code)
	}

	// amh_local_media 在 same-origin 下可连 SSE 且输出 X-Accel-Buffering: no
	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest("GET", "http://127.0.0.1:27333/api/mcp/events", nil).WithContext(sseCtx)
	sseReq.RemoteAddr = "127.0.0.1:50001"
	sseReq.Host = "127.0.0.1:27333"
	sseReq.AddCookie(mediaCookie)
	sseReq.Header.Set("Sec-Fetch-Site", "same-origin")
	sseRec := httptest.NewRecorder()
	go func() {
		time.Sleep(40 * time.Millisecond)
		sseCancel()
	}()
	env.h.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK || sseRec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("SSE /api/mcp/events code=%d X-Accel-Buffering=%q", sseRec.Code, sseRec.Header().Get("X-Accel-Buffering"))
	}

	// 3. 未登录禁访 /bg/{name}
	bgUnauth := httptest.NewRequest("GET", "http://127.0.0.1:27333/bg/wall.png", nil)
	bgUnauth.RemoteAddr = "127.0.0.1:50001"
	bgUnauth.Host = "127.0.0.1:27333"
	bgUnauthRec := httptest.NewRecorder()
	env.h.ServeHTTP(bgUnauthRec, bgUnauth)
	if bgUnauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /bg/wall.png expected 401, got %d", bgUnauthRec.Code)
	}
	bgMedia := httptest.NewRequest("GET", "http://127.0.0.1:27333/bg/wall.png", nil)
	bgMedia.RemoteAddr = "127.0.0.1:50001"
	bgMedia.Host = "127.0.0.1:27333"
	bgMedia.AddCookie(mediaCookie)
	bgMediaRec := httptest.NewRecorder()
	env.h.ServeHTTP(bgMediaRec, bgMedia)
	if bgMediaRec.Code != http.StatusOK {
		t.Fatalf("amh_local_media /bg/wall.png expected 200, got %d", bgMediaRec.Code)
	}

	// 4. 开启远程会话题测 Origin 端口校验、Content-Type 415 与无体 POST CSRF
	hash, _ := app.HashAccessPassword(testStrongPass)
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = hash
		return nil
	})
	badPortLogin := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	badPortLogin.RemoteAddr = "192.168.1.20:5555"
	badPortLogin.Host = "192.168.1.10:27333"
	badPortLogin.Header.Set("Content-Type", "application/json")
	badPortLogin.Header.Set("Origin", "http://192.168.1.10:9999")
	badPortRec := httptest.NewRecorder()
	env.h.ServeHTTP(badPortRec, badPortLogin)
	if badPortRec.Code != http.StatusForbidden {
		t.Fatalf("Origin port mismatch expected 403, got %d", badPortRec.Code)
	}

	badCT := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	badCT.RemoteAddr = "192.168.1.20:5555"
	badCT.Host = "192.168.1.10:27333"
	badCT.Header.Set("Content-Type", "text/plain")
	badCT.Header.Set("Origin", "http://192.168.1.10:27333")
	badCTRec := httptest.NewRecorder()
	env.h.ServeHTTP(badCTRec, badCT)
	if badCTRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain login expected 415, got %d", badCTRec.Code)
	}

	// 正常登录拿 Cookie + CSRF
	goodLogin := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	goodLogin.RemoteAddr = "192.168.1.20:5555"
	goodLogin.Host = "192.168.1.10:27333"
	goodLogin.Header.Set("Content-Type", "application/json")
	goodLogin.Header.Set("Origin", "http://192.168.1.10:27333")
	goodLoginRec := httptest.NewRecorder()
	env.h.ServeHTTP(goodLoginRec, goodLogin)
	if goodLoginRec.Code != http.StatusOK {
		t.Fatalf("login code=%d body=%s", goodLoginRec.Code, goodLoginRec.Body.String())
	}
	var sessCookie *http.Cookie
	for _, c := range goodLoginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			sessCookie = c
		}
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(goodLoginRec.Body.Bytes(), &lr)

	// 无体 POST /api/logout 缺 X-CSRF-Token 必拒 403
	noCSRFLogout := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/logout", nil)
	noCSRFLogout.RemoteAddr = "192.168.1.20:5555"
	noCSRFLogout.Host = "192.168.1.10:27333"
	noCSRFLogout.Header.Set("Origin", "http://192.168.1.10:27333")
	noCSRFLogout.AddCookie(sessCookie)
	noCSRFRec := httptest.NewRecorder()
	env.h.ServeHTTP(noCSRFRec, noCSRFLogout)
	if noCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("empty POST without X-CSRF-Token expected 403, got %d", noCSRFRec.Code)
	}

	okLogout := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/logout", nil)
	okLogout.RemoteAddr = "192.168.1.20:5555"
	okLogout.Host = "192.168.1.10:27333"
	okLogout.Header.Set("Origin", "http://192.168.1.10:27333")
	okLogout.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	okLogout.AddCookie(sessCookie)
	okLogoutRec := httptest.NewRecorder()
	env.h.ServeHTTP(okLogoutRec, okLogout)
	if okLogoutRec.Code != http.StatusOK {
		t.Fatalf("logout with CSRF expected 200, got %d", okLogoutRec.Code)
	}
}

func TestModpackJSONLocalOnlyAndTransferDownloadSecurity(t *testing.T) {
	env := newSecurityEnv(t)
	hash, _ := app.HashAccessPassword(testStrongPass)
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = hash
		return nil
	})

	rec, rawTok := sessions.Create("192.168.1.30", "Browser", false)
	cookie := &http.Cookie{Name: sessionCookieHTTP, Value: rawTok}

	// 1. 远程会话访问 /api/import/modpack/upload：使用允许远程的测试注册表验证 web 层对 JSON {path} 锁死 c.Local，multipart 放行
	scanReg := ops.NewRegistry(nil)
	scanReg.Register(&ops.Op{
		Name:      "instance.import.scan",
		Title:     "扫描整合包",
		Level:     ops.HumanOnly,
		LocalOnly: false,
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			return map[string]any{"ok": true}, nil
		},
	})
	scanH := New(env.mgr, env.tun, scanReg, env.asst)

	jsonUp := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/import/modpack/upload", strings.NewReader(`{"path":"server-pack.zip"}`))
	jsonUp.RemoteAddr = "192.168.1.30:4444"
	jsonUp.Host = "192.168.1.10:27333"
	jsonUp.Header.Set("Content-Type", "application/json")
	jsonUp.Header.Set("Origin", "http://192.168.1.10:27333")
	jsonUp.Header.Set("X-CSRF-Token", rec.CSRFToken)
	jsonUp.AddCookie(cookie)
	jsonUpRec := httptest.NewRecorder()
	scanH.ServeHTTP(jsonUpRec, jsonUp)
	if jsonUpRec.Code != http.StatusForbidden {
		t.Fatalf("remote JSON {path} upload expected 403, got %d body=%s", jsonUpRec.Code, jsonUpRec.Body.String())
	}

	// 远程会话 multipart 上传：缺有效 csrf 返回 403，带有效 csrf 放行到上传解析（不触发 403）
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "bad.zip")
	_, _ = fw.Write([]byte("not-a-real-zip"))
	_ = mw.Close()

	mpNoCSRF := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/import/modpack/upload", bytes.NewReader(mpBuf.Bytes()))
	mpNoCSRF.RemoteAddr = "192.168.1.30:4444"
	mpNoCSRF.Host = "192.168.1.10:27333"
	mpNoCSRF.Header.Set("Content-Type", mw.FormDataContentType())
	mpNoCSRF.Header.Set("Origin", "http://192.168.1.10:27333")
	mpNoCSRF.AddCookie(cookie)
	mpNoCSRFRec := httptest.NewRecorder()
	scanH.ServeHTTP(mpNoCSRFRec, mpNoCSRF)
	if mpNoCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("multipart without X-CSRF-Token expected 403, got %d", mpNoCSRFRec.Code)
	}

	mpOK := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/import/modpack/upload", bytes.NewReader(mpBuf.Bytes()))
	mpOK.RemoteAddr = "192.168.1.30:4444"
	mpOK.Host = "192.168.1.10:27333"
	mpOK.Header.Set("Content-Type", mw.FormDataContentType())
	mpOK.Header.Set("Origin", "http://192.168.1.10:27333")
	mpOK.Header.Set("X-CSRF-Token", rec.CSRFToken)
	mpOK.AddCookie(cookie)
	mpOKRec := httptest.NewRecorder()
	scanH.ServeHTTP(mpOKRec, mpOK)
	if mpOKRec.Code == http.StatusForbidden || mpOKRec.Code == http.StatusUnauthorized {
		t.Fatalf("remote multipart with CSRF must not return 401/403, got %d body=%s", mpOKRec.Code, mpOKRec.Body.String())
	}

	// 2. GET /api/transfer/download/{taskId} 白名单与 24h 清理校验
	transferDir := filepath.Join(app.CacheDir, "transfer")
	if err := os.MkdirAll(transferDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(transferDir, "stale.mdpack")
	_ = os.WriteFile(staleFile, []byte("old"), 0o644)
	staleTime := time.Now().Add(-25 * time.Hour)
	_ = os.Chtimes(staleFile, staleTime, staleTime)

	okFile := filepath.Join(transferDir, "pack-ok.mdpack")
	_ = os.WriteFile(okFile, []byte("MDPACK_STREAM_DATA"), 0o644)
	tkOK, _ := env.mgr.Tasks.New("导出交接包", []string{"导出"})
	tkOK.SetKind("transfer-out")
	tkOK.Finish(okFile)

	outsideFile := filepath.Join(t.TempDir(), "secret.mdpack")
	_ = os.WriteFile(outsideFile, []byte("OUTSIDE"), 0o644)
	tkOut, _ := env.mgr.Tasks.New("本机导出交接包", []string{"导出"})
	tkOut.SetKind("transfer-out")
	tkOut.Finish(outsideFile)

	// 合法下载
	dlReq := httptest.NewRequest("GET", "http://192.168.1.10:27333/api/transfer/download/"+tkOK.ID(), nil)
	dlReq.RemoteAddr = "192.168.1.30:4444"
	dlReq.Host = "192.168.1.10:27333"
	dlReq.AddCookie(cookie)
	dlReq.Header.Set("Sec-Fetch-Site", "same-origin")
	dlRec := httptest.NewRecorder()
	env.h.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || dlRec.Body.String() != "MDPACK_STREAM_DATA" {
		t.Fatalf("transfer download code=%d body=%q", dlRec.Code, dlRec.Body.String())
	}
	if _, err := os.Stat(staleFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected >24h stale transfer file cleaned up, err=%v", err)
	}

	// 受控目录外文件拦截 403
	outReq := httptest.NewRequest("GET", "http://192.168.1.10:27333/api/transfer/download/"+tkOut.ID(), nil)
	outReq.RemoteAddr = "192.168.1.30:4444"
	outReq.Host = "192.168.1.10:27333"
	outReq.AddCookie(cookie)
	outRec := httptest.NewRecorder()
	env.h.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusForbidden {
		t.Fatalf("transfer file outside cache dir expected 403, got %d", outRec.Code)
	}
}

func TestLocalTokenFilePermissionEnforcement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Fstat permission enforcement applies on Unix")
	}
	_ = newSecurityEnv(t)
	tok1, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	p := LocalTokenFile()
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLocalTokenForCLI(app.Base); err == nil {
		t.Fatal("ReadLocalTokenForCLI must refuse 0644 token file")
	}
	tok2, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	if tok2 == tok1 {
		t.Fatal("LoadOrCreateLocalToken must regenerate token after insecure permissions")
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("regenerated local.token mode=%o, want 0600", st.Mode().Perm())
	}
}

func TestMCPForwardingHeaderBlocked(t *testing.T) {
	env := newSecurityEnv(t)
	req := httptest.NewRequest("POST", "http://127.0.0.1:27333/mcp", strings.NewReader(`{}`))
	req.RemoteAddr = "127.0.0.1:4567"
	req.Host = "127.0.0.1:27333"
	req.Header.Set("Authorization", "Bearer "+getLocalToken())
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("/mcp with X-Forwarded-For expected 403, got %d body=%s", rec.Code, rec.Body.String())
	}
}
