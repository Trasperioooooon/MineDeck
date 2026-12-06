// Package serverpack 把客户端整合包转成服务端包：先把整合包摆成一个和 .minecraft 一样的工作区（stage），
// 再按模组分类（internal/sidecheck）和用户的选择算出一份产物清单（Plan），照清单写出服务端文件夹或压缩包；
// 还能把产物放进装好核心的临时文件夹里起一次服，看起不起得来（boot.go）。
//
// 工作区只在转换时写；产物清单只读工作区，所以用户改了分类可以重算、重写，不用重新下载。
// 设计说明见 docs/计划/2026-12-05-工具箱-整合包转服务端包.md。
package serverpack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/winname"
)

// 来源的格式。
const (
	FormatMrpack     = modpack.FormatMrpack
	FormatCurseForge = modpack.FormatCurseForge
	FormatFolder     = "folder" // 客户端的游戏文件夹（只限本机）
)

// PackInfo 整合包是什么。
type PackInfo struct {
	Format  string     `json:"format"`
	Name    string     `json:"name"`
	Version string     `json:"version,omitempty"`
	Core    mcsrc.Core `json:"core"`
	MC      string     `json:"mc"`
	Loader  string     `json:"loader,omitempty"` // 加载器版本，Fabric 可以空着
}

// Missing 一个没放进工作区的文件（服务端包里也就没有它）。
type Missing struct {
	Path   string `json:"path"`             // 相对游戏目录，如 mods/xxx.jar；CurseForge 查不到文件名时是「CurseForge 文件 123」
	Reason string `json:"reason"`           // 给人看的原因
	Name   string `json:"name,omitempty"`   // 项目名（查得到的话）
	URL    string `json:"url,omitempty"`    // 手动下载的页面（CurseForge）
	Host   string `json:"host,omitempty"`   // 下载地址不在内置名单里时，那个站点（信任以后可以下载）
	Client bool   `json:"client,omitempty"` // 清单写明服务端不需要（mrpack 的 env.server=unsupported）
}

// ErrNotClientPack 已经是服务端包的压缩包：不用转换，直接导入。
var ErrNotClientPack = errors.New("这已经是服务端包了，不用转换，可以直接在「导入整合包」里导入")

// CheckDeclarable 这个加载器和版本写进 variables.txt 以后，MineDeck 的「导入整合包」认不认得、装不装得了
// （同 modpack.DeclaredCore 的规矩）。原版、Quilt、1.20.1 那一代 NeoForge、Forge 和 NeoForge 没写版本的都不行。
func CheckDeclarable(core mcsrc.Core, mc, loader string) error {
	switch core {
	case mcsrc.CoreForge, mcsrc.CoreNeoForge, mcsrc.CoreFabric:
	case mcsrc.CoreVanilla, "":
		return errors.New("这个整合包没有用模组加载器，不需要转换")
	default:
		return fmt.Errorf("暂不支持 %s 加载器的整合包", core)
	}
	d, ok := modpack.DeclaredCore(RenderVariables(core, mc, loader, ""), nil)
	if !ok {
		if core != mcsrc.CoreFabric && strings.TrimSpace(loader) == "" {
			return errors.New("整合包没有写明加载器版本，转换出来的服务端包装不上加载器")
		}
		return fmt.Errorf("整合包写的版本（Minecraft %s，加载器 %s）认不出来", mc, loader)
	}
	if err := d.Unsupported(); err != nil {
		return err
	}
	return nil
}

// InspectPack 读整合包压缩包（.mrpack、CurseForge 的 zip），认不出、已经是服务端包、加载器装不了的都报错。
func InspectPack(zipPath string) (*modpack.Pack, PackInfo, error) {
	p, err := modpack.Parse(zipPath)
	if err != nil {
		return nil, PackInfo{}, err
	}
	if p.Format == modpack.FormatServer {
		return nil, PackInfo{}, ErrNotClientPack
	}
	info := PackInfo{Format: p.Format, Name: strings.TrimSpace(p.Name), Version: p.Version, Core: p.Core, MC: p.MC, Loader: p.Loader}
	if err := CheckDeclarable(p.Core, p.MC, p.Loader); err != nil {
		return nil, PackInfo{}, err
	}
	return p, info, nil
}

