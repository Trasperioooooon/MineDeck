// Package java 负责便携式 Java 运行时的自动下载与部署。
// 两级来源：Adoptium（高校镜像站和官方地址，测速后挑快的，见 adoptium.go）→ Mojang 官方运行时（BMCLAPI 镜像，逐文件）。
// 运行时安装于程序目录 runtimes/java-{major}/，不修改系统环境变量。
package java

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
)

type javaPlatform struct{ OS, Arch string }

var javaPlat = javaPlatform{runtime.GOOS, runtime.GOARCH}

type javaTarget struct {
	adoptiumOS   string
	adoptiumArch string
	archiveExt   string
	label        string
}

func platformLabel(t javaTarget) any {
	if t.adoptiumOS == "windows" && t.adoptiumArch == "x64" {
		return msg.New("runtime.windows", nil, "Windows 64 位")
	}
	return t.label
}

func (p javaPlatform) exeName() string {
	if p.OS == "windows" {
		return "java.exe"
	}
	return "java"
}

func (p javaPlatform) target() (javaTarget, error) {
	switch p {
	case javaPlatform{"darwin", "arm64"}:
		return javaTarget{adoptiumOS: "mac", adoptiumArch: "aarch64", archiveExt: ".tar.gz", label: "macOS ARM64"}, nil
	case javaPlatform{"darwin", "amd64"}:
		return javaTarget{adoptiumOS: "mac", adoptiumArch: "x64", archiveExt: ".tar.gz", label: "macOS x86_64"}, nil
	case javaPlatform{"windows", "amd64"}:
		return javaTarget{adoptiumOS: "windows", adoptiumArch: "x64", archiveExt: ".zip", label: "Windows 64 位"}, nil
	case javaPlatform{"linux", "amd64"}:
		return javaTarget{adoptiumOS: "linux", adoptiumArch: "x64", archiveExt: ".tar.gz", label: "Linux x86_64"}, nil
	case javaPlatform{"linux", "arm64"}:
		return javaTarget{adoptiumOS: "linux", adoptiumArch: "aarch64", archiveExt: ".tar.gz", label: "Linux ARM64"}, nil
	default:
		return javaTarget{}, msg.Errorf("runtime.unsupported", msg.Args{"os": p.OS, "arch": p.Arch}, "暂不支持在 %s/%s 平台自动下载便携 Java", p.OS, p.Arch)
	}
}

func (p javaPlatform) mojangKey(major int) (string, error) {
	switch p {
	case javaPlatform{"windows", "amd64"}:
		return "windows-x64", nil
	case javaPlatform{"darwin", "arm64"}:
		return "mac-os-arm64", nil
	case javaPlatform{"darwin", "amd64"}:
		return "mac-os", nil
	case javaPlatform{"linux", "amd64"}:
		return "linux", nil
	case javaPlatform{"linux", "arm64"}:
		return "", msg.Errorf("runtime.noLinuxArm", msg.Args{"javaMajor": msg.ID(major)}, "Mojang 官方未提供 Linux ARM64 的 Java %d 运行时", major)
	default:
		return "", msg.Errorf("runtime.unavailable", msg.Args{"os": p.OS, "arch": p.Arch, "javaMajor": msg.ID(major)}, "Mojang 官方未提供 %s/%s 的 Java %d 运行时", p.OS, p.Arch, major)
	}
}

// JavaUser 正在配置或运行着某套 Java 的服务器（v3.3.0 B5-10）。
type JavaUser struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

type Info struct {
	Major  int          `json:"major"`
	Path   string       `json:"path"` // java.exe 绝对路径
	Check  *CheckResult `json:"check,omitempty"`
	UsedBy []JavaUser   `json:"usedBy,omitempty"`
}

func Dir(major int) string {
	return filepath.Join(app.RuntimesDir, fmt.Sprintf("java-%d", major))
}

func Exe(major int) string {
	if javaPlat.OS == runtime.GOOS {
		return homeExe(Dir(major))
	}
	return filepath.Join(Dir(major), "bin", javaPlat.exeName())
}

// incompleteMark 「这套运行时还没装完」的记号：和 java-N 文件夹并排的一个空文件（runtimes\java-N.incomplete）。
// Ensure 动手装之前放上，整套装完才拿掉。放在文件夹外面，是因为解压前会把文件夹整个删掉重来。
func incompleteMark(major int) string { return Dir(major) + ".incomplete" }

