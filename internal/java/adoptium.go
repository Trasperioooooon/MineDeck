package java

// adoptium.go 从 Adoptium（Eclipse Temurin）取便携 Java：官方接口给文件名、校验值和官方地址，几家高校镜像站提供同一个文件。
//
// 镜像只提供文件，不提供信任：校验值只认 Adoptium 公布的 SHA-256（接口给的；接口连不上时，它在 GitHub 官方发布里随文件附的
// .sha256.txt），镜像站自己放的校验文件一律不看。
// 从哪个地址下来的文件都要对上官方校验值，对不上就换下一个（dl.Fetch 会把坏文件删掉）；拿不到官方校验值，镜像上的文件就不用。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/msg"
)

// adoptiumMirrors 摆法相同的镜像站：<根>/<大版本>/<jre 或 jdk>/<架构>/<系统>/<文件名>。只收高校和教育网办的，个人办的加速站不收。
// 线路选「自动」时按测速结果排先后，「仅国内镜像」时照这里的先后。
// 没有收的：阿里云、腾讯云、华为云的 Temurin 是另一种摆法，比官方落后一版，2026-11-20 抽查时缺文件的地址还会回 200 的网页；
// 南阳理工学院的镜像站和河南省教育科研网的由同一家运行；中科大的摆法不同，17 和 21 落后很多；
// 沈阳航空航天大学的 2026-12-23 从日本下只有每秒十几 KB，没能核对整包。
var adoptiumMirrors = []string{
	"https://mirrors.tuna.tsinghua.edu.cn/Adoptium", // 清华大学
	"https://mirrors.nju.edu.cn/adoptium",           // 南京大学
	"https://mirrors.lzu.edu.cn/adoptium",           // 兰州大学
	"https://mirrors.ha.edu.cn/Adoptium",            // 河南省教育科研网
}

var (
	adoptiumAPIBase = "https://api.adoptium.net/v3/assets"
	// adoptiumGitHub Adoptium 在 GitHub 上的官方发布。接口给的下载地址就在这里，接口的校验值也和这里的 .sha256.txt 一致。
	adoptiumGitHub = "https://github.com/adoptium"
	javaMinZipSize = int64(10 << 20)
)

// errAdoptiumUnreachable Adoptium 的接口连不上（连接被拒、DNS 解析失败、超时，见 adoptiumDown）。
// 看到它就不再问同一个主机的下一问，免得再空等一轮。
var errAdoptiumUnreachable = msg.Errorf("runtime.adoptium.unreachable", nil, "连不上 Adoptium 的接口")

func adoptiumUnreachable(cause error) error {
	return msg.Errorf("runtime.adoptium.unreachableCause", msg.Args{"reason": msg.Cause(errAdoptiumUnreachable), "error": msg.Cause(cause)}, "%w：%v", errAdoptiumUnreachable, cause)
}

// adoptiumIndexWait 向 Adoptium 的接口要清单（校验值、下载地址）时每一问最多等多久。
// 清单很小；国内连不上 api.adoptium.net 时不该让开服白等几分钟（普通下载是两轮、每轮 30 秒）。
var adoptiumIndexWait = 10 * time.Second

// mirrorIndexWait 同时读各镜像站的目录页，最多等多久。要比连接超时（6 秒）长一点：
// 目录页是现生成的，2026-12-23 从日本读清华的有时要四秒多，下载却不慢。没等到的不放弃，见 planAdoptium。
var mirrorIndexWait = 8 * time.Second

// adoptiumPkg 官方发布的一个压缩包。sha256 只来自 Adoptium，构造的地方都先过 looksLikeSHA256。
type adoptiumPkg struct{ name, sha256, link string }

