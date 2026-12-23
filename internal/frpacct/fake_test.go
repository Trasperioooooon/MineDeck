package frpacct

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"

	"minedeck/internal/app"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// 这个包的测试不连外网：没给 Options.HTTP 的默认客户端一拨号就报错；给了的都是下面这个假平台。
func TestMain(m *testing.M) {
	defaultTransport = &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("测试里不许连外网")
	}}
	os.Exit(m.Run())
}

// 测试里用的假凭据：一眼看得出是假的。
const (
	fakeAuth   = "OPENFRP-fake-authorization-0001"
	fakeAuth2  = "OPENFRP-fake-authorization-0002"
	fakeToken  = "fake-openfrp-user-token-abcdef12"
	fakeKey    = "fake-sakura-access-key-1234"
	fakeKey2   = "fake-sakura-access-key-5678"
	fakeUUID   = "0f0f0f0f-1111-2222-3333-444444444444"
	consoleURL = "https://console.openfrp.net/usercenter?argoaccess=" + fakeUUID
)

// fakePlat 一个假的平台：OpenFrp 的 api、access 和樱花的 api 都由它回。按官方文档的样子回。
type fakePlat struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// OpenFrp
	ofAuth      string // 认哪一份 Authorization
	ofRenew     string // 下一个业务响应在头里带回的新 Authorization（给一次就清，之后只认新的）
	ofUser      map[string]any
	ofNodes     []map[string]any
	ofProxies   []map[string]any
	ofNextID    int
	ofNewBodies []map[string]any
	ofRejectNew []string // newProxy 依次拒绝时说的话
	authURL     string   // requestLogin 回的授权地址
	clientPub   *[32]byte
	approved    string // 用户在浏览器里点了同意：轮询时把这串加密回去
	pollStatus  int    // 不为 0 时轮询回这个状态（带 pollMsg）
	pollMsg     string
	polls       []string // 每次轮询的查询串
	pollBodies  int      // 带了请求体的轮询有几次
	// 樱花
	nfKey     string
	nfUser    map[string]any
	nfNodes   map[string]any
	nfTunnels []map[string]any
	nfBodies  []map[string]any
	nfNextID  int
	nfReject  map[string]any // 不为空时樱花的业务接口一律回这个（HTTP 500）
	// 通用
	hits     map[string]int
	holds    map[string]chan struct{} // 路径的下一个请求收到以后先等这个通道
	arrived  map[string]chan struct{} // 被扣住的请求到了
	status   map[string]int           // 路径一律回这个 HTTP 状态和一段网页
	drop     map[string]bool          // 路径照常处理，然后把连接掐掉（结果不明）
	cut      map[string]bool          // 路径收到请求就把连接掐掉、不处理（发出去了、平台没做）
	reply    map[string]string        // 路径一律回这段原文（HTTP 200）
	redirect map[string]string        // 路径一律回 302、跳到这个路径（同一个假平台上）
	stale    map[string]chan struct{} // 路径的下一个请求先按现在的样子算好响应，等这个通道关了才回（一次早先发出、晚回来的读）
	served   map[string]int           // 路径处理完（算好响应）的次数
}

