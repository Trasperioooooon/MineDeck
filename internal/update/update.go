// Package update 自动更新：检查 GitHub Releases，下载新版 exe 并通过
// update.bat 在退出后原子替换（国内经 gh 加速镜像兜底）。
package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
)

type Release struct {
	Tag          string   `json:"tag"`
	Notes        string   `json:"notes"`
	AssetURL     string   `json:"-"`
	DownloadURLs []string `json:"-"` // 按优先级排列的候选下载地址（官网 dl.minedeck.cn 优先，再 GitHub 镜像/直连）
	Size         int64    `json:"sizeBytes"`
	Prerelease   bool     `json:"prerelease"` // 查到的是测试版（预发布）：标签带「-」后缀，或 GitHub 上标成了预发布
	Channel      string   `json:"-"`          // 按哪个渠道查到的（app.UpdateStable / app.UpdateLatest）
	SHA256       string   `json:"-"`          // 校验通过的 exe SHA-256
	SHA256Source string   `json:"-"`          // "github" | "site"
	Source       string   `json:"source,omitempty"`
	checksumURL  string
	checksumErr  error
}

// apiBase GitHub API 的地址。只有测试把它换成 httptest 起的假接口，程序里不改。
var apiBase = "https://api.github.com"

// minUpdateExeSize 完整性下限（防错误页被当 exe 保存）；测试可调小。
var minUpdateExeSize int64 = 4 << 20

// currentVersion 正在用的版本。只有测试换它（app.Version 是常量，测不了「用着测试版」和「用着正式版」两种情形）。
var currentVersion = app.Version

