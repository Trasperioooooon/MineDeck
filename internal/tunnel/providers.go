package tunnel

import (
	"archive/zip"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/procutil"
	"minedeck/internal/zipguard"
)

const (
	frpcDownloadHint = "请检查网络，或点「详情」按说明手动放入客户端"
	frpcDamagedHint  = "客户端异常，请点「详情」或「复制原文」查看处理"
)

func isLocalIOHint(err error) bool {
	s := errhint.FromError(err)
	return strings.Contains(s, "磁盘") || strings.Contains(s, "占用") || strings.Contains(s, "权限")
}

// Provider 一个穿透服务商的适配器。
type Provider interface {
	ID() string
	// EnsureFrpc 确保该服务商的 frpc 客户端就绪，返回 exe 绝对路径。
	EnsureFrpc(con *procutil.Console) (string, error)
	// Launch 构造 frpc 的启动参数，以及要额外传给 frpc 进程的环境变量（"名=值"）。
	// t.Credential 此时是解开后的明文，只在内存里用，不能写进任何文件。
	Launch(t *Tunnel) (args, env []string, err error)
}

func providerOf(id string) Provider {
	switch id {
	case "openfrp":
		return openfrpProvider{}
	case "natfrp":
		return natfrpProvider{}
	case "custom":
		return customProvider{}
	}
	return nil
}

// errFrpcNotWindows Mac 版还没接上 frpc 的下载：服务商给的、frp 官方的这里都按 Windows 的包下（frpc_windows_amd64.zip），
// 先拦下，不白下一个 Windows 的 exe。
var errFrpcNotWindows = errors.New("Mac 版还不能下载 frpc：内网穿透目前只支持 Windows")

// frpcDownloadable 这个平台上下不下载 frpc。是变量只为测试：下载、解压、校验那几步和平台无关，Mac 上跑测试时打开。
var frpcDownloadable = runtime.GOOS == "windows"

func frpcDir(provider string) string {
	return filepath.Join(app.RuntimesDir, "frpc", provider)
}

// findExe 在目录中查找 frpc 可执行文件（先后见 frpcCandidates），跳过 skip 里的（这一轮已经判坏、没删的，见 usableFrpc）。
func findExe(dir string, skip ...string) string {
	for _, p := range frpcCandidates(dir) {
		if !slices.Contains(skip, p) {
			return p
		}
	}
	return ""
}

// isFrpcExeName 文件名像不像 frpc 的 exe（findExe 和解压后的检查用同一套规则）。
func isFrpcExeName(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".exe") && strings.Contains(n, "frpc")
}

// unzipDisk 解压 frpc 时查余量用的设置（是变量：测试里换 Query，造「解压到一半盘满了」）。
var unzipDisk = diskguard.Options{AllowUnknown: true}

// renameFile 解压的最后一步把临时文件改成正式名字（是变量：测试里让它半路失败）。
var renameFile = os.Rename

// unzipPart 解压时临时文件的名字：不以 .exe 结尾，findExe 认不出来。
const unzipPart = ".minedeck-unzip-*.part"

// extractZipFlat 解压 zip 并抹平目录层级（frp 发行包带一层目录），返回这次放进去的文件名。
//
// 以前直接往正式文件名里写，解压到一半出错（盘满、zip 坏了）就留下半截的 frpc exe，findExe 下次找到它照用，
// 隧道一直起不来，只能手动删。现在先写成不以 .exe 结尾的临时文件，全部写完、zip 里记的 CRC 和大小都对上，
// 再逐个改成正式名字；任何一步失败，删掉这次写出来的临时文件和已经改了名的文件，文件夹回到解压前的样子。
// 解压前就在的同名文件（用户自己放的、以前解压出来的 LICENSE）不动、不覆盖：只有找不到 frpc 时才解压，
// 不会有旧的 frpc exe 挡着新的。上次解压到一半程序被关掉留下的临时文件，开始前先清掉。
func extractZipFlat(zipPath, destDir string) (_ []string, err error) {
	zr, err := zipguard.Open(zipPath, zipguard.Default)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	lease, err := diskguard.Acquire(context.Background(), destDir, unzipDisk)
	if err != nil {
		return nil, err
	}
	defer lease.Close()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	// 上次留下的临时文件按名字逐个比对，不用 filepath.Glob：destDir 里带 [ ] 这类字符时会被当成通配符，
	// 匹配到旁边别的文件夹（比如 MineDeck[1] 匹配到 MineDeck1，2026-11-18 Codex 复审）
	if ents, err := os.ReadDir(destDir); err == nil {
		pre, suf, _ := strings.Cut(unzipPart, "*")
		for _, e := range ents {
			if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, pre) && strings.HasSuffix(n, suf) {
				_ = os.Remove(filepath.Join(destDir, n))
			}
		}
	}
	type part struct{ tmp, name string }
	var parts []part
	var placed []string // 已经改成正式名字的
	defer func() {
		if err == nil {
			return
		}
		for _, p := range parts {
			_ = os.Remove(p.tmp)
		}
		for _, n := range placed {
			_ = os.Remove(filepath.Join(destDir, n))
		}
	}()
	seen := map[string]int{} // 小写的文件名 → parts 里的位置：Windows 上不分大小写，抹平以后同名的后面那个算数（同以前）
	for _, f := range zr.File {
		if err := lease.Check(0); err != nil {
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if base == "" || base == "." || strings.Contains(base, "..") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(destDir, base)); err == nil {
			continue
		}
		tmp, err := writeZipEntry(f, destDir, lease)
		if err != nil {
			return nil, err
		}
		if k, ok := seen[strings.ToLower(base)]; ok {
			_ = os.Remove(parts[k].tmp)
			parts[k] = part{tmp, base}
			continue
		}
		seen[strings.ToLower(base)] = len(parts)
		parts = append(parts, part{tmp, base})
	}
	for _, p := range parts {
		dest := filepath.Join(destDir, p.name)
		if _, err := os.Lstat(dest); err == nil { // 解压的这会儿冒出来的：不覆盖
			_ = os.Remove(p.tmp)
			continue
		}
		if err := renameFile(p.tmp, dest); err != nil {
			return nil, err
		}
		placed = append(placed, p.name)
	}
	return placed, nil
}

