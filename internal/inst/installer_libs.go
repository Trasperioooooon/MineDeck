package inst

// installer_libs.go B5-32：Forge / NeoForge 的依赖库由 MineDeck 自己先下好，安装器只做本地处理。
//
// 以前依赖库是官方安装器自己下的（带 --mirror 指向 BMCLAPI），它下哪个文件断了就整个退出，MineDeck 只能把安装器整个重跑，
// 换源、重试、续传、进度都管不到；NeoForge 的安装器还会直连 maven.neoforged.net（两份大陆实测都完全连不上）。
// 现在跑安装器之前，照安装器 jar 里 install_profile.json、version.json 列的依赖库，按官方给的 SHA-1 一个个下进共享缓存
// cache/libraries/（BMCLAPI 在前、官方在后，B5-41），再由 restoreCachedLibraries 放进服务器文件夹。安装器看到文件在、
// 校验对得上就不再下：2026-12-05 在仓库外实测，NeoForge 21.1.77 的 135 次、Forge 1.20.1 的 65 次检查全部认了本地文件。
//
// 只管有路径、有下载地址、有 SHA-1 的那些。安装器 jar 里自带的（maven/ 下面）、没有下载地址的（处理器生成）、
// 原版服务端（另外提前放好）不管。下不下来的不算失败：记一行，交给安装器自己再试（照旧带 --mirror，安装器最多跑 3 次）。
//
// 映射表（install_profile 的 MOJMAPS）不预下。实测两个安装器都不认提前放好的那份：NeoForge 21.1.77 的处理器先删再下，
// Forge 1.20.1 的参数里没带 --skipIfExists，Forge 的安装器 jar 带签名、改不了参数。照旧由安装器从 Mojang 下
// （两份大陆报告里 Mojang 官方都通）。

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

var (
	// libMirrorBase 依赖库的国内镜像：BMCLAPI 的 maven，路径照官方的 maven 路径（大陆实测 20 个依赖库 20 个都下得到）。
	libMirrorBase = "https://bmclapi2.bangbang93.com/maven/"
	// libPrefetchWorkers 同时下几个依赖库（依赖库又多又小，一个一个下大半时间花在等首字节上）。
	libPrefetchWorkers = 6
)

// installerLib 安装器清单里一个要预先下好的依赖库。
type installerLib struct {
	rel  string // libraries/ 下的相对路径（斜杠分隔）
	url  string // 清单里写的官方下载地址
	sha1 string // 小写十六进制
	size int64  // 清单里写的大小，没写是 0
}

