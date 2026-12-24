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
	"fmt"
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
	"sync"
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

type memMCPKeys struct {
	mu   sync.Mutex
	vals map[string]string
}

func (k *memMCPKeys) Get(name string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.vals[name], nil
}

func (k *memMCPKeys) Set(name, plain string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.vals == nil {
		k.vals = map[string]string{}
	}
	k.vals[name] = plain
	return nil
}

func (k *memMCPKeys) State(name string) (bool, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.vals[name] != "", false
}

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
	oldMode, oldLocalPort, oldAdminPort, oldTLS, oldLoop := app.RuntimeListenMode, app.RuntimeLocalPort, app.LocalAdminPort(), app.RuntimeTLS, app.RuntimeTrustLoopbackProx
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
		app.SetLocalAdminPort(oldAdminPort)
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
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(base, "data", "ai"), Keys: app.Secrets(), HTTP: nd.client(), Mirrors: dl.PriceMirrors})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	asst := catalog.NewAssistant(reg, aiSvc, getLocalToken())
	mcpSvc := mcp.New(mcp.Options{
		Ops:     reg,
		Dir:     mcp.DataDir(base),
		Keys:    &memMCPKeys{},
		Redact:  catalog.NewRedactor(getLocalToken(), aiSvc),
		Version: app.Version,
	})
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

	// 检查三池隔离审计日志上限（每池 authAuditPoolMax 条，三池合计最多 3*authAuditPoolMax 条）与 0600 权限
	for i := 0; i < 530; i++ {
		appendAuthAudit(AuthAuditEvent{Event: "login_failed", IP: "203.0.113.1", Device: "test"})
	}
	evs := readAuthAuditEvents()
	if len(evs) > 3*authAuditPoolMax {
		t.Fatalf("audit ring size = %d, exceeds max %d", len(evs), 3*authAuditPoolMax)
	}
	failPoolCount := 0
	for _, ev := range evs {
		if ev.Event != "login_success" && ev.Event != "logout" && ev.Event != "password_reset" &&
			ev.Event != "session_kicked" && ev.Event != "session_revoked" &&
			ev.Event != "ban_triggered" && ev.Event != "ban_suppressed_summary" {
			failPoolCount++
		}
	}
	if failPoolCount > authAuditPoolMax {
		t.Fatalf("audit fail pool size = %d, exceeds max %d", failPoolCount, authAuditPoolMax)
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
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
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
	restoreLinux := app.SetLinuxHeadlessForTest(true)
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
	restoreLinux()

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
	wantMediaCookieName := localMediaCookieName + "_27333"
	var mediaCookie *http.Cookie
	for _, c := range xRec.Result().Cookies() {
		if c.Name == wantMediaCookieName {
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

	// 2. GET /api/transfer/download/{taskId} 白名单、非 Linux 403 与 remote-downloads 24h 清理校验
	transferDir := filepath.Join(app.CacheDir, "transfer")
	remoteDownloadsDir := filepath.Join(transferDir, "remote-downloads")
	if err := os.MkdirAll(remoteDownloadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleTime := time.Now().Add(-25 * time.Hour)
	staleDefaultFile := filepath.Join(transferDir, "keep-default-stale.mdpack")
	_ = os.WriteFile(staleDefaultFile, []byte("keep-old"), 0o644)
	_ = os.Chtimes(staleDefaultFile, staleTime, staleTime)

	staleRemoteFile := filepath.Join(remoteDownloadsDir, "stale-remote.mdpack")
	_ = os.WriteFile(staleRemoteFile, []byte("old-remote"), 0o644)
	_ = os.Chtimes(staleRemoteFile, staleTime, staleTime)

	okFile := filepath.Join(remoteDownloadsDir, "pack-ok.mdpack")
	_ = os.WriteFile(okFile, []byte("MDPACK_STREAM_DATA"), 0o644)
	tkOK, _ := env.mgr.Tasks.New("导出交接包", []string{"导出"})
	tkOK.SetKind("transfer-out")
	tkOK.Finish(okFile)

	outsideFile := filepath.Join(t.TempDir(), "secret.mdpack")
	_ = os.WriteFile(outsideFile, []byte("OUTSIDE"), 0o644)
	tkOut, _ := env.mgr.Tasks.New("本机导出交接包", []string{"导出"})
	tkOut.SetKind("transfer-out")
	tkOut.Finish(outsideFile)

	// 非 Linux 局域网普通会话（Local=false, RemoteAdmin=false）下载必得 403
	restoreNonLinux := app.SetLinuxHeadlessForTest(false)
	winDLReq := httptest.NewRequest("GET", "http://192.168.1.10:27333/api/transfer/download/"+tkOK.ID(), nil)
	winDLReq.RemoteAddr = "192.168.1.30:4444"
	winDLReq.Host = "192.168.1.10:27333"
	winDLReq.AddCookie(cookie)
	winDLReq.Header.Set("Sec-Fetch-Site", "same-origin")
	winDLRec := httptest.NewRecorder()
	env.h.ServeHTTP(winDLRec, winDLReq)
	restoreNonLinux()
	if winDLRec.Code != http.StatusForbidden {
		t.Fatalf("non-Linux LAN transfer download expected 403, got %d body=%s", winDLRec.Code, winDLRec.Body.String())
	}

	// Linux 远程管理员（RemoteAdmin=true）合法下载：放行 200，仅清理 remote-downloads 中 >24h 旧包，绝不误删默认目录
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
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
	if _, err := os.Stat(staleDefaultFile); err != nil {
		t.Fatalf("default cache/transfer stale file must never be auto-deleted, err=%v", err)
	}
	if _, err := os.Stat(staleRemoteFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected >24h stale file in remote-downloads cleaned up, err=%v", err)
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
	if err := env.mcp.SetEnabled(true); err != nil {
		t.Fatalf("enable MCP failed: %v", err)
	}
	mcpTok, err := env.mcp.Token()
	if err != nil || mcpTok == "" {
		t.Fatalf("get real MCP token failed: tok=%q err=%v", mcpTok, err)
	}

	const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"sec-test","version":"1.0"}}}`
	doMCP := func(targetURL, remoteAddr, host string, hdrs map[string]string, ctxWrap func(context.Context) context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", targetURL, strings.NewReader(initBody))
		if ctxWrap != nil {
			req = req.WithContext(ctxWrap(req.Context()))
		}
		req.RemoteAddr = remoteAddr
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+mcpTok)
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		env.h.ServeHTTP(rec, req)
		return rec
	}

	// 1. 基线正向：启用 MCP 且凭真实 MCP 令牌直连回环 POST /mcp 必须返回 200
	okRec := doMCP("http://127.0.0.1:27333/mcp", "127.0.0.1:4567", "127.0.0.1:27333", nil, nil)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"result"`) {
		t.Fatalf("direct local /mcp initialize expected 200 with result, got %d body=%s", okRec.Code, okRec.Body.String())
	}

	// 2. 携带转发头经网关访问 /mcp 必须 403 且明确包含「禁止经反向代理访问」
	fwdRec := doMCP("http://127.0.0.1:27333/mcp", "127.0.0.1:4567", "127.0.0.1:27333", map[string]string{
		"X-Forwarded-For": "203.0.113.9",
	}, nil)
	if fwdRec.Code != http.StatusForbidden || !strings.Contains(fwdRec.Body.String(), "禁止经反向代理访问") {
		t.Fatalf("/mcp with X-Forwarded-For expected 403 proxy-block message, got %d body=%s", fwdRec.Code, fwdRec.Body.String())
	}

	// 3. 直接调用 mcp.Service.ServeHTTP 带转发头同样必须 403（防止仅删 mcp/http.go:71 逃逸）
	directMCPReq := httptest.NewRequest("POST", "http://127.0.0.1:27333/mcp", strings.NewReader(initBody))
	directMCPReq.RemoteAddr = "127.0.0.1:4567"
	directMCPReq.Host = "127.0.0.1:27333"
	directMCPReq.Header.Set("Content-Type", "application/json")
	directMCPReq.Header.Set("Authorization", "Bearer "+mcpTok)
	directMCPReq.Header.Set("X-Forwarded-For", "203.0.113.9")
	directMCPRec := httptest.NewRecorder()
	env.mcp.ServeHTTP(directMCPRec, directMCPReq)
	if directMCPRec.Code != http.StatusForbidden || !strings.Contains(directMCPRec.Body.String(), "禁止经反向代理访问") {
		t.Fatalf("direct mcp.ServeHTTP with X-Forwarded-For expected 403 proxy-block message, got %d body=%s", directMCPRec.Code, directMCPRec.Body.String())
	}

	// 4. 开启 public + trustedProxies 含回环：主端口（无论是否带转发头）一律 403 禁止经反代访问，仅 localPort 与 local.sock 返回 200
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.AccessPasswordHash = hash
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"panel.example.com"}
		c.LocalPort = 27334
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModePublic

	mainNoFwd := doMCP("http://127.0.0.1:27333/mcp", "127.0.0.1:4567", "127.0.0.1:27333", nil, nil)
	if mainNoFwd.Code != http.StatusForbidden || !strings.Contains(mainNoFwd.Body.String(), "禁止经反向代理访问") {
		t.Fatalf("loopback-proxy main port /mcp (no fwd) expected 403 proxy-block, got %d body=%s", mainNoFwd.Code, mainNoFwd.Body.String())
	}

	mainWithFwd := doMCP("https://panel.example.com/mcp", "127.0.0.1:4567", "127.0.0.1:27333", map[string]string{
		"X-Forwarded-For":   "203.0.113.9",
		"X-Forwarded-Proto": "https",
	}, nil)
	if mainWithFwd.Code != http.StatusForbidden || !strings.Contains(mainWithFwd.Body.String(), "禁止经反向代理访问") {
		t.Fatalf("loopback-proxy main port /mcp (with fwd) expected 403 proxy-block, got %d body=%s", mainWithFwd.Code, mainWithFwd.Body.String())
	}

	localPortOK := doMCP("http://127.0.0.1:27334/mcp", "127.0.0.1:4567", "127.0.0.1:27334", nil, WithLocalPort)
	if localPortOK.Code != http.StatusOK || !strings.Contains(localPortOK.Body.String(), `"result"`) {
		t.Fatalf("localPort /mcp in public mode expected 200, got %d body=%s", localPortOK.Code, localPortOK.Body.String())
	}

	localPortFwd := doMCP("http://127.0.0.1:27334/mcp", "127.0.0.1:4567", "127.0.0.1:27334", map[string]string{
		"X-Forwarded-For": "203.0.113.9",
	}, WithLocalPort)
	if localPortFwd.Code != http.StatusForbidden || !strings.Contains(localPortFwd.Body.String(), "禁止经反向代理访问") {
		t.Fatalf("localPort /mcp with forwarding header expected 403 proxy-block, got %d body=%s", localPortFwd.Code, localPortFwd.Body.String())
	}

	localSockOK := doMCP("http://localhost/mcp", "@", "localhost", nil, mcp.WithLocalSocket)
	if localSockOK.Code != http.StatusOK || !strings.Contains(localSockOK.Body.String(), `"result"`) {
		t.Fatalf("local.sock /mcp in public mode expected 200, got %d body=%s", localSockOK.Code, localSockOK.Body.String())
	}
}