// writeZipEntry 把 zip 里的一个文件写进 dir 下的临时文件，返回临时文件的路径；出错时不留下它。
// CRC 对不上时读的那一步就会报错（archive/zip 读到结尾时核对）；写出来的字节数也要和 zip 里记的一样。
func writeZipEntry(f *zip.File, dir string, lease *diskguard.Lease) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	w, err := os.CreateTemp(dir, unzipPart)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(lease.Writer(w), rc)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && uint64(n) != f.UncompressedSize64 {
		err = fmt.Errorf("%s 解压出来的大小不对（%d / %d 字节）", f.Name, n, f.UncompressedSize64)
	}
	if err != nil {
		_ = os.Remove(w.Name())
		return "", err
	}
	return w.Name(), nil
}

// ---------- OpenFrp（基于 OpenFrp OPENAPI，接入条款要求显著署名） ----------

type openfrpProvider struct{}

// openfrpHTTPClient 只给 OpenFrp 的 frpc zip 下载使用。staticassets.naids.com 的腾讯 EdgeOne
// 会把 Go 默认 ClientHello 当机器人并返回 567；只宣告 TLS 1.3 会改变 ClientHello，实测可以过闸。
// 这是在绕过 CDN 机器人防护，不是普通的 TLS 兼容设置。EdgeOne 随时可能把「只报 TLS 1.3 的 Go 指纹」
// 也加进黑名单；失效时这里要重新判断，不能当成永久有效的固定配置。
//
// openfrpCompatHTTPClient 是握手没成时的退路（A55，见 openfrpDownloadZip）：网络出口只支持到 TLS 1.2 的
// （少数公司网络、代理、杀毒软件的 HTTPS 扫描）只报 TLS 1.3 就握不上手。它报的是 Go 默认的 ClientHello，
// 直连 EdgeOne 那个源多半还是 567；下不下得成要看别的下载源，下不成就照报错手动放 frpc。不为过 567 伪造 TLS 指纹。
var (
	openfrpHTTPClient       = newOpenfrpHTTPClient(tls.VersionTLS13)
	openfrpCompatHTTPClient = newOpenfrpHTTPClient(0) // 0：用 Go 默认的最低版本
)

// newOpenfrpHTTPClient 两个下载客户端只差 TLS 最低版本，别的在这一处设，退回的那个不会漏掉哪一条。
// 不设 http.Client.Timeout：总时限仍由 EnsureFrpc 的 context 和 dl 的无进展看门狗控制。
// 跳转只跟 https 的：下回来的 frpc 没有哈希可对，却是要运行的程序。
func newOpenfrpHTTPClient(minTLS uint16) *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost:   8,
		ForceAttemptHTTP2:     true, // 设置 TLSClientConfig 后 Go 不再自动升 h2，必须显式打开。
		TLSClientConfig:       &tls.Config{MinVersion: minTLS},
	}, CheckRedirect: dl.HTTPSRedirect}
}

// openfrpSoftwareMeta 是 commonQuery?key=software 里和下载 frpc 有关的字段。
// latest_ver 是纯数字版本（0.68.0），只用于版本比较；下载目录是 latest_full
// （OF_0.68.0_…）。latest 是同一个目录名再包一层斜杠，不拿来拼地址。
type openfrpSoftwareMeta struct {
	Data struct {
		Latest     string `json:"latest"`
		LatestFull string `json:"latest_full"`
		LatestVer  string `json:"latest_ver"`
		Source     []struct {
			Label string `json:"label"`
			Value string `json:"value"`
		} `json:"source"`
	} `json:"data"`
}

