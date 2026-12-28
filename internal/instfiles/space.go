// Package instfiles 详情页「文件」（文件管理，2026-12-16）在服务器文件夹里读写用的那一层：
// 一道路径关（Space.Resolve），哪些东西能看、能改的规矩，以及列目录、改名、移动、复制、删除进「最近删除」、
// 压缩、解压、上传这些动文件的做法。
//
// 不管局域网开关怎么设，这里的规矩都要守（方案 docs/计划/2026-12-16-文件管理.md 第四节）：
//   - 只在服务器文件夹以内：请求里的路径先洗干净，再解开符号链接、目录联接，真实落点和它的上一级都必须在服务器文件夹里，
//     查不清的不读不写；判断「是不是 MineDeck 自己的、是不是存档、是不是转发密钥」一律按真实路径和文件身份，
//     大小写、Windows 短文件名、链接都绕不过去；
//   - MineDeck 自己的文件只读，「是它、在它里面、里面有它」都算；
//   - 服务器开着时存档、mods 和 plugins 里的 jar、根上的 jar 只读，停着时改它们要占维护位（由调用方按 Hold 去占）；
//   - 所有写都是先写新文件再换上去，或者整项改名，不在原文件上覆盖写；
//   - 新起的名字过 internal/winname，同一层里只差大小写算重名。
//
// 权限（谁能调、局域网开关）、锁（UseFilesInstance、维护位）、操作记录由 internal/ops/catalog 管，这里只认 Space 上的
// Running（服务器是不是开着）和 LAN（调用者是不是局域网设备）。
package instfiles

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
	"minedeck/internal/tmpsweep"
	"minedeck/internal/winname"
)

// 上限（方案第八节第 7 条）。做成变量是为了测试能调小。
var (
	MaxList             = 10000   // 一层最多列几项
	EditMax       int64 = 2 << 20 // 编辑区最多多大的文件
	UploadLimit   int64 = 4 << 30 // 上传单次合计
	UnzipMaxBytes int64 = 8 << 30 // 解压出来合计
	UnzipMaxFiles       = 100_000 // 解压出来最多几个文件
	MaxBatch            = 1000    // 一次最多操作几项（移动、复制、删除、压缩、下载）
)

// TrashDir 文件管理删掉的东西放在哪（相对服务器文件夹）：同删插件、模组放 .minedeck/已删除/mods、plugins，各管各的。
const TrashDir = ".minedeck/已删除/文件"

// StageDir 上传、解压、复制、压缩用的临时文件夹（相对服务器文件夹）。不出现在列表里，做完当场清掉，
// 异常退出留下的由启动时的 SweepStaging 清。
const StageDir = ".minedeck/文件管理临时"

// 给人看的几句原因：列表的 lock、read、into，以及写被拦时的报错。
const (
	whyRoot       = "不能对服务器文件夹本身这样做"
	whyOutside    = "指到了服务器文件夹外面，或查不清实际在哪里"
	whyWorldLive  = "服务器运行中，存档仅可查看和下载"
	whyLevelLive  = "读不了 server.properties，查不清存档在哪个文件夹；服务器运行中不能修改文件"
	whyCoreLive   = "服务器运行中，核心文件被占用，停止后方可修改"
	whyIntoOwn    = "此处为 MineDeck 的内部文件夹，不能放入文件"
	whyReserved   = "这个名称由 MineDeck 保留"
	WhyLANSecret  = "转发密钥：局域网设备只能整份替换，不能查看、下载、复制或移动"
	WhyLANInline  = "含有转发密钥的配置：局域网设备只能在编辑区修改，不能复制、改名、移动或删除"
	whyLANOwn     = "局域网设备不能查看 MineDeck 的内部文件（其中可能含有转发密钥的旧备份）"
	whyLANBridge  = "局域网设备不能查看 MineDeck 与模组之间的令牌"
	whyNotDir     = "不是文件夹"
	whyOwnDefault = "MineDeck 的内部文件，仅可查看和下载"
)