// IsInstalled 这个大版本的便携 Java 装好了没有。
//
// 只看 bin\java.exe 在不在是不够的：解压到一半磁盘不够、逐文件下载断在中间、程序中途被结束，都会留下
// 「java.exe 在、别的文件不全」的半截。以前这种半截下次会被当成装好了直接拿去开服，报的是 JVM 自己的错，
// 也不会再重新下载，只能手动删文件夹。所以记号还在的不算装好，Ensure 会重装。
// 这道记号出现之前装好的运行时没有记号，照旧算装好。
func IsInstalled(major int) bool {
	st, err := os.Stat(Exe(major))
	if err != nil || st.IsDir() {
		return false
	}
	if _, err := os.Lstat(incompleteMark(major)); err == nil {
		return false
	}
	return true
}

// Installed 扫描已部署的运行时。
func Installed() []Info {
	ents, err := os.ReadDir(app.RuntimesDir)
	if err != nil {
		return nil
	}
	var out []Info
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "java-") {
			continue
		}
		major, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "java-"))
		if err != nil {
			continue
		}
		if IsInstalled(major) {
			p := Exe(major)
			out = append(out, Info{Major: major, Path: p, Check: cachedCheck(p)})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Major < out[b].Major })
	return out
}

var (
	ensureMu        sync.Mutex
	activeDownloads atomic.Int32
)

// Busy 报告当前是否正在下载或安装 MineDeck 的 Java 运行时（用于清理缓存时的并发保护）。
func Busy() bool { return activeDownloads.Load() > 0 }

// SwitchFunc 下载中因为太慢换了线路时调用，from、to 只到主机名；后台任务传 tasks.Task 的 NetSwitch（任务页那条提示），不需要的传 nil。
// 任务日志里那一句由本包用 logf 记，调用方不用再记。
type SwitchFunc = func(from, to string)

// Ensure 确保指定 major 版本的便携 Java 就绪，返回 java.exe 绝对路径。
func Ensure(ctx context.Context, major int, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc) (string, error) {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	if IsInstalled(major) {
		return Exe(major), nil
	}
	if err := autoInstallErr(major); err != nil {
		return "", err
	}
	activeDownloads.Add(1)
	defer activeDownloads.Add(-1)
	logf("%s", msg.Sprintf("runtime.downloading", msg.Args{"javaMajor": msg.ID(major)}, "需要 Java %d，开始下载便携式运行时（不影响系统环境）", major))
	// 先放「还没装完」的记号，整套装完（finalize）才拿掉：中途失败或程序被结束，留下的半截不会被当成装好了
	if err := os.MkdirAll(app.RuntimesDir, 0o755); err != nil {
		return "", msg.Errorf("runtime.prepare", msg.Args{"javaMajor": msg.ID(major), "error": msg.Cause(err)}, "准备安装 Java %d 失败：%w", major, err)
	}
	if err := os.WriteFile(incompleteMark(major), nil, 0o644); err != nil {
		return "", msg.Errorf("runtime.clean", msg.Args{"javaMajor": msg.ID(major), "error": msg.Cause(err)}, "准备安装 Java %d 失败：%w", major, err)
	}
	if err := fetchRuntime(ctx, major, Dir(major), logf, prog, onSwitch); err != nil {
		return "", err
	}
	return finalize(major)
}

