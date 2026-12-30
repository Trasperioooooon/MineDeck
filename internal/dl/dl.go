// Package dl 提供多源故障转移下载：按优先级尝试镜像/官方源，
// 自动重试（指数退避）、哈希校验（SHA-1/SHA-256/MD5）、原子落盘、无进展看门狗。
package dl

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/diskguard"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

// UA 下载和访问各家接口时带的 User-Agent（OpenFrp 的使用条款要求带上应用程序的 User-Agent）。格式照旧，只按系统换最后的系统名。
var UA = userAgentFor(runtime.GOOS)

func userAgentFor(goos string) string {
	name := map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}[goos]
	if name == "" {
		name = goos
	}
	return "MineDeck/1.0 (Minecraft server setup tool; " + name + ")"
}

// ErrPartGone 文件完整写入后，在重新打开校验或发布之前消失。原因可能是隔离，也可能是被移动或删除。
var ErrPartGone = msg.Errorf("download.partGone", nil, "下载完成后临时文件已消失，可能已被其他程序删除、移动或隔离，请检查目标文件夹后重试")

func missingPart(part string, err error) error {
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// 目标目录本身消失或不可访问时，仍报原始文件系统错误。
	if _, e := os.Lstat(part); !errors.Is(e, os.ErrNotExist) {
		return err
	}
	if dir, e := os.Stat(filepath.Dir(part)); e != nil || !dir.IsDir() {
		return err
	}
	// 详情保留系统错误，外层任务和提示只使用同一条可翻译的消息。
	m := msg.FromError(ErrPartGone)
	return errhint.WrapMessage(msg.Wrapf(m, "%w：%w", ErrPartGone, err), m)
}

// ErrVerify 下载的内容没有通过哈希校验。和「下载不下来」不同：地址本身没坏，
// 是拿回来的内容对不上给定的校验值（改动过的文件、坏 CDN 等）。
// 调用方可以用 errors.Is 认出它，把这样的文件降级成「待用户处置」而不是整次失败。
var ErrVerify = msg.Errorf("download.hash", nil, "哈希校验失败")

// downloadSite MineDeck 自己的下载镜像。主机名只写在这一处；软件更新的下载地址由官网的版本清单给出，不从这里拼。
const downloadSite = "https://dl.minedeck.cn"

// GHMirrors 把 GitHub 直链（github.com 的 Release 资产、raw.githubusercontent.com 的文件）包装成候选地址：
// 先经 gh-proxy.com 加速，最后直连。自家下载镜像上另有一份的用 SiteMirrors。
func GHMirrors(u string) []string {
	return []string{
		"https://gh-proxy.com/" + u,
		u,
	}
}

// SiteMirrors 一个 GitHub 文件的候选地址：先试自家下载镜像上的 path，再按 GHMirrors 的先后试 u。
// 镜像上不一定有这个文件（没放这个平台的、还没来得及放的），回 404 就换下一个。
// 自家镜像和第三方加速站一样不当可信来源：frp 的包要对上官方 SHA-256，价格文件按不可信数据严格校验（用在哪里见 ai 包的 prices.go）。
func SiteMirrors(path, u string) []string {
	return append([]string{downloadSite + "/" + path}, GHMirrors(u)...)
}

// PriceMirrors AI 价格文件（u 是 LiteLLM 的 GitHub 直链，见 ai.PriceURL）的候选地址。
func PriceMirrors(u string) []string {
	return SiteMirrors("data/litellm/model_prices_and_context_window.json", u)
}

var Client = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		// 连接超时设短（见 route.go 的 dialTimeout）：连不上的下载站尽快换下一个
		DialContext:           newDialer().DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost:   8,
	},
	// 重定向地址里带了账号就停下：不把用户名密码再发出去，失败摘要里也不留这段。
	CheckRedirect: refuseRedirectSecrets,
}

// DownloadRedirect 让使用自有 HTTP 客户端的下载保留原来的跳转限制，同时移除跨源 Referer。
func DownloadRedirect(check func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	if check == nil {
		return refuseRedirectSecrets
	}
	return func(req *http.Request, via []*http.Request) error {
		if err := refuseRedirectSecrets(req, via); err != nil {
			return err
		}
		return check(req, via)
	}
}

// net/http 会自动填入上一跳的完整地址。跨源时不把下载参数带到另一个站点。
func stripCrossOriginReferer(req *http.Request, via []*http.Request) {
	if len(via) == 0 {
		return
	}
	prev := via[len(via)-1]
	if prev == nil || prev.URL == nil || req.URL == nil || prev.URL.Scheme != req.URL.Scheme || !strings.EqualFold(prev.URL.Host, req.URL.Host) {
		req.Header.Del("Referer")
	}
}