// ownRootWhy 根上 MineDeck 自己的文件和它们只读的原因。名单和 inst.IsControlFile 对得上（那份是给导入用的，另外还把 logs、
// crash-reports 当成控制目录；文件管理里这两个文件夹照常能清理，所以不照搬，见 ownWhy）。
var ownRootWhy = map[string]string{
	"instance.json":           "该服务器在 MineDeck 中的设置，仅可查看和下载",
	"instance.json.tmp":       "该服务器在 MineDeck 中的设置，仅可查看和下载",
	"instance.json.bak":       "该服务器在 MineDeck 中的设置，仅可查看和下载",
	"run.bat":                 "启动脚本，由 MineDeck 根据「设置 → 启动与内存」生成，仅可查看和下载",
	"run.before-minedeck.bat": "启动脚本，由 MineDeck 根据「设置 → 启动与内存」生成，仅可查看和下载",
	"user_jvm_args.txt":       "启动参数，请在「设置 → 启动与内存」中修改，此处仅可查看和下载",
	"gameai.json":             "游戏内 AI 的设置，仅可查看和下载",
	"gameai-state.json":       "游戏内 AI 的用量记录，仅可查看和下载",
}

// Windows 不生成 shell 脚本。文件管理允许处理随包附带的 .sh，
// 导入时仍由 inst.IsControlFile 在所有平台拦截同名控制文件。
func shellScriptWhy(name string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if name == "run.before-minedeck.sh" {
		return "启动脚本备份，仅可查看和下载"
	}
	return ownRootWhy["run.bat"]
}

// ownDirs MineDeck 自己的文件夹（小写、斜杠）和只读的原因。
var ownDirs = []struct{ rel, why string }{
	{".minedeck", "MineDeck 的配置备份、换地图恢复点与已删除的文件，仅可查看和下载；已删除的文件请在「最近删除」中处理"},
	{"config/minedeck", "MineDeck 与模组通信所用的端口和令牌，仅可查看和下载"},
}

// whyLink 链接本身不能改名、移动、删除时的原因：去系统的文件管理程序里处理。
var whyLink = whyLinkFor(runtime.GOOS)

func whyLinkFor(goos string) string {
	if goos == "darwin" {
		return "这是链接，请在访达中处理"
	}
	return "这是链接或目录联接，请在资源管理器中处理"
}

// Space 一台服务器的文件夹，带上判断规矩要用的几样。每个请求现开一个（服务器开没开、存档叫什么都可能变）。
type Space struct {
	Dir     string
	Running bool // 不是「已停止」（启动中、运行中、停止中都算开着）
	LAN     bool // 调用者是局域网设备：套用局域网的读限制（方案第八节第 4 条甲）
	// Held 这一次操作已经占着的位（catalog 占好以后填上）。上传、解压一个一个放文件时，要碰存档、jar 的文件
	// 只有占着对应的维护位才放（见 heldEnough），开始时没算到的不在没占位的情况下动
	Held     Hold
	real     string     // 服务器文件夹的真实落点（inst.RealPathStrict 的写法）
	mains    []mainFile // 根上那几份代理端主配置（在的），按文件身份认别名用
	levels   []string   // 存档文件夹（小写、斜杠、相对服务器文件夹）
	levelBad bool       // server.properties 读不出来：不知道存档在哪，所有写都按碰存档算
	levelDat sync.Map   // 开着服时哪些文件夹里有 level.dat（相对路径 → bool）：列一层时每一项都往上找，同一个上一级只查一次
}

type mainFile struct {
	kind ops.ProxyConfigKind
	info os.FileInfo
}

// Open 开一个 Space。服务器文件夹本身查不清落点时拒绝。
func Open(dir string, running, lan bool) (*Space, error) {
	real, err := inst.RealPathStrict(dir)
	if err != nil {
		return nil, ops.Errorf(400, "查不清服务器文件夹实际在哪里，没有读写")
	}
	s := &Space{Dir: filepath.Clean(dir), Running: running, LAN: lan, real: real}
	// 代理端主配置按文件身份认，同代理配置页（catalog 的 inodeKind）：不看核心，根上有这几个名字的文件就算
	for _, spec := range ops.ProxyMainFiles {
		if st, err := os.Stat(filepath.Join(s.Dir, spec.Name)); err == nil && st.Mode().IsRegular() {
			s.mains = append(s.mains, mainFile{spec.Kind, st})
		}
	}
	lv, err := inst.LevelNameStrict(dir)
	if err != nil {
		s.levelBad, lv = true, "world"
	}
	lv = strings.ToLower(lv)
	s.levels = []string{lv, lv + "_nether", lv + "_the_end"}
	return s, nil
}