func newFakePlat(t *testing.T) *fakePlat {
	f := &fakePlat{
		t: t, ofAuth: fakeAuth, authURL: consoleURL, nfKey: fakeKey, ofNextID: 300000, nfNextID: 700000,
		hits: map[string]int{}, holds: map[string]chan struct{}{}, arrived: map[string]chan struct{}{},
		status: map[string]int{}, drop: map[string]bool{}, cut: map[string]bool{}, reply: map[string]string{}, redirect: map[string]string{},
		stale: map[string]chan struct{}{}, served: map[string]int{},
		ofUser: map[string]any{"username": "steve", "friendlyGroup": "VIP", "group": "vip", "realname": true, "token": fakeToken,
			"traffic": 20480, "used": 1600, "proxies": 10, "email": "steve@example.invalid", "regTime": "2022-04-06 11:39:01", "id": 4,
			"inLimit": 1536, "outLimit": 1536},
		ofNodes: []map[string]any{
			{"id": 2, "name": "香港-2", "comments": "尽力优化", "description": "香港-2 尽力优化", "classify": 2, "group": "vip;svip;admin;dev",
				"needRealname": true, "bandwidth": 30, "bandwidthMagnification": 1, "status": 200, "fullyLoaded": false, "allowPort": "(30000,30010)",
				"hostname": "您无权查询此节点的地址", "protocolSupport": map[string]any{"tcp": true, "udp": true, "http": true, "https": true}},
			{"id": 9, "name": "义乌电信家宽", "description": "", "classify": 1, "group": "normal;vip;svip", "needRealname": true, "bandwidth": 100,
				"bandwidthMagnification": 1, "status": 200, "fullyLoaded": false, "allowPort": nil,
				"protocolSupport": map[string]any{"tcp": true, "udp": false}},
			{"id": 11, "name": "广州移动", "classify": 1, "group": "svip", "status": 200, "fullyLoaded": true,
				"protocolSupport": map[string]any{"tcp": true, "udp": true}},
			{"id": 45, "name": "北京移动", "classify": 1, "group": "normal", "status": 500, "protocolSupport": map[string]any{"tcp": true}},
		},
		ofProxies: []map[string]any{
			{"id": 204518, "proxyName": "old_server", "proxyType": "tcp", "nid": 2, "friendlyNode": "香港-4", "localIp": "127.0.0.1",
				"localPort": 25566, "remotePort": 30512, "connectAddress": "frp-hk.openfrp.net:30512"},
			{"id": 204519, "proxyName": "voice_01", "proxyType": "udp", "nid": 2, "friendlyNode": "香港-2", "localPort": 24454,
				"connectAddress": "frp-hk.openfrp.net:30600"},
		},
		nfUser: map[string]any{"id": 10, "name": "steve", "avatar": "https://gravatar.example.invalid/x", "token": fakeKey, "speed": "10 Mbps",
			"tunnels": 2, "realname": 1, "group": map[string]any{"name": "普通用户", "level": 0, "expires": 0},
			"traffic": []any{322122547, 5046586572}, "sign": map[string]any{"config": []any{1, 2}, "signed": false, "last": "2026-11-28", "days": 12, "traffic": 31.5}},
		nfNodes: map[string]any{
			"5":  map[string]any{"name": "浙江移动PLUS1", "host": "sk-5.natfrp.cloud", "description": "通用穿透节点", "vip": 0, "flag": 4 | 8 | 32},
			"7":  map[string]any{"name": "江苏镇江多线PLUS-扩容1", "host": "sk-7.natfrp.cloud", "description": "游戏专用", "vip": 0, "flag": 4 | 8 | 2048},
			"9":  map[string]any{"name": "济南三线PLUS4", "host": "sk-9.natfrp.cloud", "vip": 3, "flag": 4 | 8 | 32},
			"12": map[string]any{"name": "日本1", "host": "sk-12.natfrp.cloud", "vip": 0, "flag": 32 | 512},
		},
		nfTunnels: []map[string]any{
			{"id": 778899, "name": "我的隧道", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 25565, "remote": "41522",
				"status": 0, "status_reason": nil, "online": false, "note": "", "extra": "", "export": ""},
		},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// client 把发往三个官方主机的请求改道到假平台；别的主机一律报错（测试里出现别的主机就是写错了）。
func (f *fakePlat) client() *http.Client {
	target, _ := url.Parse(f.srv.URL)
	return &http.Client{Transport: rewrite{target: target}}
}

type rewrite struct{ target *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "api.openfrp.net", "access.openfrp.net", "api.natfrp.com":
	default:
		return nil, fmt.Errorf("测试里不该发往 %s", req.URL.Host)
	}
	if req.URL.Scheme != "https" {
		return nil, fmt.Errorf("测试里收到了不是 https 的请求：%s", req.URL)
	}
	r2 := req.Clone(req.Context())
	r2.Header.Set("X-Orig-Host", req.URL.Host)
	r2.URL.Scheme, r2.URL.Host, r2.Host = "http", r.target.Host, ""
	return http.DefaultTransport.RoundTrip(r2)
}

// holdStale 路径的下一个请求先按现在的样子算好响应，扣住，等 release 才回（摆一次早先发出、还没回来的读）。
func (f *fakePlat) holdStale(path string) (release func()) {
	f.mu.Lock()
	ch := make(chan struct{})
	f.stale[path], f.arrived[path] = ch, make(chan struct{})
	f.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

func (f *fakePlat) hold(path string) (release func()) {
	f.mu.Lock()
	ch, arr := make(chan struct{}), make(chan struct{})
	f.holds[path], f.arrived[path] = ch, arr
	f.mu.Unlock()
	return func() { close(ch) }
}

func (f *fakePlat) waitArrived(path string) {
	f.t.Helper()
	f.mu.Lock()
	arr := f.arrived[path]
	f.mu.Unlock()
	select {
	case <-arr:
	case <-time.After(5 * time.Second):
		f.t.Fatalf("%s 的请求一直没到", path)
	}
}

func (f *fakePlat) hit(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakePlat) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.hits[path]++
	hold, arr := f.holds[path], f.arrived[path]
	delete(f.holds, path)
	stale := f.stale[path]
	delete(f.stale, path)
	cut := f.cut[path]
	f.mu.Unlock()
	if cut {
		if hj, ok := w.(http.Hijacker); ok {
			c, _, _ := hj.Hijack()
			_ = c.Close()
		}
		return
	}
	if stale != nil { // 先按现在的样子算好，过一会儿才回
		rec := httptest.NewRecorder()
		f.respond(rec, r, path, body)
		f.mu.Lock()
		arr := f.arrived[path]
		f.mu.Unlock()
		close(arr)
		<-stale
		maps.Copy(w.Header(), rec.Header())
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
		return
	}
	if hold != nil {
		close(arr)
		<-hold
	}
	f.respond(w, r, path, body)
}

// respond 照官方文档的样子回一个请求（serve 处理完扣住、掐断这些以后调）。
func (f *fakePlat) respond(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.served[path]++
	if to := f.redirect[path]; to != "" {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
		return
	}
	if code := f.status[path]; code != 0 {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, "<html><body>Bad Gateway "+strings.Repeat("x", 300)+"</body></html>")
		return
	}
	if raw, ok := f.reply[path]; ok {
		w.WriteHeader(200)
		_, _ = io.WriteString(w, raw)
		return
	}
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	switch host := r.Header.Get("X-Orig-Host"); {
	case host == "access.openfrp.net":
		f.serveAccess(w, r, path, in, len(body) > 0)
	case host == "api.openfrp.net":
		f.serveOpenFrp(w, r, path, in)
	case host == "api.natfrp.com":
		f.serveNatFrp(w, r, path, in)
	default:
		w.WriteHeader(404)
	}
	if f.drop[path] {
		if hj, ok := w.(http.Hijacker); ok {
			c, _, _ := hj.Hijack()
			_ = c.Close()
		}
	}
}