func TestPublicModeDirectLocalExemptions(t *testing.T) {
	env := newSecurityEnv(t)
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.AccessPasswordHash = hash
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"panel.example.com"}
		c.LocalPort = 27334
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModePublic
	tok := CurrentLocalToken()

	// 1. 外部明文 HTTP 在 public 模式下必须 403
	extHTTP := httptest.NewRequest("GET", "http://panel.example.com/api/app", nil)
	extHTTP.RemoteAddr = "198.51.100.22:5555"
	extHTTP.Host = "panel.example.com"
	extRec := httptest.NewRecorder()
	env.h.ServeHTTP(extRec, extHTTP)
	if extRec.Code != http.StatusForbidden {
		t.Fatalf("public mode external HTTP expected 403, got %d body=%s", extRec.Code, extRec.Body.String())
	}

	// 2. localPort 明文回环带有效 X-Token 必须放行 200 并授 local=true
	lpReq := httptest.NewRequest("GET", "http://127.0.0.1:27334/api/app", nil)
	lpReq = lpReq.WithContext(WithLocalPort(lpReq.Context()))
	lpReq.RemoteAddr = "127.0.0.1:54321"
	lpReq.Host = "127.0.0.1:27334"
	lpReq.Header.Set("X-Token", tok)
	lpRec := httptest.NewRecorder()
	env.h.ServeHTTP(lpRec, lpReq)
	if lpRec.Code != http.StatusOK || !strings.Contains(lpRec.Body.String(), `"local":true`) {
		t.Fatalf("public mode localPort /api/app expected 200 local=true, got %d body=%s", lpRec.Code, lpRec.Body.String())
	}

	// 3. localPort 仍禁访 /_local/*（须走 local.sock）
	lpLocal := httptest.NewRequest("POST", "http://127.0.0.1:27334/_local/auth-unban", strings.NewReader(`{"target":"all"}`))
	lpLocal = lpLocal.WithContext(WithLocalPort(lpLocal.Context()))
	lpLocal.RemoteAddr = "127.0.0.1:54321"
	lpLocal.Host = "127.0.0.1:27334"
	lpLocal.Header.Set("Content-Type", "application/json")
	lpLocal.Header.Set("X-Token", tok)
	lpLocalRec := httptest.NewRecorder()
	env.h.ServeHTTP(lpLocalRec, lpLocal)
	if lpLocalRec.Code != http.StatusForbidden {
		t.Fatalf("TCP localPort must not access /_local/*, got %d body=%s", lpLocalRec.Code, lpLocalRec.Body.String())
	}

	// 4. localPort 带转发头时丧失 DirectLocal，在 public 模式明文 HTTP 必回 403
	lpFwd := httptest.NewRequest("GET", "http://127.0.0.1:27334/api/app", nil)
	lpFwd = lpFwd.WithContext(WithLocalPort(lpFwd.Context()))
	lpFwd.RemoteAddr = "127.0.0.1:54321"
	lpFwd.Host = "127.0.0.1:27334"
	lpFwd.Header.Set("X-Token", tok)
	lpFwd.Header.Set("X-Forwarded-For", "198.51.100.22")
	lpFwdRec := httptest.NewRecorder()
	env.h.ServeHTTP(lpFwdRec, lpFwd)
	if lpFwdRec.Code != http.StatusForbidden {
		t.Fatalf("public mode localPort with X-Forwarded-For expected 403, got %d body=%s", lpFwdRec.Code, lpFwdRec.Body.String())
	}

	// 5. local.sock 明文 Unix 域套接字在 public 模式下可正常调用 /_local/auth-unban、/_local/config、/_local/tls-regen
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/_local/auth-unban", `{"target":"all"}`},
		{"/_local/config", `{"allowLocalAiUrl":true}`},
		{"/_local/tls-regen", `{"hosts":[],"lan":false,"port":27333,"force":true}`},
	} {
		sReq := httptest.NewRequest("POST", "http://localhost"+tc.path, strings.NewReader(tc.body))
		sReq = sReq.WithContext(mcp.WithLocalSocket(sReq.Context()))
		sReq.RemoteAddr = "@"
		sReq.Host = "localhost"
		sReq.Header.Set("Content-Type", "application/json")
		sReq.Header.Set("X-Token", tok)
		sRec := httptest.NewRecorder()
		env.h.ServeHTTP(sRec, sReq)
		if sRec.Code != http.StatusOK {
			t.Fatalf("public mode local.sock %s expected 200, got %d body=%s", tc.path, sRec.Code, sRec.Body.String())
		}
	}
	if !app.GetConfig().AllowLocalAIURL {
		t.Fatal("expected /_local/config to persist AllowLocalAIURL=true")
	}
}