// openfrpFrpcZip Windows amd64 定制版 frpc 的文件名（官方文档：windows 用 zip）。
const openfrpFrpcZip = "frpc_windows_amd64.zip"

// openfrpSoftwareAPI 查 OpenFrp 客户端最新版本和下载源的接口。
const openfrpSoftwareAPI = "https://api.openfrp.net/commonQuery/get?key=software"

// openfrpFrpcURLs 按官方文档拼下载地址：{source}/{latest_full}/frpc_windows_amd64.zip。
// latest_full 和下载源两端的斜杠去掉。不拼不带版本的地址，那个路径会 404。
// 下回来的 frpc 没有哈希可对、却是要运行的程序，所以下载源只认 https 的，别的跳过，一个都不剩就报错。
// latest_full 还要拼进缓存文件名（openfrpZipCache），只认字母、数字和 ._-。
func openfrpFrpcURLs(meta openfrpSoftwareMeta) ([]string, error) {
	full := strings.Trim(strings.TrimSpace(meta.Data.LatestFull), "/")
	if full == "" || len(meta.Data.Source) == 0 {
		return nil, fmt.Errorf("OpenFrp 客户端源信息为空")
	}
	if !openfrpFullOK(full) {
		return nil, fmt.Errorf("OpenFrp 给的客户端版本 %q 里有不认识的字符，不下载", full)
	}
	urls := make([]string, 0, len(meta.Data.Source))
	var notHTTPS []string
	for _, s := range meta.Data.Source {
		base := strings.TrimRight(strings.TrimSpace(s.Value), "/")
		if base == "" {
			continue
		}
		if u, err := url.Parse(base); err != nil || u.Scheme != "https" || u.Hostname() == "" {
			notHTTPS = append(notHTTPS, base)
			continue
		}
		urls = append(urls, base+"/"+full+"/"+openfrpFrpcZip)
	}
	if len(urls) == 0 && len(notHTTPS) > 0 {
		return nil, fmt.Errorf("OpenFrp 给的下载地址都不是 https 的，不下载：%s", strings.Join(notHTTPS, "、"))
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("OpenFrp 客户端源信息为空")
	}
	return urls, nil
}