// fromAdoptium 下载 Adoptium 的运行时并解压到 dest：先找 jre，没有再找 jdk（比如 Java 16 只有 jdk）。
func fromAdoptium(ctx context.Context, major int, dest string, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc) error {
	tgt, err := javaPlat.target()
	if err != nil {
		return err
	}
	fetch := func(t adoptiumTry) (string, error) {
		return fetchAdoptium(ctx, t.pkg, t.urls, logf, prog, onSwitch)
	}
	var lastErr error
	for _, imageType := range []string{"jre", "jdk"} {
		pkgs, err := adoptiumPackages(ctx, major, tgt, imageType, logf)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errAdoptiumUnreachable) {
			if app.OfficialOnly() || dl.HostDown(adoptiumGitHub) {
				return err
			}
			tries, gerr := adoptiumViaGitHub(ctx, major, tgt, imageType)
			if gerr != nil {
				return msg.Wrapf(msg.Sprintf("download.failures", msg.Args{"first": msg.Cause(err), "rest": msg.Cause(gerr)}, "%s；%s", err, gerr), "%w；%v", err, gerr)
			}
			logf("%s", msg.New("runtime.adoptium.mirror", nil, "Adoptium 的接口连不上，改用它在 GitHub 官方发布里的校验值"))
			return installAdoptium(ctx, tries, dest, tgt.archiveExt, logf, fetch)
		}
		if len(pkgs) == 0 { // 接口回了话，只是没有这一种（或者回的不是清单）：接着问下一种
			if err != nil {
				lastErr = err
			}
			continue
		}
		var lists []map[string]bool
		if !app.OfficialOnly() {
			lists = mirrorListings(ctx, major, tgt, imageType)
		}
		return installAdoptium(ctx, planAdoptium(pkgs, lists, major, tgt, imageType, app.MirrorOnly()), dest, tgt.archiveExt, logf, fetch)
	}
	if lastErr != nil {
		return msg.Errorf("runtime.adoptium.failed", msg.Args{"javaMajor": msg.ID(major), "platform": platformLabel(tgt), "error": msg.Cause(lastErr)}, "Adoptium 没有给出 Java %d 的 %s 版本：%w", major, tgt.label, lastErr)
	}
	return msg.Errorf("runtime.adoptium.unavailable", msg.Args{"javaMajor": msg.ID(major), "platform": platformLabel(tgt)}, "Adoptium 没有 Java %d 的 %s 版本", major, tgt.label)
}

// installAdoptium 依次试 tries，下成一份就解压到 dest。fetch 做其中一次下载（见 fetchAdoptium），返回压缩包的位置。
func installAdoptium(ctx context.Context, tries []adoptiumTry, dest, ext string, logf func(string, ...any), fetch func(adoptiumTry) (string, error)) error {
	var errs []error
	for _, t := range tries {
		if t.noteMsg != nil {
			logf("%s", t.noteMsg)
		} else if t.note != "" {
			logf("%s", t.note)
		}
		archivePath, err := fetch(t)
		if err == nil {
			return extractArchiveCtx(ctx, archivePath, ext, dest, logf)
		}
		if noMoreTries(ctx, err) {
			return err
		}
		errs = append(errs, err)
	}
	return joinFailures(errs...)
}

// noMoreTries 这一次没下成以后，后面几次还试不试。取消了不试。盘满了、查不到剩余空间也不试：dl.Fetch 碰上这两样会直接返回，
// 这一次里剩下的候选都还没试过；换一份文件、换一个地址结果也一样，「仅国内镜像」时还会在国内镜像没试完之前就去问官方地址。
func noMoreTries(ctx context.Context, err error) bool {
	var noSpace *diskguard.NoSpace
	return ctx.Err() != nil || errors.Is(err, diskguard.ErrUnknown) || errors.As(err, &noSpace)
}

// fetchAdoptium 从 urls 里下载 pkg、核对官方校验值，返回压缩包的位置。urls 必须都是同一个文件：校验值只有一个。
func fetchAdoptium(ctx context.Context, pkg adoptiumPkg, urls []string, logf func(string, ...any), prog dl.Progress, onSwitch SwitchFunc) (string, error) {
	if !looksLikeSHA256(pkg.sha256) { // dl.Fetch 没给校验值就不核对：没有官方校验值的绝不能走到那里
		return "", msg.Errorf("runtime.adoptium.platform", msg.Args{"file": pkg.name}, "%s 没有官方 SHA-256，不使用", pkg.name)
	}
	hosts := make([]string, 0, len(urls))
	for _, u := range urls {
		if p, err := url.Parse(u); err == nil {
			hosts = append(hosts, p.Host)
		}
	}
	sources := msg.List(hosts, func(first, rest any) *msg.Message {
		return msg.Sprintf("runtime.hosts", msg.Args{"first": first, "rest": rest}, "%s、%s", first, rest)
	})
	logf("%s", msg.Sprintf("runtime.adoptium.checksum", msg.Args{"file": pkg.name, "sources": sources}, "按 Adoptium 公布的 SHA-256 下载 %s（下载源：%s）", pkg.name, strings.Join(hosts, "、")))
	archivePath := filepath.Join(app.CacheDir, "java", pkg.name)
	return archivePath, dl.Fetch(ctx, dl.Request{
		URLs: urls, Dest: archivePath, SHA256: pkg.sha256, MinSize: javaMinZipSize,
		Probe: app.ProbeCore(),
		OnRetry: func(host string, err error) {
			logf("%s", msg.Sprintf("runtime.adoptium.retry", msg.Args{"host": host, "file": pkg.name, "error": msg.Cause(err)}, "从 %s 下载 %s 没成功（%v），换下一个下载源或稍后重试", host, pkg.name, err))
		},
		OnSwitch: noteSwitch(pkg.name, logf, onSwitch),
	}, prog)
}

