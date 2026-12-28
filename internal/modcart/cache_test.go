package modcart

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock 测试用的时钟：sleepUntil 不真等，把时间拨到要等到的那一刻（几个并发的一起等时取最晚的，不会多拨）。
type fakeClock struct {
	mu    sync.Mutex
	t     time.Time
	waits []time.Duration // 每一次要等多久
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Now()} }

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *fakeClock) sleepUntil(ctx context.Context, until time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if until.After(c.t) {
		c.waits = append(c.waits, until.Sub(c.t))
		c.t = until
	}
	return nil
}

func useClock(s *Service, c *fakeClock) { s.now, s.sleepUntil = c.now, c.sleepUntil }

// 查过的版本记几分钟：再算一遍前置不再问；Fresh 照常问（并写回去）；过了 cacheTTL 再问；换了 MC 版本是另一份。
func TestModrinthCache(t *testing.T) {
	mr := newFakeMR(t)
	s := New(t.TempDir(), mr.srv.URL)
	clock := newFakeClock()
	useClock(s, clock)
	ctx := context.Background()
	items, _, err := s.Add(ctx, Draft, []string{"aaa", "bbb"})
	if err != nil {
		t.Fatal(err)
	}
	total := func() int {
		n := 0
		for _, p := range []string{"/project/aaa/version", "/project/bbb/version", "/project/fapi/version", "/project/lib2/version",
			"/project/lib3/version", "/project/lib4/version", "/project/opt1/version", "/projects", "/version/v-lib1", "/versions"} {
			n += mr.count(p)
		}
		return n
	}
	plan1, err := s.Closure(ctx, items, Local{}, fabric, "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	cold := total()
	if cold == 0 || mr.count("/project/aaa/version") != 1 {
		t.Fatalf("第一次要联网：%d 个请求", cold)
	}
	plan2, err := s.Closure(ctx, items, Local{}, fabric, "1.20.1")
	if err != nil || total() != cold || strings.Join(titles(plan2.Files), ",") != strings.Join(titles(plan1.Files), ",") {
		t.Fatalf("几分钟之内再算不该再问：多了 %d 个请求，%v %v", total()-cold, titles(plan2.Files), err)
	}
	if _, err := s.Closure(Fresh(ctx), items, Local{}, fabric, "1.20.1"); err != nil || mr.count("/project/aaa/version") != 2 {
		t.Fatalf("Fresh 要重新问：%d %v", mr.count("/project/aaa/version"), err)
	}
	if _, err := s.Closure(ctx, items, Local{}, fabric, "1.21.1"); err != nil || mr.count("/project/aaa/version") != 3 {
		t.Fatalf("换了 MC 版本是另一份：%d %v", mr.count("/project/aaa/version"), err)
	}
	if _, err := s.Closure(ctx, items, Local{}, []string{"quilt", "fabric"}, "1.20.1"); err != nil || mr.count("/project/aaa/version") != 4 {
		t.Fatalf("换了加载器也是另一份：%d %v", mr.count("/project/aaa/version"), err)
	}
	clock.advance(cacheTTL - time.Second)
	_, _ = s.Closure(ctx, items, Local{}, fabric, "1.20.1")
	if mr.count("/project/aaa/version") != 4 {
		t.Fatalf("没过期（Fresh 那次刚写回去）不该问：%d", mr.count("/project/aaa/version"))
	}
	clock.advance(2 * time.Second)
	_, _ = s.Closure(ctx, items, Local{}, fabric, "1.20.1")
	if mr.count("/project/aaa/version") != 5 {
		t.Fatalf("过期了要重新问：%d", mr.count("/project/aaa/version"))
	}
}

// 几个窗口、AI 同时问同一个项目：只发一个请求，其余的等它；它失败了，等着的各自再问，不跟着失败。
func TestModrinthCacheInflight(t *testing.T) {
	var mu sync.Mutex
	hits, fail := 0, true
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		first := hits == 1
		mu.Unlock()
		if first {
			<-release
			if fail {
				http.Error(w, "坏了", http.StatusBadRequest) // 不重试的那种错
				return
			}
		}
		_ = json.NewEncoder(w).Encode([]mrVersion{{ID: "v1", ProjectID: "p1"}})
	}))
	t.Cleanup(srv.Close)
	s := New(t.TempDir(), srv.URL)
	run := func(n int) []error {
		var wg sync.WaitGroup
		errs := make([]error, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = s.versions(context.Background(), "p1", fabric, "1.20.1")
			}()
		}
		for { // 等第一个请求到了、别的都排上再放行（不掐表：看 inflight 里有没有它）
			s.cache.mu.Lock()
			_, busy := s.cache.inflight[versionsKey("p1", fabric, "1.20.1")]
			s.cache.mu.Unlock()
			mu.Lock()
			arrived := hits >= 1
			mu.Unlock()
			if busy && arrived {
				break
			}
			time.Sleep(time.Millisecond)
		}
		close(release)
		wg.Wait()
		return errs
	}
	errs := run(5)
	failed := 0
	for _, e := range errs {
		if e != nil {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("只有发请求的那一个跟着失败，等着的各自再问：%v", errs)
	}
	mu.Lock()
	h := hits
	mu.Unlock()
	if h < 2 || h > 5 {
		t.Fatalf("请求数：%d", h)
	}
	// 再来一批：已经记着了，一个请求都不发
	if _, err := s.versions(context.Background(), "p1", fabric, "1.20.1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != h {
		t.Fatalf("记着了不该再问：%d → %d", h, hits)
	}
}