// parseInstallerDownloads 读安装器 jar 里 install_profile.json、version.json 列的依赖库：只留有路径、有 http(s) 下载地址、
// 有 SHA-1、不是安装器自带（jar 里 maven/<路径>）、也不是原版服务端那一类（skipSharedLibCache）的，同一个路径只留一份。
func parseInstallerDownloads(installerPath string) []installerLib {
	if installerPath == "" {
		return nil
	}
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return nil
	}
	defer zr.Close()
	embedded := map[string]bool{}
	for _, f := range zr.File {
		if rel, ok := strings.CutPrefix(f.Name, "maven/"); ok && rel != "" {
			embedded[rel] = true
		}
	}
	type libJSON struct {
		Downloads *struct {
			Artifact *struct {
				Path string `json:"path"`
				URL  string `json:"url"`
				SHA1 string `json:"sha1"`
				Size int64  `json:"size"`
			} `json:"artifact"`
		} `json:"downloads"`
	}
	seen := map[string]bool{}
	var out []installerLib
	for _, f := range zr.File {
		if f.Name != "install_profile.json" && f.Name != "version.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		var mf struct {
			Libraries []libJSON `json:"libraries"`
		}
		err = json.NewDecoder(io.LimitReader(rc, 16<<20)).Decode(&mf)
		rc.Close()
		if err != nil {
			continue
		}
		for _, lib := range mf.Libraries {
			if lib.Downloads == nil || lib.Downloads.Artifact == nil {
				continue
			}
			a := lib.Downloads.Artifact
			rel := cleanLibRel(a.Path)
			sha := strings.ToLower(strings.TrimSpace(a.SHA1))
			u := strings.TrimSpace(a.URL)
			if rel == "" || seen[rel] || embedded[rel] || skipSharedLibCache(rel) || !isSHA1Hex(sha) || !isHTTPURL(u) {
				continue
			}
			seen[rel] = true
			out = append(out, installerLib{rel: rel, url: u, sha1: sha, size: max(a.Size, 0)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}

func isSHA1Hex(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// libURLs 一个依赖库的候选地址：BMCLAPI 的 maven 在前、官方在后（B5-41，依赖库又多又小，不逐个测速）；
// 「仅国内镜像」「仅官方源」照用户选的，同 mcsrc.Order2。
func libURLs(l installerLib) []string {
	mirror := strings.TrimRight(libMirrorBase, "/") + "/" + l.rel
	return mcsrc.Order2(mirror, l.url)
}

// prefetchInstallerLibraries 跑安装器之前把它要的依赖库下进共享缓存（见文件开头）。
// 只有取消、磁盘满这类再试也没用的错误才返回；个别文件下不下来只记一行，交给安装器自己下。
func prefetchInstallerLibraries(ctx context.Context, t *tasks.Task, dir, installerPath string) error {
	root := sharedLibCacheRoot()
	if root == "" {
		return nil
	}
	libs := parseInstallerDownloads(installerPath)
	if len(libs) == 0 {
		return nil
	}
	var todo []installerLib
	var total int64
	for _, l := range libs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 服务器文件夹里已经有的交给安装器核对（同 restoreCachedLibraries）；缓存里有、校验对得上的不再下
		if st, err := os.Lstat(filepath.Join(dir, "libraries", filepath.FromSlash(l.rel))); err == nil && st.Mode().IsRegular() {
			continue
		}
		if validCachedLibFile(filepath.Join(root, filepath.FromSlash(l.rel)), l.sha1) {
			continue
		}
		todo = append(todo, l)
		total += l.size
	}
	t.Logf("按官方校验值预先下载依赖库：共 %d 个，已有 %d 个", len(libs), len(libs)-len(todo))
	if len(todo) == 0 {
		t.Logf("依赖库已就绪")
		return nil
	}

	var (
		finished atomic.Int32
		inflight = make([]atomic.Int64, len(todo)) // 每个文件下到了多少字节
		mu       sync.Mutex
		failed   []string
		fatal    error
	)
	report := func() {
		var done int64
		for i := range inflight {
			done += inflight[i].Load()
		}
		tot := total
		if tot <= 0 {
			tot = -1
		}
		t.ProgressFn(fmt.Sprintf("下载依赖库（%d/%d）", finished.Load(), len(todo)))(done, tot)
	}
	report()

	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(libPrefetchWorkers, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				l := todo[i]
				name := path.Base(l.rel)
				err := dl.Fetch(ctx, dl.Request{
					URLs: libURLs(l), Dest: filepath.Join(root, filepath.FromSlash(l.rel)), SHA1: l.sha1,
					OnRetry: func(host string, err error) {
						t.Logf("从 %s 下载 %s 没成功（%v），换下一个下载源或稍后重试", host, name, err)
						t.NetRetry(host, "下载失败")
					},
					OnSwitch: switchLogger(t, name),
				}, func(done, _ int64) {
					inflight[i].Store(done)
					report()
				})
				if err == nil {
					inflight[i].Store(max(l.size, inflight[i].Load()))
					finished.Add(1)
					report()
					continue
				}
				mu.Lock()
				var noSpace *diskguard.NoSpace
				switch {
				case ctx.Err() != nil, errors.Is(err, diskguard.ErrUnknown), errors.As(err, &noSpace):
					if fatal == nil {
						fatal = err
					}
				default:
					failed = append(failed, name)
					t.Logf("依赖库 %s 没能预先下载（%v）", name, err)
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for i := range todo {
		mu.Lock()
		stop := fatal != nil
		mu.Unlock()
		if stop {
			break
		}
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if fatal != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fatal
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		t.Logf("⚠ %d 个依赖库未能预先下载，将由安装器自行下载：%s", len(failed), shortNames(failed, 5))
		return nil
	}
	t.Logf("依赖库已就绪")
	return nil
}

// switchLogger 下载中换了线路（B5-40）：任务日志记一行，任务页那条「慢」写「已切换至 xxx（原线路速度过慢）」。
func switchLogger(t *tasks.Task, name string) func(from, to string, bytesPerSec int64) {
	return func(from, to string, bytesPerSec int64) {
		t.Logf("从 %s 下载 %s 速度过慢（约 %s/秒），已切换至 %s", from, name, rateText(bytesPerSec), to)
		t.NetSwitch(from, to)
	}
}

// rateText 速度写成「38 KB」「1.2 MB」这样（后面由调用方接「/秒」）。
func rateText(bps int64) string {
	switch {
	case bps >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bps)/(1<<20))
	case bps >= 1<<10:
		return fmt.Sprintf("%d KB", bps>>10)
	default:
		return fmt.Sprintf("%d B", max(bps, 0))
	}
}