func (f *fakePlat) serveAccess(w http.ResponseWriter, r *http.Request, path string, in map[string]any, hasBody bool) {
	switch path {
	case "/argoAccess/requestLogin":
		pk, _ := base64.URLEncoding.DecodeString(fmt.Sprint(in["public_key"]))
		if len(pk) != 32 {
			writeJSON(w, 400, map[string]any{"code": 400, "msg": "public_key 不对"})
			return
		}
		var p [32]byte
		copy(p[:], pk)
		f.clientPub = &p
		writeJSON(w, 200, map[string]any{"code": 200, "msg": "query ok", "data": map[string]any{"authorization_url": f.authURL, "request_uuid": fakeUUID}})
	case "/argoAccess/pollLogin":
		if hasBody {
			f.pollBodies++
		}
		f.polls = append(f.polls, r.URL.RawQuery)
		if r.URL.Query().Get("request_uuid") == "" { // 平台 2026-11-24 以后的样子（实测）
			writeJSON(w, 400, map[string]any{"code": 400, "msg": "request_uuid参数不能为空", "data": nil})
			return
		}
		if f.pollStatus != 0 {
			writeJSON(w, f.pollStatus, map[string]any{"code": f.pollStatus, "msg": f.pollMsg, "data": nil})
			return
		}
		if f.approved == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		spub, spriv, _ := box.GenerateKey(rand.Reader)
		var nonce [24]byte
		_, _ = rand.Read(nonce[:])
		sealed := box.Seal(nonce[:], []byte(f.approved), &nonce, f.clientPub, spriv)
		w.Header().Set("X-Request-Public-Key", base64.URLEncoding.EncodeToString(spub[:]))
		writeJSON(w, 200, map[string]any{"code": 200, "msg": "query ok",
			"data": map[string]any{"authorization_data": base64.StdEncoding.EncodeToString(sealed), "request_uuid": fakeUUID}})
	default:
		w.WriteHeader(404)
	}
}