// refuseRedirectSecrets 默认客户端的重定向检查。次数沿用标准库的 10 次。
// 地址里的 userinfo（user:password@host）不跟随：那是凭据，失败时也不该出现在日志里。
func refuseRedirectSecrets(req *http.Request, via []*http.Request) error {
	stripCrossOriginReferer(req, via)
	if len(via) >= 10 {
		return msg.Errorf("download.tooMany", nil, "重定向次数太多")
	}
	if req.URL != nil && req.URL.User != nil {
		return msg.Errorf("download.redirect", nil, "重定向地址带了账号，已停止")
	}
	return nil
}

// Progress 下载进度回调；total 可能为 -1（未知大小）。
type Progress func(done, total int64)

type Request struct {
	URLs    []string // 按优先级排列的候选地址
	Dest    string   // 目标文件绝对路径
	SHA1    string
	SHA256  string
	MD5     string
	MinSize int64 // 完整性下限（防错误页面被当文件保存）
	// Client 本次下载用的 HTTP 客户端；nil 用 dl.Client。
	// 整合包文件下载传 GuardedClient(...)：每一跳连出去之前都查是不是公网，跳转只跟 https 的。
	Client *http.Client
	// OnSource 在复用缓存（空字符串）或下载成功时调用，返回最后完成下载的候选地址。
	// 回调接收原候选地址，写日志前必须去掉账号和签名参数。
	OnSource func(rawURL string)
	// OnRetry 某个地址这一次没下成、后面还会接着试（下一个地址或下一轮）时调用（host 只到主机名）；可以为 nil。
	// 最后一个地址的最后一轮也没下成时不调：不会再试了，原因看 Fetch 返回的错误（以前也调，部署页多写一句「换下一个下载源」）。
	// 给部署页提示「哪个地址超时、第几次重试」用（测试报告 B-01）
	OnRetry func(host string, err error)
	// Probe 下载之前测一下各候选地址的速度、从快的开始（B5-39，见 route.go）。只在线路选「自动」时设：
	// 「仅国内镜像」「仅官方源」照用户选的先后。依赖库、版本列表这类又多又小、先后已经定好的不设。
	Probe bool
	// OnSwitch 下载中原线路持续过慢、换到了更快的线路时调用（B5-40，见 slowswitch.go），from、to 只到主机名，
	// bytesPerSec 是原线路最近一段的平均速度。可以为 nil。换线路不是失败，不会再调 OnRetry。
	OnSwitch func(from, to string, bytesPerSec int64)
}

func (r Request) hasHash() bool { return r.SHA1 != "" || r.SHA256 != "" || r.MD5 != "" }

type multiHash struct{ s1, s256, m5 hash.Hash }

func newHashes() *multiHash {
	return &multiHash{s1: sha1.New(), s256: sha256.New(), m5: md5.New()}
}

func (m *multiHash) Write(p []byte) (int, error) {
	m.s1.Write(p)
	m.s256.Write(p)
	m.m5.Write(p)
	return len(p), nil
}

func (m *multiHash) check(r Request) error {
	eq := func(h hash.Hash, want string) bool {
		return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want)
	}
	if r.SHA1 != "" && !eq(m.s1, r.SHA1) {
		return msg.Errorf("download.sha1", msg.Args{"error": msg.Cause(ErrVerify)}, "%w：SHA-1 校验失败", ErrVerify)
	}
	if r.SHA256 != "" && !eq(m.s256, r.SHA256) {
		return msg.Errorf("download.sha256", msg.Args{"error": msg.Cause(ErrVerify)}, "%w：SHA-256 校验失败", ErrVerify)
	}
	if r.MD5 != "" && !eq(m.m5, r.MD5) {
		return msg.Errorf("download.md5", msg.Args{"error": msg.Cause(ErrVerify)}, "%w：MD5 校验失败", ErrVerify)
	}
	return nil
}

// verifyFile 检查已存在的目标文件是否可直接复用（缓存命中）。
func verifyFile(r Request) bool {
	st, err := os.Stat(r.Dest)
	if err != nil || st.IsDir() || st.Size() == 0 || st.Size() < r.MinSize {
		return false
	}
	if !r.hasHash() {
		return true
	}
	f, err := os.Open(r.Dest)
	if err != nil {
		return false
	}
	defer f.Close()
	hs := newHashes()
	if _, err := io.Copy(hs, f); err != nil {
		return false
	}
	return hs.check(r) == nil
}

// retryWait 第 n 轮开始前等多久（测试里改短）。
var retryWait = func(round int) time.Duration { return time.Duration(round*2) * time.Second }

