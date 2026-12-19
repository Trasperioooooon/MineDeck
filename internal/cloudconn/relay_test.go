package cloudconn

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
)

func entry(t *testing.T, m *Manager, id string) string {
	t.Helper()
	url, err := m.Entry(id)
	if err != nil || !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.Contains(url, "/__entry/") {
		t.Fatal("未取得有效的一次性入口")
	}
	return url
}

// 不把包含一次性地址的 *url.Error 写到测试日志。
func request(url, site string, cookie *http.Cookie) *http.Response {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Sec-Fetch-Site", site)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return nil // 失效时中转口会直接关闭下游连接
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

func openFrame(t *testing.T, url string) (string, *http.Cookie) {
	t.Helper()
	resp := request(url, "same-site", nil)
	if resp == nil || resp.StatusCode != 200 || len(resp.Cookies()) != 1 ||
		resp.Header.Get("Content-Security-Policy") != "frame-ancestors http://127.0.0.1:27333" {
		t.Fatal("入口响应或父页来源错误")
	}
	if replay := request(url, "same-site", nil); replay == nil || replay.StatusCode != 403 {
		t.Fatal("入口应当只能用一次")
	}
	base, _, _ := strings.Cut(url, "/__entry/")
	if res := request(base+"/", "same-origin", resp.Cookies()[0]); res == nil || res.StatusCode != 204 {
		t.Fatal("中转口没有使用最新会话")
	}
	return base, resp.Cookies()[0]
}

func waitFor(t *testing.T, m *Manager, state string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := m.Status()[0].State
		if got == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 %s 超时，当前 %s", state, got)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestUnauthorized(t *testing.T) {
	for _, tc := range []struct {
		name             string
		remember, reject bool
		logins           int32
	}{
		{"renew", true, false, 2},
		{"wrongPassword", true, true, 2},
		{"noPassword", false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRemote(t, false)
			m, store := setup(t)
			id := add(t, "甲", r.URL)
			connect(t, m, id, testPassword, &tc.remember, Connected)
			old, _ := store.Get(sessionKey(id))
			base, cookie := openFrame(t, entry(t, m, id))
			unused := entry(t, m, id)
			r.reject.Store(tc.reject)
			var wg sync.WaitGroup
			for range 6 {
				wg.Go(func() { request(base+"/expired", "same-origin", cookie) })
			}
			wg.Wait()
			if tc.remember && !tc.reject {
				waitFor(t, m, Connected)
				next, _ := store.Get(sessionKey(id))
				if next == "" || next == old {
					t.Fatal("重登后没有换上新会话")
				}
				if res := request(unused, "same-site", nil); res != nil && res.StatusCode == 200 {
					t.Fatal("旧入口还可用")
				}
				nextBase, nextCookie := openFrame(t, entry(t, m, id))
				// 新会话立刻又被拒时不能循环重登。
				request(nextBase+"/expired", "same-origin", nextCookie)
			}
			waitFor(t, m, NeedPassword)
			if r.logins.Load() != tc.logins {
				t.Fatalf("登录次数 = %d，预期 %d", r.logins.Load(), tc.logins)
			}
			if raw, _ := store.Get(sessionKey(id)); raw != "" {
				t.Fatal("失效会话没有删除")
			}
			if _, err := m.Entry(id); err == nil {
				t.Fatal("失效会话不应再签发入口")
			}
			if tc.reject {
				connect(t, m, id, "", nil, NeedPassword)
				if r.logins.Load() != 2 {
					t.Fatal("不能重试错误密码")
				}
			}
		})
	}
}

