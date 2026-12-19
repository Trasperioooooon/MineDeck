package cloudconn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/events"
	"minedeck/internal/secret"
)

const testPassword = "  test-访问密码  "

type memoryStore struct {
	mu      sync.Mutex
	data    map[string]string
	fail    bool
	readErr error
}

func (s *memoryStore) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data[name], s.readErr
}

func (s *memoryStore) Set(name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("internal-storage-detail")
	}
	if value == "" {
		delete(s.data, name)
	} else {
		s.data[name] = value
	}
	return nil
}

type remote struct {
	*httptest.Server
	probes, logins atomic.Int32
	reject         atomic.Bool
}

func newRemote(t *testing.T, tls bool) *remote {
	t.Helper()
	r := &remote{}
	r.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/auth/probe":
			r.probes.Add(1)
			io.WriteString(w, `{"ok":true,"data":{"needLogin":true,"headless":true}}`)
		case "/api/login":
			n := r.logins.Add(1)
			var in struct{ Password string }
			if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			if in.Password == "limited" {
				w.Header().Set("Retry-After", "42")
				w.WriteHeader(429)
				return
			}
			if in.Password != testPassword || r.reject.Load() {
				w.WriteHeader(401)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: fmt.Sprintf("private-cookie-%d", n), HttpOnly: true, Path: "/"})
		case "/expired":
			w.WriteHeader(401)
		default:
			c, err := req.Cookie("amh_session")
			if err != nil || c.Value != fmt.Sprintf("private-cookie-%d", r.logins.Load()) {
				w.WriteHeader(401)
				return
			}
			w.WriteHeader(204)
		}
	}))
	r.Config.ErrorLog = log.New(io.Discard, "", 0)
	if tls {
		r.StartTLS()
	} else {
		r.Start()
	}
	t.Cleanup(r.Close)
	return r
}

func setup(t *testing.T) (*Manager, *memoryStore) {
	t.Helper()
	return setupWithKnownHosts(t, "")
}

