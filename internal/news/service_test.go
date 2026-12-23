package news

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// site 一个假的发布地址：body 和 etag 随时能换，记下收到几次、每次带的 If-None-Match。
type site struct {
	*httptest.Server
	mu    sync.Mutex
	body  []byte
	etag  string
	code  int
	tags  []string
	block chan struct{} // 不为 nil 时等它关掉再回
}

func newSite(t *testing.T, body []byte) *site {
	t.Helper()
	s := &site{body: body, code: 200}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.tags = append(s.tags, r.Header.Get("If-None-Match"))
		body, etag, code, block := s.body, s.etag, s.code, s.block
		s.mu.Unlock()
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			}
		}
		if etag != "" {
			w.Header().Set("ETag", etag)
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.WriteHeader(code)
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) set(fn func(*site)) { s.mu.Lock(); defer s.mu.Unlock(); fn(s) }
func (s *site) hits() []string     { s.mu.Lock(); defer s.mu.Unlock(); return slices.Clone(s.tags) }

func newService(t *testing.T, c *clock, dir string, urls ...string) *Service {
	t.Helper()
	return New(Options{Dir: dir, Version: "3.5.0", URLs: urls, Client: &http.Client{}, Now: c.now})
}

// unplugged 网线拔了。不拿「刚关掉的端口」当连不上：那个端口可能马上被别的测试用去。
type unplugged struct{}

func (unplugged) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no such host")
}

func start() *clock {
	return &clock{t: time.Date(2026, 12, 23, 9, 30, 0, 0, time.FixedZone("", 9*3600))}
}

var bg = context.Background()

func TestFirstFetchAndCache(t *testing.T) {
	c, dir := start(), t.TempDir()
	main, spare := newSite(t, feedOf(mod("m1"))), newSite(t, feedOf(mod("spare")))
	main.block = make(chan struct{})
	s := newService(t, c, dir, main.URL, spare.URL)
	if st := s.Get(bg, false); !st.Fetching || len(st.Items) != 0 || st.Items == nil || st.Checked != "" || st.Failed != "" {
		t.Fatalf("第一次问应马上回「正在取」：%+v", st)
	}
	close(main.block)
	st := s.Get(bg, true)
	if st.Fetching || !slices.Equal(ids(st.Items), []string{"m1"}) || st.Checked != "2026-12-23T09:30:00+09:00" || st.Failed != "" {
		t.Fatalf("取到以后：%+v", st)
	}
	if len(spare.hits()) != 0 {
		t.Error("第一个地址取到了，不该再问第二个")
	}
	// 重开程序：缓存没过期，读本机的，不联网
	if st := newService(t, c, dir, main.URL).Get(bg, true); !slices.Equal(ids(st.Items), []string{"m1"}) || st.Checked == "" || len(main.hits()) != 1 {
		t.Errorf("应读本机缓存：%+v，问了 %d 次", st, len(main.hits()))
	}
	if got := newService(t, c, dir, main.URL).Items(); !slices.Equal(ids(got), []string{"m1"}) {
		t.Errorf("不去取也应给出缓存里的：%v", ids(got))
	}
}