// adoptiumViaGitHub 接口连不上时的办法：文件名从镜像站的目录页里挑，校验值直接向 GitHub 上的官方发布要。
//
// 信任没有放宽：.sha256.txt 和压缩包是 Adoptium 一起发布的，接口的数据就来自这里。所以只直连 github.com（https，跳转也只跟 https），
// 不经加速站；文件名是镜像站给的，必须是这个大版本、系统、架构的官方命名才认，校验文件里写的也必须是同一个文件名。
func adoptiumViaGitHub(ctx context.Context, major int, tgt javaTarget, imageType string) ([]adoptiumTry, error) {
	lists := mirrorListings(ctx, major, tgt, imageType)
	var pkgs []adoptiumPkg
	seen := map[string]bool{}
	for _, names := range lists {
		for name := range names {
			if link, ok := gitHubLink(name, major, tgt, imageType); ok && !seen[name] {
				seen[name] = true
				pkgs = append(pkgs, adoptiumPkg{name: name, link: link})
			}
		}
	}
	if len(pkgs) == 0 {
		return nil, msg.Errorf("runtime.adoptium.index", nil, "镜像站的目录里也没有找到可用的压缩包")
	}
	pkg := pickAdoptium(pkgs, lists)
	cctx, cancel := context.WithTimeout(ctx, adoptiumIndexWait)
	defer cancel()
	text, err := dl.FetchBytesHTTPS(cctx, []string{pkg.link + ".sha256.txt"})
	if err != nil {
		return nil, msg.Errorf("runtime.adoptium.missingHash", msg.Args{"error": msg.Cause(err)}, "取不到 GitHub 官方发布里的校验值：%v", err)
	}
	// 内容是一行「<SHA-256>  <文件名>」
	f := strings.Fields(string(text))
	if len(f) != 2 || !looksLikeSHA256(f[0]) || strings.TrimPrefix(f[1], "*") != pkg.name {
		return nil, msg.Errorf("runtime.adoptium.invalidHash", msg.Args{"file": pkg.name}, "GitHub 官方发布里 %s 的校验文件内容不对", pkg.name)
	}
	pkg.sha256 = strings.ToLower(f[0])
	return planAdoptium([]adoptiumPkg{pkg}, lists, major, tgt, imageType, app.MirrorOnly()), nil
}

var (
	java8Version = regexp.MustCompile(`^8u(\d+)b(\d+)$`)           // 8u514b01 → jdk8u514-b01
	javaVersion  = regexp.MustCompile(`^(\d+)((?:\.\d+)*)_(\d+)$`) // 21.0.13.1_2 → jdk-21.0.13.1+2
)

// gitHubLink 由官方命名的压缩包文件名推出它在 GitHub 官方发布里的地址；不是这个大版本、系统、架构的官方命名时 ok 为假。
func gitHubLink(name string, major int, tgt javaTarget, imageType string) (link string, ok bool) {
	ver, ok := strings.CutPrefix(name, fmt.Sprintf("OpenJDK%dU-%s_%s_%s_hotspot_", major, imageType, tgt.adoptiumArch, tgt.adoptiumOS))
	if !ok {
		return "", false
	}
	if ver, ok = strings.CutSuffix(ver, tgt.archiveExt); !ok {
		return "", false
	}
	tag := ""
	if m := java8Version.FindStringSubmatch(ver); m != nil && major == 8 {
		tag = "jdk8u" + m[1] + "-b" + m[2]
	} else if m := javaVersion.FindStringSubmatch(ver); m != nil && m[1] == strconv.Itoa(major) {
		tag = "jdk-" + m[1] + m[2] + "%2B" + m[3]
	} else {
		return "", false
	}
	return fmt.Sprintf("%s/temurin%d-binaries/releases/download/%s/%s", adoptiumGitHub, major, tag, name), true
}

