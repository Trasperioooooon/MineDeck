package tunnel

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/procutil"
)

const (
	frpcDownloadHint = "请检查网络，下次启动隧道会自动再试下载"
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

func frpcDir(provider string) string {
	return filepath.Join(app.RuntimesDir, "frpc", provider)
}

// frpcCacheDir frpc 的下载缓存：OpenFrp 和 frp 官方的压缩包、樱花的 exe 先下到这里（下载的残片 .part 也在这里），再解压、挪进 frpcDir。
func frpcCacheDir() string {
	return filepath.Join(app.CacheDir, "frpc")
}

// FrpcFolders frpc 落地的两个文件夹：解压、运行的 runtimes\frpc（各家一个子文件夹），下载缓存 cache\frpc。
// 窗口版「设置 → 存储位置」把这两处加进 Windows 安全中心的排除项（cmd/minedeck/defender_windows.go）：
// frpc 常被误报，下载、解压、运行哪一步被拦都用不了。以后 frpc 换地方放，要放在这两处底下，或者改这里。
func FrpcFolders() []string {
	return []string{filepath.Join(app.RuntimesDir, "frpc"), frpcCacheDir()}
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

// isFrpcExeName 文件名像不像这台设备上的 frpc 可执行文件（findExe 和解压后的检查用同一套规则）：名字里有 frpc，
// Windows 上以 .exe 结尾，别的系统上没有扩展名。frp 的包里同时有 frpc.toml，自定义 frps 的文件夹里有隧道的 .toml，
// 挪开的旧文件是 .bak、解压的临时文件是 .part，都带扩展名，不会被当成 frpc。
// 不只认两个标准名：OpenFrp 的 Linux、Mac 包里的可执行文件叫什么没核对过（不能下来看），解开以后按这条规则找。
func isFrpcExeName(name string) bool {
	n := strings.ToLower(name)
	if !strings.Contains(n, "frpc") {
		return false
	}
	if frpcPlat.OS == "windows" {
		return strings.HasSuffix(n, ".exe")
	}
	return filepath.Ext(n) == ""
}

// ---------- OpenFrp（基于 OpenFrp OPENAPI，接入条款要求显著署名） ----------

type openfrpProvider struct{}

// openfrpHTTPClient 只给 OpenFrp 的 frpc 压缩包下载使用。staticassets.naids.com 的腾讯 EdgeOne
// 会把 Go 默认 ClientHello 当机器人并返回 567；只宣告 TLS 1.3 会改变 ClientHello，实测可以过闸。
// 这是在绕过 CDN 机器人防护，不是普通的 TLS 兼容设置。EdgeOne 随时可能把「只报 TLS 1.3 的 Go 指纹」
// 也加进黑名单；失效时这里要重新判断，不能当成永久有效的固定配置。
//
// openfrpCompatHTTPClient 是握手没成时的退路（A55，见 openfrpDownloadArchive）：网络出口只支持到 TLS 1.2 的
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

// openfrpArchive 这台设备该下的 OpenFrp frpc 压缩包：frpc_系统_架构，Windows 用 zip、别的系统用 tar.gz。
// 出处：OPENFRP-APIDOC 的 README 写明下载地址是 {source}/{latest_full}/{file}、文件名是 frpc_{system}_{arch}，
// Windows 发行版用 zip、别的系统都用 tar.gz；2026-12-05 GET 软件接口，下载列表（soft）里 Windows、Linux、Mac 的 amd64 和 arm64 都在，
// Mac 写作 darwin（README 的系统表里写成了 drawin，按接口实际给的文件名来）。
func openfrpArchive() string { return "frpc_" + frpcPlat.key() + frpcPlat.archiveExt() }

// openfrpSoftwareAPI 查 OpenFrp 客户端最新版本和下载源的接口。
const openfrpSoftwareAPI = "https://api.openfrp.net/commonQuery/get?key=software"

// openfrpFrpcURLs 按官方文档拼下载地址：{source}/{latest_full}/{这台设备的压缩包}（openfrpArchive）。
// latest_full 和下载源两端的斜杠去掉。不拼不带版本的地址，那个路径会 404。
// 下回来的 frpc 没有哈希可对、却是要运行的程序，所以下载源只认 https 的，别的跳过，一个都不剩就报错。
// 带查询参数、# 片段、账号的也跳过：地址是拿字符串直接往后拼的，拼上去就成了 ?x=1/OF_…/frpc_….zip 这样的坏地址。
// latest_full 还要拼进缓存文件名（openfrpArchiveCache），只认字母、数字和 ._-（frpcVerOK）。
func openfrpFrpcURLs(meta openfrpSoftwareMeta) ([]string, error) {
	full := openfrpLatestFull(meta)
	if full == "" || len(meta.Data.Source) == 0 {
		return nil, fmt.Errorf("OpenFrp 客户端源信息为空")
	}
	if !frpcVerOK(full) {
		return nil, fmt.Errorf("OpenFrp 给的客户端版本 %q 里有不认识的字符，不下载", full)
	}
	urls := make([]string, 0, len(meta.Data.Source))
	var rejected []string
	for _, s := range meta.Data.Source {
		base := strings.TrimRight(strings.TrimSpace(s.Value), "/")
		if base == "" {
			continue
		}
		if u, err := url.Parse(base); err != nil || u.Scheme != "https" || u.Hostname() == "" ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(base, "#") || u.User != nil {
			rejected = append(rejected, base)
			continue
		}
		urls = append(urls, base+"/"+full+"/"+openfrpArchive())
	}
	if len(urls) == 0 && len(rejected) > 0 {
		return nil, fmt.Errorf("OpenFrp 给的下载地址都不能用（不是 https 的，或者带着查询参数、# 片段、账号），不下载：%s", strings.Join(rejected, "、"))
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("OpenFrp 客户端源信息为空")
	}
	return urls, nil
}

// openfrpLatestFull 软件接口给的 latest_full，两端的空白和斜杠去掉。
func openfrpLatestFull(meta openfrpSoftwareMeta) string {
	return strings.Trim(strings.TrimSpace(meta.Data.LatestFull), "/")
}

// openfrpArchiveCache OpenFrp 的 frpc 压缩包缓存在哪。文件名带上 latest_full（调用前已经查过字符，见 openfrpFrpcURLs）：
// dl.Fetch 对没有哈希的文件只看大小，固定名字的话，换了版本、删掉 frpc 想升级时用的还是旧包。
func openfrpArchiveCache(full string) string {
	return filepath.Join(frpcCacheDir(), "openfrp-"+full+"-"+openfrpArchive())
}

// openfrpVersionName OpenFrp 的 frpc 的版本记录（见 readFrpcStamp）。文件名不像 exe，findExe 不会把它当成客户端。
const openfrpVersionName = "openfrp-version.txt"

// openfrpProbeMin 小于这个的文件不拿来运行查版本。官方 frpc 压缩后也有好几 MB；测试里的假 exe 只有 1 KB，
// 跑它只会得到「不是有效的程序」，Windows 上还可能弹出系统对话框。
const openfrpProbeMin = 1 << 20

// openfrpReadVersion 读已经放着的 frpc 自己报的完整版本（OF_…，和软件接口的 latest_full 是同一串）。
// 读不出来（杀毒软件拦着、文件太小、不是能运行的程序）返回错误。不删文件：读不出来不等于坏了。
// 是变量只为测试：测试里的 frpc 都是假的，不能运行。
var openfrpReadVersion = readOpenfrpVersion

func (openfrpProvider) ID() string { return "openfrp" }

// openfrpChannel OpenFrp 的 frpc 跟着软件接口的 latest_full 走（规矩见 frpcversion.go）。
var openfrpChannel = frpcChannel{id: "openfrp", name: " OpenFrp ", stamp: openfrpVersionName, managed: true,
	latest: openfrpLatest, manual: openfrpManual}

// EnsureFrpc 明显坏掉的（以前解压到一半留下的半截 exe）先删掉，接着重新准备（见 frpcexe.go）。
// 能用的标准名 frpc 再跟 OpenFrp 当前的 latest_full 比一次：对不上就换成新的，换不成照用原来的。
func (openfrpProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	return openfrpChannel.ensure(con)
}

// openfrpLatest 问 OpenFrp 现在发的客户端（软件接口的 latest_full 和下载源），拼出下载地址。
// 查版本这一步的跳转也只跟 https 的（FetchJSONHTTPS）：它返回的下载地址和版本决定下回来哪个 frpc。
// 不用 openfrpHTTPClient：只宣告 TLS 1.3 是为了过下载站 CDN 的那道闸，接口这边用不着。
func openfrpLatest(ctx context.Context) (frpcRelease, error) {
	var meta openfrpSoftwareMeta
	if err := dl.FetchJSONHTTPS(ctx, []string{openfrpSoftwareAPI}, &meta); err != nil {
		return frpcRelease{}, err
	}
	urls, err := openfrpFrpcURLs(meta)
	if err != nil {
		return frpcRelease{}, err
	}
	full := openfrpLatestFull(meta)
	cache := openfrpArchiveCache(full)
	return frpcRelease{
		ver:  full,
		file: openfrpArchive(),
		fetch: func(ctx context.Context, con *procutil.Console) error {
			return openfrpDownloadArchive(ctx, con, urls, cache)
		},
		// openfrpInstall 里还会走一遍下载：fetch 刚下好的，那一遍只看一眼缓存；解压出来的 frpc 是坏的时，它靠这个删掉缓存重新下一次
		install: func(ctx context.Context, con *procutil.Console, dir string, skip []string) (string, error) {
			return openfrpInstall(ctx, con, urls, cache, dir, skip)
		},
		probe: func(exe string) string {
			if v, err := openfrpReadVersion(exe); err == nil && frpcVerOK(v) {
				return v
			}
			return ""
		},
	}, nil
}

// openfrpManual 自动下载一直不成时手动放的办法（见 frpcChannel.manual）。包里的可执行文件叫什么在
// windows/amd64、linux/amd64、linux/arm64 上已核对过（均与 frpcPlat.installName() 一致），
// 其余未核对包内文件名的平台仍说「里面的 frpc」。
func openfrpManual(dir string) string {
	inside := "frpc"
	switch frpcPlat {
	case frpcPlatform{"windows", "amd64"}, frpcPlatform{"linux", "amd64"}, frpcPlatform{"linux", "arm64"}:
		inside = frpcPlat.installName()
	}
	return fmt.Sprintf("可以自己从 OpenFrp 官网下载 %s，把里面的 %s 放入 %s 文件夹", openfrpArchive(), inside, dir)
}

// readOpenfrpVersion 运行 frpc -v。官方客户端是 UPX 压过的，版本号不在文件明文里，只能问它自己。
// 收标准输出和标准错误两路：版本写在哪一路没核对过（2026-12-05 复审：PR 只在 Linux 包上试过，Windows 版的未确认）。
// 这是拿着服务商的锁跑的（frpcLocks），所以处处设限：总共最多 10 秒；它退出以后管道还被它的子进程占着时最多再等 2 秒
// （WaitDelay）；两路输出一共只收前 64 KiB（openfrpVersionOutMax），多的丢掉，不会无限往内存里读。
// 工作目录设成 frpc 所在的文件夹，同启动隧道时一样。
func readOpenfrpVersion(exe string) (string, error) {
	st, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if st.Size() < openfrpProbeMin {
		return "", fmt.Errorf("文件只有 %d 字节，不像 OpenFrp 的 frpc，不运行它来查版本", st.Size())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-v")
	cmd.Env = procutil.CleanEnv()
	cmd.Dir = filepath.Dir(exe)
	cmd.WaitDelay = 2 * time.Second
	procutil.HideWindow(cmd)
	out := &cappedBuffer{max: openfrpVersionOutMax}
	cmd.Stdout, cmd.Stderr = out, out // 同一个 *cappedBuffer：os/exec 保证同一时间只有一路在写
	err = cmd.Run()
	ver := openfrpVersionFromOutput(out.buf.Bytes())
	if ver == "" {
		if err == nil {
			err = fmt.Errorf("没有版本号")
		}
		return "", err
	}
	return ver, nil
}

// openfrpVersionOutMax frpc -v 的输出最多收多少（两路一共）。版本号就一行，留足余量。
const openfrpVersionOutMax = 64 << 10

// cappedBuffer 最多存 max 个字节，多的丢掉、照样当写成了（不让对方因为写不进去而卡住或报错）。
type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// openfrpVersionFromOutput 从 frpc -v 的输出里取出 OF_ 开头的完整版本。
func openfrpVersionFromOutput(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, "OF_") && frpcVerOK(f) {
				return f
			}
		}
	}
	return ""
}