// openfrpFullOK latest_full 能不能拼进下载地址和缓存文件名：只有字母、数字和 ._-，不全是点，不太长。
func openfrpFullOK(full string) bool {
	if len(full) > 80 || strings.Trim(full, ".") == "" {
		return false
	}
	return !strings.ContainsFunc(full, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}

// openfrpZipCache OpenFrp 的 frpc zip 缓存在哪。文件名带上 latest_full（openfrpFrpcURLs 已经查过字符）：
// dl.Fetch 对没有哈希的文件只看大小，固定名字的话，换了版本、删掉 frpc 想升级时用的还是旧 zip。
func openfrpZipCache(meta openfrpSoftwareMeta) string {
	full := strings.Trim(strings.TrimSpace(meta.Data.LatestFull), "/")
	return filepath.Join(app.CacheDir, "frpc", "openfrp-frpc-"+full+".zip")
}

// openfrpVersionName 记下当前这份 frpc 对应的 latest_full。文件名不像 exe，findExe 不会把它当成客户端。
const openfrpVersionName = "openfrp-version.txt"

// openfrpProbeMin 小于这个的文件不拿来运行查版本。官方 frpc 压缩后也有好几 MB；测试里的假 exe 只有 1 KB，
// 跑它只会得到「不是有效的程序」，Windows 上还可能弹出系统对话框。
const openfrpProbeMin = 1 << 20

// openfrpReadVersion 读已经放着的 frpc 自己报的完整版本（OF_…，和软件接口的 latest_full 是同一串）。
// 读不出来（杀毒软件拦着、文件太小、不是能运行的程序）返回错误。不删文件：读不出来不等于坏了。
var openfrpReadVersion = readOpenfrpVersion

func (openfrpProvider) ID() string { return "openfrp" }

func (openfrpProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	dir := frpcDir("openfrp")
	// 明显坏掉的（以前解压到一半留下的半截 exe）先删掉，接着重新准备（见 frpcexe.go）。
	// 能用的标准名 frpc 再跟 OpenFrp 当前的 latest_full 比一次：对不上就换成新的。
	// 以前放着的直接用、不再核对，OpenFrp 把旧客户端标成不受支持、不再下发远程配置时，隧道会一直起不来。
	exe, skip, err := usableFrpc(dir, con, true)
	if err != nil {
		return "", err
	}
	var meta openfrpSoftwareMeta
	haveMeta := false
	replacing := false
	if exe != "" {
		stale, m, ok := openfrpNeedsUpgrade(con, exe)
		if !stale {
			return exe, nil
		}
		meta, haveMeta, replacing = m, ok, true
		con.Append(fmt.Sprintf("[MineDeck] 已有的 OpenFrp frpc 不是当前版本 %s，正在更换 ...", openfrpLatestFull(meta)))
	}
	if !frpcDownloadable {
		return "", errFrpcNotWindows
	}
	if !replacing {
		con.Append("[MineDeck] 下载 OpenFrp 定制版 frpc ...")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	// 查版本这一步的跳转也只跟 https 的：它返回的下载地址和版本决定下回来哪个 frpc。
	// 不用 openfrpHTTPClient：只宣告 TLS 1.3 是为了过下载站 CDN 的那道闸，接口这边用不着。
	if !haveMeta {
		var ferr error
		meta, ferr = fetchOpenfrpSoftware(ctx)
		if ferr != nil {
			return "", errhint.Wrap(fmt.Errorf("获取 OpenFrp 客户端版本失败: %w", ferr), frpcDownloadHint)
		}
	}
	urls, err := openfrpFrpcURLs(meta)
	if err != nil {
		return "", err
	}
	// 先下好再挪开旧文件：下载失败时原来的 frpc 还在。挪开是因为解压不覆盖已有的同名文件。
	if replacing {
		if err := openfrpDownloadZip(ctx, con, urls, openfrpZipCache(meta)); err != nil {
			_ = os.MkdirAll(dir, 0o755)
			wrapErr := fmt.Errorf("更新 OpenFrp frpc 失败（可手动从 OpenFrp 下载 frpc_windows_amd64.zip，把 zip 里的 frpc_windows_amd64.exe 放入 %s 文件夹后重试）: %w", dir, err)
			if isLocalIOHint(err) {
				return "", wrapErr
			}
			return "", errhint.Wrap(wrapErr, frpcDownloadHint)
		}
	}
	var restore func()
	if replacing {
		var parkErr error
		restore, parkErr = parkStdFrpc(dir)
		if parkErr != nil {
			return "", fmt.Errorf("更换 OpenFrp frpc 时挪不开已有的文件: %w", parkErr)
		}
	}
	got, instErr := openfrpInstall(ctx, con, urls, openfrpZipCache(meta), dir, skip)
	if instErr != nil || got == "" {
		if restore != nil {
			restore()
		}
		if instErr == nil {
			instErr = fmt.Errorf("更换 OpenFrp frpc 以后没有找到可执行文件")
		}
		return "", instErr
	}
	if restore != nil {
		dropParkedStdFrpc(dir)
	}
	if err := writeOpenfrpStamp(got, openfrpLatestFull(meta)); err != nil {
		con.Append(fmt.Sprintf("[MineDeck] 记下 OpenFrp frpc 版本失败（不影响这次启动）：%v", err))
	}
	return got, nil
}

// fetchOpenfrpSoftware 查 OpenFrp 现在发的客户端版本和下载源。
func fetchOpenfrpSoftware(ctx context.Context) (openfrpSoftwareMeta, error) {
	var meta openfrpSoftwareMeta
	err := dl.FetchJSONHTTPS(ctx, []string{openfrpSoftwareAPI}, &meta)
	return meta, err
}

func openfrpLatestFull(meta openfrpSoftwareMeta) string {
	return strings.Trim(strings.TrimSpace(meta.Data.LatestFull), "/")
}

// openfrpNeedsUpgrade 已有的标准名 frpc 是不是 OpenFrp 当前的 latest_full。
// 对不上时 ok 为真，meta 是刚查到的版本信息，调用方接着下载、不必再查一次。
// 读不出版本、接口暂时连不上、文件夹是链接（里面的文件不归 MineDeck 管）时都不换，接着用已有的。
func openfrpNeedsUpgrade(con *procutil.Console, exe string) (stale bool, meta openfrpSoftwareMeta, ok bool) {
	dir := filepath.Dir(exe)
	if !plainDir(dir) || !isStdFrpcName(filepath.Base(exe)) {
		return false, meta, false
	}
	local, stamped := readOpenfrpStamp(exe)
	if local == "" {
		v, err := openfrpReadVersion(exe)
		if err != nil || !openfrpFullOK(v) {
			con.Append("[MineDeck] 读不出已有 OpenFrp frpc 的版本，先用它启动")
			return false, meta, false
		}
		local = v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	meta, err = fetchOpenfrpSoftware(ctx)
	if err != nil {
		con.Append(fmt.Sprintf("[MineDeck] 没能向 OpenFrp 核对客户端版本，先用已有的 frpc（%v）", err))
		return false, meta, false
	}
	latest := openfrpLatestFull(meta)
	if !openfrpFullOK(latest) {
		con.Append("[MineDeck] OpenFrp 给的客户端版本认不出来，先用已有的 frpc")
		return false, meta, false
	}
	if local == latest {
		if !stamped {
			if werr := writeOpenfrpStamp(exe, latest); werr != nil {
				con.Append(fmt.Sprintf("[MineDeck] 记下 OpenFrp frpc 版本失败（不影响这次启动）：%v", werr))
			}
		}
		return false, meta, true
	}
	return true, meta, true
}

// readOpenfrpStamp 版本记录和这个 exe 对得上时，返回记下的 latest_full。
// 文件换过（大小或修改时间变了）就当没有记录，免得用户自己覆盖了 exe、记录还写着旧的。
func readOpenfrpStamp(exe string) (full string, ok bool) {
	st, err := os.Stat(exe)
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), openfrpVersionName))
	if err != nil {
		return "", false
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 3 || !openfrpFullOK(lines[0]) {
		return "", false
	}
	size, err1 := strconv.ParseInt(lines[1], 10, 64)
	mtime, err2 := strconv.ParseInt(lines[2], 10, 64)
	if err1 != nil || err2 != nil || st.Size() != size || st.ModTime().UnixNano() != mtime {
		return "", false
	}
	return lines[0], true
}

func writeOpenfrpStamp(exe, full string) error {
	if !openfrpFullOK(full) {
		return fmt.Errorf("版本号 %q 不能记", full)
	}
	st, err := os.Stat(exe)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("%s\n%d\n%d\n", full, st.Size(), st.ModTime().UnixNano())
	return os.WriteFile(filepath.Join(filepath.Dir(exe), openfrpVersionName), []byte(body), 0o644)
}

// readOpenfrpVersion 运行 frpc -v。官方客户端是 UPX 压过的，版本号不在文件明文里，只能问它自己。
func readOpenfrpVersion(exe string) (string, error) {
	st, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if st.Size() < openfrpProbeMin {
		return "", fmt.Errorf("文件只有 %d 字节，不像 OpenFrp 的 frpc，不运行它来查版本", st.Size())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-v")
	cmd.Env = procutil.CleanEnv()
	procutil.HideWindow(cmd)
	out, err := cmd.Output()
	ver := openfrpVersionFromOutput(out)
	if ver == "" {
		if err == nil {
			err = fmt.Errorf("没有版本号")
		}
		return "", err
	}
	return ver, nil
}

// openfrpVersionFromOutput 从 frpc -v 的输出里取出 OF_ 开头的完整版本。
func openfrpVersionFromOutput(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, "OF_") && openfrpFullOK(f) {
				return f
			}
		}
	}
	return ""
}

