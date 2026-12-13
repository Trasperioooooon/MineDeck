package modcart

import (
	"context"
	"strings"
	"sync"
	"time"
)

// ---- Modrinth 查询结果的短时缓存（#45）----
//
// 待装清单每加一项、移一项，界面都把整张清单的前置重算一遍；一次前置检查大约是项数的两倍个请求（每个项目、每个前置
// 都要问一次「有哪些版本」），Modrinth 每个 IP 每分钟只给 300 个。清单放到 200 项以后，不记下来的话每点一下就是三四百个请求。
// 所以把几样几分钟之内不会变的结果记下来（cacheTTL）：
//   - 某个项目在某组加载器和 MC 版本下有哪些版本（/project/{id}/version）：键是项目、加载器、版本，换了核心或版本自然对不上；
//   - 单个版本（/version/{id}、/versions?ids=[…]）；
//   - 项目的名称、slug、server_side、许可证这些（/projects?ids=[…]），按 ID 和 slug 各记一份；
//   - 文件的 SHA-1 属于哪个版本（/version_files），查不到的也记（不然服务器里每个不在 Modrinth 上的 jar 每次都要问）。
//
// 不记：搜索、下载、出错的结果（下次照常再问）。
//
// 什么时候不用缓存（Fresh）：真正安装的那一次（要装的是那一刻最新的版本，不能因为缓存装了几分钟前的版本），
// 和人点了「重新检查」。这两种照样把查到的写回去，之后的检查用新的。
// 几个窗口、AI 同时问同一样东西时只发一个请求（inflight），其余的等它回来；它要是失败了（比如它的调用方取消了），
// 等着的各自再问一次，不跟着失败。

// cacheTTL 记多久。做成变量是为了测试；测试里的时间走 Service.now，不真等。
var cacheTTL = 5 * time.Minute

// cacheMax 最多记多少条：超过时先扔掉过期的，还超就整个清掉（几千条一般用不到，这只是不让它无限长）。
const cacheMax = 20000

type freshKey struct{}

// Fresh 返回一个不读缓存的 ctx：用它查到的都是 Modrinth 那一刻的结果（照样写回缓存）。
func Fresh(ctx context.Context) context.Context { return context.WithValue(ctx, freshKey{}, true) }

func isFresh(ctx context.Context) bool { v, _ := ctx.Value(freshKey{}).(bool); return v }

type cacheEntry struct {
	at  time.Time
	val any
}

type flight struct {
	done chan struct{}
	val  any
	err  error
}

type mrCache struct {
	mu       sync.Mutex
	m        map[string]cacheEntry
	inflight map[string]*flight
}

func newCache() *mrCache {
	return &mrCache{m: map[string]cacheEntry{}, inflight: map[string]*flight{}}
}

// get 没过期的那一条。
func (s *Service) cacheGet(key string) (any, bool) {
	c := s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || s.now().Sub(e.at) >= cacheTTL {
		return nil, false
	}
	return e.val, true
}

func (s *Service) cachePut(key string, val any) {
	c := s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := s.now()
	if len(c.m) >= cacheMax {
		for k, e := range c.m {
			if now.Sub(e.at) >= cacheTTL {
				delete(c.m, k)
			}
		}
		if len(c.m) >= cacheMax {
			c.m = map[string]cacheEntry{}
		}
	}
	c.m[key] = cacheEntry{at: now, val: val}
}

// cached 有没过期的就用（ctx 是 Fresh 的除外）；没有就 fetch 一次并记下。同一个键正在问的，等那一个回来。
func (s *Service) cached(ctx context.Context, key string, fetch func() (any, error)) (any, error) {
	if !isFresh(ctx) {
		if v, ok := s.cacheGet(key); ok {
			return v, nil
		}
	}
	c := s.cache
	c.mu.Lock()
	if f, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-f.done:
			if f.err == nil {
				return f.val, nil
			}
			// 那一个失败了：自己再问一次（下面）
		case <-ctx.Done():
			return nil, ctxErr(ctx)
		}
		c.mu.Lock()
	}
	f := &flight{done: make(chan struct{})}
	c.inflight[key] = f
	c.mu.Unlock()
	f.val, f.err = fetch()
	c.mu.Lock()
	if c.inflight[key] == f {
		delete(c.inflight, key)
	}
	c.mu.Unlock()
	close(f.done)
	if f.err == nil {
		s.cachePut(key, f.val)
	}
	return f.val, f.err
}

func versionsKey(project string, loaders []string, mc string) string {
	return "vs|" + project + "|" + strings.Join(loaders, ",") + "|" + mc
}

func projectKeyID(id string) string     { return "pid|" + id }
func projectKeySlug(slug string) string { return "pslug|" + strings.ToLower(slug) }
func versionKey(id string) string       { return "v|" + id }
func hashKey(sha1 string) string        { return "h|" + strings.ToLower(sha1) }

// hashHit 按 SHA-1 查到的结果：ok=false 是 Modrinth 上没有这个文件（也记着）。
type hashHit struct {
	v  mrVersion
	ok bool
}