func (f *fakePlat) serveOpenFrp(w http.ResponseWriter, r *http.Request, path string, in map[string]any) {
	if r.Method != http.MethodPost || r.Header.Get("User-Agent") == "" {
		writeJSON(w, 200, map[string]any{"data": nil, "flag": false, "msg": "请求不对"})
		return
	}
	if r.Header.Get("Authorization") != f.ofAuth {
		writeJSON(w, 200, map[string]any{"data": nil, "flag": false, "msg": "登入凭证无效，请先登入", "detail": nil})
		return
	}
	if f.ofRenew != "" {
		w.Header().Set("Authorization", f.ofRenew)
		f.ofAuth, f.ofRenew = f.ofRenew, ""
	}
	ok := func(data any, msg string) {
		writeJSON(w, 200, map[string]any{"data": data, "flag": true, "msg": msg, "detail": nil})
	}
	switch strings.TrimPrefix(path, "/frp/api/") {
	case "getUserInfo":
		ok(f.ofUser, "ok")
	case "getNodeList":
		ok(map[string]any{"total": len(f.ofNodes), "list": f.ofNodes}, "OK")
	case "getUserProxies":
		ok(map[string]any{"total": len(f.ofProxies), "list": f.ofProxies}, "ok")
	case "newProxy":
		f.ofNewBodies = append(f.ofNewBodies, in)
		if len(f.ofRejectNew) > 0 {
			msg := f.ofRejectNew[0]
			f.ofRejectNew = f.ofRejectNew[1:]
			writeJSON(w, 200, map[string]any{"data": nil, "flag": false, "msg": msg})
			return
		}
		f.ofNextID++
		rp, _ := in["remote_port"].(float64)
		f.ofProxies = append(f.ofProxies, map[string]any{"id": f.ofNextID, "proxyName": in["name"], "proxyType": in["type"], "nid": in["node_id"],
			"friendlyNode": "香港-2", "localIp": in["local_addr"], "localPort": in["local_port"], "remotePort": rp,
			"connectAddress": fmt.Sprintf("frp-hk.openfrp.net:%d", int(rp))})
		ok(nil, "创建成功")
	case "removeProxy":
		id, _ := in["proxy_id"].(float64)
		for i, p := range f.ofProxies {
			if num(p["id"]) == int(id) {
				f.ofProxies = append(f.ofProxies[:i], f.ofProxies[i+1:]...)
				ok(nil, "操作成功")
				return
			}
		}
		writeJSON(w, 200, map[string]any{"data": nil, "flag": false, "msg": "隧道不存在"})
	default:
		w.WriteHeader(404)
	}
}

func num(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	}
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

func (f *fakePlat) serveNatFrp(w http.ResponseWriter, r *http.Request, path string, in map[string]any) {
	if r.Header.Get("Authorization") != "Bearer "+f.nfKey || r.URL.Query().Get("token") != "" {
		writeJSON(w, 500, map[string]any{"code": 401, "msg": "访问密钥无效"}) // 实测的样子：HTTP 500、体里 code 401
		return
	}
	if f.nfReject != nil {
		writeJSON(w, 500, f.nfReject)
		return
	}
	switch strings.TrimPrefix(path, "/v4") {
	case "/user/info":
		writeJSON(w, 200, f.nfUser)
	case "/nodes":
		writeJSON(w, 200, f.nfNodes)
	case "/tunnels":
		if r.Method == http.MethodGet {
			writeJSON(w, 200, f.nfTunnels)
			return
		}
		f.nfBodies = append(f.nfBodies, in)
		f.nfNextID++
		remote := strconv.Itoa(40000 + f.nfNextID%1000)
		f.nfTunnels = append(f.nfTunnels, map[string]any{"id": f.nfNextID, "name": in["name"], "type": in["type"], "node": in["node"],
			"local_ip": in["local_ip"], "local_port": in["local_port"], "remote": remote, "status": 0})
		writeJSON(w, 201, map[string]any{"id": f.nfNextID, "name": in["name"], "remote": remote, "important_warning_for_ai": "（给 AI 助手的提示）"})
	case "/tunnel/delete":
		id, _ := strconv.Atoi(fmt.Sprint(in["ids"]))
		for i, t := range f.nfTunnels {
			if num(t["id"]) == id {
				f.nfTunnels = append(f.nfTunnels[:i], f.nfTunnels[i+1:]...)
				writeJSON(w, 200, map[string]any{"deleted": []int{id}, "failed": []int{}})
				return
			}
		}
		writeJSON(w, 200, map[string]any{"deleted": []int{}, "failed": []int{}})
	default:
		w.WriteHeader(404)
	}
}