// parkStdFrpc 把目录里两个标准名的 frpc 改成「原名.bak」，给新解压出来的同名文件让位。
// 返回的函数在更换失败时把它们改回去（新文件已经占着原名的不动，免得盖掉刚解压的）。
func parkStdFrpc(dir string) (restore func(), err error) {
	var parked [][2]string
	restore = func() {
		for _, pair := range parked {
			if _, statErr := os.Lstat(pair[1]); statErr != nil {
				_ = os.Rename(pair[0], pair[1])
			}
		}
	}
	for _, name := range stdFrpcNames {
		p := filepath.Join(dir, name)
		if _, statErr := os.Lstat(p); statErr != nil {
			continue
		}
		bak := p + ".bak"
		_ = os.Remove(bak)
		if err := os.Rename(p, bak); err != nil {
			restore()
			return nil, err
		}
		parked = append(parked, [2]string{bak, p})
	}
	return restore, nil
}

// dropParkedStdFrpc 更换成功以后删掉 parkStdFrpc 留下的 .bak。
func dropParkedStdFrpc(dir string) {
	for _, name := range stdFrpcNames {
		_ = os.Remove(filepath.Join(dir, name+".bak"))
	}
}

// openfrpInstall 下载（或复用缓存的）zip、解压、挑出 frpc；skip 见 usableFrpc。
// 这个 zip 没有哈希可对：能解压、里面的 frpc 却是坏的时，以前每次启动都删掉 frpc、再从同一个缓存的 zip 解压出同样坏的一份，
// 一直循环（A56）。现在解压出来的 frpc 坏了就连同缓存的 zip 一起删掉，重新下载一次；还是坏的就停下报错，请人手动放。
func openfrpInstall(ctx context.Context, con *procutil.Console, urls []string, zipPath, dir string, skip []string) (string, error) {
	for try := 1; ; try++ {
		exe, bad, err := openfrpFetchExtract(ctx, con, urls, zipPath, dir, skip)
		if err != nil || bad == "" {
			return exe, err
		}
		if try == 2 {
			_ = os.MkdirAll(dir, 0o755)
			return "", fmt.Errorf("下载到的 frpc 是坏的：%s。重新下载了一次还是这样，已经删掉。可以手动从 OpenFrp 下载 frpc_windows_amd64.zip，"+
				"把 zip 里的 frpc_windows_amd64.exe 放入 %s 文件夹后重试", bad, dir)
		}
		con.Append(fmt.Sprintf("[MineDeck] 解压出来的 frpc 是坏的：%s。已经删掉它和缓存的压缩包，重新下载一次 ...", bad))
	}
}