func setupWithKnownHosts(t *testing.T, knownHosts string) (*Manager, *memoryStore) {
	t.Helper()
	base, cfg, keyDir := app.Base, app.GetConfig(), secret.KeyDir()
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	setConfig := func(v app.Config) {
		if _, err := app.UpdateConfig(func(c *app.Config) error { *c = v; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		setConfig(cfg)
		app.Base = base
		secret.SetKeyDir(keyDir)
	})
	setConfig(app.Config{Source: "auto"})
	store := &memoryStore{data: map[string]string{}}
	m := New(Options{KnownHosts: &knownHosts, Port: 27333, FrameOK: func() bool { return true }, Secrets: store})
	t.Cleanup(m.Close)
	return m, store
}

func add(t *testing.T, name, url string) string {
	t.Helper()
	s, err := app.AddCloudServer(app.CloudServerInput{Name: name, Method: "url", URL: url})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func connect(t *testing.T, m *Manager, id, password string, remember *bool, want string) State {
	t.Helper()
	s, err := m.Connect(t.Context(), id, password, remember)
	if err != nil || s.ID != id || s.State != want || s.Message == "" || s.ChangedAt.IsZero() {
		t.Fatalf("期望 %s，得到 %s，错误 %v", want, s.State, err)
	}
	return s
}

func TestLoginAndRestore(t *testing.T) {
	r := newRemote(t, false)
	m, store := setup(t)
	id := add(t, "甲", r.URL)
	if s := m.Status(); len(s) != 1 || s[0].State != Idle {
		t.Fatal("未连接时应当空闲")
	}
	connect(t, m, id, "", nil, NeedPassword)
	connect(t, m, id, "wrong", nil, BadPassword)
	if len(store.data) != 0 || r.logins.Load() != 1 {
		t.Fatal("不应保存错误密码或重试")
	}
	connect(t, m, id, testPassword, nil, Connected)
	session, _ := store.Get("cloud." + id + ".session")
	pw, _ := store.Get("cloud." + id + ".password")
	if pw != testPassword || session == "" {
		t.Fatal("未按台号存储两项凭据")
	}
	m.Close()
	m = New(Options{KnownHosts: new(string), Port: 27333, Secrets: store})
	defer m.Close()
	no := false
	connect(t, m, id, "", &no, Connected)
	if _, err := m.Entry(id); err == nil || !strings.Contains(err.Error(), "窗口") {
		t.Fatal("没有宿主检查时应拒绝开框")
	}
	if pw, _ := store.Get(passwordKey(id)); pw != "" || r.logins.Load() != 2 {
		t.Fatal("应复用会话并清除原有密码")
	}
	store.Set(sessionKey(id), "invalid")
	store.Set(passwordKey(id), testPassword)
	connect(t, m, id, "", &no, Connected)
	if pw, _ := store.Get(passwordKey(id)); pw != "" || r.logins.Load() != 3 {
		t.Fatal("应使用记住的密码成功登录后将它清除")
	}
	connect(t, m, id, "", nil, Connected)
	if r.logins.Load() != 3 {
		t.Fatal("不记密码也应存会话")
	}
	if err := m.Forget(id); err != nil || len(store.data) != 0 || m.Status()[0].State != Idle {
		t.Fatal("清除凭据失败")
	}
	connect(t, m, id, "", nil, NeedPassword)
}

func TestRateLimitedAndProbeErrors(t *testing.T) {
	r := newRemote(t, false)
	m, _ := setup(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	id := add(t, "甲", r.URL)
	s := connect(t, m, id, "limited", nil, RateLimited)
	if s.RetryAfter == nil || *s.RetryAfter != 42 {
		t.Fatal("应返回剩余秒数")
	}
	*s.RetryAfter = 1000
	now = now.Add(12 * time.Second)
	if *m.Status()[0].RetryAfter != 30 {
		t.Fatal("查询时应按当前时间重新计算倒计时")
	}
	now = now.Add(time.Minute)
	if *m.Status()[0].RetryAfter != 0 || retrySeconds(now.Add(8*time.Second).Format(http.TimeFormat), now) != 8 || retrySeconds("?", now) != 0 {
		t.Fatal("到期、HTTP 日期或无效限流时间处理错误")
	}
	legacy := httptest.NewServer(http.NotFoundHandler())
	old := add(t, "旧版", legacy.URL)
	connect(t, m, old, "", nil, TooOld)
	legacy.Close()
	connect(t, m, old, "", nil, Unreachable)
	if r.logins.Load() != 1 {
		t.Fatal("限流不自动重试")
	}
}

func TestBadPasswordRetryAfter(t *testing.T) {
	start := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, header string
		want         int64 // -1 表示字段应省略
	}{
		{"seconds", "9", 9},
		{"date", start.Add(12 * time.Second).Format(http.TimeFormat), 12},
		{"expired", start.Add(-time.Second).Format(http.TimeFormat), 0},
		{"zero", "0", 0},
		{"missing", "", -1},
		{"invalid", "later", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logins atomic.Int32
			r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/api/auth/probe":
					io.WriteString(w, `{"ok":true,"data":{"needLogin":true}}`)
				case "/api/login":
					logins.Add(1)
					if tc.header != "" {
						w.Header().Set("Retry-After", tc.header)
					}
					w.WriteHeader(http.StatusUnauthorized)
				default:
					t.Error("不应发起其他请求")
				}
			}))
			defer r.Close()
			m, store := setup(t)
			now := start
			m.now = func() time.Time { return now }
			id := add(t, "甲", r.URL)
			ch := cloudEvents(id)
			store.Set(passwordKey(id), testPassword)
			s := connect(t, m, id, "", nil, BadPassword)
			checkStored(t, store, id, "password", "")
			check := func(v any, want int64) {
				t.Helper()
				raw, err := json.Marshal(v)
				var data map[string]any
				if err != nil || json.Unmarshal(raw, &data) != nil || data["state"] != BadPassword ||
					data["changedAt"] != start.Format(time.RFC3339Nano) || data["message"] != "访问密码错误" {
					t.Fatal("密码错误状态或起算时间不符")
				}
				if n, ok := data["retryAfter"]; ok != (want >= 0) || ok && n != float64(want) {
					t.Fatal("密码错误的剩余秒数或字段有无不符")
				}
			}
			check(s, tc.want)
			for _, state := range []string{Connecting, BadPassword} {
				select {
				case e := <-ch:
					if e.Data["state"] != state {
						t.Fatal("登录状态事件顺序不符")
					}
					if state == BadPassword {
						check(e.Data, tc.want)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("缺少登录状态事件")
				}
			}
			for _, elapsed := range []int64{3, 20} {
				now = start.Add(time.Duration(elapsed) * time.Second)
				want := tc.want
				if want >= 0 {
					want = max(0, want-elapsed)
				}
				check(m.Status()[0], want)
			}
			connect(t, m, id, "", nil, NeedPassword)
			if logins.Load() != 1 {
				t.Fatal("不能继续尝试被拒的密码")
			}
		})
	}
}