// SetRetryWait 换掉「第 n 轮开始前等多久」，返回换回去的函数。只给测试用，程序里不要调：
// 别的包测「下载失败」时经 dltest.FastRetry 调它，不必真等 2 秒、4 秒。
func SetRetryWait(f func(round int) time.Duration) (restore func()) {
	old := retryWait
	retryWait = f
	return func() { retryWait = old }
}

// ShareDeadline 为后续候选地址预留时间。remaining 包含当前地址。
// 没有总时限或只剩一个候选时沿用原 context。
func ShareDeadline(ctx context.Context, remaining int) (context.Context, context.CancelFunc) {
	at, ok := ctx.Deadline()
	if !ok || remaining <= 1 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, time.Until(at)/time.Duration(remaining))
}

// Fetch 执行多源下载：URLs 依序尝试，整体最多 3 轮，轮间指数退避。
// 设了 Probe 的先测速重排；最近连不上的下载站排到最后（见 route.go）。有别的候选地址时，下载中持续过慢会换线路（见 slowswitch.go）。
func Fetch(ctx context.Context, r Request, prog Progress) error {
	release, err := atomicfile.LockPathContext(ctx, r.Dest)
	if err != nil {
		return err
	}
	defer release()
	if len(r.URLs) == 0 {
		return msg.Errorf("download.empty", nil, "没有可用下载源")
	}
	if verifyFile(r) {
		if r.OnSource != nil {
			r.OnSource("")
		}
		if prog != nil {
			if st, err := os.Stat(r.Dest); err == nil {
				prog(st.Size(), st.Size())
			}
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.Dest), 0o755); err != nil {
		return err
	}
	client := r.Client
	if client == nil {
		client = Client
	}
	urls := r.URLs
	if r.Probe && len(urls) > 1 {
		urls = rankByProbe(ctx, client, urls)
	}
	// 每个地址只留最后一次失败。全部试完再汇总，避免界面上只剩最后一个主机名。
	// 每一次失败另外都记进 tried：同一个源前一轮写盘被杀毒软件拦下、后一轮超时，AnyFailure 仍要认得出前一轮（Codex 复审发现）
	var fails []urlFail
	var tried []error
	failAt := map[string]int{}
	switches := 0
	for round := 0; round < 3; round++ {
		if round > 0 {
			select {
			case <-ctx.Done():
				return ctxFail(ctx, tried)
			case <-time.After(retryWait(round)):
			}
		}
		// 每一轮按当时的情况排：上一轮连不上的下载站排到最后
		queue := append([]string(nil), demoteDown(urls)...)
		// 这一轮已经失败过的地址不当换线路的目标：镜像给的文件校验不符、官方又慢时，不切回坏镜像、把官方下好的 .part 删掉（复审 5-3）
		failed := map[string]bool{}
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			var alts []string
			if switches < maxSwitches {
				alts = othersOf(urls, u, failed)
			}
			err := fetchOne(ctx, u, r, client, prog, alts)
			var sw *switchError
			if errors.As(err, &sw) {
				if ctx.Err() != nil {
					// 看门刚决定换线路，用户就取消了：按取消算，不把原下载站记慢、不往任务日志里写换线路（复审 5-5）
					return ctxFail(ctx, tried)
				}
				// 换线路不是失败：不记进失败汇总、不调 OnRetry。新线路马上接着下，原线路留在这一轮的最后，新线路也不行时再回来
				switches++
				markSlow(hostKey(sw.from)) // 后面的文件先不从它下（见 route.go 的 hostSlowFor）
				if r.OnSwitch != nil {
					r.OnSwitch(shortURL(sw.from), shortURL(sw.to), int64(sw.speed))
				}
				queue = append(append([]string{sw.to}, without(queue, sw.to)...), u)
				continue
			}
			var noSpace *diskguard.NoSpace
			if errors.Is(err, diskguard.ErrUnknown) || errors.As(err, &noSpace) {
				return err
			}
			if err == nil {
				if r.OnSource != nil {
					r.OnSource(u)
				}
				return nil
			}
			if ctx.Err() != nil {
				return ctxFail(ctx, tried)
			}
			if errors.Is(err, ErrPartGone) {
				return err
			}
			tried = append(tried, err)
			failed[u] = true
			if j, ok := failAt[u]; ok {
				fails[j].err = err
			} else {
				failAt[u] = len(fails)
				fails = append(fails, urlFail{url: u, err: err})
			}
			if r.OnRetry != nil && !(round == 2 && len(queue) == 0) {
				r.OnRetry(shortURL(u), err)
			}
		}
	}
	return newFetchFail(inCallerOrder(fails, r.URLs), tried)
}