// noteSwitch 给 dl.Request.OnSwitch 用：通过 logf 记录与 dl.SwitchLogger 相同的日志，再调用可选的 onSwitch 回调。
func noteSwitch(name string, logf func(string, ...any), onSwitch SwitchFunc) func(from, to string, bytesPerSec int64) {
	return func(from, to string, bytesPerSec int64) {
		logf("%s", dl.SwitchMessage(name, from, to, bytesPerSec))
		if onSwitch != nil {
			onSwitch(from, to)
		}
	}
}

// adoptiumTry 一次下载：同一个文件的几个候选地址，校验值就是这个文件自己的。note 是开始之前往任务日志里写的一句，可以为空。
type adoptiumTry struct {
	noteMsg *msg.Message
	pkg     adoptiumPkg
	urls    []string
	note    string
}

// planAdoptium 排出要依次试的几次下载，前一次的候选全没下成才试后一次。pkgs 是官方清单，最新的在最前；
// lists 是各镜像站的目录（见 mirrorListings），线路选「仅官方源」时是 nil。
//
// 先下 pickAdoptium 选的那一份；它不是最新的、又没下成时，再下最新的那一份。每一份用自己的校验值，不混在一次里。
//
// 官方地址平时和镜像站放在同一次里。线路选「仅国内镜像」（mirrorOnly）时不行：下载中变慢，dl.Fetch 会在同一次的候选里
// 挑快的换过去，不看 Request.Probe，国内镜像还能用就可能换到官方地址。所以前面几次只给国内镜像，都没成才单独用官方地址下一次。
func planAdoptium(pkgs []adoptiumPkg, lists []map[string]bool, major int, tgt javaTarget, imageType string, mirrorOnly bool) []adoptiumTry {
	mirrors := func(p adoptiumPkg) (urls []string) {
		var unread []string
		for i, names := range lists {
			u := mirrorDir(adoptiumMirrors[i], major, tgt, imageType) + p.name
			switch {
			case names[p.name]:
				urls = append(urls, u)
			case names == nil: // 目录页没读到，不等于文件下不了：直接用官方文件名去试，排在确认有的后面
				unread = append(unread, u)
			}
		}
		return append(urls, unread...)
	}
	var tries []adoptiumTry
	add := func(p adoptiumPkg, note *msg.Message) {
		urls := mirrors(p)
		if !mirrorOnly {
			urls = append(urls, p.link)
		}
		if len(urls) > 0 {
			tries = append(tries, adoptiumTry{pkg: p, urls: urls, noteMsg: note})
		}
	}
	best, latest := pickAdoptium(pkgs, lists), pkgs[0]
	add(best, nil)
	if latest.name != best.name {
		add(latest, msg.Sprintf("runtime.adoptium.noDownload", msg.Args{"failedFile": best.name, "latestFile": latest.name}, "%s 没有下载成功，改为下载官方最新的 %s", best.name, latest.name))
	}
	if mirrorOnly {
		note := msg.New("runtime.adoptium.noMirror", nil, "国内镜像站都没有下载成功，最后改用 Adoptium 官方地址")
		if len(tries) == 0 {
			note = msg.Sprintf("runtime.adoptium.absent", msg.Args{"file": latest.name}, "国内镜像站没有 %s，改用 Adoptium 官方地址", latest.name)
		}
		tries = append(tries, adoptiumTry{pkg: latest, urls: []string{latest.link}, noteMsg: note})
	}
	return tries
}

// pickAdoptium 先下官方清单里的哪一份：目录页确认有的镜像站里，至少两家都有的最新一份；没有就选只有一家有的；
// 哪家都确认不了（目录页都没读到、线路选「仅官方源」）就是官方最新的。
//
// 新版本刚发布的那几天各家镜像同步有先后，不为了新一个小版本，把候选缩到一家刚同步完的镜像和国内很慢的 GitHub。
func pickAdoptium(pkgs []adoptiumPkg, lists []map[string]bool) adoptiumPkg {
	for _, need := range []int{2, 1} {
		var best adoptiumPkg
		for _, p := range pkgs {
			n := 0
			for _, names := range lists {
				if names[p.name] {
					n++
				}
			}
			if n >= need && (best.name == "" || javaZipLess(best.name, p.name)) {
				best = p
			}
		}
		if best.name != "" {
			return best
		}
	}
	return pkgs[0]
}

func mirrorDir(base string, major int, tgt javaTarget, imageType string) string {
	return fmt.Sprintf("%s/%d/%s/%s/%s/", strings.TrimRight(base, "/"), major, imageType, tgt.adoptiumArch, tgt.adoptiumOS)
}