// rateFake 照 Modrinth 的限流：每分钟 limit 个请求，响应头带 X-Ratelimit-Limit / -Remaining / -Reset，超了回 429。时间走假时钟。
// 项目 m0…：每两个有一个必装前置 d<i>（其中一半只写了版本 ID），每三个有一个可选前置 o<i>。
type rateFake struct {
	srv         *httptest.Server
	clock       *fakeClock
	limit       int
	mu          sync.Mutex
	windowStart time.Time
	used        int
	requests    int
	tooMany     int
	paths       map[string]int
}

func newRateFake(t *testing.T, clock *fakeClock, limit int) *rateFake {
	f := &rateFake{clock: clock, limit: limit, windowStart: clock.now(), paths: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func rfVersion(id string) map[string]any {
	var deps []map[string]any
	var i int
	if _, err := fmt.Sscanf(id, "m%d", &i); err == nil {
		if i%2 == 0 {
			if i%4 == 0 {
				deps = append(deps, map[string]any{"version_id": fmt.Sprintf("vd%d", i), "dependency_type": "required"})
			} else {
				deps = append(deps, map[string]any{"project_id": fmt.Sprintf("d%d", i), "dependency_type": "required"})
			}
		}
		if i%3 == 0 {
			deps = append(deps, map[string]any{"project_id": fmt.Sprintf("o%d", i), "dependency_type": "optional"})
		}
	}
	return map[string]any{"id": "v" + id, "project_id": id, "version_number": "1", "version_type": "release",
		"loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "dependencies": deps,
		"files": []map[string]any{{"url": "http://x/" + id + ".jar", "filename": id + ".jar", "primary": true, "size": 1}}}
}

func (f *rateFake) serve(w http.ResponseWriter, r *http.Request) {
	now := f.clock.now()
	f.mu.Lock()
	if !now.Before(f.windowStart.Add(time.Minute)) {
		f.windowStart, f.used = now, 0
	}
	f.requests++
	f.paths[r.URL.Path]++
	reset := int(math.Ceil(f.windowStart.Add(time.Minute).Sub(now).Seconds()))
	over := f.used >= f.limit
	if over {
		f.tooMany++
	} else {
		f.used++
	}
	remaining := f.limit - f.used
	f.mu.Unlock()
	w.Header().Set("X-Ratelimit-Limit", strconv.Itoa(f.limit))
	w.Header().Set("X-Ratelimit-Remaining", strconv.Itoa(remaining))
	w.Header().Set("X-Ratelimit-Reset", strconv.Itoa(reset))
	if over {
		http.Error(w, "too many", http.StatusTooManyRequests)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/projects":
		var ids []string
		_ = json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids)
		out := []map[string]any{}
		for _, id := range ids {
			out = append(out, map[string]any{"id": id, "slug": id, "title": id, "project_type": "mod", "server_side": "required"})
		}
		_ = json.NewEncoder(w).Encode(out)
	case p == "/versions":
		var ids []string
		_ = json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids)
		out := []map[string]any{}
		for _, id := range ids {
			v := rfVersion(strings.TrimPrefix(id, "v"))
			out = append(out, v)
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(p, "/version/"):
		_ = json.NewEncoder(w).Encode(rfVersion(strings.TrimPrefix(strings.TrimPrefix(p, "/version/"), "v")))
	case strings.HasSuffix(p, "/version"):
		_ = json.NewEncoder(w).Encode([]map[string]any{rfVersion(strings.TrimSuffix(strings.TrimPrefix(p, "/project/"), "/version"))})
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}
}

func (f *rateFake) stats() (requests, tooMany int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.tooMany
}

func rateItems(n int) []Item {
	var items []Item
	for i := range n {
		id := fmt.Sprintf("m%d", i)
		items = append(items, Item{ProjectID: id, Slug: id, Title: id, Kind: "mod"})
	}
	return items
}

// 清单 200 项、什么都没记着（冷的）：要三四百个请求，超过一分钟 300 个的额度。按响应头排队，等到下一分钟接着查，
// 不报错、不撞 429；查过以后只加一项（热的）只问新加的那几样。
func TestColdClosureWaitsForRateLimit(t *testing.T) {
	clock := newFakeClock()
	f := newRateFake(t, clock, 300)
	s := New(t.TempDir(), f.srv.URL)
	useClock(s, clock)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	start := clock.now()
	var notices []time.Duration
	var nmu sync.Mutex
	nctx := WithWaitNotice(ctx, func(d time.Duration, _ string) { nmu.Lock(); notices = append(notices, d); nmu.Unlock() })
	plan, err := s.Closure(nctx, rateItems(200), Local{}, fabric, "1.20.1")
	if err != nil {
		t.Fatalf("冷的检查不该报错：%v", err)
	}
	reqs, tooMany := f.stats()
	elapsed := clock.now().Sub(start)
	t.Logf("200 项冷检查：%d 个请求（/project/*/version %d 个、/versions %d 个、/projects %d 个），撞上 429 %d 次，真等了 %d 回（%v），假时钟走了 %v；要下载 %d 个文件",
		reqs, reqs-f.paths["/versions"]-f.paths["/projects"], f.paths["/versions"], f.paths["/projects"], tooMany, len(clock.waits), clock.waits, elapsed.Round(time.Second), len(plan.Files))
	if tooMany != 0 {
		t.Errorf("按响应头排队，不该撞上 429：%d 次", tooMany)
	}
	if reqs <= 300 || len(notices) == 0 || elapsed > time.Minute+5*time.Second {
		t.Errorf("要超过一分钟的额度、等过、最多等两个窗口：%d 个请求，等了 %d 回，%v", reqs, len(notices), elapsed)
	}
	if len(plan.Files) != 300 || len(plan.Optional) == 0 { // 200 项 + 100 个必装前置
		t.Errorf("结果不对：%d 个文件、%d 个可选前置", len(plan.Files), len(plan.Optional))
	}
	// 热的：刚查过，清单多了一项
	before, _ := f.stats()
	plan, err = s.Closure(ctx, rateItems(201), Local{}, fabric, "1.20.1")
	hot, _ := f.stats()
	t.Logf("刚查过、只加了一项：%d 个请求", hot-before)
	if err != nil || hot-before > 4 || len(plan.Files) != 302 { // m200 带一个必装前置
		t.Errorf("热的检查只问新加的：%d 个请求，%d 个文件 %v", hot-before, len(plan.Files), err)
	}
}

// 要等的比调用方给的时限还长：不干等到超时，直接说「每分钟最多查 300 次」；真撞上 429 时按头里的重置时间等，等完照常回来。
func TestRateLimitDeadlineAnd429(t *testing.T) {
	clock := newFakeClock()
	f := newRateFake(t, clock, 300)
	s := New(t.TempDir(), f.srv.URL)
	useClock(s, clock)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := s.Closure(ctx, rateItems(200), Local{}, fabric, "1.20.1")
	if err == nil || !strings.Contains(err.Error(), "每分钟最多查 300 次") || codeOf(err) != 502 {
		t.Fatalf("时限不够等时应直接说清：%v", err)
	}
	// 外面别的程序已经把这一分钟用完了（本地不知道）：撞上 429，按头里写的等到下一分钟再查
	clock.advance(time.Minute)
	f.mu.Lock()
	f.windowStart, f.used = clock.now(), 300
	f.mu.Unlock()
	s2 := New(t.TempDir(), f.srv.URL)
	useClock(s2, clock)
	before := clock.now()
	vs, err := s2.versions(context.Background(), "m1", fabric, "1.20.1")
	if err != nil || len(vs) != 1 || clock.now().Sub(before) < 55*time.Second {
		t.Fatalf("撞上 429 要等到重置再查：%v %v 等了 %v", vs, err, clock.now().Sub(before))
	}
}

// 按 SHA-1 认文件（服务器里已有的、清单里从电脑添加的）一次最多问 100 个：清单 200 项全是本地文件时分两批（#45）。
// 问过的记着，再认一遍不再问。
func TestVersionFilesInBatches(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hashes []string `json:"hashes"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sizes = append(sizes, len(body.Hashes))
		mu.Unlock()
		out := map[string]mrVersion{}
		for i, h := range body.Hashes {
			if i%2 == 0 {
				out[h] = mrVersion{ID: "v-" + h[:6], ProjectID: "p-" + h[:6]}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	s := New(t.TempDir(), srv.URL)
	var hashes []string
	for i := range 250 {
		hashes = append(hashes, fmt.Sprintf("%040x", i+1))
	}
	got, err := s.versionFiles(context.Background(), hashes)
	if err != nil || len(got) != 125 {
		t.Fatalf("认出来一半：%d %v", len(got), err)
	}
	mu.Lock()
	if fmt.Sprint(sizes) != "[100 100 50]" {
		t.Fatalf("应分三批、每批最多 100 个：%v", sizes)
	}
	mu.Unlock()
	if again, _ := s.versionFiles(context.Background(), hashes); len(again) != 125 {
		t.Fatalf("再认一遍：%d", len(again))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sizes) != 3 {
		t.Fatalf("问过的（连认不出的）记着，不该再问：%v", sizes)
	}
}