// fetchRuntime 下载并解压到 dest：先 Adoptium，不成再用 Mojang 官方运行时。两边都没成时返回各自的原因。
func fetchRuntime(ctx context.Context, major int, dest string, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc) error {
	if err := autoInstallErr(major); err != nil {
		return err
	}
	adoptErr := fromAdoptium(ctx, major, dest, logf, prog, onSwitch)
	if adoptErr == nil {
		return nil
	}
	urls := mcsrc.URLPair(mojangRuntimeAll)
	if ctx.Err() == nil {
		why := msg.Sprintf("runtime.adoptFailed", msg.Args{"error": msg.Cause(adoptErr)}, "从 Adoptium 下载没有成功（%v）", adoptErr)
		if errors.Is(adoptErr, errAdoptiumUnreachable) {
			why = msg.New("runtime.unreachable", nil, "Adoptium 的接口连不上")
		}
		if _, err := javaPlat.mojangKey(major); err == nil {
			// 不写具体来源：清单按策略选地址，刚连不上、太慢的站还会往后排，这里说的未必是实际先请求的那个
			logf("%s", msg.Sprintf("runtime.fallback", msg.Args{"reason": why}, "%s，改用 Mojang 官方运行时", why))
		} else {
			logf("%s", msg.Sprintf("runtime.unsupportedFallback", msg.Args{"reason": why}, "%s（当前平台无 Mojang 官方运行时可兜底）", why))
		}
	}
	mojangErr := fetchMojang(ctx, major, dest, logf, prog, onSwitch, urls)
	if mojangErr == nil {
		if major == 8 {
			logf("%s", msg.New("runtime.mojangOldJava8", nil, "本次下载的 Mojang 官方运行时是较旧的 Java 8 版本，后续不会自动更新"))
		}
		return nil
	}
	failures := joinFailures(
		msg.Errorf("runtime.adoptiumFailed", msg.Args{"error": msg.Cause(adoptErr)}, "Adoptium: %w", adoptErr),
		msg.Errorf("runtime.mojangFailed", msg.Args{"error": msg.Cause(mojangErr)}, "Mojang 运行时: %w", mojangErr))
	rawErr := msg.Errorf("runtime.allFailed", msg.Args{"javaMajor": msg.ID(major), "error": msg.Cause(failures)}, "Java %d 全部下载源均失败: %w", major, failures)
	if ctx.Err() != nil {
		return rawErr
	}
	return errhint.WrapMessage(rawErr, msg.New("runtime.advice", nil, "可在「设置 → 下载与网络」切换下载源，或手动添加 Java"))
}

// joinFailures 同 errors.Join：文字一行一条，错误链逐条保留。另把各条原因的消息组合起来，外语界面才不会夹着整段中文。
func joinFailures(errs ...error) error {
	errs = slices.DeleteFunc(errs, func(err error) bool { return err == nil })
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	causes := make([]any, len(errs))
	for i, err := range errs {
		causes[i] = msg.Cause(err)
	}
	m := msg.List(causes, func(first, rest any) *msg.Message {
		return msg.Sprintf("runtime.failures", msg.Args{"first": first, "rest": rest}, "%s\n%s", first, rest)
	}).(*msg.Message)
	return msg.Wrapf(m, "%w", errors.Join(errs...))
}

func finalize(major int) (string, error) {
	exe := Exe(major)
	if st, err := os.Stat(exe); err != nil || st.IsDir() {
		return "", msg.Errorf("runtime.missing", msg.Args{"javaMajor": msg.ID(major), "executable": filepath.Join("bin", javaPlat.exeName())}, "Java %d 装好后没找到 %s", major, filepath.Join("bin", javaPlat.exeName()))
	}
	if err := os.Remove(incompleteMark(major)); err != nil && !os.IsNotExist(err) {
		return "", errhint.WrapMessage(msg.Errorf("runtime.marker", msg.Args{"javaMajor": msg.ID(major), "error": msg.Cause(err)}, "Java %d 文件已写入，但未能去掉安装记号（%w）；若该记号仍在，下次需要安装时将重新安装", major, err), msg.New("runtime.markerHint", nil, "未能去掉安装记号，请检查文件夹权限；下次需要安装时若该记号仍在将重新安装"))
	}
	return exe, nil
}

// ---------- 来源 1：Adoptium（下载见 adoptium.go，这里是文件名和接口的小工具） ----------