func TestLeaveEntryAndSwitch(t *testing.T) {
	r := newRemote(t, false)
	m, _ := setup(t)
	a := add(t, "甲", r.URL)
	b := add(t, "乙", r.URL)
	var now time.Duration
	var fire func()
	m.afterFunc = func(d time.Duration, f func()) *time.Timer {
		if d != 10*time.Minute {
			t.Fatal("保留时间应为十分钟")
		}
		at := now + d
		fire = func() {
			if now >= at {
				f() // 模拟 Stop 时已经排队的回调
			}
		}
		return time.NewTimer(time.Hour)
	}
	if _, err := m.Entry(a); err == nil || !strings.Contains(err.Error(), "连接") {
		t.Fatal("未连接应拒绝入口")
	}
	connect(t, m, a, testPassword, nil, Connected)
	first := entry(t, m, a)
	if err := m.Leave(a); err != nil {
		t.Fatal(err)
	}
	now += 9 * time.Minute
	fire()
	if second := entry(t, m, a); first == second {
		t.Fatal("应重新签发入口")
	}
	now += time.Minute
	fire()
	openFrame(t, first)
	if r.logins.Load() != 1 || r.probes.Load() != 1 || m.Status()[0].State != Connected {
		t.Fatal("十分钟内开框应取消断开且不重连")
	}
	m.Leave(a)
	now += 10 * time.Minute
	fire()
	if m.Status()[0].State != Idle {
		t.Fatal("离开十分钟没有断开")
	}
	connect(t, m, a, "", nil, Connected)
	m.frameOK = func() bool { return false }
	if _, err := m.Entry(a); err == nil || !strings.Contains(err.Error(), "窗口") {
		t.Fatal("过滤未装上应拒绝")
	}
	m.frameOK = func() bool { return true }
	old := entry(t, m, a)
	m.Leave(a)
	connect(t, m, b, testPassword, nil, Connected)
	now += 10 * time.Minute
	fire()
	if s := m.Status(); s[0].State != Idle || s[1].State != Connected {
		t.Fatal("旧计时器不能断开新连接")
	}
	if _, err := m.Entry(a); err == nil || request(old, "same-site", nil) != nil {
		t.Fatal("换台时应先断开原中转口")
	}
	openFrame(t, entry(t, m, b))
	m.Close()
	m.Close()
	if _, err := m.Connect(t.Context(), b, "", nil); err == nil || m.Status()[1].State != Idle {
		t.Fatal("退出后不应重新连接")
	}
}

func TestCancelInFlight(t *testing.T) {
	for _, action := range []string{"same", "switch", "edit", "delete", "disconnect", "close"} {
		t.Run(action, func(t *testing.T) {
			started := make(chan struct{})
			var blocked atomic.Bool
			slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/api/auth/probe" {
					io.WriteString(w, `{"ok":true,"data":{"needLogin":true}}`)
					return
				}
				io.Copy(io.Discard, req.Body)
				if blocked.CompareAndSwap(false, true) {
					close(started)
					select {
					case <-req.Context().Done():
					case <-time.After(5 * time.Second):
					}
				}
				http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "stale", HttpOnly: true, Path: "/"})
			}))
			defer slow.Close()
			r := newRemote(t, false)
			m, store := setup(t)
			a := add(t, "甲", slow.URL)
			b := add(t, "乙", r.URL)
			done := make(chan error, 1)
			go func() {
				_, err := m.Connect(t.Context(), a, testPassword, nil)
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("登录没有开始")
			}
			if m.Status()[0].State != Connecting {
				t.Fatal("应能在登录期间查询状态")
			}
			var err error
			switch action {
			case "same":
				connect(t, m, a, "", nil, NeedPassword)
			case "switch":
				connect(t, m, b, testPassword, nil, Connected)
			case "edit":
				_, err = m.UpdateServer(a, app.CloudServerInput{Name: "新", Method: "url", URL: r.URL})
			case "delete":
				err = m.DeleteServer(a)
			case "disconnect":
				err = m.Disconnect(a)
			case "close":
				m.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, errCanceled) {
					t.Fatal("旧连接未取消")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("未能及时取消旧连接")
			}
			pw, _ := store.Get(passwordKey(a))
			session, _ := store.Get(sessionKey(a))
			if pw != "" || session != "" {
				t.Fatal("已取消的请求写回了凭据")
			}
		})
	}
}

func TestConcurrentConnections(t *testing.T) {
	r := newRemote(t, false)
	m, _ := setup(t)
	ids := []string{add(t, "甲", r.URL), add(t, "乙", r.URL)}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			id := ids[i%2]
			m.Connect(t.Context(), id, testPassword, nil)
			m.Status()
			m.Leave(id)
			m.Entry(id)
			if i%3 == 0 {
				m.Disconnect(id)
			}
		})
	}
	wg.Wait()
	active := 0
	for _, s := range m.Status() {
		switch s.State {
		case Connected:
			active++
		case Idle:
		default:
			t.Fatalf("并发结束后状态异常 %s", s.State)
		}
	}
	if active > 1 {
		t.Fatal("同时连上了多台服务器")
	}
}