// othersOf 除了 u 和 skip 里的以外的候选地址（看门的拿它们去比速度）。
func othersOf(urls []string, u string, skip map[string]bool) []string {
	out := make([]string, 0, len(urls))
	for _, x := range urls {
		if x != u && !skip[x] {
			out = append(out, x)
		}
	}
	return out
}

func without(urls []string, u string) []string {
	out := urls[:0:0]
	for _, x := range urls {
		if x != u {
			out = append(out, x)
		}
	}
	return out
}

// inCallerOrder 失败汇总按调用方给的先后排，不按测速、连不上重排以后实际试的先后：
// errors.Is 只认「最后一个地址」（ErrVerify 的老语义，导入整合包靠它分转待决还是整次失败），这个「最后」一直是调用方排在最后的那个。
func inCallerOrder(fails []urlFail, order []string) []urlFail {
	pos := make(map[string]int, len(order))
	for i, u := range order {
		if _, ok := pos[u]; !ok {
			pos[u] = i
		}
	}
	sort.SliceStable(fails, func(a, b int) bool { return pos[fails[a].url] < pos[fails[b].url] })
	return fails
}

// ctxFail 重试途中整体超时或被取消时返回的错误：说法和 errors.Is 都还是 ctx 的错误，
// 之前每一次的失败带在里面给 AnyFailure。前一次写盘被杀毒软件拦下、后面拖到了总超时，界面上仍要说是被拦下了（Codex 复审发现）。
func ctxFail(ctx context.Context, tried []error) error {
	if len(tried) == 0 {
		return ctx.Err()
	}
	return &fetchFailError{msg: ctx.Err().Error(), last: ctx.Err(), all: tried}
}

// urlFail 一个候选地址的最后一次失败。
type urlFail struct {
	url string
	err error
}

// fetchFailError 多源都没下成。Error 给界面一行摘要（每个源的主机名和原因，原因不截断）；
// Unwrap 仍是最后一个地址的原始错误，errors.Is 认得出哈希校验失败。每一次尝试的错误都留在 all 里，见 AnyFailure。
type fetchFailError struct {
	message *msg.Message
	msg     string
	last    error
	all     []error
}

func (e *fetchFailError) ErrorMessage() *msg.Message { return e.message }
func (e *fetchFailError) Error() string              { return e.msg }

func (e *fetchFailError) Unwrap() error { return e.last }

// AnyFailure 判断这次失败里有没有一个错误让 match 返回 true：先看 err 本身（含包装链），
// 是 Fetch 的多源汇总错误时，再逐个看每一次尝试的错误（不只是每个地址的最后一次）。
// errors.Is 只认最后一个地址：那是 ErrVerify 的老语义，导入整合包靠它分「转待决」还是「整次失败」，不能变。
// 要问「有没有哪个源是因为某种原因没下成的」（比如写盘时被杀毒软件拦下，后面的源只是 404）用这个。
func AnyFailure(err error, match func(error) bool) bool {
	if match(err) {
		return true
	}
	var ff *fetchFailError
	if errors.As(err, &ff) {
		for _, e := range ff.all {
			if match(e) {
				return true
			}
		}
	}
	return false
}

// httpStatusError 保留状态码供最终摘要归类；Error 的子串格式不变，重试回调等原有调用方不受影响。
type httpStatusError struct {
	status int
}

func (e *httpStatusError) Error() string { return fmt.Sprintf("HTTP %d", e.status) }

// HTTPStatus Fetch 没下成时，调用方排在最后的那个地址回的 HTTP 状态码（和 errors.Is 认的是同一个地址）；
// 不是因为状态码没下成的返回 0。FetchBytes 这一类取小文件的也认，看的是最后试的那个地址。比如 404 / 410 说明源站上已经没有这个文件了（AI 伙伴模组据此回退到别的版本）。
func HTTPStatus(err error) int {
	var se *httpStatusError
	if errors.As(err, &se) {
		return se.status
	}
	return 0
}

func httpStatusHint(status int) string {
	if m := httpStatusMessage(status); m != nil {
		return m.Text
	}
	return ""
}
func httpStatusMessage(status int) *msg.Message {
	switch status {
	case 567: // 腾讯 EdgeOne 拦机器人时回的状态码
		return msg.New("download.cdn", nil, "被源站 CDN 的机器人防护拦截")
	case 403: // 所有下载源共用这句话，单凭 403 断定不了是哪一种，只能把常见的几种都说到
		return msg.New("download.denied", nil, "源站拒绝访问：可能是机器人防护、链接失效或没有权限")
	case 520, 521, 522, 523, 524:
		return msg.New("download.timeout", nil, "源站故障或超时")
	case 404:
		return msg.New("download.missing", nil, "该源没有这个文件")
	default:
		return nil
	}
}

