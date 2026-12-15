package mcdr

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

const maxCacheEntries = 512

type pathStamp struct {
	path    string
	exists  bool
	mode    os.FileMode
	size    int64
	modTime time.Time
}

func (a pathStamp) same(b pathStamp) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return a.mode == b.mode && a.size == b.size && a.modTime.Equal(b.modTime)
}

func stampOf(p string) (pathStamp, bool) {
	st, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return pathStamp{path: p, exists: false}, true
		}
		return pathStamp{}, false
	}
	return pathStamp{
		path:    p,
		exists:  true,
		mode:    st.Mode(),
		size:    st.Size(),
		modTime: st.ModTime(),
	}, true
}

type watchSet struct {
	seen      map[string]struct{}
	stamps    []pathStamp
	cacheable bool
}

func newWatchSet() *watchSet {
	return &watchSet{
		seen:      map[string]struct{}{},
		cacheable: true,
	}
}

func (w *watchSet) record(p string, st os.FileInfo, err error) {
	if w == nil || p == "" {
		return
	}
	k := pathKey(p)
	if _, dup := w.seen[k]; dup {
		return
	}
	w.seen[k] = struct{}{}
	if err == nil || errors.Is(err, errNotRegular) {
		if st != nil {
			w.stamps = append(w.stamps, pathStamp{
				path:    p,
				exists:  true,
				mode:    st.Mode(),
				size:    st.Size(),
				modTime: st.ModTime(),
			})
			return
		}
	}
	if st == nil && errors.Is(err, os.ErrNotExist) {
		w.stamps = append(w.stamps, pathStamp{path: p, exists: false})
		return
	}
	// 非「不存在」或读写途中的临时性错误（如权限、占用、打开瞬间被替换）：本次结果不进缓存，下次重新检查。
	w.cacheable = false
}

func (w *watchSet) unusable() {
	if w != nil {
		w.cacheable = false
	}
}

type cacheEntry struct {
	stamps []pathStamp
	info   *Info // nil 表示负缓存（当前非 MCDR 目录）
}

// Cache 并发安全的按文件/目录修改时间缓存，供实例列表每几秒轮询时复用 MCDR 识别结果。
// 命中缓存时仅对相关路径执行 os.Lstat 核对存在性、类型、大小与修改时间，不打开文件、不解析 YAML、不列插件目录。
type Cache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
}

// NewCache 新建一个空的 MCDR 识别缓存。
func NewCache() *Cache {
	return &Cache{entries: map[string]cacheEntry{}}
}

// Inspect 带修改时间缓存地识别 serverDir。返回的 *Info 是独立副本，可安全修改。
func (c *Cache) Inspect(serverDir string) *Info {
	if c == nil {
		return Inspect(serverDir)
	}
	dir := cleanAbs(serverDir)
	if dir == "" {
		return nil
	}
	key := pathKey(dir)
	c.mu.RLock()
	ent, ok := c.entries[key]
	c.mu.RUnlock()
	if ok && stampsUnchanged(ent.stamps) {
		return cloneInfo(ent.info)
	}

	w := newWatchSet()
	info := inspectCore(dir, w)
	if w.cacheable {
		c.mu.Lock()
		if c.entries == nil {
			c.entries = map[string]cacheEntry{}
		}
		if _, exists := c.entries[key]; !exists && len(c.entries) >= maxCacheEntries {
			c.entries = map[string]cacheEntry{}
		}
		c.entries[key] = cacheEntry{
			stamps: w.stamps,
			info:   cloneInfo(info),
		}
		c.mu.Unlock()
	}
	return cloneInfo(info)
}

func stampsUnchanged(stamps []pathStamp) bool {
	for _, want := range stamps {
		cur, ok := stampOf(want.path)
		if !ok || !want.same(cur) {
			return false
		}
	}
	return true
}

func cloneInfo(in *Info) *Info {
	if in == nil {
		return nil
	}
	cp := *in
	return &cp
}

func pathKey(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}