// Target 一个解析过的路径。
type Target struct {
	Rel     string      // 洗干净的请求路径（斜杠分隔，"" 是服务器文件夹本身）
	Abs     string      // 服务器文件夹 + Rel
	RealRel string      // 真实落点相对服务器文件夹真实落点的路径（斜杠，大小写按磁盘上的）：规矩按它判
	Info    fs.FileInfo // Lstat；不存在时 nil
	Link    string      // ""、"inside"（末级是链接，指到服务器文件夹里面）
}

// Exists 这个路径上有没有东西。
func (t *Target) Exists() bool { return t.Info != nil }

// IsDir 是不是文件夹（链接按它指着的算）。
func (t *Target) IsDir() bool {
	if t.Info == nil {
		return false
	}
	if t.Link != "" {
		st, err := os.Stat(t.Abs)
		return err == nil && st.IsDir()
	}
	return t.Info.IsDir()
}

// CleanRel 检查请求里的路径：斜杠分隔、相对服务器文件夹，空串是服务器文件夹本身。每一段不能是空的、. 或 ..，
// 不带反斜杠、冒号（Windows 的备用数据流）和控制字符，结尾不能是点或空格（Windows 会悄悄去掉，指到别的文件）。
// 不认绝对路径、盘符。不化简：带 . 和 .. 的直接拒绝，不替调用方猜。
func CleanRel(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	if len(p) > 4096 || !utf8.ValidString(p) || strings.HasPrefix(p, "/") {
		return "", ops.Errorf(400, "路径不对：要写相对服务器文件夹的路径")
	}
	for _, seg := range strings.Split(p, "/") {
		if !segOK(seg) {
			return "", ops.Errorf(400, "路径不对：%s", p)
		}
	}
	return p, nil
}

func segOK(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || len(seg) > 255 || strings.TrimRight(seg, ". ") != seg {
		return false
	}
	for _, r := range seg {
		if r < 0x20 || r == 0x7f || r == '\\' || r == ':' {
			return false
		}
	}
	// Windows 的设备名（CON、NUL、COM1……）：在 Windows 上当路径打开时指的可能是设备，不是文件
	return runtime.GOOS != "windows" || !winname.Reserved(seg)
}

// Resolve 解析一个路径：洗干净，真实落点和上一级都必须在服务器文件夹里（不存在的按还在的那一级上层算，新建也管得住）。
// 隐藏的东西（MineDeck 的临时文件、新建记号、临时文件夹）当作没有。
func (s *Space) Resolve(rel string) (*Target, error) {
	clean, err := CleanRel(rel)
	if err != nil {
		return nil, err
	}
	t := &Target{Rel: clean, Abs: filepath.Join(s.Dir, filepath.FromSlash(clean))}
	st, err := os.Lstat(t.Abs)
	switch {
	case err == nil:
		t.Info = st
	case !errors.Is(err, fs.ErrNotExist):
		return nil, ops.Errorf(400, "读不了 %s：%v", clean, err)
	}
	real, err := s.realOf(t.Abs)
	if err != nil {
		return nil, err
	}
	if clean != "" {
		if _, err := s.realOf(filepath.Dir(t.Abs)); err != nil {
			return nil, err
		}
	}
	t.RealRel = s.relOfReal(real)
	if t.Info != nil && linkmode.IsLink(t.Info.Mode()) {
		t.Link = "inside"
	}
	if s.hidden(t.RealRel) {
		return nil, ops.Errorf(404, "没有 %s", clean)
	}
	return t, nil
}

// realOf 一个路径的真实落点，必须在服务器文件夹里。
func (s *Space) realOf(abs string) (string, error) {
	real, err := inst.RealPathStrict(abs)
	if err != nil {
		return "", ops.Errorf(400, "查不清这个路径实际指到哪里（可能是断掉的目录联接），没有读写")
	}
	if !inst.InsideReal(s.real, real) {
		return "", ops.Errorf(400, "路径不对：指到了服务器文件夹外面")
	}
	return real, nil
}

// inside 一个路径的真实落点在不在服务器文件夹里（不报原因，给内部那几个固定位置用，比如最近删除、临时文件夹）。
func (s *Space) inside(abs string) bool {
	_, err := s.realOf(abs)
	return err == nil
}

func (s *Space) relOfReal(real string) string {
	if real == s.real {
		return ""
	}
	root := strings.TrimRight(s.real, string(filepath.Separator)) + string(filepath.Separator)
	return filepath.ToSlash(strings.TrimPrefix(real, root))
}

// ---- 规矩 ----

func lower(s string) string { return strings.ToLower(s) }

