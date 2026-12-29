package forgeinstaller

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/tasks"
)

// VanillaRelPath 从 Forge 安装器 jar 内的 install_profile.json 读取原版服务端预放置路径（serverJarPath），
// 展开 {ROOT} / {MINECRAFT_VERSION} 占位符；读取不到或不合法时回退到现代 Forge/NeoForge 约定路径
// libraries/net/minecraft/server/<mc>/server-<mc>.jar。
func VanillaRelPath(installerPath, mc string) string {
	fallback := filepath.Join("libraries", "net", "minecraft", "server", mc, "server-"+mc+".jar")
	if installerPath == "" || mc == "" {
		return fallback
	}
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return fallback
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "install_profile.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fallback
		}
		var prof struct {
			ServerJarPath string `json:"serverJarPath"`
		}
		err = json.NewDecoder(io.LimitReader(rc, 4<<20)).Decode(&prof)
		rc.Close()
		if err != nil || strings.TrimSpace(prof.ServerJarPath) == "" {
			return fallback
		}
		p := strings.TrimSpace(prof.ServerJarPath)
		p = strings.ReplaceAll(p, "{ROOT}", ".")
		// Forge 1.17 以后的安装器写的是 {LIBRARY_DIR}/net/minecraft/server/...（--installServer . 时就是 ./libraries）。
		// 以前没展开它，原版服务端被放进服务器文件夹里一个叫「{LIBRARY_DIR}」的文件夹，安装器找不到、自己又去 Mojang 下了一份
		// （12-05 真机建 Forge 1.20.1 时看到的）
		p = strings.ReplaceAll(p, "{LIBRARY_DIR}", "libraries")
		p = strings.ReplaceAll(p, "{MINECRAFT_VERSION}", mc)
		p = strings.ReplaceAll(p, "\\", "/")
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimPrefix(p, "/")
		if strings.ContainsAny(p, "{}") { // 还有不认识的占位符：照约定的路径放
			return fallback
		}
		clean := filepath.Clean(filepath.FromSlash(p))
		if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fallback
		}
		return clean
	}
	return fallback
}

// legacyInstaller 是不是老式的 Forge 安装器：install_profile.json 里是 install、versionInfo 两段的那种，到 1.12.2 的 14.23.5.2847 为止
// （14.23.5.2851 起换成新的）。读不了的当作新的。
func legacyInstaller(installerPath string) bool {
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "install_profile.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return false
		}
		defer rc.Close()
		var prof struct {
			VersionInfo json.RawMessage `json:"versionInfo"`
		}
		return json.NewDecoder(io.LimitReader(rc, 4<<20)).Decode(&prof) == nil && len(prof.VersionInfo) > 0
	}
	return false
}

type installerLibSpec struct {
	rel        string   // slash-separated relative path under libraries/
	sha1       string   // lowercase hex sha1; empty if installer manifest omitted it
	alternates []string // 旧版安装清单同一依赖可以有多个合法校验值
}

// parseInstallerLibraries 解析 Forge/NeoForge 安装器 jar 内的 install_profile.json 与 version.json，
// 提取依赖库在 libraries/ 下的相对路径及可选 SHA-1，供共享库缓存的预填充与回收校验。
func parseInstallerLibraries(installerPath string, reinstall bool) []installerLibSpec {
	if installerPath == "" {
		return nil
	}
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return nil
	}
	defer zr.Close()

	byRel := map[string]installerLibSpec{}
	add := func(rawPath, sha string) {
		rel := cleanLibRel(rawPath)
		if rel == "" {
			return
		}
		sha = strings.ToLower(strings.TrimSpace(sha))
		if prev, ok := byRel[rel]; !ok || (prev.sha1 == "" && sha != "") {
			byRel[rel] = installerLibSpec{rel: rel, sha1: sha}
		}
	}

	type libJSON struct {
		Name      string `json:"name"`
		Downloads *struct {
			Artifact *struct {
				Path string `json:"path"`
				SHA1 string `json:"sha1"`
			} `json:"artifact"`
		} `json:"downloads"`
	}
	type manifestJSON struct {
		Libraries   []libJSON `json:"libraries"`
		VersionInfo *struct {
			Libraries []struct {
				Name      string   `json:"name"`
				Server    bool     `json:"serverreq"`
				Checksums []string `json:"checksums"`
			} `json:"libraries"`
		} `json:"versionInfo"`
	}

	for _, f := range zr.File {
		if f.Name != "install_profile.json" && f.Name != "version.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		var mf manifestJSON
		err = json.NewDecoder(io.LimitReader(rc, 16<<20)).Decode(&mf)
		rc.Close()
		if err != nil {
			continue
		}
		// 旧版的 versionInfo 还包含客户端依赖和安装器自带的核心。
		// 只在当前服务器重装时读取 serverreq，不扩大跨服务器共享缓存的范围。
		if reinstall && f.Name == "install_profile.json" && mf.VersionInfo != nil && len(mf.Libraries) == 0 {
			for _, lib := range mf.VersionInfo.Libraries {
				if !lib.Server {
					continue
				}
				if sp, ok := legacyLibrary(lib.Name, lib.Checksums); ok {
					byRel[sp.rel] = sp
				}
			}
		}
		for _, lib := range mf.Libraries {
			if lib.Downloads != nil && lib.Downloads.Artifact != nil && lib.Downloads.Artifact.Path != "" {
				add(lib.Downloads.Artifact.Path, lib.Downloads.Artifact.SHA1)
				continue
			}
			if p := mavenCoordToRelPath(lib.Name); p != "" {
				add(p, "")
			}
		}
	}
	if len(byRel) == 0 {
		return nil
	}
	out := make([]installerLibSpec, 0, len(byRel))
	for _, sp := range byRel {
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}