// openfrpFetchExtract 下载一次、解压一次、挑出 frpc。解压出来的 frpc 是坏的时，bad 说明是哪个、怎么坏的（这时 exe 为空）。
// 这个 zip 没有哈希可对，dl.Fetch 下次见它够大就直接复用：解压不了、里面的 frpc 是坏的、或者里面没有 frpc 的，删掉，下次重新下载；
// 删不掉的照实报出来（dropZipCache）。
// frpc 解压出来又被杀毒软件删了的（errFrpcGone）不算 zip 坏了，留着。
func openfrpFetchExtract(ctx context.Context, con *procutil.Console, urls []string, zipPath, dir string, skip []string) (exe, bad string, err error) {
	if err := openfrpDownloadZip(ctx, con, urls, zipPath); err != nil {
		_ = os.MkdirAll(dir, 0o755) // 提示里叫人把 exe 放进这个文件夹，先建好（同樱花那条）
		wrapErr := fmt.Errorf("下载 OpenFrp frpc 失败（可手动从 OpenFrp 下载 frpc_windows_amd64.zip，把 zip 里的 frpc_windows_amd64.exe 放入 %s 文件夹后重试）: %w", dir, err)
		if isLocalIOHint(err) {
			return "", "", wrapErr
		}
		return "", "", errhint.Wrap(wrapErr, frpcDownloadHint)
	}
	names, err := extractZipFlat(zipPath, dir)
	if err != nil {
		return "", "", alsoDropZip(err, zipPath)
	}
	if bad, err = dropBadExtracted(con, dir, names); err != nil {
		return "", bad, alsoDropZip(err, zipPath)
	}
	if bad != "" {
		// 删不掉就不进第二轮：下一轮 dl.Fetch 见它够大会直接复用，说「重新下载了一次」就不是真的
		if zerr := dropZipCache(zipPath); zerr != nil {
			return "", bad, fmt.Errorf("下载到的 frpc 是坏的：%s，%w", bad, zerr)
		}
		return "", bad, nil
	}
	exe, err = frpcAfterExtract(dir, names, skip, fmt.Errorf("OpenFrp frpc 解压后未找到可执行文件"))
	if err != nil && !errors.Is(err, errFrpcGone) {
		err = alsoDropZip(err, zipPath)
	}
	return exe, "", err
}

// openfrpDownloadZip 下载 frpc 的 zip：先用只报 TLS 1.3 的 openfrpHTTPClient；没下成、值得退回的（见 tlsFallbackWorth），
// 换 openfrpCompatHTTPClient 把整次下载再来一遍，只退这一次。两次用的是同一个 dl.Request，大小检查一样，
// 下回来以后的解压、结构检查也一样。
func openfrpDownloadZip(ctx context.Context, con *procutil.Console, urls []string, zipPath string) error {
	req := dl.Request{URLs: urls, Dest: zipPath, MinSize: 1 << 20, Client: openfrpHTTPClient}
	watched, handshakeErr := watchTLSHandshake(ctx)
	err := dl.Fetch(watched, req, nil)
	hsErr := handshakeErr()
	if !tlsFallbackWorth(ctx, err, hsErr) {
		return err
	}
	con.Append(fmt.Sprintf("[MineDeck] TLS 1.3 连不上，改用兼容的连接方式重试 ...（握手时：%v）", hsErr))
	req.Client = openfrpCompatHTTPClient
	compatErr := dl.Fetch(ctx, req, nil)
	if compatErr == nil {
		return nil
	}
	// 往外传的是退回那次的错误：frpcBlockedHint 用 dl.AnyFailure 认「写盘时被杀毒软件拦下」，
	// AnyFailure 只逐个看找到的第一个多源汇总错误，那得是最后这一次。前一次只留说法。
	return fmt.Errorf("两种连接方式都试过了。只用 TLS 1.3 时：%v；改用兼容的连接方式后：%w", err, compatErr)
}

// tlsFallbackWorth 第一次下载（只报 TLS 1.3）没成以后，值不值得换兼容的客户端再来一次：途中有握手没成（hsErr）才退。
// 总时限到了、被取消的不退。写盘时被杀毒软件拦下的也不退：卡在本机，换 TLS 版本救不了；
// 退了的话往外传的是退回那次的错误，frpcBlockedHint 就认不出这一次被拦下了。
func tlsFallbackWorth(ctx context.Context, err, hsErr error) bool {
	return err != nil && hsErr != nil && ctx.Err() == nil && !dl.AnyFailure(err, isVirusErr)
}

// watchTLSHandshake 给 ctx 挂上 httptrace，记下途中第一次没成的 TLS 握手（换个 TLS 版本也救不了的不记）。
// 看握手这一步本身，是因为 dl 交回来的错误分不出来：连接在握手时和传数据时被重置是同一种错误；
// 老式服务器、中间设备直接回 TLS 1.2 时 Go 给的是一句没有类型的错误；回明文时 net/http 还会把 RecordHeaderError 换成别的说法。
func watchTLSHandshake(ctx context.Context) (context.Context, func() error) {
	var mu sync.Mutex // 握手在拨号的协程里，请求结束以后还可能在跑
	var first error
	done := func(_ tls.ConnectionState, err error) {
		if err == nil || !tlsVersionMayHelp(err) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if first == nil {
			first = err
		}
	}
	get := func() error {
		mu.Lock()
		defer mu.Unlock()
		return first
	}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{TLSHandshakeDone: done}), get
}

