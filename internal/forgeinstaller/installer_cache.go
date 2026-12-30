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
	"minedeck/internal/linkmode"
	"minedeck/internal/tasks"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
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
	rel       string   // libraries 下以斜杠分隔的相对路径
	checksums []string // 清单允许的 SHA-1。未提供时，复用前检查整个 jar。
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
	invalid := map[string]bool{}
	add := func(rawPath, sha string) {
		rel := cleanLibRel(rawPath)
		if rel == "" {
			return
		}
		sha = strings.ToLower(strings.TrimSpace(sha))
		if prev, ok := byRel[rel]; !ok || (len(prev.checksums) == 0 && sha != "") {
			sp := installerLibSpec{rel: rel}
			if sha != "" {
				sp.checksums = []string{sha}
			}
			byRel[rel] = sp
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
				sp, ok := legacyLibrary(lib.Name, lib.Checksums)
				if sp.rel == "" {
					continue
				}
				// 重复坐标不能用后面的空列表覆盖已有校验值，也不能绕过损坏的记录。
				if !ok {
					invalid[sp.rel] = true
					continue
				}
				sp.checksums = append(byRel[sp.rel].checksums, sp.checksums...)
				byRel[sp.rel] = sp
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
		if !invalid[sp.rel] {
			out = append(out, sp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}

func legacyLibrary(name string, checksums []string) (installerLibSpec, bool) {
	if strings.ContainsAny(name, `/\`) {
		return installerLibSpec{}, false
	}
	p := mavenCoordToRelPath(name)
	if !winname.PathOK(p) {
		return installerLibSpec{}, false
	}
	sp := installerLibSpec{rel: p}
	for _, sum := range checksums {
		sum = strings.ToLower(strings.TrimSpace(sum))
		if !isSHA1Hex(sum) {
			continue
		}
		sp.checksums = append(sp.checksums, sum)
	}
	// 清单给了校验值但都不能用时，不能退回只看 jar 能否打开。
	return sp, len(checksums) == 0 || len(sp.checksums) > 0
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

func validCachedLibFile(ctx context.Context, path string, checksums ...string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		return false
	}
	if len(checksums) != 0 {
		got, err := fileSHA1Hex(path)
		return err == nil && slices.ContainsFunc(checksums, func(sum string) bool { return strings.EqualFold(sum, got) })
	}
	return strings.EqualFold(filepath.Ext(path), ".jar") && readableLibraryJar(ctx, path)
}

// 旧版安装器会直接沿用已存在的无校验值依赖。只读 ZIP 文件目录无法识别空包和
// 压缩数据损坏的条目，必须读到每个条目的结尾，才能让 archive/zip 核对 CRC。
func readableLibraryJar(ctx context.Context, path string) bool {
	zr, err := zipguard.OpenContext(ctx, path, zipguard.Default)
	if err != nil {
		return false
	}
	defer zr.Close()
	// 仅限制复用检查的解压量。无法在上限内核实的文件交由安装器重新下载。
	const limit = 256 << 20
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if ctx.Err() != nil || f.UncompressedSize64 > uint64(limit-total) {
			return false
		}
		r, err := f.Open()
		if err != nil {
			return false
		}
		n, err := io.Copy(io.Discard, io.LimitReader(r, limit-total+1))
		if closeErr := r.Close(); err != nil || closeErr != nil || n > limit-total {
			return false
		}
		total += n
	}
	return total > 0
}

// 重装时只复用这台服务器自己的文件。检查末级文件之前先检查沿途目录，
// 遇到符号链接或 Windows 目录联接，就跳过这项依赖。
func plainLibraryParents(root, rel string) bool {
	for {
		if !linkmode.IsPlainDir(root) {
			return false
		}
		part, rest, ok := strings.Cut(rel, "/")
		if !ok {
			return true
		}
		root, rel = filepath.Join(root, part), rest
	}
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
		if !plainLibraryParents(srcRoot, sp.rel) || !validCachedLibFile(ctx, src, sp.checksums...) {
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
		if !plainLibraryParents(filepath.Join(dir, "libraries"), sp.rel) || !validCachedLibFile(context.Background(), src, sp.checksums...) {
			continue
		}
		dst := filepath.Join(root, filepath.FromSlash(sp.rel))
		if validCachedLibFile(context.Background(), dst, sp.checksums...) {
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
