package java

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

// ScannedJava 本机已安装（非本工具便携部署）的 Java。
type ScannedJava struct {
	Path    string       `json:"path"`
	Major   int          `json:"major"`
	Version string       `json:"version"`
	Check   *CheckResult `json:"check,omitempty"`
	UsedBy  []JavaUser   `json:"usedBy,omitempty"`
	// Manual 用户手动添加的（AddManual）。扫描只看系统登记的、环境变量和常见安装目录，别处的找不到，换掉缓存时要靠它并回去
	Manual bool `json:"manual,omitempty"`
}

var (
	scanMu sync.Mutex
	cached []ScannedJava
	loaded bool
)

func cacheFile() string { return filepath.Join(app.CacheDir, "javas.json") }

// Cached 返回上次扫描结果（进程内存 + 磁盘缓存），手动添加的也在里面。
func Cached() []ScannedJava {
	scanMu.Lock()
	defer scanMu.Unlock()
	loadLocked()
	out := make([]ScannedJava, len(cached))
	copy(out, cached)
	for i := range out {
		out[i].Check = cachedCheck(out[i].Path)
	}
	return out
}

// loadLocked 第一次用到时把磁盘上的缓存读进来。调用方拿着 scanMu。
func loadLocked() {
	if loaded {
		return
	}
	loaded = true
	if b, err := os.ReadFile(cacheFile()); err == nil {
		_ = json.Unmarshal(b, &cached)
	}
}

// storeLocked 换掉缓存并存盘。调用方拿着 scanMu：存盘也在锁里，扫描和手动添加同时存时，后存的才不会是旧的那份。
// 文件里有用户手动添加的，丢了要他重新找一遍，所以用原子替换。
func storeLocked(list []ScannedJava) {
	clean := make([]ScannedJava, len(list))
	copy(clean, list)
	for i := range clean {
		clean[i].Check = nil  // 检查结果只留内存，重启后重新检查
		clean[i].UsedBy = nil // 关联服务器按当前实例实时计算，不落缓存
	}
	cached, loaded = clean, true
	if !app.StorageReady() {
		return
	}
	if b, err := json.MarshalIndent(clean, "", "  "); err == nil {
		_ = atomicfile.Write(cacheFile(), b, 0o644)
	}
}

// replaceScanned 用这次扫描的结果换掉缓存，手动添加的并回去：文件已经不在的（gone，键见 checkKey）剔掉，别的都留着；
// 这次没探测出版本的也留，沿用原来记的（机器忙时 java -version 会超时）。
// 从现在的缓存里取，不用扫描开始时看到的那份：扫描要好几秒，中途添加的也得留下。
func replaceScanned(found []ScannedJava, gone map[string]bool) []ScannedJava {
	scanMu.Lock()
	defer scanMu.Unlock()
	loadLocked()
	at := make(map[string]int, len(found))
	for i := range found {
		at[checkKey(found[i].Path)] = i
	}
	for _, old := range cached {
		k := checkKey(old.Path)
		if !old.Manual || gone[k] {
			continue
		}
		if i, ok := at[k]; ok {
			found[i].Manual = true
		} else {
			found = append(found, old)
		}
	}
	sort.Slice(found, func(a, b int) bool {
		if found[a].Major != found[b].Major {
			return found[a].Major > found[b].Major
		}
		return found[a].Path < found[b].Path
	})
	storeLocked(found)
	return found
}

// ownRuntime 路径在不在 MineDeck 自己的便携运行时文件夹里。那些由 MineDeck 装和卸，不算本机装的 Java。
func ownRuntime(p string) bool {
	return strings.HasPrefix(strings.ToLower(p), strings.ToLower(app.RuntimesDir))
}