func TestCertConfirmation(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", changed), func(t *testing.T) {
			r := newRemote(t, true)
			m, _ := setup(t)
			id := add(t, "甲", r.URL)
			add(t, "乙", r.URL)
			want, saved := CertUnknown, ""
			if changed {
				want, saved = CertChanged, strings.Repeat("a", 64)
				_, err := app.UpdateConfig(func(c *app.Config) error {
					c.CloudServers = append([]app.CloudServer(nil), c.CloudServers...)
					c.CloudServers[0].CertFingerprint = saved
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			before := app.GetConfig()
			s := connect(t, m, id, testPassword, nil, want)
			sum := sha256.Sum256(r.Certificate().Raw)
			fp := hex.EncodeToString(sum[:])
			if s.SeenFingerprint != fp || s.SavedFingerprint != saved || r.probes.Load() != 0 || r.logins.Load() != 0 {
				t.Fatal("确认前只应取得正确的指纹")
			}
			if _, err := m.AcceptCert(t.Context(), id, strings.Repeat("b", 64)); !errors.Is(err, errCert) || !reflect.DeepEqual(before, app.GetConfig()) {
				t.Fatal("指纹不一致不应改配置")
			}
			s, err := m.AcceptCert(t.Context(), id, fp)
			if err != nil || s.State != Connected || r.logins.Load() != 1 || r.probes.Load() != 1 || s.SeenFingerprint != "" || s.SavedFingerprint != "" {
				t.Fatal("确认后应重新探测并使用原输入登录")
			}
			if before.CloudServers[0].CertFingerprint != saved {
				t.Fatal("修改了旧配置快照")
			}
			before.CloudServers[0].CertFingerprint = fp
			if !reflect.DeepEqual(before, app.GetConfig()) {
				t.Fatal("只能修改这一台的指纹")
			}
			raw, err := os.ReadFile(app.ConfigFile())
			if err != nil || !strings.Contains(string(raw), fp) || strings.Contains(string(raw), testPassword) || strings.Contains(string(raw), "private-cookie") {
				t.Fatal("配置没有正确落盘或含凭据")
			}
			if _, err := m.AcceptCert(t.Context(), id, fp); err == nil {
				t.Fatal("不接受重复确认")
			}
			connect(t, m, id, "", nil, Connected)
			if r.logins.Load() != 1 {
				t.Fatal("已记住指纹时应恢复会话")
			}
		})
	}
}