// tlsVersionMayHelp 握手没成的原因，换个 TLS 版本有没有可能解决。超时、被取消、证书对不上的，换了也一样，不退回。
func tlsVersionMayHelp(err error) bool {
	var ne net.Error
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &cert), errors.Is(err, context.Canceled):
		return false
	case errors.As(err, &ne) && ne.Timeout(): // context.DeadlineExceeded 也算
		return false
	}
	return true
}

// dropZipCache 删掉坏了的缓存 zip（已经不在了算删掉了）。删不掉（被别的程序开着）时交回给人看的一句，带上系统给的原因：
// 留着它的话下次启动还是复用它，得请人自己处理。
func dropZipCache(zipPath string) error {
	err := os.Remove(zipPath)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if pe := (*os.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err // 路径后面会写，不重复
	}
	return fmt.Errorf("缓存的压缩包删不掉（%w），请关掉占用它的程序或手动删掉 %s 后重试", err, zipPath)
}

// alsoDropZip 出错以后连缓存的 zip 一起删掉；删不掉时把那一句接在 err 后面（errors.Is 两个原因都认得出）。
func alsoDropZip(err error, zipPath string) error {
	if zerr := dropZipCache(zipPath); zerr != nil {
		return fmt.Errorf("%w。%w", err, zerr)
	}
	return err
}

// dropBadExtracted 这次解压出来的 frpc 逐个查一遍，坏的删掉（是这次刚放进去的，归 MineDeck 管；删前同样确认没被换掉）。
// 返回第一个坏的是哪个、怎么坏的，都好时为空。删不掉时返回错误。一直在变、按判断不了放过的，往隧道日志里说一句。
func dropBadExtracted(con *procutil.Console, dir string, names []string) (bad string, err error) {
	for _, n := range names {
		if !isFrpcExeName(n) {
			continue
		}
		c, err := checkFrpc(filepath.Join(dir, n), func(exeState) bool { return true })
		if c.changing {
			noteFrpcChanging(con, n)
		}
		if c.state == exeTruncated || c.state == exeNotPE {
			if bad == "" {
				bad = fmt.Sprintf("%s（%s）", n, c.why)
			}
			if err != nil {
				wrapErr := fmt.Errorf("解压出来的 %s 是坏的（%s），又没能删掉它（%w）。请关掉可能占着它的程序，手动删掉这个文件后重试。它在这个文件夹：%s", n, c.why, err, dir)
				if errhint.FromError(err) != "" {
					return bad, wrapErr
				}
				return bad, errhint.Wrap(wrapErr, frpcDamagedHint)
			}
		}
	}
	return bad, nil
}

func (openfrpProvider) Launch(t *Tunnel) ([]string, []string, error) {
	// 简易启动：frpc -u <用户密钥> -p <隧道ID>（官方 ez_startup 机制）。
	// 已知限制：凭据在命令行参数里，本机进程列表看得到；服务商自己的 frpc 未必支持别的传法，暂不改。
	return []string{"-u", t.Credential, "-p", strings.TrimSpace(t.ProxyID)}, nil, nil
}

// ---------- 樱花 SakuraFrp ----------

type natfrpProvider struct{}

func (natfrpProvider) ID() string { return "natfrp" }

func (natfrpProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	dir := frpcDir("natfrp")
	// 这里的 frpc 是用户自己放的：半截的才删，别的拿不准的不删、报出来（见 usableFrpc）
	if exe, _, err := usableFrpc(dir, con, false); err != nil || exe != "" {
		return exe, err
	}
	// 樱花未提供稳定的直链下载 API，引导用户手动放置（一次性操作）。
	// 放过又不见了的，多半是被杀毒软件删了（见 blocked.go）：程序分不出是没放过还是被删了，两种都说到。
	_ = os.MkdirAll(dir, 0o755)
	return "", fmt.Errorf(
		"首次使用需手动放置樱花 frpc：登录 SakuraFrp 管理面板 → 软件下载 → 下载「frpc」Windows amd64 版，"+
			"把 exe 放入 %s 文件夹后重试（仅需一次）。放过以后又不见了的，多半是被杀毒软件删了："+
			"到 Windows 安全中心的「保护历史记录」或杀毒软件的隔离区里恢复它", dir)
}

func (natfrpProvider) Launch(t *Tunnel) ([]string, []string, error) {
	// 官方启动语法：frpc -f <访问密钥>:<隧道ID>（同 OpenFrp，凭据在命令行参数里）
	return []string{"-f", t.Credential + ":" + strings.TrimSpace(t.ProxyID)}, nil, nil
}

// ---------- 自定义 frps（标准版 frp） ----------

type customProvider struct{}

func (customProvider) ID() string { return "custom" }