// newFetchFail 汇总多源失败。tried 是按顺序的每一次失败，给 AnyFailure 用；为空时用每个地址的最后一次。
func newFetchFail(fails []urlFail, tried []error) error {
	seen := make(map[string]struct{}, len(fails))
	parts := make([]string, 0, len(fails))
	var reasons []*msg.Message
	all := tried
	if len(all) == 0 {
		all = make([]error, 0, len(fails))
		for _, f := range fails {
			all = append(all, f.err)
		}
	}
	var last error
	for _, f := range fails {
		last = f.err
		safe := sanitizeNetErr(f.err)
		reason := flattenReason(safe)
		var detail any = reason
		if safe != nil && safe.Error() == reason {
			detail = msg.Cause(safe)
		}
		var statusErr *httpStatusError
		if errors.As(f.err, &statusErr) {
			if hintMsg := httpStatusMessage(statusErr.status); hintMsg != nil {
				hint := hintMsg.Text
				detail = msg.Sprintf("download.status", msg.Args{"status": detail, "hint": hintMsg}, "%s（%s）", reason, hint)
				reason += "（" + hint + "）"
			}
		}
		host, hostArg := displayHost(f.url)
		line := host + ": " + reason
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		parts = append(parts, line)
		reasons = append(reasons, msg.Sprintf("download.failure", msg.Args{"host": hostArg, "reason": detail}, "%s: %s", host, reason))
	}
	summary := strings.Join(parts, "；")
	failures := msg.List(reasons, func(first, rest any) *msg.Message {
		return msg.Sprintf("download.failures", msg.Args{"first": first, "rest": rest}, "%s；%s", first, rest)
	})
	message := msg.Sprintf("download.exhausted", msg.Args{"failures": failures}, "多次尝试后仍下载失败（%s）", summary)
	return &fetchFailError{
		msg: message.Text, message: message,
		last: last,
		all:  all,
	}
}

// netReasonError 去掉 *url.Error 外壳里的完整 URL（可能含账号、签名查询串），同时保留底层错误的 errors.Is / errors.As。
type netReasonError struct {
	message *msg.Message
	msg     string
	err     error
}

func (e *netReasonError) ErrorMessage() *msg.Message { return e.message }
func (e *netReasonError) Error() string              { return e.msg }
func (e *netReasonError) Unwrap() error              { return e.err }

func sanitizeNetErr(err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	inner := ue.Err
	for {
		var next *url.Error
		if !errors.As(inner, &next) || next.Err == nil {
			break
		}
		inner = next.Err
	}
	if inner == nil {
		return msg.Errorf("download.invalid", nil, "请求地址无效")
	}
	text := strings.Join(strings.Fields(inner.Error()), " ")
	if strings.HasPrefix(text, "failed to parse Location header") {
		// net/http 会把解析不了的跳转地址原样写进这句话，里面可能带账号和签名查询串
		m := msg.New("download.malformed", nil, "服务器给的跳转地址无效")
		return &netReasonError{msg: m.Text, err: inner, message: m}
	}
	m := msg.FromError(inner) // 停在重定向检查上时，原因是我们自己写的
	if m != nil && m.Text != text {
		m = nil
	}
	return &netReasonError{msg: text, err: inner, message: m}
}

// compactReason 一个源的失败原因，压成一行。
// 连不上、超时这类错误（*url.Error）只留底层原因：主机名已经写在前面，完整地址只会把句子拉长，
// 还可能带着签名用的查询串。其余的原样保留，不截断：本机写文件出错时报错是「操作 路径: 原因」，
// 原因在最后，截断正好把它截掉（磁盘满、文件被杀毒软件占用）。
// 整句太长时隧道卡片自己会截（tunnel 的 setLastErr），控制台里留的是全文。
func compactReason(err error) string {
	return flattenReason(sanitizeNetErr(err))
}

func flattenReason(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

func shortURL(raw string) string { host, _ := displayHost(raw); return host }
func displayHost(raw string) (string, any) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// 解析不了就不要把原文写进日志：原文里可能有查询串或账号。
		m := msg.New("download.redacted", nil, "下载地址")
		return m.Text, m
	}
	return u.Host, u.Host // Host 不含 userinfo
}