// openfrpInstall 下载（或复用缓存的）压缩包、解压、挑出 frpc；skip 见 usableFrpc。
// 这个包没有哈希可对：能解压、里面的 frpc 却是坏的时，以前每次启动都删掉 frpc、再从同一个缓存的包解压出同样坏的一份，
// 一直循环（A56）。现在解压出来的 frpc 坏了就连同缓存的包一起删掉，重新下载一次；还是坏的就停下报错。
func openfrpInstall(ctx context.Context, con *procutil.Console, urls []string, cache, dir string, skip []string) (string, error) {
	for try := 1; ; try++ {
		exe, bad, err := openfrpFetchExtract(ctx, con, urls, cache, dir, skip)
		if err != nil || bad == "" {
			return exe, err
		}
		if try == 2 {
			_ = os.MkdirAll(dir, 0o755)
			return "", fmt.Errorf("下载到的 frpc 是坏的：%s。重新下载了一次还是这样，已经删掉。一直这样的话，%s", bad, openfrpManual(dir))
		}
		con.Append(fmt.Sprintf("[MineDeck] 解压出来的 frpc 是坏的：%s。已经删掉它和缓存的压缩包，重新下载一次 ...", bad))
	}
}

// openfrpFetchExtract 下载一次、解压一次、挑出 frpc。解压出来的 frpc 是坏的时，bad 说明是哪个、怎么坏的（这时 exe 为空）。
// 这个包没有哈希可对，dl.Fetch 下次见它够大就直接复用：解压不了、里面的 frpc 是坏的、或者里面没有 frpc 的，删掉，下次重新下载；
// 删不掉的照实报出来（dropFrpcCache）。
// frpc 解压出来又被杀毒软件删了的（errFrpcGone）不算包坏了，留着。
func openfrpFetchExtract(ctx context.Context, con *procutil.Console, urls []string, cache, dir string, skip []string) (exe, bad string, err error) {
	if err := openfrpDownloadArchive(ctx, con, urls, cache); err != nil {
		_ = os.MkdirAll(dir, 0o755) // 提示里叫人把 exe 放进这个文件夹，先建好
		return "", "", frpcFetchFailed("下载 OpenFrp 的 frpc 没成", err, openfrpManual(dir))
	}
	names, err := extractFlat(cache, dir)
	if err != nil {
		return "", "", openfrpUnpackFailed(err, cache)
	}
	if bad, err = dropBadExtracted(con, dir, names); err != nil {
		return "", bad, alsoDropCache(err, cache)
	}
	if bad != "" {
		// 删不掉就不进第二轮：下一轮 dl.Fetch 见它够大会直接复用，说「重新下载了一次」就不是真的
		if cerr := dropFrpcCache(cache); cerr != nil {
			return "", bad, fmt.Errorf("下载到的 frpc 是坏的：%s，%w", bad, cerr)
		}
		return "", bad, nil
	}
	exe, err = frpcAfterExtract(dir, names, skip, fmt.Errorf("OpenFrp frpc 解压后未找到可执行文件"))
	if err != nil {
		err = openfrpUnpackFailed(err, cache)
	}
	return exe, "", err
}