func TestCertStaleAfterEdit(t *testing.T) {
	r := newRemote(t, true)
	m, _ := setup(t)
	id := add(t, "甲", r.URL)
	s := connect(t, m, id, testPassword, nil, CertUnknown)
	if _, err := m.UpdateServer(id, app.CloudServerInput{Name: "新地址", Method: "url", URL: "https://127.0.0.1:1234"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AcceptCert(t.Context(), id, s.SeenFingerprint); err == nil || app.ListCloudServers()[0].CertFingerprint != "" {
		t.Fatal("不能把旧地址的指纹写到新地址")
	}
}

func TestCredentialFailure(t *testing.T) {
	r := newRemote(t, false)
	m, store := setup(t)
	id := add(t, "甲", r.URL)
	store.readErr = secret.ErrUnreadable
	connect(t, m, id, "", nil, NeedPassword)
	connect(t, m, id, testPassword, nil, Connected)
	store.readErr = secret.ErrKeyUnusable
	connect(t, m, id, "", nil, Unreachable)
	if len(store.data) != 2 || r.logins.Load() != 1 {
		t.Fatal("密钥暂时不可用时不能删凭据或继续登录")
	}
	store.readErr = nil
	m.Forget(id)
	store.fail = true
	s := connect(t, m, id, testPassword, nil, Unreachable)
	if s.Message != errCredentials.Error() {
		t.Fatal("不能回显存储错误细节")
	}
	if err := m.DeleteServer(id); !errors.Is(err, errCredentials) || len(app.ListCloudServers()) != 1 {
		t.Fatal("未能清理凭据不应删掉列表项")
	}
}

func TestDisableRememberWhileConnected(t *testing.T) {
	r := newRemote(t, false)
	m, store := setup(t)
	id := add(t, "甲", r.URL)
	connect(t, m, id, testPassword, nil, Connected)
	no := false
	_, err := m.UpdateServer(id, app.CloudServerInput{
		Name: "甲", Method: app.CloudMethodURL, URL: r.URL + "/", RememberPassword: &no,
	})
	if err != nil || m.Status()[0].State != Connected {
		t.Fatal("只关记住密码、网址规范化后不变时应保持连接")
	}
	if pw, _ := store.Get(passwordKey(id)); pw != "" {
		t.Fatal("关闭记住密码后还留着原密码")
	}
	if raw, _ := store.Get(sessionKey(id)); raw == "" {
		t.Fatal("关闭记住密码时应保留会话")
	}
	base, cookie := openFrame(t, entry(t, m, id))
	request(base+"/expired", "same-origin", cookie)
	waitFor(t, m, NeedPassword)
	if r.logins.Load() != 1 {
		t.Fatal("已关闭记住密码时不应重登")
	}
}

func TestStateEventsAndPrivacy(t *testing.T) {
	r := newRemote(t, true)
	m, _ := setup(t)
	id := add(t, "甲", r.URL)
	ch := make(chan events.Event, 16)
	events.Subscribe(func(e events.Event) {
		if e.Type == "cloud.state" && e.Data["id"] == id {
			select {
			case ch <- e:
			default:
			}
		}
	})
	s := connect(t, m, id, testPassword, nil, CertUnknown)
	s, err := m.AcceptCert(t.Context(), id, s.SeenFingerprint)
	if err != nil || s.State != Connected {
		t.Fatal("连接失败")
	}
	url, err := m.Entry(id)
	if err != nil || url == "" {
		t.Fatal("开框失败")
	}
	port := fmt.Sprint(m.active.relay.Port())
	check := func(raw []byte, state string) {
		t.Helper()
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil || data["state"] != state || data["id"] != id || data["message"] != messages[state] || data["changedAt"] == nil {
			t.Fatal("返回的状态字段不符")
		}
		fields := 4
		if state == CertUnknown {
			fields++
			if data["seenFingerprint"] == nil {
				t.Fatal("首次连接须带指纹")
			}
		}
		if len(data) != fields {
			t.Fatal("出现额外字段")
		}
		for _, secret := range []string{testPassword, "private-cookie", "amh_session", url, ":" + port, "/__entry/"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("状态含敏感内容")
			}
		}
	}
	for _, snapshot := range []State{s, m.Status()[0]} {
		b, _ := json.Marshal(snapshot)
		check(b, Connected)
	}
	m.Disconnect(id)
	for _, state := range []string{Connecting, CertUnknown, Connecting, Connected, Idle} {
		select {
		case e := <-ch:
			b, _ := json.Marshal(e.Data)
			check(b, state)
		case <-time.After(3 * time.Second):
			t.Fatalf("没收到 %s 事件", state)
		}
	}
}