const frpVersion = "0.61.1"

// frpSHA256 为 frp_0.61.1_windows_amd64.zip 的官方 SHA-256，取自 fatedier/frp
// v0.61.1 Release 附带的 frp_sha256_checksums.txt。下载走国内加速镜像也必须
// 过这道校验，镜像被投毒/劫持时直接拒收（升级 frpVersion 时须同步更新）。是变量只为测试能换成假 zip 的哈希。
var frpSHA256 = "e0094cd0baf03d5ff9ce9739199406871ad8788cf51e766f00ad3a9e7a836f3a"

func (customProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	dir := frpcDir("custom")
	exe, skip, err := usableFrpc(dir, con, true)
	if err != nil || exe != "" {
		return exe, err
	}
	if !frpcDownloadable {
		return "", errFrpcNotWindows
	}
	con.Append("[MineDeck] 下载标准版 frp 客户端 ...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	file := fmt.Sprintf("frp_%s_windows_amd64.zip", frpVersion)
	ghPath := fmt.Sprintf("https://github.com/fatedier/frp/releases/download/v%s/%s", frpVersion, file)
	// 国内加速镜像优先，最后直连。这里的跳转不限 https：下回来的 zip 要对上官方的 SHA-256（frpSHA256），内容换不了；
	// 国内镜像可能跳到 http 的地址，限了反而下不下来
	urls := dl.GHMirrors(ghPath)
	zipPath := filepath.Join(app.CacheDir, "frpc", file)
	if err := dl.Fetch(ctx, dl.Request{URLs: urls, Dest: zipPath, SHA256: frpSHA256, MinSize: 1 << 20}, nil); err != nil {
		wrapErr := fmt.Errorf("下载 frp 客户端失败（可手动将 frpc.exe 放入 %s）: %w", dir, err)
		if isLocalIOHint(err) {
			return "", wrapErr
		}
		return "", errhint.Wrap(wrapErr, frpcDownloadHint)
	}
	names, err := extractZipFlat(zipPath, dir)
	if err != nil {
		return "", err
	}
	exe, err = frpcAfterExtract(dir, names, skip, fmt.Errorf("frp 解压后未找到 frpc.exe"))
	if err != nil {
		return "", err
	}
	return exe, nil
}

// frpTokenEnv 自定义 frps 的 token 放在 frpc 进程的这个环境变量里。
const frpTokenEnv = "MINEDECK_FRP_TOKEN"

// tomlEscape 把每个字符都写成 TOML 字符串转义 \uXXXX / \UXXXXXXXX。frp 用 html/template 渲染配置文件，
// 环境变量原样代进去时 + & " ' < > 会被转成 HTML 实体，token 就对不上了；反斜杠和十六进制数字不会被转义，
// 渲染完再由 TOML 还原成原字符。frpc 0.61.1 实测可用（token 含这些符号、中文和 emoji 都能登录）。
func tomlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r > 0xFFFF {
			fmt.Fprintf(&b, `\U%08X`, r)
		} else {
			fmt.Fprintf(&b, `\u%04X`, r)
		}
	}
	return b.String()
}

func (customProvider) Launch(t *Tunnel) ([]string, []string, error) {
	// 生成标准 frp TOML 配置（loginFailExit=false：连不上持续重试而非退出）。
	// token 不落盘：配置里只写模板，frpc 读配置时从自己的环境变量取（frp 配置文件支持 {{ .Envs.变量名 }}）。
	// 模板放在第一行、早于任何用户填的内容：frp 按 HTML 模板渲染整份文件，前面的文字会影响转义的上下文。
	// 地址是配置里唯一原样写进去的用户文字：保存时已经只认域名和 IP，启动前再查一遍，兜住以前存下的（B-5）。
	// 以前存下的可能带着空格、方括号，按保存时的写法整理一遍，写进配置的就是查过的这个。
	addr := normServerAddr(t.ServerAddr)
	if err := checkServerAddr(addr); err != nil {
		return nil, nil, err
	}
	var cfg string
	var env []string
	if t.Credential != "" {
		cfg = "auth.token = \"{{ .Envs." + frpTokenEnv + " }}\"\n"
		env = []string{frpTokenEnv + "=" + tomlEscape(t.Credential)}
	}
	cfg += fmt.Sprintf(`serverAddr = %q
serverPort = %d
loginFailExit = false
`, addr, t.ServerPort)
	proto := "tcp"
	if t.Proto == "udp" { // 语音隧道：Simple Voice Chat 走 UDP
		proto = "udp"
	}
	cfg += fmt.Sprintf(`
[[proxies]]
name = "minedeck-%s"
type = %q
localIP = "127.0.0.1"
localPort = %d
remotePort = %d
`, t.ID, proto, t.LocalPort, t.RemotePort)
	dir := frpcDir("custom")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	cfgPath := filepath.Join(dir, t.ID+".toml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return nil, nil, err
	}
	return []string{"-c", cfgPath}, env, nil
}