// openfrpUnpackFailed 包解不开、放不进文件夹，或者里面没有 frpc：删掉缓存的包，标成 frpcInstallError（首次准备时由 fresh 带上手动放的办法）。
// 包或者解出来的 frpc 转眼不见了的（errFrpcGone，被杀毒软件隔离）不算包坏了，原样返回，另有说明（见 blocked.go）。
// 缓存删不掉的不标：那一句自己写了怎么处理，再加一段，卡片上按字数截断时它就看不到了。
func openfrpUnpackFailed(err error, cache string) error {
	if errors.Is(err, errFrpcGone) {
		return err
	}
	if cerr := dropFrpcCache(cache); cerr != nil {
		return fmt.Errorf("%w。%w", err, cerr)
	}
	return &frpcInstallError{err}
}

func frpcSwitchLog(con *procutil.Console, file string) func(string, string, int64) {
	return func(from, to string, speed int64) {
		con.Append("[MineDeck] " + dl.SwitchLine(file, from, to, speed))
	}
}

// openfrpDownloadArchive 下载 OpenFrp 的 frpc 压缩包（zip 或 tar.gz）：先用只报 TLS 1.3 的 openfrpHTTPClient；
// 没下成、值得退回的（见 tlsFallbackWorth），换 openfrpCompatHTTPClient 把整次下载再来一遍，只退这一次。两次用的是同一个 dl.Request，大小检查一样，
// 下回来以后的解压、结构检查也一样。
func openfrpDownloadArchive(ctx context.Context, con *procutil.Console, urls []string, cache string) error {
	req := dl.Request{URLs: urls, Dest: cache, MinSize: 1 << 20, Client: openfrpHTTPClient, OnSwitch: frpcSwitchLog(con, "frpc")}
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

// dropFrpcCache 删掉下载缓存里不能用的 frpc：OpenFrp 的压缩包，樱花的程序本身（已经不在了算删掉了）。
// 删不掉（被别的程序开着）时交回给人看的一句，带上系统给的原因：留着它的话下次启动还是复用它，得请人自己处理。
func dropFrpcCache(cache string) error {
	err := os.Remove(cache)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if pe := (*os.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err // 路径后面会写，不重复
	}
	return fmt.Errorf("下载缓存删不掉（%w），请关掉占用它的程序或手动删掉 %s 后重试", err, cache)
}

// alsoDropCache 出错以后连下载缓存一起删掉；删不掉时把那一句接在 err 后面（errors.Is 两个原因都认得出）。
func alsoDropCache(err error, cache string) error {
	if cerr := dropFrpcCache(cache); cerr != nil {
		return fmt.Errorf("%w。%w", err, cerr)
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
		if c.state == exeTruncated || c.state == exeNotProgram {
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

// natfrpClientsAPI 樱花穿透公开的客户端下载信息：官方 API 文档（https://api.natfrp.com/docs/ 的 openapi.yaml）里的
// GET /system/clients，security 是空的，不用登录、不带访问密钥。frpc 那一类按「系统_架构」列出每个平台的下载地址、哈希和大小，
// 下回来的是程序本身，不是压缩包（2026-12-05 GET 核对：windows、linux、darwin 的 amd64 和 arm64 都在，
// 文件名是 frpc_系统_架构，Windows 上带 .exe）。
const natfrpClientsAPI = "https://api.natfrp.com/v4/system/clients"

// natfrpVersionName 樱花 frpc 的版本记录（见 readFrpcStamp）。
const natfrpVersionName = "natfrp-version.txt"

// natfrpMaxSize 樱花给的 frpc 最大多大：现在各平台都在二十 MB 左右，超过这个的不像 frpc，不下载。
const natfrpMaxSize = 256 << 20

// natfrpClients /system/clients 里用到的 frpc 那一类。
type natfrpClients struct {
	Frpc struct {
		Ver   string                 `json:"ver"`
		Archs map[string]natfrpBuild `json:"archs"`
	} `json:"frpc"`
}

// natfrpBuild 一个平台的 frpc：下载地址、哈希、大小。
type natfrpBuild struct {
	URL  string `json:"url"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

// natfrpChannel 樱花的 frpc 跟着 /system/clients 给的版本走（规矩见 frpcversion.go）。
var natfrpChannel = frpcChannel{id: "natfrp", name: "樱花穿透", stamp: natfrpVersionName, managed: false,
	latest: natfrpLatest, manual: natfrpManual}

// EnsureFrpc 樱花的 frpc 以前要用户登录面板自己下、自己放（当时以为樱花没有稳定的下载地址），很多人下错了文件、平台或版本。
// 现在照官方接口按这台设备自动下载、核对哈希，跟着樱花当前的版本换。
// 用户自己放过的：标准名的（frpc.exe、frpc_windows_amd64.exe）和樱花当前版本的大小、哈希对得上就照用、记下版本；
// 对不上的（旧版本、下错了）当旧的去换，换不成照用原来的。不是标准名的、文件夹是链接的不归 MineDeck 换，照用。
func (natfrpProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	return natfrpChannel.ensure(con)
}

// natfrpLatest 问樱花现在发的 frpc，挑出这台设备的那一份。
func natfrpLatest(ctx context.Context) (frpcRelease, error) {
	var cl natfrpClients
	if err := dl.FetchJSONHTTPS(ctx, []string{natfrpClientsAPI}, &cl); err != nil {
		return frpcRelease{}, err
	}
	ver := strings.TrimSpace(cl.Frpc.Ver)
	b, ok := cl.Frpc.Archs[frpcPlat.key()]
	if !ok {
		return frpcRelease{}, fmt.Errorf("樱花穿透的下载列表里没有这台设备（%s）的 frpc", frpcPlat.key())
	}
	req, err := natfrpRequest(ver, b)
	if err != nil {
		return frpcRelease{}, err
	}
	file := frpcPlat.installName()
	return frpcRelease{
		ver:  ver,
		file: file,
		fetch: func(ctx context.Context, _ *procutil.Console) error {
			return dl.Fetch(ctx, req, nil)
		},
		install: func(_ context.Context, con *procutil.Console, dir string, skip []string) (string, error) {
			return natfrpInstall(con, req.Dest, dir, file, skip)
		},
		probe: func(exe string) string {
			if natfrpSame(exe, b) {
				return ver
			}
			return ""
		},
	}, nil
}

// natfrpRequest 核对接口给的这一项，拼出下载请求：
//   - 地址只认 https 的，下载时的跳转也只跟 https 的；
//   - 哈希按长度认：32 位十六进制按 MD5、64 位按 SHA-256，别的不下载。官方文档只写了「下载文件哈希值」，没写是哪种算法；
//     2026-12-05 接口给的都是 32 位；当天下了一份 frpc_linux_amd64 核对过，就是整个文件的 MD5。MD5 防得住传坏、防不住有意伪造，所以地址和跳转都要 https；
//   - 大小要有、不能太大，下回来的不能比它小；
//   - 版本号只有字母、数字和 ._-：要拼进缓存的文件夹名。缓存的文件名用官方的叫法，不取地址里的。
func natfrpRequest(ver string, b natfrpBuild) (dl.Request, error) {
	if !frpcVerOK(ver) {
		return dl.Request{}, fmt.Errorf("樱花穿透给的 frpc 版本号 %q 里有不认识的字符，不下载", ver)
	}
	u, err := url.Parse(strings.TrimSpace(b.URL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return dl.Request{}, fmt.Errorf("樱花穿透给的 frpc 下载地址不是 https 的，不下载：%s", b.URL)
	}
	if b.Size <= 0 || b.Size > natfrpMaxSize {
		return dl.Request{}, fmt.Errorf("樱花穿透给的 frpc 大小不对（%d 字节），不下载", b.Size)
	}
	c := *dl.Client
	c.CheckRedirect = dl.HTTPSRedirect
	req := dl.Request{URLs: []string{u.String()}, Dest: filepath.Join(frpcCacheDir(), "natfrp-"+ver, frpcPlat.installName()),
		MinSize: b.Size, Client: &c}
	switch kind, sum := natfrpHashKind(b.Hash); kind {
	case "md5":
		req.MD5 = sum
	case "sha256":
		req.SHA256 = sum
	default:
		return dl.Request{}, fmt.Errorf("樱花穿透给的 frpc 校验值认不出来（%q），不下载", b.Hash)
	}
	return req, nil
}

// natfrpHashKind 按长度认樱花给的哈希（natfrpRequest、natfrpSame 共用）：32 位十六进制是 MD5，64 位是 SHA-256，
// 认不出来的 kind 为空。sum 是去掉空白、转成小写的那一串。
func natfrpHashKind(raw string) (kind, sum string) {
	sum = strings.ToLower(strings.TrimSpace(raw))
	if !isHexString(sum) {
		return "", sum
	}
	switch len(sum) {
	case 32:
		return "md5", sum
	case 64:
		return "sha256", sum
	}
	return "", sum
}

func isHexString(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

// natfrpSame 已经放着的 frpc 是不是就是樱花当前给的这一份：大小一样、哈希（算法同 natfrpRequest）对得上。不运行它。
func natfrpSame(exe string, b natfrpBuild) bool {
	// 先看樱花给的校验值认不认得：认不出来就不用去开文件
	var h hash.Hash
	kind, want := natfrpHashKind(b.Hash)
	switch kind {
	case "md5":
		h = md5.New()
	case "sha256":
		h = sha256.New()
	default:
		return false
	}
	st, err := os.Stat(exe)
	if err != nil || st.Size() != b.Size {
		return false
	}
	f, err := os.Open(exe)
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == want
}

// natfrpInstall 把下好的 frpc 从缓存放进 frpc 文件夹，用官方的文件名：同解压一样先写临时文件、设好可执行位再改名
// （placeFile），中途失败不留半截的。放进去以后照样查一遍结构：这台设备的系统不认的删掉，连缓存一起。
func natfrpInstall(con *procutil.Console, cache, dir, file string, skip []string) (string, error) {
	names, err := placeFile(cache, dir, file)
	if errors.Is(err, errFrpcGone) { // 被杀毒软件拿掉了，另有说明（见 blocked.go）
		return "", err
	}
	if err != nil {
		return "", &frpcInstallError{err}
	}
	bad, err := dropBadExtracted(con, dir, names)
	if err != nil {
		return "", alsoDropCache(err, cache)
	}
	if bad != "" {
		return "", alsoDropCache(fmt.Errorf("樱花穿透给的 frpc 在这台设备上不能运行：%s，已经删掉", bad), cache)
	}
	return frpcAfterExtract(dir, names, skip, fmt.Errorf("樱花穿透的 frpc 放进文件夹以后没找到"))
}

// natfrpManual 自动下载一直不成时手动放的办法（见 frpcChannel.manual）。
func natfrpManual(dir string) string {
	return fmt.Sprintf("可以登录樱花穿透管理面板，在「软件下载」里下载 %s，放入 %s 文件夹", frpcPlat.installName(), dir)
}

func (natfrpProvider) Launch(t *Tunnel) ([]string, []string, error) {
	// 官方启动语法：frpc -f <访问密钥>:<隧道ID>（同 OpenFrp，凭据在命令行参数里）
	return []string{"-f", t.Credential + ":" + strings.TrimSpace(t.ProxyID)}, nil, nil
}

// ---------- 自定义 frps（标准版 frp） ----------

type customProvider struct{}

func (customProvider) ID() string { return "custom" }

const frpVersion = "0.61.1"

// frpSHA256 frp 官方 v0.61.1 各平台发行包的 SHA-256，键是「系统_架构」（frpcPlatform.key）。
// 照官方 Release 附带的 frp_sha256_checksums.txt 抄的（https://github.com/fatedier/frp/releases/download/v0.61.1/frp_sha256_checksums.txt，
// 2026-12-05 核对；Windows amd64 那一条和以前写死的一样）。不管从哪个候选地址下的都必须过这道校验（自家下载镜像也一样），镜像被投毒、劫持时直接拒收。
// 升级 frpVersion 时整张表一起换。是变量只为测试能换成假包的哈希。
var frpSHA256 = map[string]string{
	"windows_amd64": "e0094cd0baf03d5ff9ce9739199406871ad8788cf51e766f00ad3a9e7a836f3a",
	"windows_arm64": "099914b6f66b1d983a9402e3a9a116bccc683c877f6dbfbbb5c0f171b584675f",
	"linux_amd64":   "bff260b68ca7b1461182a46c4f34e9709ba32764eed30a15dd94ac97f50a2c40",
	"linux_arm64":   "af6366f2b43920ebfe6235dba6060770399ed1fb18601e5818552bd46a7621f8",
	"darwin_amd64":  "403a0ee5e92f083a863d984b7af1e9d70ba2aaa28e87f42f1fe085adf76b8491",
	"darwin_arm64":  "3e65f13a17a284bd6013e6bb6856bc2720074cea6094cc446c1f4c3932154c2d",
}

// frpPackage 这台设备该下的 frp 官方发行包：frp_版本_系统_架构，Windows 用 zip、别的系统用 tar.gz（同 frp 仓库的 package.sh），
// 和它的 SHA-256。表里没有这个平台的返回 false。
func frpPackage() (file, sum string, ok bool) {
	sum, ok = frpSHA256[frpcPlat.key()]
	return fmt.Sprintf("frp_%s_%s%s", frpVersion, frpcPlat.key(), frpcPlat.archiveExt()), sum, ok
}

func customFrpSources(file string) []string {
	official := fmt.Sprintf("https://github.com/fatedier/frp/releases/download/v%s/%s", frpVersion, file)
	// 站点镜像尚未收录 macOS 包。
	if frpcPlat.OS == "darwin" {
		return []string{official}
	}
	return dl.SiteMirrors("frp/v"+frpVersion+"/"+file, official)
}

// customManual 自动下载一直不成时手动放的办法：frp 官方的包里，frpc 就叫 frpc（Windows 上 frpc.exe）。
func customManual(file, dir string) string {
	return fmt.Sprintf("可以自己从 frp 的 GitHub 发布页下载 %s，把里面的 %s 放入 %s 文件夹", file, frpcPlat.exe("frpc"), dir)
}

// EnsureFrpc 自定义 frps 用 frp 官方固定版本的 frpc，不跟着换版本：文件夹里有能用的就用，没有就按平台下载、核对 SHA-256、解压。
func (customProvider) EnsureFrpc(con *procutil.Console) (string, error) {
	unlock := lockFrpc("custom", con)
	defer unlock()
	dir := frpcDir("custom")
	exe, skip, err := usableFrpc(dir, con, true)
	if err != nil || exe != "" {
		return exe, err
	}
	if !frpcDownloadable {
		return "", errFrpcNotWindows
	}
	file, sum, ok := frpPackage()
	if !ok {
		return "", errNoFrpcBuild(frpcPlat)
	}
	con.Append(fmt.Sprintf("[MineDeck] 下载 frp 官方的 frpc（%s）...", file))
	ctx, cancel := context.WithTimeout(context.Background(), frpcFreshTimeout)
	defer cancel()
	// 先试自家下载镜像，再试 GitHub 加速站，最后直连；镜像上没有这个平台的包时回 404，换下一个。
	// 这里的跳转不限 https：下回来的包要对上官方的 SHA-256（frpSHA256），内容换不了；
	// 加速站可能跳到 http 的地址，限了反而下不下来
	pkg := filepath.Join(frpcCacheDir(), file)
	urls := customFrpSources(file)
	if err := dl.Fetch(ctx, dl.Request{
		URLs: urls, Dest: pkg, SHA256: sum, MinSize: 1 << 20,
		OnSwitch: frpcSwitchLog(con, file), ShareDeadline: true,
	}, nil); err != nil {
		_ = os.MkdirAll(dir, 0o755)
		return "", frpcFetchFailed("下载 frp 官方的 frpc 没成", err, customManual(file, dir))
	}
	// 这个包核对过官方的 SHA-256，解压失败不是它坏了（多半是盘满），留着，下次不用重新下载
	names, err := extractFlat(pkg, dir)
	if err == nil {
		exe, err = frpcAfterExtract(dir, names, skip, fmt.Errorf("frp 的包里没有找到 frpc"))
	}
	if err != nil && !errors.Is(err, errFrpcGone) {
		err = frpcInstallFailed("安装 frp 官方的 frpc 没成", err, dir, customManual(file, dir))
	}
	return exe, err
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
	localIP := strings.TrimSpace(t.LocalIP)
	if localIP == "" {
		localIP = "127.0.0.1"
	}
	cfg += fmt.Sprintf(`
[[proxies]]
name = "minedeck-%s"
type = %q
localIP = %q
localPort = %d
remotePort = %d
`, t.ID, proto, localIP, t.LocalPort, t.RemotePort)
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