// Scan 扫描本机 Java（注册表或系统的 Java 目录 / JAVA_HOME / PATH / 常见安装目录），连同以前手动添加的一起验证版本后缓存。
func Scan() []ScannedJava {
	seen := map[string]string{} // lower(path) -> 原始路径
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if skipJava(p) {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			p = homeExe(p)
		}
		if !strings.EqualFold(filepath.Base(p), exeName) {
			return
		}
		if _, err := os.Stat(p); err != nil {
			return
		}
		if ownRuntime(p) {
			return
		}
		seen[seenKey(p)] = p
	}

	// 1. 系统登记的（Windows 是注册表；按平台，见 scan_windows.go / scan_darwin.go）
	registeredJavas(add)

	// 2. JAVA_HOME 与 PATH
	add(os.Getenv("JAVA_HOME"))
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		add(filepath.Join(dir, exeName))
	}

	// 3. 常见安装目录（按平台）
	commonJavaDirs(add)

	// 4. 手动添加的：不在上面几处里，同一个路径上也可能换过版本，跟着重新验证。文件已经不在的记下来，换缓存时剔掉
	paths := make(map[string]string, len(seen)) // checkKey(path) -> 原始路径
	for _, p := range seen {
		paths[checkKey(p)] = p
	}
	gone := map[string]bool{}
	for _, j := range Cached() {
		if !j.Manual {
			continue
		}
		k := checkKey(j.Path)
		if _, err := os.Stat(j.Path); errors.Is(err, fs.ErrNotExist) {
			gone[k] = true
		} else if _, ok := paths[k]; !ok {
			paths[k] = j.Path
		}
	}

	// 5. 并发验证版本
	type result struct {
		j  ScannedJava
		ok bool
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	results := make(chan result, len(paths))
	for _, p := range paths {
		wg.Add(1)
		sem <- struct{}{}
		go func(path string) {
			defer wg.Done()
			defer func() { <-sem }()
			if ver, major, ok := probeJava(path); ok {
				results <- result{ScannedJava{Path: path, Major: major, Version: ver}, true}
			}
		}(p)
	}
	wg.Wait()
	close(results)
	var list []ScannedJava
	for r := range results {
		if r.ok {
			list = append(list, r.j)
		}
	}
	return replaceScanned(list, gone)
}

var verRe = regexp.MustCompile(`version "([^"]+)"`)

// probeJava 运行 java -version 验证并解析版本。
func probeJava(path string) (version string, major int, ok bool) {
	out, err := runJavaVersion(context.Background(), path)
	if err != nil {
		return "", 0, false
	}
	m := verRe.FindSubmatch(out)
	if m == nil {
		return "", 0, false
	}
	version = string(m[1])
	major = runtimeMajor(version)
	return version, major, major > 0
}

// AddManual 手动添加一个 Java 路径（验证后加入缓存，以后重新扫描也留着，见 replaceScanned）。
func AddManual(path string) (*ScannedJava, error) {
	p := filepath.Clean(path)
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		p = homeExe(p)
	}
	// 只允许指向 java 可执行文件本身，避免把任意 exe 交给 probeJava 执行
	if !IsExeName(filepath.Base(p)) {
		return nil, fmt.Errorf("请选择 %s（或 Java 的安装文件夹）", exeName)
	}
	ver, major, ok := probeJava(p)
	if !ok {
		return nil, errhint.Wrap(fmt.Errorf("无法识别该路径的 Java（java -version 执行失败）: %s", p), "这个路径下的 Java 运行不了，请确认选的 Java 完整可用")
	}
	j := ScannedJava{Path: p, Major: major, Version: ver, Manual: !ownRuntime(p)}
	scanMu.Lock()
	defer scanMu.Unlock()
	loadLocked()
	list := slices.Clone(cached)
	if i := slices.IndexFunc(list, func(e ScannedJava) bool { return checkKey(e.Path) == checkKey(p) }); i >= 0 {
		list[i] = j // 扫描已经找到的也记成手动添加的：以后扫描找不到它了（比如从 PATH 里去掉了）还留着
	} else {
		list = append(list, j)
	}
	storeLocked(list)
	return &j, nil
}

// Resolve 返回满足 major 的 java.exe：本机已装（需通过启动检查，否则改用 MineDeck 下载的 Java，B5-38） > 便携已装 > 自动下载。
func Resolve(ctx context.Context, major int, logf func(string, ...any), prog func(done, total int64), onSwitch SwitchFunc) (string, error) {
	for _, j := range Cached() {
		if j.Major == major {
			if _, err := os.Stat(j.Path); err == nil {
				chk := checkExe(context.Background(), j.Path, major, false)
				storeCheck(j.Path, CheckResult{OK: chk.OK, Reason: chk.Reason})
				if chk.OK {
					logf("%s", msg.Sprintf("runtime.local", msg.Args{"javaMajor": msg.ID(major), "version": j.Version, "path": j.Path}, "使用本机已安装的 Java %d（%s）: %s", major, j.Version, j.Path))
					return j.Path, nil
				}
				logf("%s", msg.Sprintf("runtime.localBroken", msg.Args{"javaMajor": msg.ID(major), "path": j.Path, "reason": chk.ReasonArg()}, "本机已安装的 Java %d（%s）无法正常启动（%s），改用 MineDeck 下载的 Java", major, j.Path, chk.Reason))
			}
		}
	}
	return Ensure(ctx, major, logf, prog, onSwitch)
}