// ghRelease GitHub Releases 接口里用得到的字段。
type ghRelease struct {
	TagName    string `json:"tag_name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// StartupNotice 启动时后台检查发现的新版本，存在内存里供界面安静提示。
type StartupNotice struct {
	Tag        string `json:"tag"`
	Notes      string `json:"notes,omitempty"`
	SizeBytes  int64  `json:"sizeBytes,omitempty"`
	Prerelease bool   `json:"prerelease,omitempty"`
	Channel    string `json:"channel"`
}

var (
	startupMu     sync.Mutex
	startupNotice *StartupNotice
)

// StartupUpdate 返回启动时后台检查记住的新版本通知；没有、已清除，或者不是当前渠道查到的，返回 nil。
// 换渠道时会清掉通知，但检查可能在换渠道以前就发出、换完才回来，又把原渠道的结果记进来。
func StartupUpdate() *StartupNotice {
	ch := app.UpdateChannelFor(app.GetConfig().UpdateChannel, currentVersion)
	startupMu.Lock()
	defer startupMu.Unlock()
	if startupNotice == nil || startupNotice.Channel != ch {
		return nil
	}
	cp := *startupNotice
	return &cp
}

// ClearStartupUpdate 清掉内存里的启动更新通知（切换渠道、手动检查无更新或开始更新时调用）。
func ClearStartupUpdate() {
	startupMu.Lock()
	startupNotice = nil
	startupMu.Unlock()
}

// SetStartupUpdate 记下发现的新版本通知（启动检查或手动检查查到新版本时调用）。
func SetStartupUpdate(rel *Release) {
	if rel == nil || rel.Tag == "" {
		return
	}
	startupMu.Lock()
	startupNotice = &StartupNotice{
		Tag:        rel.Tag,
		Notes:      rel.Notes,
		SizeBytes:  rel.Size,
		Prerelease: rel.Prerelease,
		Channel:    rel.Channel,
	}
	startupMu.Unlock()
}

// ChannelLabel 返回更新渠道的中文名称，用于启动检查日志等。
func ChannelLabel(ch string) string {
	if ch == app.UpdateLatest {
		return "测试版渠道"
	}
	return "稳定版渠道"
}

func versionLabel(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return v
	}
	return "v" + v
}

// Check 按设置里的更新渠道查询；repo 形如 "user/MineDeck"。
// 渠道没选过时按正在用的版本定（见 app.UpdateChannelFor）。「检查更新」「立即更新」都走这里。
func Check(ctx context.Context, repo string) (*Release, bool, error) {
	rel, has, err := check(ctx, repo, app.UpdateChannelFor(app.GetConfig().UpdateChannel, currentVersion), currentVersion)
	if err == nil && !has {
		ClearStartupUpdate()
	}
	return rel, has, err
}

// RunStartupCheck 启动时按当前配置渠道检查一次更新：记录渠道与结果日志，
// 查到有新版本时存进内存，供设置入口和「更新与关于」页不打扰提示。
func RunStartupCheck(ctx context.Context, repo string, logf func(string, ...any)) {
	ch := app.UpdateChannelFor(app.GetConfig().UpdateChannel, currentVersion)
	label := ChannelLabel(ch)
	rel, has, err := check(context.WithValue(ctx, noticeKey{}, true), repo, ch, currentVersion)
	if err != nil {
		if logf != nil {
			logf("%s：后台检查更新失败：%v", label, err)
		}
		return
	}
	cur := versionLabel(currentVersion)
	if has {
		startupMu.Lock()
		startupNotice = &StartupNotice{
			Tag:        rel.Tag,
			Notes:      rel.Notes,
			SizeBytes:  rel.Size,
			Prerelease: rel.Prerelease,
			Channel:    ch,
		}
		startupMu.Unlock()
		if logf != nil {
			logf("%s：有新版本 %s（当前 %s），可在设置中更新", label, rel.Tag, cur)
		}
		return
	}
	ClearStartupUpdate()
	if logf != nil {
		if rel.Tag == "" {
			logf("%s：已是最新 %s（当前没有找到正式发布版本）", label, cur)
		} else {
			logf("%s：已是最新 %s", label, cur)
		}
	}
}

func isStableRelease(r ghRelease) bool {
	return !r.Draft && !r.Prerelease && versionTag.MatchString(strings.TrimSpace(r.TagName)) && !isPre(r.TagName)
}

func wrapUpdateFallbackHint(err error, fallbackHint string) error {
	if err == nil || errhint.FromError(err) != "" {
		return err
	}
	return errhint.Wrap(err, fallbackHint)
}

func fetchReleasesPage(ctx context.Context, repo string) ([]ghRelease, error) {
	var list []ghRelease
	api := apiBase + "/repos/" + repo + "/releases?per_page=30"
	if err := dl.FetchJSON(ctx, []string{api}, &list); err != nil {
		return nil, wrapUpdateFallbackHint(fmt.Errorf("检查更新失败（连不上 GitHub）：%w", err), "请检查网络后重试，或直接去发布页查看")
	}
	return list, nil
}

// check 按 channel 查 repo 的新版本，返回查到的那个版本和它是不是比 current 新（严格更新；任何渠道都不会「更新」到更旧的版本）。
//   - 稳定版：优先查 releases/latest；如果返回的是预发布或带预发布后缀的标签（如测试版被手动标成 Latest），
//     改为在第一页发布列表里取最新的正式版，找不到就当没有更新。
//   - 最新版：取第一页发布列表，跳过草稿和标签不是版本号的，在正式版和预发布版里按版本号取最大的，不靠接口返回的顺序。
//
// 取到以后附件和校验和的处理两条渠道一样：exe 要有官方 SHA256SUMS（直连 GitHub 取）才装，预发布版不放宽（见 Apply）。
func check(ctx context.Context, repo, channel, current string) (*Release, bool, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" || !strings.Contains(repo, "/") {
		return nil, false, fmt.Errorf("未配置更新仓库（在全局设置填写，如 yourname/MineDeck）")
	}
	if channel != app.UpdateLatest {
		channel = app.UpdateStable
	}
	// 用户改过自定义更新仓库时只走 GitHub，不拿官网的官方发布混用。
	if strings.EqualFold(repo, app.DefaultUpdateRepo) {
		switch app.UpdateSourceOf() {
		case app.UpdateSourceSite:
			return checkSite(ctx, repo, channel, current, nil)
		case app.UpdateSourceAuto:
			return checkAutoBoth(ctx, repo, channel, current)
		}
	}
	return checkGitHub(ctx, repo, channel, current)
}

// checkAutoBoth 自动模式（B5-24）：并发询问官网与 GitHub，取版本号较新的那个；
// 哪边连不上就用另一边。官网已返回后对 GitHub 最多再等 siteChecksumTimeout，避免国内直连 GitHub 长时间卡死；
// 若官网校验和与 GitHub 官方 SHA256SUMS 冲突则立即安全拒绝。
func checkAutoBoth(ctx context.Context, repo, channel, current string) (*Release, bool, error) {
	type res struct {
		rel *Release
		has bool
		err error
	}
	siteCh := make(chan res, 1)
	ghCh := make(chan res, 1)

	ghCtx, cancelGH := context.WithCancel(ctx)
	defer cancelGH()

	// 通知检查分别计量官网清单和 GitHub 校验文件，避免把后者的等待归到官网。
	// 下载前的完整检查沿用原来的时间预算。
	siteCtx := ctx
	var indexReady chan struct{}
	if ctx.Value(noticeKey{}) == true {
		var cancelSite context.CancelFunc
		siteCtx, cancelSite = context.WithCancel(ctx)
		defer cancelSite()
		indexReady = make(chan struct{})
	}
	go func() {
		r, h, e := checkSite(siteCtx, repo, channel, current, indexReady)
		siteCh <- res{r, h, e}
	}()
	go func() {
		r, h, e := checkGitHub(ghCtx, repo, channel, current)
		ghCh <- res{r, h, e}
	}()

	var siteRes, ghRes res
	var gotSite, gotGH bool

	select {
	case siteRes = <-siteCh:
		gotSite = true
		if errors.Is(siteRes.err, errChecksumMismatch) {
			return nil, false, siteRes.err
		}
		if siteRes.err == nil {
			// 官网已拿到结果：给 GitHub 有限时间窗口，超时或不可达就直接用官网结果
			wait := apiRoute.wait(ctx, apiBase)
			timer := time.NewTimer(wait)
			select {
			case ghRes = <-ghCh:
				gotGH = true
			case <-timer.C:
				apiRoute.timeout(ctx, apiBase, wait)
				cancelGH()
			case <-ctx.Done():
				cancelGH()
			}
			timer.Stop()
		} else {
			ghRes = <-ghCh
			gotGH = true
		}
	case ghRes = <-ghCh:
		gotGH = true
		if ghRes.err == nil {
			wait := siteRoute.wait(ctx, siteBase)
			timer := time.NewTimer(wait)
			select {
			case siteRes = <-siteCh:
				gotSite = true
			case <-indexReady:
				// 官网已响应，校验文件有自己的独立时限。
				select {
				case siteRes = <-siteCh:
					gotSite = true
				case <-ctx.Done():
				}
			case <-timer.C:
				siteRoute.timeout(ctx, siteBase, wait)
			case <-ctx.Done():
			}
			timer.Stop()
		} else {
			siteRes = <-siteCh
			gotSite = true
		}
	}

	if gotSite && errors.Is(siteRes.err, errChecksumMismatch) {
		return nil, false, siteRes.err
	}
	siteOK := gotSite && siteRes.err == nil && siteRes.rel != nil
	ghOK := gotGH && ghRes.err == nil && ghRes.rel != nil
	if gotSite {
		siteRoute.result(ctx, siteBase, siteRes.err)
	}
	if gotGH {
		apiRoute.result(ctx, apiBase, ghRes.err)
	}
	switch {
	case siteOK && ghOK:
		if ghRes.rel.Tag != "" && (siteRes.rel.Tag == "" || compare(ghRes.rel.Tag, siteRes.rel.Tag) > 0) {
			return ghRes.rel, ghRes.has, nil
		}
		// 版本相同时优先官网结果，使 dl.minedeck.cn 排在下载首位
		return siteRes.rel, siteRes.has, nil
	case siteOK:
		return siteRes.rel, siteRes.has, nil
	case ghOK:
		return ghRes.rel, ghRes.has, nil
	case gotSite && siteRes.err != nil:
		return nil, false, siteRes.err
	case gotGH && ghRes.err != nil:
		return nil, false, ghRes.err
	default:
		return nil, false, ctx.Err()
	}
}

func checkGitHub(ctx context.Context, repo, channel, current string) (*Release, bool, error) {
	var rel ghRelease
	if channel == app.UpdateLatest {
		list, err := fetchReleasesPage(ctx, repo)
		if err != nil {
			return nil, false, err
		}
		found := false
		for _, r := range list {
			if r.Draft || !versionTag.MatchString(strings.TrimSpace(r.TagName)) {
				continue // 草稿没发出来；标签不是版本号的（别的东西的发布）不比
			}
			if !found || compare(r.TagName, rel.TagName) > 0 {
				rel, found = r, true
			}
		}
		if !found {
			return nil, false, fmt.Errorf("这个仓库还没有任何发布版本")
		}
	} else {
		channel = app.UpdateStable
		api := apiBase + "/repos/" + repo + "/releases/latest"
		if err := dl.FetchJSON(ctx, []string{api}, &rel); err != nil {
			return nil, false, wrapUpdateFallbackHint(fmt.Errorf("检查更新失败（连不上 GitHub）：%w", err), "请检查网络后重试，或直接去发布页查看")
		}
		if rel.TagName == "" {
			return nil, false, fmt.Errorf("这个仓库还没有任何发布版本")
		}
		if !isStableRelease(rel) {
			// A80：GitHub 上允许把带 -beta 的发布标成 Latest；稳定渠道只收正式版，退回第一页发布列表重选
			list, err := fetchReleasesPage(ctx, repo)
			if err != nil {
				return nil, false, err
			}
			rel = ghRelease{}
			found := false
			for _, r := range list {
				if !isStableRelease(r) {
					continue
				}
				if !found || compare(r.TagName, rel.TagName) > 0 {
					rel, found = r, true
				}
			}
			if !found {
				return &Release{Channel: app.UpdateStable, Source: "github"}, false, nil
			}
		}
	}
	wantAsset := platformAssetName()
	r := &Release{Tag: rel.TagName, Notes: rel.Body, Prerelease: rel.Prerelease || isPre(rel.TagName), Channel: channel, Source: "github"}
	for _, a := range rel.Assets {
		low := strings.ToLower(a.Name)
		if runtime.GOOS == "linux" {
			if wantAsset != "" && strings.EqualFold(a.Name, wantAsset) {
				r.AssetURL, r.Size = a.URL, a.Size
			}
		} else if strings.HasSuffix(low, ".exe") {
			r.AssetURL, r.Size = a.URL, a.Size
		}
		if low == "sha256sums" || strings.HasSuffix(low, ".sha256") {
			r.checksumURL = a.URL
		}
	}
	if r.AssetURL != "" {
		if app.UpdateSourceOf() == app.UpdateSourceGitHub {
			r.DownloadURLs = []string{r.AssetURL}
		} else {
			r.DownloadURLs = updateMirrors(r.AssetURL)
		}
	}
	// GitHub 通知只用发布元数据，没有官网校验值要比对。下载前的 Check 会单独取附件。
	if ctx.Value(noticeKey{}) != true && r.AssetURL != "" && r.checksumURL != "" && wantAsset != "" {
		r.SHA256 = fetchChecksum(ctx, r.checksumURL, wantAsset)
		if r.SHA256 != "" {
			r.SHA256Source = "github"
		}
	}
	return r, newer(rel.TagName, current), nil
}

// fetchChecksum 直连（绝不经镜像）拉取官方 checksums 资产并取出 filename 的 SHA-256。
// 校验和必须来自可信源：若走第三方镜像，镜像可同时伪造发布包与其校验和，防护形同虚设。
func fetchChecksum(ctx context.Context, url, filename string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	resp, err := dl.Client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return parseChecksumLine(string(body), filename)
}

func parseChecksumLine(body, filename string) string {
	body = strings.TrimPrefix(body, "\xef\xbb\xbf")
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line) // 兼容 "<hash>  file" 与 "<hash> *file"
		if len(fields) >= 2 && strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*") == filename {
			return strings.TrimSpace(fields[0])
		}
	}
	return ""
}

// versionTag 「最新版」渠道认作版本的标签：v 可有可无，三段数字，可带「-预发布后缀」和「+构建信息」。
// 同一个仓库里别的东西的发布（标签不是这个样子的）不参加比较。
var versionTag = regexp.MustCompile(`^[vV]?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// Newer 报告版本 a 是否比 b 新（规则见 compare）。
func Newer(a, b string) bool { return compare(a, b) > 0 }

// IsPre 报告版本号是否带预发布后缀（如 "3.2.0-beta.1"），即测试版。
func IsPre(v string) bool { return isPre(v) }

// newer 比较 "v1.2.3" 风格版本号：tag 比 current 新才为 true。
func newer(tag, current string) bool { return compare(tag, current) > 0 }

// isPre 报告版本号是否带预发布后缀（如 "2.9.0-beta.1"）。
func isPre(v string) bool { return parseVer(v).pre != nil }

// ver 拆开的版本号：三段数字，加上预发布后缀按「.」拆成的段（nil = 正式版）。
type ver struct {
	nums [3]string // 去掉前导零的数字串（空串当 0）；按字符串长度再按字典序比，数字再大也不会溢出
	pre  []string
}

// parseVer 拆版本号：去掉首尾空白和开头的 v，丢掉「+构建信息」（按语义化版本不参与比较），按第一个「-」分出预发布后缀。
// 数字段里不是数字的部分当 0（老行为：不认识的写法不报错，只是不会比谁新）。预发布后缀严格按 SemVer 原样拆分、区分大小写。
func parseVer(v string) ver {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	v, _, _ = strings.Cut(v, "+")
	core, pre, hasPre := strings.Cut(v, "-")
	var out ver
	for i, p := range strings.SplitN(core, ".", 3) {
		out.nums[i] = digits(p)
	}
	if hasPre {
		out.pre = strings.Split(pre, ".")
	}
	return out
}

// digits 取一段开头的数字并去掉前导零；没有数字时为空串（当 0）。
func digits(s string) string {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	return strings.TrimLeft(s[:end], "0")
}

// isNum 一段预发布后缀是不是纯数字。
func isNum(s string) bool {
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

// cmpNum 比两个去掉前导零的数字串：位数多的大，位数一样按字典序。
func cmpNum(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// compare 按语义化版本的规矩比 a 和 b：a 新返回 1，一样返回 0，a 旧返回 -1。
//   - 先比三段数字（2.10.0 比 2.9.0 新）。
//   - 数字相同时正式版比预发布版新（3.2.0 比 3.2.0-beta.3 新）：装着测试版的人收得到同号的正式版。
//   - 都是预发布时逐段比后缀：纯数字的段按数字比（beta.2 < beta.3 < beta.10），别的按字符串比（alpha < beta < rc），
//     纯数字的段比非数字的段旧；前面都一样时段数少的更旧（beta < beta.1）。
func compare(a, b string) int {
	va, vb := parseVer(a), parseVer(b)
	for i := 0; i < 3; i++ {
		if c := cmpNum(va.nums[i], vb.nums[i]); c != 0 {
			return c
		}
	}
	switch {
	case va.pre == nil && vb.pre == nil:
		return 0
	case va.pre == nil:
		return 1
	case vb.pre == nil:
		return -1
	}
	for i := 0; i < len(va.pre) && i < len(vb.pre); i++ {
		x, y := va.pre[i], vb.pre[i]
		nx, ny := isNum(x), isNum(y)
		var c int
		switch {
		case nx && ny:
			c = cmpNum(strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0"))
		case nx:
			c = -1
		case ny:
			c = 1
		default:
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	switch {
	case len(va.pre) < len(vb.pre):
		return -1
	case len(va.pre) > len(vb.pre):
		return 1
	}
	return 0
}

// errNoSelfUpdate 换程序的那一步（run_windows.go / run_linux.go）仅支持 Windows 与 Linux；Mac 版先拦下。
var errNoSelfUpdate = errors.New("Mac 版还不能在程序里自动更新，请到发布页下载新版本")

func platformAssetName() string {
	return platformAssetNameFor(runtime.GOOS, runtime.GOARCH)
}

func platformAssetNameFor(goos, goarch string) string {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "minedeck-linux-amd64.tar.gz"
		case "arm64":
			return "minedeck-linux-arm64.tar.gz"
		default:
			return ""
		}
	default:
		return "MineDeck.exe"
	}
}

func ensureSelfUpdateSupported() error {
	return ensureSelfUpdateSupportedFor(runtime.GOOS, runtime.GOARCH)
}

func ensureSelfUpdateSupportedFor(goos, goarch string) error {
	switch goos {
	case "windows":
		return nil
	case "linux":
		if platformAssetNameFor(goos, goarch) == "" {
			return fmt.Errorf("当前 Linux 架构（%s）暂不支持程序内自动更新，请到发布页手动下载", goarch)
		}
		return nil
	default:
		return errNoSelfUpdate
	}
}

// validateReleaseForDownload 下载或安装前统一校验 Release 具备可下载源和可信校验和。
func validateReleaseForDownload(r *Release) error {
	if r == nil {
		return fmt.Errorf("未查到可用更新")
	}
	if len(downloadURLsOf(r)) == 0 {
		if runtime.GOOS == "linux" {
			if name := platformAssetName(); name != "" {
				return fmt.Errorf("这个版本没有附带 %s 安装包", name)
			}
			return fmt.Errorf("这个版本没有附带适用于当前 Linux 架构的安装包")
		}
		return fmt.Errorf("这个版本没有附带 exe 文件")
	}
	if r.checksumErr != nil {
		return r.checksumErr
	}
	if r.SHA256 == "" {
		// 无官方校验和则拒绝：避免经第三方镜像下载并执行未经校验的包（供应链/MITM RCE）
		return fmt.Errorf("拿不到这个版本的 SHA256SUMS（文件没有，或下不下来）。没有这份校验，已取消更新。")
	}
	return nil
}

// downloadURLsOf 返回按优先级排列的新版 exe 下载候选地址。
func downloadURLsOf(r *Release) []string {
	if r == nil {
		return nil
	}
	if len(r.DownloadURLs) > 0 {
		return r.DownloadURLs
	}
	if r.AssetURL == "" {
		return nil
	}
	if app.UpdateSourceOf() == app.UpdateSourceGitHub {
		return []string{r.AssetURL}
	}
	return updateMirrors(r.AssetURL)
}

// updateMirrors 软件更新的 GitHub 加速候选：gh-proxy.com，最后直连。ghfast.top 不再用：12-05 两份大陆实测里
// 一份很慢（301 字节等了 8 秒）、一份超时。下载 frpc、取 AI 价格数据另有自己的候选（dl.SiteMirrors），同样不用它。
func updateMirrors(u string) []string {
	return []string{"https://gh-proxy.com/" + u, u}
}

// releaseRequest 让一步更新和先下载后安装共用同一组日志、校验值和线路选项。
func releaseRequest(r *Release, dest string) dl.Request {
	return dl.Request{
		URLs: downloadURLsOf(r), Dest: dest, MinSize: minUpdateExeSize, SHA256: r.SHA256,
		Probe: app.ProbeUpdate(), OnSwitch: switchLog(r.Tag),
		OnSource: func(raw string) { logUpdateSource(r, raw) },
	}
}

func logUpdateSource(r *Release, raw string) {
	from := "本地缓存"
	if raw != "" {
		from = updateLogURL(raw)
	}
	sum := "未知"
	switch r.SHA256Source {
	case "site":
		sum = "官网版本清单"
	case "github":
		sum = "GitHub 发布附件"
	}
	log.Printf("软件更新：安装包来源 %s，SHA-256 来源 %s", from, sum)
}

// 记录实际完成下载的候选地址，不记录重定向后的临时链接或查询参数。
// 加速站路径中可能嵌套另一条 URL，带账号或参数时只记外层站点。
func updateLogURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "未知"
	}
	origin := u.Scheme + "://" + u.Host
	if strings.ContainsAny(u.Path, "@?#\r\n") {
		return origin
	}
	return origin + u.EscapedPath()
}

// Apply 下载新版并完成换血准备；调用方随后应触发程序退出。
func Apply(ctx context.Context, r *Release) error {
	if err := ensureSelfUpdateSupported(); err != nil {
		return err
	}
	if err := validateReleaseForDownload(r); err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		archivePath := filepath.Join(linuxUpdateDir(), platformAssetName())
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if err := dl.Fetch(cctx, releaseRequest(r, archivePath), nil); err != nil {
			return wrapUpdateFallbackHint(fmt.Errorf("下载新版本失败: %w", err), "请检查网络后重试，或去发布页手动下载")
		}
		if err := applyLinuxArchive(archivePath); err != nil {
			dl.RemoveDownload(archivePath)
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	newExe := filepath.Join(app.Base, "MineDeck.new.exe")
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	// 经官方源/镜像下载并以 SHA-256 强校验：任何伪造或损坏的 exe 都会校验失败、绝不落地执行
	if err := dl.Fetch(cctx, releaseRequest(r, newExe), nil); err != nil {
		return wrapUpdateFallbackHint(fmt.Errorf("下载新版本失败: %w", err), "请检查网络后重试，或去发布页手动下载")
	}
	// 换 exe 的脚本等本进程退出以后才动手，怎么写的、为什么这么写见 run_windows.go 的 swapScript
	return startSwap(app.Base, exe, newExe, os.Getpid())
}

// switchLog 给下载新版本的 dl.Request.OnSwitch 用（B5-40）：软件更新的进度在「设置 → 关于」里，那里没有地方说
// 换了线路，不新加界面，只写程序日志。
func switchLog(tag string) func(from, to string, bytesPerSec int64) {
	name := strings.TrimSpace("MineDeck " + tag)
	return func(from, to string, bytesPerSec int64) {
		log.Printf("软件更新：%s", dl.SwitchLine(name, from, to, bytesPerSec))
	}
}