// under rel 是不是 base 本身或者在它里面（都是小写、斜杠）。
func under(rel, base string) bool { return rel == base || strings.HasPrefix(rel, base+"/") }

// hidden 不出现在列表里、当作没有的：根上的新建记号、MineDeck 起名的临时文件、文件管理的临时文件夹。
func (s *Space) hidden(realRel string) bool {
	low := lower(realRel)
	if low == lower(inst.CreatingMarker) || under(low, lower(StageDir)) {
		return true
	}
	return tmpsweep.IsOurs(filepath.Base(filepath.FromSlash(realRel)))
}

// ownWhy realRel 是不是 MineDeck 自己的文件（或在它的文件夹里面），是就返回只读的原因。
func ownWhy(realRel string) string {
	low := lower(realRel)
	if !strings.Contains(low, "/") {
		if low == "run.sh" || low == "run.before-minedeck.sh" {
			return shellScriptWhy(low)
		}
		if why, ok := ownRootWhy[low]; ok {
			return why
		}
	}
	for _, d := range ownDirs {
		if under(low, d.rel) {
			return d.why
		}
	}
	// 和导入用的名单对一遍：以后 inst 往名单里加了新的根文件，这里也跟着只读（logs、crash-reports 不算，见 ownRootWhy）
	if !under(low, "logs") && !under(low, "crash-reports") && inst.IsControlFile(realRel) {
		return whyOwnDefault
	}
	return ""
}

// containsOwn 文件夹 realRel 里面有没有 MineDeck 自己的东西（只看确实在的）。有就返回原因。
func (s *Space) containsOwn(realRel string) string {
	low := lower(realRel)
	for _, d := range ownDirs {
		if low != d.rel && (low == "" || strings.HasPrefix(d.rel, low+"/")) {
			if _, err := os.Lstat(filepath.Join(s.Dir, filepath.FromSlash(d.rel))); err == nil {
				return "其中含有 MineDeck 的内部文件（" + d.rel + "），不能整体重命名、移动或删除"
			}
		}
	}
	return ""
}

// worldSelf realRel 是不是存档文件夹或在它里面；worldContains 里面有没有存档文件夹。
func (s *Space) worldSelf(realRel string) bool {
	low := lower(realRel)
	for _, lv := range s.levels {
		if under(low, lv) {
			return true
		}
	}
	return false
}

// isWorld realRel 是不是存档（或在存档里面）：level-name 那几个文件夹；服务器开着时，带 level.dat 的文件夹（和它里面的）也算。
// 开着服时在编辑区改了 server.properties 的 level-name，进程用的还是启动时那一个存档，光按配置认就保护错了；
// 存档入口是指到服务器文件夹里别处的目录联接时，真实路径和配置里写的对不上，也靠这一条认（2026-12-17 Codex 复审）。
func (s *Space) isWorld(realRel string) bool {
	if s.worldSelf(realRel) {
		return true
	}
	if !s.Running || realRel == "" {
		return false
	}
	for p := realRel; p != ""; p = parentOf(p) {
		if s.hasLevelDat(p) {
			return true
		}
	}
	return false
}

// hasLevelDat 文件夹 rel 里有没有 level.dat。一个 Space 只管一次请求，查过的记下来。
func (s *Space) hasLevelDat(rel string) bool {
	if v, ok := s.levelDat.Load(rel); ok {
		return v.(bool)
	}
	st, err := os.Stat(filepath.Join(s.Dir, filepath.FromSlash(rel), "level.dat"))
	has := err == nil && st.Mode().IsRegular()
	s.levelDat.Store(rel, has)
	return has
}

// treeWhy 把文件夹 srcAbs 整个放到 destRel（真实路径）上：里面的东西会不会落进 MineDeck 自己的文件夹、存档。
// 只看最外层的名字不够：根上没有 config 时，把一个里面有 minedeck 的文件夹改名成 config，就等于往 config/minedeck 里放了东西；
// level-name 是 worlds/main 时，开着服往根上放一个里面有 main 的 worlds 也一样（2026-12-17 Codex 复审）。
func (s *Space) treeWhy(srcAbs, destRel string) (string, Hold) {
	low := lower(destRel)
	has := func(target string) bool {
		_, err := os.Lstat(filepath.Join(srcAbs, filepath.FromSlash(target[len(low)+1:])))
		return err == nil
	}
	for _, d := range ownDirs {
		if strings.HasPrefix(d.rel, low+"/") && has(d.rel) {
			return "其中的内容会落进 MineDeck 的内部文件夹（" + d.rel + "）", ""
		}
	}
	var hold Hold
	for _, lv := range s.levels {
		if strings.HasPrefix(lv, low+"/") && has(lv) {
			if s.Running {
				return whyWorldLive, ""
			}
			hold = hold.merge(inst.FilesWorldHold)
		}
	}
	return "", hold
}