func safeJavaArchiveName(name, ext string) bool {
	if ext == "" || len(name) <= len(ext) {
		return false
	}
	return strings.HasSuffix(strings.ToLower(name), strings.ToLower(ext)) &&
		!strings.ContainsAny(name, `/\`) && winname.OK(name)
}

func safeJavaZipName(name string) bool {
	return safeJavaArchiveName(name, ".zip")
}

// javaZipLess 按文件名里的版本号比新旧（如 17.0.9 < 17.0.14、8u92 < 8u442），避免字母序把 .9 排在 .14 后面。
// 版本段和构建号分开比：17.0.21.1_2 比 17.0.21_9 新，21.0.5_11 比 21_35 新。只拿数字段一路比会把这两对判反。
func javaZipLess(a, b string) bool {
	return javaVersionLess(a, b, javaZipVersion)
}

func javaVersionLess(a, b string, parse func(string) ([]int, int)) bool {
	va, ba := parse(a)
	vb, bb := parse(b)
	for i := 0; i < len(va) || i < len(vb); i++ {
		x, y := 0, 0
		if i < len(va) {
			x = va[i]
		}
		if i < len(vb) {
			y = vb[i]
		}
		if x != y {
			return x < y
		}
	}
	if ba != bb {
		return ba < bb
	}
	return a < b
}

// javaZipVersion 从 Adoptium 的文件名里拆出版本段和构建号：
// …hotspot_17.0.21.1_2.zip → [17 0 21 1], 2；…hotspot_8u442b06.tar.gz → [8 442], 6；…hotspot_21_35.zip → [21], 35。
func javaZipVersion(name string) ([]int, int) {
	s := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tgz", ".zip"} {
		if trimmed, ok := strings.CutSuffix(s, ext); ok {
			s = trimmed
			break
		}
	}
	if i := strings.LastIndex(s, "hotspot_"); i >= 0 {
		s = s[i+len("hotspot_"):]
	}
	ver, build := s, ""
	if i := strings.LastIndexAny(s, "_b"); i >= 0 && allDigits(s[i+1:]) {
		ver, build = s[:i], s[i+1:] // 切出来的不是纯数字（没有 hotspot_ 前缀的怪名字）就整段当版本
	}
	b := 0
	if nums := extractNums(build); len(nums) > 0 {
		b = nums[0]
	}
	return extractNums(ver), b
}

func extractNums(s string) []int {
	var out []int
	cur := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			if cur < 0 {
				cur = int(c - '0')
			} else if cur <= (math.MaxInt-9)/10 {
				cur = cur*10 + int(c-'0')
			}
		} else if cur >= 0 {
			out = append(out, cur)
			cur = -1
		}
	}
	if cur >= 0 {
		out = append(out, cur)
	}
	return out
}

func extractArchiveCtx(ctx context.Context, archivePath, ext, destDir string, logf func(string, ...any)) error {
	switch strings.ToLower(ext) {
	case ".zip":
		return extractZipCtx(ctx, archivePath, destDir, logf)
	case ".tar.gz":
		return extractTarGzCtx(ctx, archivePath, destDir, logf)
	default:
		return msg.Errorf("runtime.archive", msg.Args{"format": ext}, "不支持的压缩包格式: %s", ext)
	}
}

// looksLikeSHA256 是不是 64 位十六进制。镜像页面、HTML 404 不能拿来当校验值。
func looksLikeSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// fetchAdoptiumJSON 向 Adoptium 的接口问一个清单，最多等 adoptiumIndexWait。
func fetchAdoptiumJSON(ctx context.Context, u string, out any) error {
	cctx, cancel := context.WithTimeout(ctx, adoptiumIndexWait)
	defer cancel()
	return dl.FetchJSONHTTPS(cctx, []string{u}, out)
}

// adoptiumDown 这次没问到是不是因为「连不上」：错误底下是 net.Error 才算，连接被拒、代理连不上、DNS 解析失败、超时
// （context.DeadlineExceeded 也是 net.Error）、连接被重置这类。对面回 TLS 警报的（只会老版本 TLS、要客户端证书）
// 底下是 *net.OpError，也算。对面正常关闭、证书验证不过、上层取消、回了话的（404、5xx、回的不是 JSON）都不算：
// 接口还在，jre 换 jdk 可能就有。
// dl 包会剥掉 *url.Error 这一层，不然所有传输错误都会被当成连不上（*url.Error 自己也是 net.Error）。
func adoptiumDown(err error) bool {
	var ne net.Error
	return errors.As(err, &ne)
}

// ---------- 来源 2：Mojang 官方 Java 运行时（BMCLAPI 可镜像，逐文件下载） ----------

var mojangRuntimeAll = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

func safeMojangRel(cleanDest, raw string) (string, string, error) {
	if raw == "" || strings.HasPrefix(raw, "/") || hasDrivePrefix(raw) {
		return "", "", msg.Errorf("runtime.invalidPath", msg.Args{"path": raw}, "Mojang 运行时清单含非法路径: %q", raw)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "", "", msg.Errorf("runtime.invalidSegment", msg.Args{"path": raw}, "Mojang 运行时清单含非法路径: %q", raw)
		}
	}
	trimmed := strings.TrimSuffix(raw, "/")
	if trimmed == "" {
		return "", "", msg.Errorf("runtime.invalidName", msg.Args{"path": raw}, "Mojang 运行时清单含非法路径: %q", raw)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", "", msg.Errorf("runtime.diskName", msg.Args{"path": raw}, "Mojang 运行时清单含非法路径: %q", raw)
		}
	}
	target := filepath.Join(cleanDest, filepath.FromSlash(trimmed))
	if !isStrictlyUnder(cleanDest, target) {
		return "", "", msg.Errorf("runtime.traversal", msg.Args{"path": raw}, "Mojang 运行时清单路径越界: %q", raw)
	}
	return trimmed, target, nil
}

func sanitizeMojangLinkTarget(rel, linkTarget string) error {
	if err := sanitizeSymlinkTarget(msg.New("runtime.link", nil, "Mojang 运行时链接"), linkTarget); err != nil {
		return fmt.Errorf("%w (%s)", err, rel)
	}
	return validateSymlinkGraph(msg.New("runtime.link", nil, "Mojang 运行时链接"), map[string]string{rel: linkTarget})
}

func fromMojangTo(ctx context.Context, major int, dest string, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc) error {
	return fetchMojang(ctx, major, dest, logf, prog, onSwitch, mcsrc.URLPair(mojangRuntimeAll))
}

func fetchMojang(ctx context.Context, major int, dest string, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc, urls []string) error {
	mojangKey, err := javaPlat.mojangKey(major)
	if err != nil {
		return err
	}
	var all map[string]map[string][]struct {
		Manifest struct {
			URL string `json:"url"`
		} `json:"manifest"`
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
	}
	if err := dl.FetchJSON(ctx, urls, &all); err != nil {
		return err
	}
	comps, ok := all[mojangKey]
	if !ok {
		return msg.Errorf("runtime.platform", msg.Args{"platform": javaPlat.OS + "/" + javaPlat.Arch, "mojangKey": mojangKey}, "Mojang 的 Java 下载列表里没有 %s（%s）", javaPlat.OS+"/"+javaPlat.Arch, mojangKey)
	}
	manifestURL, best := "", ""
	for _, entries := range comps {
		for _, e := range entries {
			// 同一平台可能同时列出 8u51 和 8u202，按更新号比较。
			if runtimeMajor(e.Version.Name) == major && e.Manifest.URL != "" && (best == "" || javaVersionLess(best, e.Version.Name, mojangVersion)) {
				best, manifestURL = e.Version.Name, e.Manifest.URL
			}
		}
	}
	if manifestURL == "" {
		return msg.Errorf("runtime.unknown", msg.Args{"javaMajor": msg.ID(major)}, "Mojang 未提供 Java %d 运行时", major)
	}
	logf("%s", msg.Sprintf("runtime.official", msg.Args{"version": msg.ID(best)}, "使用 Mojang 官方运行时 %s（逐文件下载）", best))

	var mf struct {
		Files map[string]struct {
			Type       string `json:"type"`
			Executable bool   `json:"executable"`
			Target     string `json:"target"`
			Downloads  struct {
				Raw struct {
					URL  string `json:"url"`
					SHA1 string `json:"sha1"`
					Size int64  `json:"size"`
				} `json:"raw"`
			} `json:"downloads"`
		} `json:"files"`
	}
	if err := dl.FetchJSON(ctx, mcsrc.URLPair(manifestURL), &mf); err != nil {
		return err
	}
	cleanDest := filepath.Clean(dest)
	type job struct {
		rel, target, url, sha1 string
		size                   int64
		executable             bool
	}
	type linkJob struct {
		rel, destPath, linkTarget string
	}
	var dirs []string
	var jobs []job
	var links []linkJob
	var total int64
	seen := make(map[string]string, len(mf.Files))
	var seenLower map[string]string
	if runtime.GOOS != "linux" {
		seenLower = make(map[string]string, len(mf.Files))
	}
	symlinkMap := map[string]string{}

	rawKeys := make([]string, 0, len(mf.Files))
	for rel := range mf.Files {
		rawKeys = append(rawKeys, rel)
	}
	sort.Strings(rawKeys)

	for _, rel := range rawKeys {
		f := mf.Files[rel]
		normRel, destPath, err := safeMojangRel(cleanDest, rel)
		if err != nil {
			return err
		}
		if _, dup := seen[normRel]; dup {
			return msg.Errorf("runtime.duplicate", msg.Args{"path": normRel}, "Mojang 运行时清单含重复路径: %s", normRel)
		}
		if seenLower != nil {
			lk := archiveFold(normRel)
			if _, dup := seenLower[lk]; dup {
				return msg.Errorf("runtime.caseConflict", msg.Args{"path": normRel}, "Mojang 运行时清单存在大小写或 Unicode 等价写法的路径冲突: %s", normRel)
			}
			seenLower[lk] = f.Type
		}
		seen[normRel] = f.Type
		switch f.Type {
		case "directory":
			dirs = append(dirs, normRel)
		case "file":
			if f.Downloads.Raw.URL == "" {
				continue
			}
			jobs = append(jobs, job{
				rel:        normRel,
				target:     destPath,
				url:        f.Downloads.Raw.URL,
				sha1:       f.Downloads.Raw.SHA1,
				size:       f.Downloads.Raw.Size,
				executable: f.Executable,
			})
			total += f.Downloads.Raw.Size
		case "link":
			if err := sanitizeMojangLinkTarget(normRel, f.Target); err != nil {
				return err
			}
			symlinkMap[normRel] = f.Target
			links = append(links, linkJob{rel: normRel, destPath: destPath, linkTarget: f.Target})
		}
	}
	seenKeys := make([]string, 0, len(seen))
	for k := range seen {
		seenKeys = append(seenKeys, k)
	}
	sort.Strings(seenKeys)
	for _, rel := range seenKeys {
		for parent := pathDirSlash(rel); parent != ""; parent = pathDirSlash(parent) {
			pt, ok := seen[parent]
			if !ok && seenLower != nil {
				pt, ok = seenLower[archiveFold(parent)]
			}
			if !ok || pt == "directory" {
				continue
			}
			if pt == "link" {
				return msg.Errorf("runtime.parentLink", msg.Args{"path": rel, "parentPath": parent}, "Mojang 运行时清单路径经过符号链接父目录: %s（父路径 %s）", rel, parent)
			}
			return msg.Errorf("runtime.parentConflict", msg.Args{"path": rel, "parentPath": parent}, "Mojang 运行时清单路径父目录与非目录条目冲突: %s（父路径 %s）", rel, parent)
		}
	}
	if err := validateSymlinkGraph(msg.New("runtime.link", nil, "Mojang 运行时链接"), symlinkMap); err != nil {
		return err
	}

	fileRels := make([]string, 0, len(jobs))
	for _, j := range jobs {
		fileRels = append(fileRels, j.rel)
	}
	linkRels := make([]string, 0, len(links))
	for _, l := range links {
		linkRels = append(linkRels, l.rel)
	}
	if err := pruneMojangDest(cleanDest, dirs, fileRels, linkRels); err != nil {
		return err
	}
	if err := ensurePlainDirPath(cleanDest, ""); err != nil {
		return err
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		if err := ensurePlainDirPath(cleanDest, d); err != nil {
			return err
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].rel < jobs[j].rel })
	for _, j := range jobs {
		if err := ensurePlainDirPath(cleanDest, pathDirSlash(j.rel)); err != nil {
			return err
		}
		if st, lerr := os.Lstat(j.target); lerr == nil {
			if linkmode.IsLink(st.Mode()) || !st.Mode().IsRegular() {
				return msg.Errorf("runtime.fileConflict", msg.Args{"path": j.rel}, "Mojang 运行时文件路径冲突: %s", j.rel)
			}
		} else if !os.IsNotExist(lerr) {
			return lerr
		}
	}

	var doneBytes atomic.Int64
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	// 首个错误用互斥保护而非 atomic.Value：dl.Fetch 可返回异构 error 具体类型
	// （*errorString / context.deadlineExceededError / *fmt.wrapError…），并发存入 atomic.Value 会 panic 整个进程
	var errMu sync.Mutex
	var firstErr error
	setErr := func(e error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		errMu.Unlock()
	}
	getErr := func() error { errMu.Lock(); defer errMu.Unlock(); return firstErr }
	for _, j := range jobs {
		if getErr() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			err := dl.Fetch(ctx, dl.Request{
				URLs: mcsrc.URLPair(j.url), Dest: j.target, SHA1: j.sha1,
				OnSwitch: noteSwitch(filepath.Base(j.target), logf, onSwitch),
			}, nil)
			if err != nil {
				setErr(err)
				return
			}
			if prog != nil {
				prog(doneBytes.Add(j.size), total)
			}
		}(j)
	}
	wg.Wait()
	if e := getErr(); e != nil {
		return e
	}
	for _, j := range jobs {
		if j.executable || (javaPlat.OS != "windows" && (strings.HasPrefix(j.rel, "bin/") || (javaPlat.OS == "darwin" && strings.HasSuffix(j.rel, "/bin/java")) || strings.HasSuffix(j.rel, "/jspawnhelper") || j.rel == "jspawnhelper")) {
			if err := os.Chmod(j.target, 0o755); err != nil {
				return err
			}
		}
	}
	sort.Slice(links, func(i, j int) bool { return links[i].rel < links[j].rel })
	for _, l := range links {
		if err := ensurePlainDirPath(cleanDest, pathDirSlash(l.rel)); err != nil {
			return err
		}
		if _, lerr := os.Lstat(l.destPath); lerr == nil {
			return msg.Errorf("runtime.linkExists", msg.Args{"path": l.rel}, "Mojang 运行时链接与已有条目同名冲突: %s", l.rel)
		}
		if err := os.Symlink(filepath.FromSlash(l.linkTarget), l.destPath); err != nil {
			return err
		}
	}
	if err := verifyExtractedSymlinksOnDisk(msg.New("runtime.link", nil, "Mojang 运行时链接"), cleanDest); err != nil {
		return err
	}
	return nil
}

// pruneMojangDest 在不跟随任何符号链接或重解析点的前提下清理 cleanDest：
// 保留属于本次清单且校验复用候选的普通文件（及其 .part 续传临时文件）与所需真实目录，
// 清除旧软链、特殊条目、清单外多余条目及与目录/文件/链接冲突的同名条目。
func pruneMojangDest(cleanDest string, dirs, fileRels, linkRels []string) error {
	st, err := os.Lstat(cleanDest)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !linkmode.IsPlainDirInfo(st) {
		return os.Remove(cleanDest)
	}

	foldCase := runtime.GOOS != "linux"
	keyFn := func(rel string) string {
		if foldCase {
			return archiveFold(rel)
		}
		return rel
	}

	wantFiles := make(map[string]bool, len(fileRels))
	wantDirs := make(map[string]bool, len(dirs)+len(fileRels)+len(linkRels))
	addParents := func(rel string) {
		for parent := pathDirSlash(rel); parent != ""; parent = pathDirSlash(parent) {
			wantDirs[keyFn(parent)] = true
		}
	}
	for _, d := range dirs {
		wantDirs[keyFn(d)] = true
		addParents(d)
	}
	for _, rel := range fileRels {
		wantFiles[keyFn(rel)] = true
		addParents(rel)
	}
	for _, rel := range linkRels {
		addParents(rel)
	}

	var pruneDir func(absDir, relDir string) error
	pruneDir = func(absDir, relDir string) error {
		ents, err := os.ReadDir(absDir)
		if err != nil {
			return err
		}
		for _, e := range ents {
			name := e.Name()
			full := filepath.Join(absDir, name)
			rel := name
			if relDir != "" {
				rel = relDir + "/" + name
			}
			est, err := os.Lstat(full)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if linkmode.IsLink(est.Mode()) {
				if err := os.Remove(full); err != nil {
					return err
				}
				continue
			}
			if linkmode.IsPlainDirInfo(est) {
				if err := pruneDir(full, rel); err != nil {
					return err
				}
				if !wantDirs[keyFn(rel)] {
					if err := os.Remove(full); err != nil {
						return err
					}
				}
				continue
			}
			if !est.Mode().IsRegular() || !shouldKeepMojangFile(rel, wantFiles, keyFn, foldCase) {
				if err := os.Remove(full); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return pruneDir(cleanDest, "")
}

func shouldKeepMojangFile(rel string, wantFiles map[string]bool, keyFn func(string) string, foldCase bool) bool {
	if wantFiles[keyFn(rel)] {
		return true
	}
	if len(rel) > len(".part") {
		suffix := rel[len(rel)-len(".part"):]
		if suffix == ".part" || (foldCase && strings.EqualFold(suffix, ".part")) {
			base := rel[:len(rel)-len(".part")]
			return wantFiles[keyFn(base)]
		}
	}
	return false
}

// mojangVersion 将 1.8.0_202 和 8u202 归到相同的更新号。清单里的 -cacert 后缀
// 标识证书包，不参与版本段或构建号比较。构建号可写作 8u202b08、8u202-b08 或 21+35。
func mojangVersion(name string) ([]int, int) {
	ver, tag, _ := strings.Cut(name, "-")
	if update, ok := strings.CutPrefix(ver, "1.8.0_"); ok {
		ver = "8u" + update
	}
	ver, build, plus := strings.Cut(ver, "+")
	if !plus && strings.HasPrefix(ver, "8u") {
		if b, ok := strings.CutPrefix(tag, "b"); ok && allDigits(b) {
			build = b
		} else {
			ver, build, _ = strings.Cut(ver, "b")
		}
	}
	n, _ := strconv.Atoi(build)
	return extractNums(ver), n
}

// runtimeMajor 解析 "8u51-cacert462b08" / "1.8.0_51" / "16.0.1.9.1" / "21.0.3" 形式的主版本号。
func runtimeMajor(name string) int {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == '+' })
	if len(parts) == 0 {
		return 0
	}
	if update, ok := strings.CutPrefix(parts[0], "8u"); ok {
		u, build, hasBuild := strings.Cut(update, "b")
		if allDigits(u) && (!hasBuild || allDigits(build)) {
			return 8
		}
		return 0
	}
	n, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0
	}
	if n == 1 && len(parts) > 1 { // 1.8.x → 8
		if m, err := strconv.Atoi(parts[1]); err == nil {
			return m
		}
	}
	return n
}

// dirSize 文件夹里普通文件的大小合计（不跟随链接，读不了的跳过）；不存在算 0。
func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// extractDiskFree 查磁盘余量的函数；nil 用系统的。测试用它让余量在解压中途变得不够。
var extractDiskFree func(string) (int64, error)

// extractZip 同 extractZipCtx，不能取消、排队时不出声。
func extractZip(zipPath, destDir string) error {
	return extractZipCtx(context.Background(), zipPath, destDir, nil)
}

// extractZipCtx 解压 JRE zip 至 destDir，自动剥离顶层目录，含 zip-slip 防护。
// 解到一半失败的，把已经解出来的删掉再返回：不留半截。
//
// 解压要排队拿这个盘的写入名额：同一个盘上正在做几分钟的备份、还原、地图暂存时，要等它做完。以前等的时候取消不了
// （用的是 context.Background()），任务日志里也看不出在等什么，新建服务器就停在「准备 Java」不动（2026-11-16 复审记下的）。
// 现在跟着 ctx 走：排队时、解压途中取消都会停下（解出来的照旧删掉）；要排队时用 logf 说一声。
func extractZipCtx(ctx context.Context, zipPath, destDir string, logf func(string, ...any)) (err error) {
	zr, err := zipguard.Open(zipPath, zipguard.Default)
	if err != nil {
		return msg.Errorf("runtime.zip", msg.Args{"error": msg.Cause(err)}, "打开 zip 失败: %w", err)
	}
	defer zr.Close()
	// 一开头就按解开以后的总大小要余量。原来只要求还剩保留的那 256 MiB：剩三四百兆的盘开头放行，
	// 旧文件夹删了、解到一半才报空间不够（解压过程中每个文件之前、每写 64 MiB 都会再查）
	// 下面会先把旧的文件夹整个删掉（重装装了一半的运行时就是这样），它占着的那部分算回来
	var total int64
	for _, f := range zr.File {
		if n := int64(f.UncompressedSize64); n > 0 && total <= math.MaxInt64-n {
			total += n
		}
	}
	need := max(total-dirSize(destDir), 0)
	opt := diskguard.Options{AllowUnknown: true, Need: need, Query: extractDiskFree}
	if logf != nil {
		opt.OnWait = func() {
			logf("%s", msg.New("runtime.busy", nil, "这个盘上正有别的大批量写入在进行（备份、还原、导入地图这类），等它做完再解压 Java"))
		}
	}
	lease, err := diskguard.Acquire(ctx, destDir, opt)
	if err != nil {
		return err
	}
	defer lease.Close()

	// 检测统一顶层目录
	top := ""
	uniform := true
	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if name == "" {
			continue
		}
		first, _, _ := strings.Cut(name, "/")
		if top == "" {
			top = first
		} else if first != top {
			uniform = false
			break
		}
	}
	if !uniform {
		top = ""
	}

	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	// 从这里起失败就把解出来的删掉。bin\java.exe 在压缩包里排得很靠前，最大的 lib\modules 排在后面：
	// 留着半截既占着本来就不够的空间，看上去又像是装好了
	defer func() {
		if err != nil {
			_ = os.RemoveAll(destDir)
		}
	}()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		if err := lease.Check(0); err != nil {
			return err
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if top != "" {
			name = strings.TrimPrefix(strings.TrimPrefix(name, top), "/")
		}
		if name == "" {
			continue
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(name))
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return msg.Errorf("runtime.zipLink", msg.Args{"path": f.Name}, "zip 内含非法路径: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, cerr := io.Copy(lease.Writer(w), rc)
		rc.Close()
		if werr := w.Close(); cerr == nil {
			cerr = werr
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