// parseContentRange 解析 HTTP 206 响应的 Content-Range（如 "bytes 1024-2047/4096" 或 "bytes 1024-2047/*"）。
func parseContentRange(hdr string) (start, total int64, ok bool) {
	hdr = strings.TrimSpace(hdr)
	if !strings.HasPrefix(strings.ToLower(hdr), "bytes ") {
		return 0, 0, false
	}
	rest := strings.TrimSpace(hdr[6:])
	rng, totStr, hasSlash := strings.Cut(rest, "/")
	if !hasSlash {
		return 0, 0, false
	}
	startStr, _, hasDash := strings.Cut(strings.TrimSpace(rng), "-")
	if !hasDash {
		return 0, 0, false
	}
	s, err := strconv.ParseInt(strings.TrimSpace(startStr), 10, 64)
	if err != nil || s < 0 {
		return 0, 0, false
	}
	totStr = strings.TrimSpace(totStr)
	if totStr == "*" {
		return s, -1, true
	}
	t, err := strconv.ParseInt(totStr, 10, 64)
	if err != nil || t <= s {
		return 0, 0, false
	}
	return s, t, true
}

// RemoveDownload 删掉 dest 和 Fetch 为它留下的续传残片（dest.part、dest.part.etag）。带校验值的下载失败、取消时 Fetch 会留着
// .part 等下次续传；每次换一个随机名字的临时文件用不上它，下载失败、取消或者用完以后要连残片一起删（不然一直留在 mods 这类文件夹里）。
func RemoveDownload(dest string) {
	for _, p := range []string{dest, dest + ".part", dest + ".part.etag"} {
		_ = os.Remove(p)
	}
}

func loadPartMeta(metaPath string) (savedURL, etag string) {
	b, err := os.ReadFile(metaPath)
	if err != nil {
		return "", ""
	}
	u, e, ok := strings.Cut(string(b), "\n")
	if !ok {
		return "", ""
	}
	return strings.TrimSpace(u), strings.TrimSpace(e)
}

func savePartMeta(metaPath, rawURL, etag string) {
	etag = strings.TrimSpace(etag)
	if etag == "" {
		_ = os.Remove(metaPath)
		return
	}
	_ = os.WriteFile(metaPath, []byte(rawURL+"\n"+etag), 0o644)
}

func verifyPartFile(part string, r Request) error {
	f, err := os.Open(part)
	if err != nil {
		return err
	}
	defer f.Close()
	hs := newHashes()
	if _, err := io.Copy(hs, f); err != nil {
		return err
	}
	return hs.check(r)
}