func (s *Space) worldContains(realRel string) bool {
	low := lower(realRel)
	for _, lv := range s.levels {
		if low == "" || strings.HasPrefix(lv, low+"/") {
			return true
		}
	}
	return false
}

// jarZone mods、plugins 文件夹本身和里面的东西。
func jarZone(realRel string) bool {
	low := lower(realRel)
	return under(low, "mods") || under(low, "plugins")
}

func isJar(name string) bool { return strings.HasSuffix(lower(name), ".jar") }

// liveJar 开着的服务器占着的 jar：mods、plugins 里的，和服务器文件夹根上的（核心）。
func liveJar(realRel string) bool {
	return isJar(realRel) && (!strings.Contains(realRel, "/") || jarZone(realRel))
}

// dirHasJar mods、plugins 里的一个文件夹（或这两个文件夹本身）里面有没有 jar：开着的服务器占着它们，整个改名、移动、删除不了。
// 不顺着链接走，最多看 maxJarScan 项，看不完按有算。
func dirHasJar(abs string) bool {
	n, found := 0, false
	_ = filepath.WalkDir(abs, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > maxJarScan {
			found = true
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 || linkmode.IsLink(d.Type()) {
			return nil
		}
		if !d.IsDir() && isJar(d.Name()) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

const maxJarScan = 20000

// KindOf 按文件身份认的代理端主配置种类（根上的原件，以及别处指回它的符号链接、目录联接、硬链接都认得出），
// 不是时是 ProxyConfigOther。先比大小再比身份：列一个几千个文件的文件夹时不用一个个打开。
func (s *Space) KindOf(t *Target) ops.ProxyConfigKind {
	if len(s.mains) == 0 || t.Info == nil {
		return ops.ProxyConfigOther
	}
	return s.kindOfAbs(t.Abs)
}

func (s *Space) kindOfAbs(abs string) ops.ProxyConfigKind {
	if len(s.mains) == 0 {
		return ops.ProxyConfigOther
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return ops.ProxyConfigOther
	}
	for _, m := range s.mains {
		if st.Size() == m.info.Size() && os.SameFile(st, m.info) {
			return m.kind
		}
	}
	return ops.ProxyConfigOther
}

// lanMain 局域网设备碰到的代理端主配置种类（本机永远是 ProxyConfigOther）。
func (s *Space) lanMain(t *Target) ops.ProxyConfigKind {
	if !s.LAN {
		return ops.ProxyConfigOther
	}
	return s.KindOf(t)
}

// Hold 要动的东西需要服务器停着、并占上维护位时，用哪个原因去占（inst.FilesWorldHold / FilesJarHold），空串是不用占、登记「修改文件」就行。
type Hold string

// merge 两个要求合起来：碰存档的优先（做完要清 WorldFrom）。
func (h Hold) merge(o Hold) Hold {
	if h == inst.FilesWorldHold || o == inst.FilesWorldHold {
		return inst.FilesWorldHold
	}
	if h != "" {
		return h
	}
	return o
}

// ItemWrite 能不能改、删、改名、移走 t 这一项本身。能的话返回要占的维护位（可能是空）；不能返回原因。
func (s *Space) ItemWrite(t *Target) (why string, hold Hold) { return s.itemWrite(t, false, true) }

// ContentWrite 能不能在编辑区改 t 的内容（整份换掉）。和 ItemWrite 只差一处：局域网设备改代理端主配置的内容可以
// （转发密钥只能整份换、带行内密钥的配置没改过的那一行照原文写回，由 catalog 管），改名、移动、删除仍然不行。
func (s *Space) ContentWrite(t *Target) (why string, hold Hold) { return s.itemWrite(t, true, true) }

// itemWhy 同 ItemWrite，只要原因、不算要占的位（列表用）：停着服时不用为了算位去翻 mods、plugins 里的每个文件夹。
func (s *Space) itemWhy(t *Target) string {
	why, _ := s.itemWrite(t, false, false)
	return why
}

func (s *Space) itemWrite(t *Target, content, needHold bool) (why string, hold Hold) {
	if t.Rel == "" || t.RealRel == "" {
		return whyRoot, ""
	}
	if t.Link != "" {
		return whyLink, ""
	}
	if why := ownWhy(t.RealRel); why != "" {
		return why, ""
	}
	dir := t.IsDir()
	if dir {
		if why := s.containsOwn(t.RealRel); why != "" {
			return why, ""
		}
	}
	if !content {
		switch s.lanMain(t) {
		case ops.ProxyConfigSecret:
			return WhyLANSecret, ""
		case ops.ProxyConfigInline:
			return WhyLANInline, ""
		}
	}
	if s.levelBad || s.isWorld(t.RealRel) || (dir && s.worldContains(t.RealRel)) {
		if s.Running {
			if s.levelBad {
				return whyLevelLive, ""
			}
			return whyWorldLive, ""
		}
		hold = inst.FilesWorldHold
	}
	if (!dir && liveJar(t.RealRel)) || (dir && (s.Running || needHold) && jarZone(t.RealRel) && dirHasJar(t.Abs)) {
		if s.Running {
			return jarLiveWhy(t.RealRel, dir), ""
		}
		hold = hold.merge(inst.FilesJarHold)
	}
	return "", hold
}

func jarLiveWhy(realRel string, dir bool) string {
	what := "插件"
	if under(lower(realRel), "mods") {
		what = "模组"
	}
	switch {
	case !strings.Contains(realRel, "/") && !dir:
		return whyCoreLive
	case dir:
		return "服务器运行中，其中的" + what + "文件被占用，停止后方可重命名、移动或删除"
	}
	return "服务器运行中，" + what + "文件被占用，停止后方可修改"
}

// IntoWrite 能不能往文件夹 d 里放新东西（新建、上传、复制或移动进来、解压到这里）。
func (s *Space) IntoWrite(d *Target) (why string, hold Hold) {
	if !d.IsDir() {
		return whyNotDir, ""
	}
	if ownWhy(d.RealRel) != "" {
		return whyIntoOwn, ""
	}
	if s.levelBad || s.isWorld(d.RealRel) {
		if s.Running {
			if s.levelBad {
				return whyLevelLive, ""
			}
			return whyWorldLive, ""
		}
		return "", inst.FilesWorldHold
	}
	return "", ""
}

// NewName 在文件夹 d 里新起一个叫 name 的东西行不行：名字能在 Windows 上原样用、不是 MineDeck 保留的、
// 落点不是 MineDeck 自己的东西；开着服时不能新建存档文件夹。同名（只差大小写也算）的由调用方按需要处理（见 Sibling）。
func (s *Space) NewName(d *Target, name string) (why string, hold Hold) {
	if why := NameWhy(name); why != "" {
		return why, ""
	}
	rel := joinRel(d.RealRel, name)
	if lower(name) == lower(inst.CreatingMarker) || tmpsweep.IsOurs(name) || under(lower(rel), lower(StageDir)) {
		return whyReserved, ""
	}
	if ownWhy(rel) != "" {
		return whyReserved, ""
	}
	if s.levelBad || s.isWorld(rel) {
		if s.Running {
			if s.levelBad {
				return whyLevelLive, ""
			}
			return whyWorldLive, ""
		}
		return "", inst.FilesWorldHold
	}
	if liveJar(rel) && !s.Running {
		return "", inst.FilesJarHold
	}
	return "", ""
}

// ReadWhy t 能不能打开、下载、复制、压缩；不能返回原因。
func (s *Space) ReadWhy(t *Target) string {
	if !s.LAN {
		return ""
	}
	low := lower(t.RealRel)
	if under(low, ".minedeck") {
		return whyLANOwn
	}
	if under(low, "config/minedeck") {
		return whyLANBridge
	}
	if s.lanMain(t) == ops.ProxyConfigSecret {
		return WhyLANSecret
	}
	return ""
}

// lanNoRead 局域网设备读不到的位置（真实路径）：.minedeck 和 config/minedeck 里面的一切。
func lanNoRead(realRel string) bool {
	low := lower(realRel)
	return under(low, ".minedeck") || under(low, "config/minedeck")
}

// CopyWhy 能不能复制 t（局域网设备不能复制带转发密钥的配置：副本按文件身份认不出来，原文就漏出去了）。
func (s *Space) CopyWhy(t *Target) string {
	if why := s.ReadWhy(t); why != "" {
		return why
	}
	if s.lanMain(t) == ops.ProxyConfigInline {
		return WhyLANInline
	}
	return ""
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}