func TestLANModeAlwaysEnforcesPrivateGateEvenWithHTTPS(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	env := newSecurityEnv(t)
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = hash
		c.TrustedProxies = []string{"127.0.0.1"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModeLAN
	app.RuntimeTLS = true

	// 1. lan + 内置 HTTPS (r.TLS != nil)：公网客户端与 NAT64 必须 403，私网与 Tailscale(CGNAT) 放行
	pubTLS := httptest.NewRequest("POST", "https://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	pubTLS.TLS = &tls.ConnectionState{}
	pubTLS.RemoteAddr = "198.51.100.55:4444"
	pubTLS.Host = "192.168.1.10:27333"
	pubTLS.Header.Set("Content-Type", "application/json")
	pubTLS.Header.Set("Origin", "https://192.168.1.10:27333")
	pubTLSRec := httptest.NewRecorder()
	env.h.ServeHTTP(pubTLSRec, pubTLS)
	if pubTLSRec.Code != http.StatusForbidden {
		t.Fatalf("lan + built-in HTTPS must block public IP 198.51.100.55 with 403, got %d body=%s", pubTLSRec.Code, pubTLSRec.Body.String())
	}

	nat64TLS := httptest.NewRequest("POST", "https://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	nat64TLS.TLS = &tls.ConnectionState{}
	nat64TLS.RemoteAddr = "[64:ff9b::1.2.3.4]:4444"
	nat64TLS.Host = "192.168.1.10:27333"
	nat64TLS.Header.Set("Content-Type", "application/json")
	nat64TLS.Header.Set("Origin", "https://192.168.1.10:27333")
	nat64TLSRec := httptest.NewRecorder()
	env.h.ServeHTTP(nat64TLSRec, nat64TLS)
	if nat64TLSRec.Code != http.StatusForbidden {
		t.Fatalf("lan + built-in HTTPS must block NAT64 with 403, got %d body=%s", nat64TLSRec.Code, nat64TLSRec.Body.String())
	}

	// 2. lan + HTTPS 反向代理（X-Forwarded-Proto: https）：公网源 IP 仍必须 403，私网源 IP 放行 200
	proxyPub := httptest.NewRequest("POST", "https://192.168.1.10/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	proxyPub.RemoteAddr = "127.0.0.1:4567"
	proxyPub.Host = "192.168.1.10"
	proxyPub.Header.Set("X-Forwarded-For", "198.51.100.55")
	proxyPub.Header.Set("X-Forwarded-Proto", "https")
	proxyPub.Header.Set("Content-Type", "application/json")
	proxyPub.Header.Set("Origin", "https://192.168.1.10")
	proxyPubRec := httptest.NewRecorder()
	env.h.ServeHTTP(proxyPubRec, proxyPub)
	if proxyPubRec.Code != http.StatusForbidden {
		t.Fatalf("lan + HTTPS proxy must block public IP 198.51.100.55 with 403, got %d body=%s", proxyPubRec.Code, proxyPubRec.Body.String())
	}

	proxyLAN := httptest.NewRequest("POST", "https://192.168.1.10/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	proxyLAN.RemoteAddr = "127.0.0.1:4567"
	proxyLAN.Host = "192.168.1.10"
	proxyLAN.Header.Set("X-Forwarded-For", "100.64.5.6")
	proxyLAN.Header.Set("X-Forwarded-Proto", "https")
	proxyLAN.Header.Set("Content-Type", "application/json")
	proxyLAN.Header.Set("Origin", "https://192.168.1.10")
	proxyLANRec := httptest.NewRecorder()
	env.h.ServeHTTP(proxyLANRec, proxyLAN)
	if proxyLANRec.Code != http.StatusOK {
		t.Fatalf("lan + HTTPS proxy should allow Tailscale CGNAT IP 100.64.5.6, got %d body=%s", proxyLANRec.Code, proxyLANRec.Body.String())
	}

	// 3. lan 模式下自动网卡 IP 收集（Host 校验与自签证书 SAN）必须过滤掉公网网卡与 NAT64，仅保留私网/Tailscale/ULA
	oldIfFn := interfaceAddrsFn
	t.Cleanup(func() {
		interfaceAddrsFn = oldIfFn
		resetLocalInterfaceIPsCacheForTest()
	})
	interfaceAddrsFn = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("203.0.113.55"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("100.64.2.3"), Mask: net.CIDRMask(32, 32)},
			&net.IPNet{IP: net.ParseIP("64:ff9b::1.2.3.4"), Mask: net.CIDRMask(96, 128)},
			&net.IPNet{IP: net.ParseIP("fc00::10"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}
	resetLocalInterfaceIPsCacheForTest()

	cfgLAN := app.Config{ListenMode: app.ListenModeLAN}
	if isAllowedHostValue("203.0.113.55:27333", cfgLAN, app.ListenModeLAN, false, true) {
		t.Fatal("lan mode Host check must NOT auto-allow public NIC IP 203.0.113.55")
	}
	if !isAllowedHostValue("192.168.1.10:27333", cfgLAN, app.ListenModeLAN, false, true) {
		t.Fatal("lan mode Host check must allow private NIC IP 192.168.1.10")
	}
	if !isAllowedHostValue("100.64.2.3:27333", cfgLAN, app.ListenModeLAN, false, true) {
		t.Fatal("lan mode Host check must allow CGNAT/Tailscale NIC IP 100.64.2.3")
	}

	certPath, _, _, _, err := GenerateSelfSignedCert(t.TempDir(), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(pemBytes)
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	sanIPs := map[string]bool{}
	for _, ip := range cert.IPAddresses {
		sanIPs[ip.String()] = true
	}
	if sanIPs["203.0.113.55"] {
		t.Fatalf("lan self-signed cert SAN must exclude public NIC IP 203.0.113.55: %v", cert.IPAddresses)
	}
	if sanIPs["64:ff9b::102:304"] {
		t.Fatalf("lan self-signed cert SAN must exclude NAT64 IP: %v", cert.IPAddresses)
	}
	for _, want := range []string{"192.168.1.10", "100.64.2.3", "fc00::10"} {
		if !sanIPs[want] {
			t.Fatalf("lan self-signed cert SAN missing %s: %v", want, cert.IPAddresses)
		}
	}
}

func TestShutdownBodyForwardingAndVerifyCurrentPasswordCodes(t *testing.T) {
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

	// 用带独立注册表的测试处理器验证 POST /api/shutdown 解析可选 JSON 请求体并将 currentPassword 透传至 app.shutdown，
	// 同时模拟合流后经 populateRemoteCaller 调用 verifyCurrentPasswordWithPool 返回精确 HTTP 状态码 403 / 401 / 429。
	var capturedVerify func(string) error
	populateRemoteCaller = func(_ *ops.Caller, _ string, _ bool, fn func(string) error) {
		capturedVerify = fn
	}

	var gotBodyPw string
	shutdownReg := ops.NewRegistry(nil)
	shutdownReg.Register(&ops.Op{
		Name:  "app.shutdown",
		Title: "退出程序",
		Level: ops.HumanOnly,
		Run: func(_ context.Context, c ops.Caller, a ops.Args) (any, error) {
			var req struct {
				CurrentPassword string `json:"currentPassword"`
			}
			_ = a.Bind(&req)
			gotBodyPw = req.CurrentPassword
			if !c.Local {
				if capturedVerify == nil {
					return nil, ops.Errorf(http.StatusUnauthorized, "缺少会话校验器")
				}
				if err := capturedVerify(req.CurrentPassword); err != nil {
					return nil, err
				}
			}
			return "ok", nil
		},
	})
	h := New(env.mgr, env.tun, shutdownReg, env.asst)

	// 1. 本机空体 POST /api/shutdown（无 Content-Type）仍兼容返回 200
	localReq := httptest.NewRequest("POST", "http://127.0.0.1:27333/api/shutdown", nil)
	localReq.RemoteAddr = "127.0.0.1:50001"
	localReq.Host = "127.0.0.1:27333"
	localReq.Header.Set("X-Token", CurrentLocalToken())
	localRec := httptest.NewRecorder()
	h.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusOK {
		t.Fatalf("local empty POST /api/shutdown expected 200, got %d body=%s", localRec.Code, localRec.Body.String())
	}

	// 2. 远程会话 POST /api/shutdown：前 4 次错误密码返回 403，第 5 次返回 401 并吊销会话与 SSE
	sessRec, rawTok := sessions.Create("192.168.1.30", "Browser", false)
	cookie := &http.Cookie{Name: sessionCookieHTTP, Value: rawTok}
	var sseCancelled atomic.Bool
	unreg := sessions.RegisterSSE(sessRec.ID, false, func() { sseCancelled.Store(true) })
	defer unreg()

	callRemoteShutdown := func(pw string) *httptest.ResponseRecorder {
		capturedVerify = nil
		body := fmt.Sprintf(`{"currentPassword":%q}`, pw)
		req := httptest.NewRequest("POST", "http://192.168.1.10:27333/api/shutdown", strings.NewReader(body))
		req.RemoteAddr = "192.168.1.30:4444"
		req.Host = "192.168.1.10:27333"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://192.168.1.10:27333")
		req.Header.Set("X-CSRF-Token", sessRec.CSRFToken)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for i := 1; i <= 4; i++ {
		rec := callRemoteShutdown("WrongPass!123")
		if gotBodyPw != "WrongPass!123" {
			t.Fatalf("attempt %d: app.shutdown did not receive currentPassword, got %q", i, gotBodyPw)
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d wrong currentPassword expected 403, got %d body=%s", i, rec.Code, rec.Body.String())
		}
		if sseCancelled.Load() {
			t.Fatalf("attempt %d should not revoke session/SSE before 5th failure", i)
		}
	}
	rec5 := callRemoteShutdown("WrongPass!123")
	if rec5.Code != http.StatusUnauthorized {
		t.Fatalf("5th wrong currentPassword expected 401, got %d body=%s", rec5.Code, rec5.Body.String())
	}
	if !sseCancelled.Load() {
		t.Fatal("5th wrong currentPassword must cancel SSE immediately")
	}

	// 3. 失效或空会话调用 VerifyCurrentPassword 返回精确 401
	if err := sessions.VerifyCurrentPassword("", testStrongPass, "192.168.1.30", "UA"); ops.CodeOf(err) != http.StatusUnauthorized {
		t.Fatalf("empty sessionId VerifyCurrentPassword expected 401, got %d (%v)", ops.CodeOf(err), err)
	}
	if err := sessions.VerifyCurrentPassword(sessRec.ID, testStrongPass, "192.168.1.30", "UA"); ops.CodeOf(err) != http.StatusUnauthorized {
		t.Fatalf("revoked sessionId VerifyCurrentPassword expected 401, got %d (%v)", ops.CodeOf(err), err)
	}

	// 4. 新远程会话带正确 currentPassword 调用 POST /api/shutdown 返回 200
	sessRec2, rawTok2 := sessions.Create("192.168.1.31", "Browser", false)
	sessRec = sessRec2
	cookie = &http.Cookie{Name: sessionCookieHTTP, Value: rawTok2}
	okRec := callRemoteShutdown(testStrongPass)
	if okRec.Code != http.StatusOK || gotBodyPw != testStrongPass {
		t.Fatalf("remote shutdown with valid currentPassword expected 200, got %d pw=%q body=%s", okRec.Code, gotBodyPw, okRec.Body.String())
	}

	// 5. bcrypt 池满超时调用 verifyCurrentPasswordWithPool 返回精确 429
	var poolReleases []func()
	for i := 0; i < loginMaxConcurrent(); i++ {
		rel, ok := loginLimiter.AcquireBcryptPool(context.Background(), netip.MustParseAddr(fmt.Sprintf("198.51.100.%d", i+1)))
		if !ok {
			t.Fatalf("failed to pre-fill pool slot %d", i)
		}
		poolReleases = append(poolReleases, rel)
	}
	defer func() {
		for _, r := range poolReleases {
			r()
		}
	}()
	shortCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	errBusy := verifyCurrentPasswordWithPool(shortCtx, sessRec2.ID, testStrongPass, netip.MustParseAddr("192.168.1.31"), "Browser")
	if ops.CodeOf(errBusy) != http.StatusTooManyRequests {
		t.Fatalf("bcrypt pool busy expected 429, got %d (%v)", ops.CodeOf(errBusy), errBusy)
	}
}

func TestAcquireBcryptPoolFairBucketsKnownGoodPriorityAndNoLostWakeup(t *testing.T) {
	t.Run("KnownGoodPriority", func(t *testing.T) {
		lim := newLoginRateLimiter()
		lim.poolWaitMax = 3 * time.Second
		knownIP := netip.MustParseAddr("198.51.100.10")
		lim.RecordSuccess(knownIP)

		var holds []func()
		for i := 0; i < loginMaxConcurrent(); i++ {
			rel, ok := lim.AcquireBcryptPool(context.Background(), netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)))
			if !ok {
				t.Fatalf("prefill slot %d failed", i)
			}
			holds = append(holds, rel)
		}

		orderCh := make(chan string, 10)
		// 先入队 5 个未知攻击网段等待者
		for i := 0; i < 5; i++ {
			ip := netip.MustParseAddr(fmt.Sprintf("203.0.113.%d", i+1))
			go func() {
				rel, ok := lim.AcquireBcryptPool(context.Background(), ip)
				if ok {
					orderCh <- "attacker"
					rel()
				}
			}()
		}
		waitForQueued(t, lim, 5)

		// 再入队 1 个 30 天熟客网段等待者
		go func() {
			rel, ok := lim.AcquireBcryptPool(context.Background(), knownIP)
			if ok {
				orderCh <- "known-good"
				rel()
			}
		}()
		waitForQueued(t, lim, 6)

		// 释放 1 个槽位：首个唤醒者必须是熟客网段
		holds[0]()
		select {
		case first := <-orderCh:
			if first != "known-good" {
				t.Fatalf("first woken waiter = %q, want known-good", first)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for known-good waiter")
		}
		for _, r := range holds[1:] {
			r()
		}
		for i := 0; i < 5; i++ {
			select {
			case <-orderCh:
			case <-time.After(2 * time.Second):
				t.Fatal("timed out draining remaining waiters")
			}
		}
	})

	t.Run("FairRoundRobinAcrossBuckets", func(t *testing.T) {
		lim := newLoginRateLimiter()
		lim.poolWaitMax = 3 * time.Second

		var holds []func()
		for i := 0; i < loginMaxConcurrent(); i++ {
			rel, ok := lim.AcquireBcryptPool(context.Background(), netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)))
			if !ok {
				t.Fatalf("prefill slot %d failed", i)
			}
			holds = append(holds, rel)
		}

		type woken struct {
			tag string
			rel func()
		}
		wokenCh := make(chan woken, 16)
		enqueue := func(tag string, ip netip.Addr) {
			go func() {
				rel, ok := lim.AcquireBcryptPool(context.Background(), ip)
				if ok {
					wokenCh <- woken{tag: tag, rel: rel}
				}
			}()
		}

		// 先把攻击者单一 /24（203.0.113.0/24）塞入 6 个等待者
		for i := 0; i < 6; i++ {
			enqueue("A", netip.MustParseAddr(fmt.Sprintf("203.0.113.%d", i+1)))
		}
		waitForQueued(t, lim, 6)

		// 再分别加入陌生新网段 B（198.51.100.0/24）与 IPv6 /48 网段 C（2001:db8:cafe::1）
		enqueue("B", netip.MustParseAddr("198.51.100.7"))
		waitForQueued(t, lim, 7)
		enqueue("C", netip.MustParseAddr("2001:db8:cafe::1"))
		waitForQueued(t, lim, 8)

		// 依次经单槽接力移交观察前 3 次唤醒顺序（兼容 1~2 核机器 loginMaxConcurrent()==2 的场景）
		var firstThree []string
		nextRelease := holds[0]
		for i := 0; i < 3; i++ {
			nextRelease()
			select {
			case w := <-wokenCh:
				firstThree = append(firstThree, w.tag)
				nextRelease = w.rel
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for release #%d", i+1)
			}
		}
		// 预期轮转顺序：A -> B -> C（新网段 B 与 C 绝不能被前面 6 个 A 饿死）
		gotSeq := strings.Join(firstThree, ",")
		if gotSeq != "A,B,C" {
			t.Fatalf("bucket round-robin order = %s, want A,B,C", gotSeq)
		}

		nextRelease()
		for _, r := range holds[1:] {
			r()
		}
		for i := 0; i < 5; i++ {
			select {
			case w := <-wokenCh:
				w.rel()
			case <-time.After(2 * time.Second):
				t.Fatal("timed out draining A waiters")
			}
		}
	})

	t.Run("NoLostWakeupOnConcurrentCancel", func(t *testing.T) {
		lim := newLoginRateLimiter()
		lim.poolWaitMax = 2 * time.Second

		// 确定性复现「w1 已获授并发槽（w1.granted=true 且 w1.ch 已关闭）同时 ctx1.Done() 已就绪」的竞态窗口：
		// 利用 beforeSelectHook 让 w1 入队后暂停于 select 之前，先由 releasePool 移交槽位并 cancel ctx1，再放行进入 select；
		// 重复 24 轮（约半数轮次会命中 case <-ctx.Done()），若缺少 if w.granted { l.releasePoolLocked() } 必触发丢唤醒导致 w2 超时失败。
		var hitCancelAfterGrant int
		for round := 0; round < 24; round++ {
			var holds []func()
			for i := 0; i < loginMaxConcurrent(); i++ {
				rel, ok := lim.AcquireBcryptPool(context.Background(), netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)))
				if !ok {
					t.Fatalf("round %d: prefill %d failed", round, i)
				}
				holds = append(holds, rel)
			}

			w1Paused := make(chan struct{})
			w1Resume := make(chan struct{})
			lim.mu.Lock()
			lim.beforeSelectHook = func() {
				close(w1Paused)
				<-w1Resume
			}
			lim.mu.Unlock()

			ctx1, cancel1 := context.WithCancel(context.Background())
			done1 := make(chan bool, 1)
			go func() {
				rel, ok := lim.AcquireBcryptPool(ctx1, netip.MustParseAddr("203.0.113.1"))
				if ok {
					rel()
				}
				done1 <- ok
			}()
			<-w1Paused

			lim.mu.Lock()
			lim.beforeSelectHook = nil
			lim.mu.Unlock()

			done2 := make(chan bool, 1)
			go func() {
				rel, ok := lim.AcquireBcryptPool(context.Background(), netip.MustParseAddr("198.51.100.1"))
				if ok {
					rel()
				}
				done2 <- ok
			}()
			waitForQueued(t, lim, 2)

			// 先释放 1 个槽位（移交给队首 w1 -> w1.granted=true 且 close(w1.ch)），并同步取消 ctx1，再放行 w1 进入 select
			holds[0]()
			cancel1()
			close(w1Resume)

			if ok1 := <-done1; !ok1 {
				hitCancelAfterGrant++
			}
			select {
			case ok2 := <-done2:
				if !ok2 {
					t.Fatalf("round %d: waiter2 returned false (lost wakeup)", round)
				}
			case <-time.After(1200 * time.Millisecond):
				t.Fatalf("round %d: waiter2 timed out waiting for handed-off slot (lost wakeup)", round)
			}
			for _, r := range holds[1:] {
				r()
			}

			lim.mu.Lock()
			active, queued := lim.poolActive, len(lim.bucketOrder)
			lim.mu.Unlock()
			if active != 0 || queued != 0 {
				t.Fatalf("round %d: leaked pool state active=%d queuedBuckets=%d", round, active, queued)
			}
		}
		if hitCancelAfterGrant == 0 {
			t.Fatal("test never hit cancel-after-grant select branch")
		}
	})
}

func waitForQueued(t *testing.T, lim *loginRateLimiter, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		lim.mu.Lock()
		total := 0
		for _, q := range lim.bucketQueues {
			total += len(q)
		}
		lim.mu.Unlock()
		if total >= want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d queued waiters", want)
}

func TestCurrentLocalTokenTracksResetAndTLSRegenConsistency(t *testing.T) {
	env := newSecurityEnv(t)
	tok1, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	if CurrentLocalToken() != tok1 {
		t.Fatalf("CurrentLocalToken=%q, want %q", CurrentLocalToken(), tok1)
	}
	tok2, err := ResetLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	if tok2 == tok1 || CurrentLocalToken() != tok2 {
		t.Fatalf("CurrentLocalToken after reset=%q, want %q (!= %q)", CurrentLocalToken(), tok2, tok1)
	}

	// 验证 /_local/tls-regen 保留既有 AllowedHosts，追加新主机去重且不覆盖原列表
	hash, _ := app.HashAccessPassword(testStrongPass)
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.AccessPasswordHash = hash
		c.AllowedHosts = []string{"203.0.113.5", "203.0.113.5:27333"}
		return nil
	})
	// 无内置 TLS 时不带 force 调 /_local/tls-regen 应回 400 拒绝
	noForceReq := httptest.NewRequest("POST", "http://localhost/_local/tls-regen", strings.NewReader(`{"hosts":[],"lan":false,"port":27333}`))
	noForceReq = noForceReq.WithContext(mcp.WithLocalSocket(noForceReq.Context()))
	noForceReq.RemoteAddr = "@"
	noForceReq.Host = "localhost"
	noForceReq.Header.Set("Content-Type", "application/json")
	noForceReq.Header.Set("X-Token", tok2)
	noForceRec := httptest.NewRecorder()
	env.h.ServeHTTP(noForceRec, noForceReq)
	if noForceRec.Code != http.StatusBadRequest {
		t.Fatalf("/_local/tls-regen without force on empty TLSCertFile expected 400, got %d body=%s", noForceRec.Code, noForceRec.Body.String())
	}

	// 首次启用自签证书须带 force=true：不抹除 203.0.113.5
	req1 := httptest.NewRequest("POST", "http://localhost/_local/tls-regen", strings.NewReader(`{"hosts":[],"lan":false,"port":27333,"force":true}`))
	req1 = req1.WithContext(mcp.WithLocalSocket(req1.Context()))
	req1.RemoteAddr = "@"
	req1.Host = "localhost"
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-Token", tok2)
	rec1 := httptest.NewRecorder()
	env.h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("/_local/tls-regen empty hosts code=%d body=%s", rec1.Code, rec1.Body.String())
	}
	pemBytes, err := os.ReadFile(app.GetConfig().TLSCertFile)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(pemBytes)
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	hasOrigIP := false
	for _, ip := range cert.IPAddresses {
		if ip.String() == "203.0.113.5" {
			hasOrigIP = true
		}
	}
	if !hasOrigIP {
		t.Fatalf("runtime /_local/tls-regen dropped existing AllowedHosts IP 203.0.113.5: %v", cert.IPAddresses)
	}

	// 追加新域名并重复传已有 IP：应合并去重
	req2 := httptest.NewRequest("POST", "http://localhost/_local/tls-regen", strings.NewReader(`{"hosts":["panel.example.com","203.0.113.5"],"lan":false,"port":27333}`))
	req2 = req2.WithContext(mcp.WithLocalSocket(req2.Context()))
	req2.RemoteAddr = "@"
	req2.Host = "localhost"
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Token", tok2)
	rec2 := httptest.NewRecorder()
	env.h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("/_local/tls-regen add host code=%d body=%s", rec2.Code, rec2.Body.String())
	}
	gotHosts := app.GetConfig().AllowedHosts
	seen := map[string]int{}
	for _, h := range gotHosts {
		seen[h]++
		if seen[h] > 1 {
			t.Fatalf("duplicate host %q in AllowedHosts: %v", h, gotHosts)
		}
	}
	for _, want := range []string{"203.0.113.5", "203.0.113.5:27333", "panel.example.com", "panel.example.com:27333"} {
		if seen[want] != 1 {
			t.Fatalf("AllowedHosts missing %q: %v", want, gotHosts)
		}
	}
}