// FetchFunc 下载清单里的一个文件到 dest，会被并发调（生产环境是 inst.ModpackFetcher 按一次分析造的那个；测试换成假的）。
type FetchFunc func(ctx context.Context, f modpack.File, dest string) error

// ResolveCFFunc 把 CurseForge 引用换成直链（生产环境是 modpack.ResolveCF）。
type ResolveCFFunc func(ctx context.Context, refs []modpack.CFRef, key string) ([]modpack.File, []modpack.CFRef, error)

// StageOptions 摆工作区要用的东西。
type StageOptions struct {
	Fetch     FetchFunc
	ResolveCF ResolveCFFunc
	CFKey     string
	JarCache  string                                // 按 SHA-1 存的下载缓存文件夹；空串不用缓存
	Progress  func(label string, done, total int64) // 可以为 nil
	Logf      func(format string, a ...any)         // 可以为 nil
	Trusted   func(host string) bool                // 用户信任过的站点（同导入整合包）；nil 只认内置名单
	MaxBytes  int64                                 // 合计大小上限：StagePack 只管解出来的覆盖文件，StageFolder 管复制的全部文件，清单里下载的不算；0 用 8 GiB
	MaxFiles  int                                   // 文件个数上限，管的范围同 MaxBytes；0 用 20 万
	OnWrite   func(dest string, size int64) error   // 写每个文件之前调（查磁盘余量用），可以为 nil
	Fetched   func(f modpack.File)                  // 清单里的一个文件下载好、校验过、放进工作区以后调（并发调用），可以为 nil
}

func (o *StageOptions) logf(format string, a ...any) {
	if o.Logf != nil {
		o.Logf(format, a...)
	}
}

func (o *StageOptions) limits() (int64, int) {
	b, n := o.MaxBytes, o.MaxFiles
	if b <= 0 {
		b = 8 << 30
	}
	if n <= 0 {
		n = 200_000
	}
	return b, n
}

// StagePack 把压缩包整合包摆进 stageDir（要求是空的或不存在）：先下载清单里的文件，再解覆盖文件夹（后写的为准，同导入整合包）。
// 没法自动下载的文件不报错，列在返回的 Missing 里。
func StagePack(ctx context.Context, p *modpack.Pack, stageDir string, opt StageOptions) ([]Missing, error) {
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return nil, err
	}
	var missing []Missing
	for _, rel := range p.ClientOnly {
		missing = append(missing, Missing{Path: rel, Reason: "整合包清单写明服务端不需要，没有下载", Client: true})
	}
	if opt.Trusted != nil {
		p.Reclassify(opt.Trusted)
	}
	for _, pf := range p.Pending {
		m := Missing{Path: pf.Path, Reason: pendingReason(pf.Reason)}
		if pf.Reason == modpack.ReasonHost {
			if hs := modpack.HostOf(pf.URLs); len(hs) > 0 {
				m.Host = hs[0]
			}
		}
		missing = append(missing, m)
	}
	files := p.Files
	if len(p.CFRefs) > 0 {
		if opt.ResolveCF == nil {
			return nil, errors.New("没有 CurseForge 的解析")
		}
		opt.logf("通过 CurseForge API 查 %d 个文件的下载地址…", len(p.CFRefs))
		cf, unresolved, err := opt.ResolveCF(ctx, p.CFRefs, opt.CFKey)
		if err != nil {
			opt.logf("CurseForge 没查全：%v", err)
		}
		files = append(files, cf...)
		for _, r := range unresolved {
			m := Missing{Name: r.Name, URL: r.URL, Reason: cfWhy(r.Why)}
			m.Path = fmt.Sprintf("CurseForge 文件 %d", r.FileID)
			if r.FileName != "" {
				m.Path = path.Join(r.Dir, r.FileName)
			}
			missing = append(missing, m)
		}
	}
	bad, err := downloadAll(ctx, files, stageDir, &opt)
	if err != nil {
		return nil, err
	}
	missing = append(missing, bad...)
	maxBytes, maxFiles := opt.limits()
	var count int
	var total int64
	err = modpack.ExtractOverrides(p, stageDir, func(rel string, r io.Reader) error {
		count++
		if count > maxFiles {
			return fmt.Errorf("整合包的覆盖文件超过 %d 个", maxFiles)
		}
		dest, err := stagePath(stageDir, rel)
		if err != nil {
			opt.logf("跳过名字不能用的文件：%s", rel)
			return nil
		}
		n, err := writeStageFile(dest, r, maxBytes-total, &opt)
		total += n
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("解压整合包的覆盖文件失败：%w", err)
	}
	return missing, nil
}