// 前一个地址不能用（出错、内容不合格、太大、跳到 http）就试下一个。
func TestFallsBackToNextURL(t *testing.T) {
	plain := newSite(t, feedOf(mod("plain")))
	for name, set := range map[string]func(*site){
		"404": func(s *site) { s.code = 404 },
		"登录页": func(s *site) { s.body = []byte("<html>") },
		"太大":  func(s *site) { s.body = append(s.body, strings.Repeat(" ", maxFeed)...) },
		"别的格式": func(s *site) {
			s.body = []byte(`{"schema":9,"items":[]}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad, good := newSite(t, feedOf(mod("bad"))), newSite(t, feedOf(mod("good")))
			set(bad)
			st := newService(t, start(), t.TempDir(), bad.URL, good.URL).Get(bg, true)
			if !slices.Equal(ids(st.Items), []string{"good"}) || st.Failed != "" {
				t.Errorf("应用第二个地址的：%+v", st)
			}
		})
	}
	jump := httptest.NewServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(jump.Close)
	st := newService(t, start(), t.TempDir(), jump.URL).Get(bg, true)
	if len(st.Items) != 0 || len(plain.hits()) != 0 || !strings.Contains(st.Failed, "重定向") {
		t.Errorf("跳到 http 的不该跟：%+v", st)
	}
}

func TestETag(t *testing.T) {
	c, dir := start(), t.TempDir()
	a, b := newSite(t, feedOf(mod("a1"))), newSite(t, feedOf(mod("b1")))
	a.etag, b.etag = `"a-1"`, `"b-1"`
	s := newService(t, c, dir, a.URL, b.URL)
	s.Get(bg, true)
	c.add(maxAge)
	st := s.Get(bg, true)
	if got := a.hits(); !slices.Equal(got, []string{"", `"a-1"`}) {
		t.Fatalf("第二次应带上次的 ETag：%q", got)
	}
	if !slices.Equal(ids(st.Items), []string{"a1"}) || st.Checked != "2026-12-23T15:30:00+09:00" {
		t.Errorf("内容没变时留着原来的，更新时间算这一次：%+v", st)
	}
	// 更新时间也要存下：重开程序不该又去取
	if newService(t, c, dir, a.URL, b.URL).Get(bg, true); len(a.hits()) != 2 {
		t.Error("重开以后不该又去取")
	}
	// 换成从第二个地址取的，再问第一个时不能带第二个地址给的 ETag；内容换了照样换上
	a.set(func(s *site) { s.code = 500; s.etag = "" })
	c.add(maxAge)
	if st = s.Get(bg, true); !slices.Equal(ids(st.Items), []string{"b1"}) {
		t.Fatalf("应换成第二个地址的：%+v", st)
	}
	a.set(func(s *site) { s.code, s.etag, s.body = 200, `"b-1"`, feedOf(mod("a2")) })
	c.add(maxAge)
	if st = s.Get(bg, true); !slices.Equal(ids(st.Items), []string{"a2"}) {
		t.Errorf("ETag 只能拿去问给它的那个地址：%+v", st)
	}
}

func TestKeepsCacheWhenFailing(t *testing.T) {
	c := start()
	a := newSite(t, feedOf(mod("m1")))
	s := newService(t, c, t.TempDir(), a.URL)
	s.Get(bg, true)
	c.add(maxAge)
	a.set(func(s *site) { s.code = 503 })
	st := s.Get(bg, true)
	if !slices.Equal(ids(st.Items), []string{"m1"}) || !strings.Contains(st.Failed, "HTTP 503") || st.Offline || st.Checked != "2026-12-23T09:30:00+09:00" {
		t.Errorf("没取到时留着原来的，说明原因：%+v", st)
	}
	s.o.Client = &http.Client{Transport: unplugged{}}
	if st = s.Refresh(bg); !st.Offline || st.Failed == "" || len(st.Items) != 1 {
		t.Errorf("连不上：%+v", st)
	}
	s = newService(t, c, t.TempDir(), a.URL)
	s.o.Client = &http.Client{Transport: unplugged{}}
	if st = s.Get(bg, true); len(st.Items) != 0 || st.Items == nil || !st.Offline || st.Fetching {
		t.Errorf("没有缓存又连不上：%+v", st)
	}
}

// 什么时候去取：自动的看 6 小时，失败以后隔 10 分钟；「刷新」刚成功过的不重复取，失败过的马上能重试。
func TestWhenToFetch(t *testing.T) {
	c := start()
	a := newSite(t, feedOf(mod("m1")))
	s := newService(t, c, t.TempDir(), a.URL)
	step := func(what string, want int, fn func()) {
		t.Helper()
		before := len(a.hits())
		fn()
		if got := len(a.hits()) - before; got != want {
			t.Errorf("%s：取了 %d 次，应为 %d", what, got, want)
		}
	}
	get, refresh := func() { s.Get(bg, true) }, func() { s.Refresh(bg) }
	step("第一次", 1, get)
	c.add(maxAge - time.Second)
	step("不到 6 小时", 0, get)
	step("不到 6 小时，点刷新", 1, refresh)
	c.add(minGap - time.Second)
	step("刚刷新过又点", 0, refresh)
	c.add(time.Second)
	step("过了 10 分钟再点", 1, refresh)
	a.set(func(s *site) { s.code = 500 })
	c.add(maxAge)
	step("过了 6 小时", 1, get)
	step("刚失败过，自动的不马上再试", 0, get)
	step("刚失败过，点重试", 1, refresh)
	c.add(minGap)
	step("失败以后过了 10 分钟", 1, get)
	a.set(func(s *site) { s.code = 200 })
	step("重试", 1, refresh)
	c.add(-24 * time.Hour)
	step("电脑的时间往回调过", 1, get)
}

// 几处同时要，只取一轮；发起的页面先走了，这一轮照样取完、存下。
func TestOneRoundAtATime(t *testing.T) {
	c, dir := start(), t.TempDir()
	a := newSite(t, feedOf(mod("m1")))
	a.block = make(chan struct{})
	s := newService(t, c, dir, a.URL)
	gone, cancel := context.WithCancel(bg)
	cancel()
	if st := s.Refresh(gone); !st.Fetching {
		t.Errorf("等的人走了应马上返回：%+v", st)
	}
	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := State{}
			if i%2 == 0 {
				st = s.Get(bg, true)
			} else {
				st = s.Refresh(bg)
			}
			if len(st.Items) == 1 && !st.Fetching {
				ok.Add(1)
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(a.block)
	wg.Wait()
	if ok.Load() != 8 || len(a.hits()) != 1 {
		t.Errorf("8 处都应等到结果、只取一次：%d 处，取了 %d 次", ok.Load(), len(a.hits()))
	}
	if _, err := os.Stat(filepath.Join(dir, "cache.json")); err != nil {
		t.Errorf("应存下缓存：%v", err)
	}
}

// 还没同意协议时不联网、不写文件；同意以后不用重开程序。
func TestWaitsForConsent(t *testing.T) {
	a := newSite(t, feedOf(mod("m1")))
	dir := filepath.Join(t.TempDir(), "news")
	var ready atomic.Bool
	s := New(Options{Dir: dir, Version: "3.5.0", URLs: []string{a.URL}, Client: &http.Client{}, Ready: ready.Load})
	s.Start()
	if st := s.Refresh(bg); st.Fetching || len(st.Items) != 0 || len(a.hits()) != 0 {
		t.Fatalf("同意以前不该去取：%+v", st)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("同意以前不该建文件夹：%v", err)
	}
	ready.Store(true)
	if st := s.Get(bg, true); len(st.Items) != 1 {
		t.Errorf("同意以后应能取：%+v", st)
	}
	// 有缓存、配置却没了（回到同意协议那一步）：条目不给出去，别处拿不到它去问 Modrinth
	ready.Store(false)
	if got := s.Items(); len(got) != 0 {
		t.Errorf("还不能联网时不该给出条目：%v", ids(got))
	}
}

// 缓存文件也按不可信数据再校验一遍；坏了当没有。
func TestCacheIsValidatedAgain(t *testing.T) {
	c := start()
	write := func(t *testing.T, v any) string {
		dir := t.TempDir()
		b, ok := v.([]byte)
		if !ok {
			b, _ = json.Marshal(v)
		}
		if err := os.WriteFile(filepath.Join(dir, "cache.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	cache := func(feed []byte) obj {
		return obj{"v": 1, "checkedAt": c.now(), "source": "https://x.test/", "feed": json.RawMessage(feed)}
	}
	dir := write(t, cache(feedOf(mod("ok"), mod("bad", obj{"links": []obj{{"label": "x", "url": "javascript:alert(1)"}}}), mod("newer", obj{"minVersion": "3.6.0"}))))
	if st := newService(t, c, dir, "http://127.0.0.1:1").Get(bg, true); !slices.Equal(ids(st.Items), []string{"ok"}) || st.Failed != "" {
		t.Errorf("缓存里不合格的不该出来：%+v", st)
	}
	if st := New(Options{Dir: dir, Version: "3.6.0", URLs: []string{"http://127.0.0.1:1"}, Client: &http.Client{}, Now: c.now}).Get(bg, true); !slices.Equal(ids(st.Items), []string{"ok", "newer"}) {
		t.Errorf("升级以后原来看不了的应出来：%+v", st)
	}
	for name, v := range map[string]any{
		"写了一半": []byte(`{"v":1,"checkedAt":"2026-`), "空文件": []byte{}, "别的版本": obj{"v": 9, "checkedAt": c.now(), "feed": json.RawMessage(feedOf(mod("ok")))},
		"内容不合格": cache([]byte(`{"schema":1,"items":[]}`)), "没有内容": obj{"v": 1, "checkedAt": c.now()},
	} {
		a := newSite(t, feedOf(mod("fresh")))
		if st := newService(t, c, write(t, v), a.URL).Get(bg, true); !slices.Equal(ids(st.Items), []string{"fresh"}) {
			t.Errorf("%s：应当作没有缓存、重新取：%+v", name, st)
		}
	}
}

func TestSlowServerTimesOut(t *testing.T) {
	old := tryTimeout
	tryTimeout = 500 * time.Millisecond // 好的那个地址也只有这么久，太短的话机器忙时会一起超时
	t.Cleanup(func() { tryTimeout = old })
	slow, good := newSite(t, feedOf(mod("slow"))), newSite(t, feedOf(mod("good")))
	slow.block = make(chan struct{})
	t.Cleanup(func() { close(slow.block) })
	if st := newService(t, start(), t.TempDir(), slow.URL, good.URL).Get(bg, true); !slices.Equal(ids(st.Items), []string{"good"}) {
		t.Errorf("一直不回的应放弃、换下一个：%+v", st)
	}
}

// 内容里有 < > & 时缓存也读得回来。
func TestCacheRoundTrip(t *testing.T) {
	c, dir := start(), t.TempDir()
	body := strings.Repeat("<&>", maxBody/3)
	var items []any
	for i := range 60 {
		items = append(items, mod("m"+string(rune('a'+i/26))+string(rune('a'+i%26)), obj{"body": body}))
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(obj{"schema": 1, "items": items})
	if b.Len() > maxFeed || b.Len() < maxFeed*9/10 {
		t.Fatalf("这条用例要的是接近上限的大小：%d", b.Len())
	}
	a := newSite(t, []byte(b.String()))
	newService(t, c, dir, a.URL).Get(bg, true)
	a.Close()
	if st := newService(t, c, dir, a.URL).Get(bg, true); len(st.Items) != 60 || st.Items[0].Body != body || st.Failed != "" {
		t.Errorf("重开以后应读回 60 条：%d %s", len(st.Items), st.Failed)
	}
}