// memKeys 内存里的密钥存储，行为同 internal/secret.Store：bad 里的名字算「存着、却解不开」（Get 报 secret.ErrUnreadable）；
// loadErr 不为空时整个存储读不了（State 报解不开，Get、Set 都报这个错）；setErr 不为空时写不进去；
// sealErr 不为空时只有存新值写不进去（真存储上新值要先加密，删除不用），删除照常。
type memKeys struct {
	mu      sync.Mutex
	m       map[string]string
	bad     map[string]bool
	setErr  error
	loadErr error
	sealErr error
	failSet map[string]int // 这个名字接下来的几次 Set 失败（一时的故障：比如文件被别的程序锁了一下）
}

func newMemKeys() *memKeys {
	return &memKeys{m: map[string]string{}, bad: map[string]bool{}, failSet: map[string]int{}}
}

func (k *memKeys) Get(n string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loadErr != nil {
		return "", k.loadErr
	}
	if k.bad[n] {
		return "", fmt.Errorf("%w（测试里摆的解不开）", secret.ErrUnreadable)
	}
	return k.m[n], nil
}

func (k *memKeys) Set(n, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loadErr != nil {
		return k.loadErr
	}
	if k.setErr != nil {
		return k.setErr
	}
	if k.sealErr != nil && v != "" {
		return k.sealErr
	}
	if k.failSet[n] > 0 {
		k.failSet[n]--
		return errors.New("测试：这一次写不进去")
	}
	delete(k.bad, n)
	if v == "" {
		delete(k.m, n)
	} else {
		k.m[n] = v
	}
	return nil
}

func (k *memKeys) State(n string) (bool, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.loadErr != nil || k.bad[n] {
		return false, true
	}
	return k.m[n] != "", false
}

func (k *memKeys) get(n string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[n]
}

// env 一套测试用的账户服务：临时程序目录、空的隧道列表、假平台、内存里的密钥存储。
type env struct {
	*fakePlat
	svc  *Service
	keys *memKeys
	tun  *tunnel.Manager
	now  *fakeClock
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func tempBase(t *testing.T) {
	t.Helper()
	old := []string{app.Base, app.RuntimesDir, app.CacheDir}
	oldKeyDir := secret.KeyDir()
	t.Cleanup(func() {
		app.Base, app.RuntimesDir, app.CacheDir = old[0], old[1], old[2]
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	app.CacheDir = filepath.Join(app.Base, "cache")
	secret.SetKeyDir(app.Base)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	tempBase(t)
	f := newFakePlat(t)
	clock := &fakeClock{t: time.Date(2026, 11, 29, 21, 0, 0, 0, time.Local)}
	e := &env{fakePlat: f, keys: newMemKeys(), tun: tunnel.NewManager(), now: clock}
	e.svc = New(Options{Keys: e.keys, Tun: e.tun, HTTP: f.client(), WebPort: 27333,
		PollEvery: 5 * time.Millisecond, AuthTimeout: 3 * time.Second, Now: clock.Now})
	t.Cleanup(e.svc.Close)
	return e
}

// connected 两家都连上（直接放进密钥存储，不走授权流程）。
func (e *env) connected() *env {
	_ = e.keys.Set(keyOpenFrp, fakeAuth)
	_ = e.keys.Set(keyNatFrp, fakeKey)
	return e
}

// needDPAPI 隧道列表存凭据需要平台密钥存储，目前支持 Windows、Linux 与 macOS。
func needDPAPI(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
}

// waitState 等到这家平台的状态变成 want（授权在后台轮询）。
func (e *env) waitState(t *testing.T, p, want string) PlatformStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := e.svc.PlatformStatus(p)
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s 的状态一直是 %+v，等的是 %s", p, st, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func codeOf(err error) int { return StatusCode(err) }

// waitUntil 等 cond 成立（后台在轮询、在取数时用），最多等 5 秒。不赌固定的时长。
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("一直等不到：%s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// pollCount 授权轮询到达假平台的次数。
func (f *fakePlat) pollCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.polls)
}