func pendingReason(r string) string {
	switch r {
	case modpack.ReasonHost:
		return "下载地址不在允许的站点里，没有下载"
	case modpack.ReasonNoHash:
		return "整合包没有给校验值，没有下载"
	default:
		return "没有能用的下载地址"
	}
}

func cfWhy(why string) string {
	switch why {
	case modpack.CFWhyNoKey:
		return "没有填 CurseForge API Key，没法自动下载"
	case modpack.CFWhyNoDist:
		return "作者不允许第三方工具下载，要到 CurseForge 网站手动下载"
	case modpack.CFWhyGone:
		return "CurseForge 上已经没有这个文件"
	case modpack.CFWhyName:
		return "文件名在这台电脑上用不了"
	default:
		return "CurseForge 接口没查成"
	}
}

// stagePath 相对路径落在 stageDir 里的位置：每一段都要是 Windows 上写得出来的普通名字，不能跑到外面去。
func stagePath(stageDir, rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	clean := path.Clean(rel)
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." || path.IsAbs(clean) {
		return "", fmt.Errorf("路径不能用：%s", rel)
	}
	for _, seg := range strings.Split(clean, "/") {
		if !winname.OK(seg) {
			return "", fmt.Errorf("路径不能用：%s", rel)
		}
	}
	return filepath.Join(stageDir, filepath.FromSlash(clean)), nil
}