func legacyLibrary(name string, checksums []string) (installerLibSpec, bool) {
	if strings.ContainsAny(name, `/\`) {
		return installerLibSpec{}, false
	}
	p := cleanLibRel(mavenCoordToRelPath(name))
	if p == "" {
		return installerLibSpec{}, false
	}
	sp := installerLibSpec{rel: p}
	for _, sum := range checksums {
		sum = strings.ToLower(strings.TrimSpace(sum))
		if !isSHA1Hex(sum) {
			continue
		}
		if sp.sha1 == "" {
			sp.sha1 = sum
		} else {
			sp.alternates = append(sp.alternates, sum)
		}
	}
	// 清单给了校验值但都不能用时，不能退回只看 jar 能否打开。
	return sp, len(checksums) == 0 || sp.sha1 != ""
}

func cleanLibRel(raw string) string {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return ""
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || filepath.IsAbs(filepath.FromSlash(clean)) {
		return ""
	}
	return clean
}

// mavenCoordToRelPath 把 "group:artifact:version[:classifier][@ext]" 转成 Maven 仓库相对路径。
func mavenCoordToRelPath(coord string) string {
	coord = strings.TrimSpace(coord)
	if coord == "" {
		return ""
	}
	ext := "jar"
	if base, e, ok := strings.Cut(coord, "@"); ok {
		coord = base
		if e != "" {
			ext = e
		}
	}
	parts := strings.Split(coord, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return ""
	}
	group, artifact, version := parts[0], parts[1], parts[2]
	if group == "" || artifact == "" || version == "" {
		return ""
	}
	file := artifact + "-" + version
	if len(parts) == 4 && parts[3] != "" {
		file += "-" + parts[3]
	}
	file += "." + ext
	return strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + file
}

func sharedLibCacheRoot() string {
	if app.CacheDir == "" {
		return ""
	}
	return filepath.Join(app.CacheDir, "libraries")
}

func fileSHA1Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validCachedLibFile(path, wantSHA1 string, alternates ...string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		return false
	}
	if wantSHA1 != "" {
		got, err := fileSHA1Hex(path)
		return err == nil && (strings.EqualFold(got, wantSHA1) || slices.Contains(alternates, got))
	}
	if strings.EqualFold(filepath.Ext(path), ".jar") {
		zr, err := zip.OpenReader(path)
		if err != nil {
			return false
		}
		_ = zr.Close()
		return true
	}
	return false
}

// skipSharedLibCache 跳过原版服务端与安装器产物：原版服务端单独缓存在 cache/vanilla/，
// 其余按清单校验后存入共享库缓存。
func skipSharedLibCache(rel string) bool {
	return strings.HasPrefix(rel, "net/minecraft/server/")
}

// CopyFileFunc 将 src 复制到 dst。调用方负责目标文件的硬链接检查。
type CopyFileFunc func(ctx context.Context, src, dst string) error

// restoreCachedLibraries 在运行 Forge/NeoForge 安装器前，把共享缓存 cache/libraries/ 中已校验通过的依赖库
// 预复制到实例的 libraries/ 目录，减少重复下载。
func restoreCachedLibraries(ctx context.Context, t *tasks.Task, dir, installerPath string, copyFileContext CopyFileFunc) int {
	root := sharedLibCacheRoot()
	if root == "" {
		return 0
	}
	restored := copyListedLibraries(ctx, root, dir, installerPath, copyFileContext, false)
	if restored > 0 && t != nil {
		t.Logf("已从共享缓存复用 %d 个安装器依赖库", restored)
	}
	return restored
}

// CopyListedLibraries 把 srcRoot（这台服务器原有的 libraries）里、安装器清单列着的、
// 校验对得上的依赖库复制到 dir/libraries；dir 里已经有的不动。返回复制了几个。原版服务端不在这里放（见 skipSharedLibCache）。
// 重新安装核心时用它把服务器原有的好库先放进临时文件夹（见 inst.seedInstallerLibraries）。
func CopyListedLibraries(ctx context.Context, srcRoot, dir, installerPath string, copyFileContext CopyFileFunc) int {
	return copyListedLibraries(ctx, srcRoot, dir, installerPath, copyFileContext, true)
}

func copyListedLibraries(ctx context.Context, srcRoot, dir, installerPath string, copyFileContext CopyFileFunc, reinstall bool) int {
	specs := parseInstallerLibraries(installerPath, reinstall)
	if len(specs) == 0 {
		return 0
	}
	copied := 0
	for _, sp := range specs {
		if ctx.Err() != nil {
			break
		}
		if skipSharedLibCache(sp.rel) {
			continue
		}
		dst := filepath.Join(dir, "libraries", filepath.FromSlash(sp.rel))
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := filepath.Join(srcRoot, filepath.FromSlash(sp.rel))
		if !validCachedLibFile(src, sp.sha1, sp.alternates...) {
			continue
		}
		if err := copyFileContext(ctx, src, dst); err == nil {
			copied++
		}
	}
	return copied
}

// harvestInstalledLibraries 在安装器退出后（无论成功还是失败、且在清理失败目录之前）把校验通过的依赖库
// 原子写入共享缓存 cache/libraries/，让重试或下次建服可直接复用。
func harvestInstalledLibraries(dir, installerPath string) int {
	root := sharedLibCacheRoot()
	if root == "" {
		return 0
	}
	specs := parseInstallerLibraries(installerPath, false)
	if len(specs) == 0 {
		return 0
	}
	harvested := 0
	for _, sp := range specs {
		if skipSharedLibCache(sp.rel) {
			continue
		}
		src := filepath.Join(dir, "libraries", filepath.FromSlash(sp.rel))
		if !validCachedLibFile(src, sp.sha1) {
			continue
		}
		dst := filepath.Join(root, filepath.FromSlash(sp.rel))
		if validCachedLibFile(dst, sp.sha1) {
			continue
		}
		if err := copyFileAtomic(src, dst); err == nil {
			harvested++
		}
	}
	return harvested
}

func copyFileAtomic(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".lib-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

const (
	maxInstallerLogBytes = 20 << 20 // 20 MiB
	maxKeptInstallerLogs = 20
)

// PreserveLog 在失败清理删除实例目录前，把安装器生成的日志文件复制到 <app.Base>/logs/installer/ 下保留。
func PreserveLog(dir, installerJar string) string {
	if app.Base == "" || dir == "" {
		return ""
	}
	var candidates []string
	if installerJar != "" {
		candidates = append(candidates, filepath.Join(dir, installerJar+".log"))
	}
	candidates = append(candidates,
		filepath.Join(dir, "installer.jar.log"),
		filepath.Join(dir, "installer.log"),
	)
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.HasSuffix(low, "-installer.jar.log") || strings.HasSuffix(low, "installer.log") {
				candidates = append(candidates, filepath.Join(dir, e.Name()))
			}
		}
	}

	var srcPath string
	seen := map[string]bool{}
	for _, c := range candidates {
		key := strings.ToLower(c)
		if seen[key] {
			continue
		}
		seen[key] = true
		st, err := os.Lstat(c)
		if err == nil && st.Mode().IsRegular() && st.Size() > 0 {
			srcPath = c
			break
		}
	}
	if srcPath == "" {
		return ""
	}

	logDir := filepath.Join(app.Base, "logs", "installer")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return ""
	}
	baseName := filepath.Base(srcPath)
	stamp := time.Now().Format("20060102-150405")
	dstPath := filepath.Join(logDir, stamp+"-"+baseName)
	for n := 2; n <= 99; n++ {
		if _, err := os.Stat(dstPath); os.IsNotExist(err) {
			break
		}
		dstPath = filepath.Join(logDir, fmt.Sprintf("%s-%d-%s", stamp, n, baseName))
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return ""
	}
	defer in.Close()
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return ""
	}
	_, copyErr := io.Copy(out, io.LimitReader(in, maxInstallerLogBytes))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dstPath)
		return ""
	}
	pruneInstallerLogs(logDir)
	return dstPath
}

func pruneInstallerLogs(logDir string) {
	ents, err := os.ReadDir(logDir)
	if err != nil || len(ents) <= maxKeptInstallerLogs {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			items = append(items, item{name: e.Name(), mod: info.ModTime()})
		}
	}
	if len(items) <= maxKeptInstallerLogs {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	for _, it := range items[maxKeptInstallerLogs:] {
		_ = os.Remove(filepath.Join(logDir, it.name))
	}
}