// mirrorListings 同时读各镜像站的目录页，返回每家有哪些压缩包，和 adoptiumMirrors 一一对应。
// 没读到的是 nil：超时、连不上、5xx，或者回了网页、里面却一个压缩包都没有（维护页、页面改了写法）。
// 回 404 的是空的 map：这家没有这个版本的目录，不用再试。
// 先看目录页是为了知道哪一份已经同步到了哪几家，新版本刚发布时各家不一样。
func mirrorListings(ctx context.Context, major int, tgt javaTarget, imageType string) []map[string]bool {
	link := regexp.MustCompile(`href="(OpenJDK[^"]*(?i:` + regexp.QuoteMeta(tgt.archiveExt) + `))"`)
	cctx, cancel := context.WithTimeout(ctx, mirrorIndexWait)
	defer cancel()
	lists := make([]map[string]bool, len(adoptiumMirrors))
	var wg sync.WaitGroup
	for i, base := range adoptiumMirrors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			page, err := dl.FetchBytes(cctx, []string{mirrorDir(base, major, tgt, imageType)})
			names := map[string]bool{}
			if err != nil {
				if dl.HTTPStatus(err) == http.StatusNotFound {
					lists[i] = names
				}
				return
			}
			for _, m := range link.FindAllStringSubmatch(string(page), -1) {
				if safeJavaArchiveName(m[1], tgt.archiveExt) {
					names[m[1]] = true
				}
			}
			if len(names) > 0 {
				lists[i] = names
			}
		}()
	}
	wg.Wait()
	return lists
}

// adoptiumPackages 向 Adoptium 的接口要官方清单，当前发布的排在最前。
// 会用镜像时再要最近二十份正式版：镜像经常比「最新」晚一个小版本，要按同一个文件名找到它自己的校验值，不能拿另一份的去套。
// 接口连不上返回 errAdoptiumUnreachable；接口回了话但没给出清单（404、5xx、回的不是 JSON）返回别的错误。
func adoptiumPackages(ctx context.Context, major int, tgt javaTarget, imageType string, logf func(string, ...any)) ([]adoptiumPkg, error) {
	type apiPackage struct {
		Link     string `json:"link"`
		Checksum string `json:"checksum"`
		Name     string `json:"name"`
	}
	var pkgs []adoptiumPkg
	seen := map[string]bool{}
	add := func(p apiPackage) {
		if p.Link == "" || seen[p.Name] || !safeJavaArchiveName(p.Name, tgt.archiveExt) {
			return
		}
		seen[p.Name] = true
		if !looksLikeSHA256(p.Checksum) {
			logf("%s", msg.Sprintf("runtime.adoptium.invalid", msg.Args{"file": p.Name}, "Adoptium 没有给出 %s 的 SHA-256，跳过这一份", p.Name))
			return
		}
		pkgs = append(pkgs, adoptiumPkg{name: p.Name, sha256: strings.ToLower(p.Checksum), link: p.Link})
	}
	apiRoot := strings.TrimRight(adoptiumAPIBase, "/")
	query := fmt.Sprintf("?os=%s&architecture=%s&image_type=%s&vendor=eclipse", tgt.adoptiumOS, tgt.adoptiumArch, imageType)

	var current []struct {
		Binary struct {
			Package apiPackage `json:"package"`
		} `json:"binary"`
	}
	errLatest := fetchAdoptiumJSON(ctx, fmt.Sprintf("%s/latest/%d/hotspot%s", apiRoot, major, query), &current)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if adoptiumDown(errLatest) { // 后面几问是同一个主机，不再空等
		return nil, adoptiumUnreachable(errLatest)
	}
	for _, a := range current {
		add(a.Binary.Package)
	}
	if app.OfficialOnly() {
		return pkgs, errLatest
	}

	var releases []struct {
		Binaries []struct {
			Package apiPackage `json:"package"`
		} `json:"binaries"`
	}
	errPage := fetchAdoptiumJSON(ctx, fmt.Sprintf("%s/feature_releases/%d/ga%s&page=0&page_size=20", apiRoot, major, query), &releases)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errLatest != nil && adoptiumDown(errPage) {
		return nil, adoptiumUnreachable(errPage)
	}
	for _, rel := range releases {
		for _, b := range rel.Binaries {
			add(b.Package)
		}
	}
	return pkgs, joinFailures(errLatest, errPage)
}