// writeStageFile 写一个文件（最多 budget 字节），返回写了多少。
func writeStageFile(dest string, r io.Reader, budget int64, opt *StageOptions) (int64, error) {
	if budget <= 0 {
		return 0, errors.New("工作区超过了大小上限")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(r, budget+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > budget {
		err = errors.New("工作区超过了大小上限")
	}
	if err == nil && opt.OnWrite != nil {
		err = opt.OnWrite(dest, n)
	}
	return n, err
}

// downloadAll 并发下载（6 个一起），有 SHA-1 的先下到缓存再复制进工作区。
// 下载下来对不上校验值的（dl.ErrVerify，重试也不会好）不放进工作区，列在返回的清单里，别的照常下完（同导入整合包）；
// 别的错（连不上、重试完也下不了）整次失败，重来时下好的都在缓存里，很快。
func downloadAll(ctx context.Context, files []modpack.File, stageDir string, opt *StageOptions) ([]Missing, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if opt.Fetch == nil {
		return nil, errors.New("没有下载器")
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	var done atomic.Int64
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	var bad []Missing
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}
	failed := func() bool { mu.Lock(); defer mu.Unlock(); return firstErr != nil }
	for _, f := range files {
		if failed() || ctx.Err() != nil {
			break
		}
		dest, err := stagePath(stageDir, f.Path)
		if err != nil {
			opt.logf("跳过名字不能用的文件：%s", f.Path)
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(f modpack.File, dest string) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := fetchOne(ctx, f, dest, opt); err != nil {
				if errors.Is(err, dl.ErrVerify) {
					opt.logf("%s 下载下来对不上整合包给的校验值，没有采用", f.Path)
					mu.Lock()
					bad = append(bad, Missing{Path: f.Path, Reason: "下载下来的内容对不上整合包给的校验值，没有采用"})
					mu.Unlock()
				} else {
					fail(fmt.Errorf("下载 %s 失败：%w", f.Path, err))
					return
				}
			} else if opt.Fetched != nil {
				opt.Fetched(f)
			}
			if opt.Progress != nil {
				opt.Progress("下载整合包文件", done.Add(f.Size), total)
			}
		}(f, dest)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if firstErr != nil {
		return nil, firstErr
	}
	sort.Slice(bad, func(a, b int) bool { return bad[a].Path < bad[b].Path })
	opt.logf("整合包文件下载完成（%d 个）", len(files)-len(bad))
	return bad, nil
}

func fetchOne(ctx context.Context, f modpack.File, dest string, opt *StageOptions) error {
	sha := strings.ToLower(strings.TrimSpace(f.SHA1))
	if opt.JarCache == "" || !isHex40(sha) {
		return fetchTo(ctx, f, dest, opt)
	}
	cached := filepath.Join(opt.JarCache, sha)
	if err := fetchTo(ctx, f, cached, opt); err != nil {
		return err
	}
	touch(cached)
	in, err := os.Open(cached)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = writeStageFile(dest, in, 1<<40, opt)
	return err
}

// fetchTo 下载一个文件到 dest。对不上校验值时把续传用的残片一起删掉：内容本身就不对，留着下次也是拼出同样的坏文件。
func fetchTo(ctx context.Context, f modpack.File, dest string, opt *StageOptions) error {
	err := opt.Fetch(ctx, f, dest)
	if errors.Is(err, dl.ErrVerify) {
		_ = os.Remove(dest + ".part")
		_ = os.Remove(dest + ".part.etag")
	}
	return err
}

func isHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// 复制客户端文件夹时整个跳过的文件夹（小写）：启动器的版本、依赖库、资源索引，和运行时留下的日志、截图、缓存。
// 服务端用不上，又常有好几 GB；这些在净化时本来也要去掉（见 sanitize.go 的 rootJunkDirs）。
var folderSkipDirs = map[string]bool{
	"versions": true, "libraries": true, "assets": true, "natives": true, "runtime": true,
	"logs": true, "crash-reports": true, "screenshots": true, ".mixin.out": true, "downloads": true,
	"backups": true, ".fabric": true, "pcl": true, "customskinloader": true,
}

// StageFolder 把客户端的游戏文件夹（gameDir）复制进 stageDir。只读 gameDir；跳过启动器和运行时的文件夹，不跟链接（遇到链接就跳过）。
// gameDir 本身是目录联接的（ResolveGameDir 只在它是用户亲手选的文件夹时才会这样）照样跟进去。
// 返回跳过的那几个文件夹（相对 gameDir）。
func StageFolder(ctx context.Context, gameDir, stageDir string, opt StageOptions) ([]string, error) {
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return nil, err
	}
	maxBytes, maxFiles := opt.limits()
	var skipped []string
	var count int
	var total int64
	// 末尾带上分隔符：WalkDir 对根做 Lstat，根是目录联接时拿到的不是文件夹，一个文件都不复制；带着分隔符的 Lstat 会跟进最后
	// 这一段（Go 在 Windows 上照 POSIX 的规矩这样做，macOS 本来就是）。里面的链接照旧不跟
	root := filepath.Clean(gameDir)
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir(): // 真文件夹，含云同步的（它带 ModeDir）；符号链接、目录联接在这里都不算文件夹，不会进去
		case d.Type().IsRegular():
		case cloudFile(p, d.Type()): // OneDrive 这类云同步的文件（见 cloudFileModes）
		default:
			return nil // 符号链接、目录联接、设备这些：不跟、不复制
		}
		if d.IsDir() {
			if !strings.Contains(rel, "/") && folderSkipDirs[strings.ToLower(d.Name())] {
				skipped = append(skipped, rel)
				return filepath.SkipDir
			}
			return nil
		}
		dest, perr := stagePath(stageDir, rel)
		if perr != nil {
			opt.logf("跳过名字不能用的文件：%s", rel)
			return nil
		}
		count++
		if count > maxFiles {
			return fmt.Errorf("游戏文件夹里的文件超过 %d 个，请选版本文件夹或先清理不用的文件", maxFiles)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		n, werr := writeStageFile(dest, in, maxBytes-total, &opt)
		in.Close()
		total += n
		if werr != nil {
			return werr
		}
		if opt.Progress != nil && count%200 == 0 {
			opt.Progress("复制游戏文件夹", total, -1)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("复制游戏文件夹失败：%w", err)
	}
	return skipped, nil
}