func fetchOne(ctx context.Context, rawURL string, r Request, client *http.Client, prog Progress, alts []string) error {
	// 只查余量，不占这个盘的独占名额：下载的速度由网络决定，占着名额的话同一个盘上的下载只能一个一个来
	// （整合包是 6 路一起下的），备份、地图暂存也得等它传完。查不到余量照旧下载，和加这道检查之前一样：
	// 有的盘就是查不了，不能因此连服务端都下不下来
	lease, err := diskguard.Acquire(ctx, filepath.Dir(r.Dest), diskguard.Options{Shared: true, AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()

	part := r.Dest + ".part"
	metaPath := r.Dest + ".part.etag"

	// 最多两趟：第一趟允许按已有 .part 续传；若 416 / Content-Range 不符 / 续传拼出坏校验值，则清掉 .part 从字节 0 完整重下一次。
	for attempt := 0; attempt < 2; attempt++ {
		var offset int64
		var useETag string
		if attempt == 0 {
			if st, serr := os.Stat(part); serr == nil && !st.IsDir() && st.Size() > 0 {
				if r.hasHash() {
					offset = st.Size()
				} else if su, et := loadPartMeta(metaPath); su == rawURL && et != "" {
					offset = st.Size()
					useETag = et
				}
			}
		}
		if offset == 0 {
			_ = os.Remove(part)
			_ = os.Remove(metaPath)
		}

		cctx, cancel := context.WithCancel(ctx)
		// 90 秒无新字节则中断本次尝试，换下一个源
		watchdog := time.AfterFunc(90*time.Second, cancel)
		// 有别的候选地址时另有速度看门（B5-40）：持续过慢、别的线路明显更快就取消这次、换过去
		guard := newSpeedGuard(client, r.hasHash(), alts, cancel)
		if guard != nil {
			go guard.run(cctx)
		}
		// stop 这次尝试结束时调一次：停掉两个看门的。速度看门决定了换线路时返回换线路的错误
		stop := func() *switchError {
			watchdog.Stop()
			cancel()
			if to, sp, ok := guard.finish(); ok {
				return &switchError{from: rawURL, to: to, speed: sp}
			}
			return nil
		}
		req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
		if err != nil {
			stop()
			return sanitizeNetErr(err)
		}
		req.Header.Set("User-Agent", UA)
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			if useETag != "" {
				req.Header.Set("If-Range", useETag)
			}
		}
		resp, err := client.Do(req)
		if err != nil {
			if sw := stop(); sw != nil {
				return sw
			}
			noteConnectFailure(ctx, err)
			return sanitizeNetErr(err)
		}
		noteReachable(rawURL, resp)

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 && attempt == 0 {
			resp.Body.Close()
			stop()
			_ = os.Remove(part)
			_ = os.Remove(metaPath)
			continue
		}

		resumed := false
		var fullTotal int64 = -1
		var needBytes int64
		switch resp.StatusCode {
		case http.StatusOK:
			offset = 0
			fullTotal = resp.ContentLength
			needBytes = max(resp.ContentLength, 0)
			if !r.hasHash() {
				savePartMeta(metaPath, rawURL, resp.Header.Get("ETag"))
			}
		case http.StatusPartialContent:
			if offset == 0 {
				resp.Body.Close()
				stop()
				return &httpStatusError{status: resp.StatusCode}
			}
			crStart, crTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
			if !ok || crStart != offset {
				resp.Body.Close()
				stop()
				_ = os.Remove(part)
				_ = os.Remove(metaPath)
				if attempt == 0 {
					continue
				}
				return msg.Errorf("download.range", nil, "断点续传返回的字节范围与本地文件不一致")
			}
			resumed = true
			fullTotal = crTotal
			if fullTotal <= 0 && resp.ContentLength >= 0 {
				fullTotal = offset + resp.ContentLength
			}
			needBytes = max(resp.ContentLength, 0)
		default:
			code := resp.StatusCode
			resp.Body.Close()
			stop()
			return &httpStatusError{status: code}
		}
		guard.setRange(offset, fullTotal)

		if err := lease.Check(needBytes); err != nil {
			resp.Body.Close()
			stop()
			return err
		}

		flags := os.O_CREATE | os.O_RDWR
		if !resumed {
			flags |= os.O_TRUNC
		}
		f, err := os.OpenFile(part, flags, 0o644)
		if err != nil {
			resp.Body.Close()
			stop()
			return err
		}
		if resumed {
			if _, err := f.Seek(offset, io.SeekStart); err != nil {
				f.Close()
				resp.Body.Close()
				stop()
				return err
			}
		}
		w := lease.Writer(f)
		var written int64
		buf := make([]byte, 256*1024)
		var werr error
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				watchdog.Reset(90 * time.Second)
				guard.add(n)
				if _, werr = w.Write(buf[:n]); werr != nil {
					break
				}
				written += int64(n)
				if prog != nil {
					prog(offset+written, fullTotal)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				werr = rerr
				break
			}
		}
		cerr := f.Close()
		resp.Body.Close()
		sw := stop()
		if werr == nil {
			werr = cerr
		}
		if werr != nil {
			// 无校验值且无 ETag 时不能续传，直接清掉残片；有校验值或有 ETag 时保留 .part 供下次续传
			// （换线路时也一样：有校验值的在新线路上接着续，没有的 .part.etag 只认原来的地址，新线路从头下）
			if !r.hasHash() && resp.Header.Get("ETag") == "" && useETag == "" {
				_ = os.Remove(part)
				_ = os.Remove(metaPath)
			}
			if sw != nil {
				return sw
			}
			return werr
		}

		finalSize := offset + written
		if fullTotal > 0 && finalSize != fullTotal {
			if resumed && attempt == 0 {
				_ = os.Remove(part)
				_ = os.Remove(metaPath)
				continue
			}
			if !r.hasHash() && resp.Header.Get("ETag") == "" && useETag == "" {
				_ = os.Remove(part)
				_ = os.Remove(metaPath)
			}
			return msg.Errorf("download.incomplete", msg.Args{"received": finalSize, "expected": fullTotal}, "下载不完整 (%d/%d 字节)", finalSize, fullTotal)
		}
		if finalSize < r.MinSize {
			_ = os.Remove(part)
			_ = os.Remove(metaPath)
			if resumed && attempt == 0 {
				continue
			}
			return msg.Errorf("download.small", msg.Args{"bytes": finalSize}, "文件过小 (%d 字节)，疑似为错误页面", finalSize)
		}
		if r.hasHash() {
			if verr := verifyPartFile(part, r); verr != nil {
				if err := missingPart(part, verr); errors.Is(err, ErrPartGone) {
					_ = os.Remove(metaPath)
					return err
				}
				_ = os.Remove(part)
				_ = os.Remove(metaPath)
				if resumed && attempt == 0 {
					// 换源续传拼出了坏文件：删除残片后从头完整重下一次，再决定是否报 ErrVerify
					continue
				}
				return verr
			}
		}
		_ = os.Remove(metaPath)
		return missingPart(part, atomicfile.ReplaceContext(ctx, part, r.Dest))
	}
	return msg.Errorf("download.unfinished", nil, "下载未完成")
}

// FetchJSON 依次尝试多个 URL 获取并解析 JSON。回了 200、内容却解析不了的（镜像的个别节点会给截断的文件，也可能回一页网页）
// 当这个地址没取到，接着试下一个（同 FetchBytesChecked）。全都不成时 out 保持原样。
func FetchJSON(ctx context.Context, urls []string, out any) error {
	return fetchJSON(ctx, Client, urls, out)
}

// FetchJSONHTTPS 同 FetchJSON，但跳转只跟 https 的（HTTPSRedirect）：给「拿回来的内容决定接下来下载、运行什么」的接口用，
// 比如 OpenFrp 查 frpc 版本和下载源的那一步。别的设置和 Client 一样（每次按当时的 Client 抄一份，只换跳转的规矩）。
func FetchJSONHTTPS(ctx context.Context, urls []string, out any) error {
	return fetchJSON(ctx, httpsClient(), urls, out)
}

func fetchJSON(ctx context.Context, client *http.Client, urls []string, out any) error {
	dst := reflect.ValueOf(out)
	if dst.Kind() != reflect.Pointer || dst.IsNil() {
		return &json.InvalidUnmarshalError{Type: reflect.TypeOf(out)}
	}
	_, err := fetchBytes(ctx, client, urls, func(b []byte) error {
		// 每个地址都解进一个新的值：类型对不上时 Unmarshal 会先填进去一部分，直接解进 out 的话，下一个地址的结果就和它混在一起
		got := reflect.New(dst.Type().Elem())
		if err := json.Unmarshal(b, got.Interface()); err != nil {
			return msg.Errorf("download.parse", msg.Args{"error": msg.Cause(err)}, "内容解析不了：%w", err)
		}
		dst.Elem().Set(got.Elem())
		return nil
	})
	return err
}

// httpsClient 照当时的 Client 抄一份，跳转换成只跟 https 的。
func httpsClient() *http.Client {
	c := *Client
	c.CheckRedirect = HTTPSRedirect
	return &c
}

// FetchBytesHTTPS 同 FetchBytes，但跳转只跟 https 的（HTTPSRedirect 且拦截带 userinfo 的重定向）。
func FetchBytesHTTPS(ctx context.Context, urls []string) ([]byte, error) {
	return fetchBytes(ctx, httpsClient(), urls, nil)
}

// FetchBytes 依次尝试多个 URL 获取小体积响应（上限 64MB，单次 30 秒超时）。
func FetchBytes(ctx context.Context, urls []string) ([]byte, error) {
	return fetchBytes(ctx, Client, urls, nil)
}

// FetchBytesChecked 同 FetchBytes，但取回来的内容先给 check 看，通不过就当这个地址没取到，接着试下一个。
// 给「回了 200、内容却可能不完整」的地方用：镜像把请求转给各处的节点，个别节点会给截断的文件，不带长度，传输上看不出来。
func FetchBytesChecked(ctx context.Context, urls []string, check func([]byte) error) ([]byte, error) {
	return fetchBytes(ctx, Client, urls, check)
}

func fetchBytes(ctx context.Context, client *http.Client, urls []string, check func([]byte) error) ([]byte, error) {
	var lastErr error
	for round := 0; round < 2; round++ {
		// 最近连不上的下载站排到最后（见 route.go），连不上的这一次也记下来
		for _, u := range demoteDown(urls) {
			b, err := fetchBytesOne(ctx, client, u)
			if err == nil && check != nil {
				err = check(b)
			}
			if err == nil {
				return b, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// 来源前缀也带消息，内层的原因（解析失败等）才能按语言显示。
			host, hostArg := displayHost(u)
			m := msg.Sprintf("download.failure", msg.Args{"host": hostArg, "reason": msg.Cause(err)}, "%s: %s", host, err)
			lastErr = msg.Wrapf(m, "%s: %w", host, err)
		}
	}
	return nil, lastErr
}

func fetchBytesOne(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, sanitizeNetErr(err)
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Accept", "application/json, text/html;q=0.9, */*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		noteConnectFailure(ctx, err)
		return nil, sanitizeNetErr(err)
	}
	defer resp.Body.Close()
	noteReachable(url, resp)
	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{status: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}
