// Package mcdr 只读识别已经存在的 MCDReforged（MCDR）目录。
//
// 不安装 Python，不下载 MCDR，不启动它的进程，不改 config.yml / permission.yml，
// 也不把 !! 指令接进操作层。permission.yml 只看 default_level，不读玩家名单。
// 认出来只是为了告诉界面：MineDeck 仍直接启动游戏核心，MCDR 的插件这次不会加载。
// 范围见 docs/设计与参考/MCDR探索.md。
package mcdr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	// WhereSelf 服务器目录自己就是 MCDR 工作目录（working_directory 为 .）。
	WhereSelf = "self"
	// WhereParent 上一级是 MCDR 根，working_directory（含缺省默认值 server）指向这台服务器的目录。
	WhereParent = "parent"
	// WhereRoot 当前目录是 MCDR 根，但 working_directory 不是这里（游戏文件在下一级、缺省指向 server，或路径不安全）。
	WhereRoot = "root"

	defaultWorkingDir = "server"
	configName        = "config.yml"
	permName          = "permission.yml"
	maxFileRead       = 256 << 10
)

// ErrAdoptBlock 选中的目录是 MCDR 根目录、而游戏服务端在别处时返回的基础错误，供 errors.Is 判断。
var ErrAdoptBlock = errors.New("MCDR 根目录拦截")

type blockError struct {
	msg string
}

func (e *blockError) Error() string { return e.msg }
func (e *blockError) Unwrap() error { return ErrAdoptBlock }

var errNotRegular = errors.New("not a regular file")

// errReplaced Lstat 与 Open 之间文件被替换（如编辑器原子重命名保存）。
var errReplaced = errors.New("file replaced between Lstat and Open")

// pluginCap 每个插件目录最多看这么多项，总数也到此为止。超出时 PluginsAtLeast 为 true。
var pluginCap = 400

// readHook 测试用：每次实际打开磁盘文件或列目录时调一次，用来核对缓存命中时不重复读盘。
var readHook func()

// handlerRe MCDR 自带的 handler 都以 _handler 结尾（vanilla_handler、bukkit14_handler 等）。
// custom_handlers 里登记的自定义 handler 名字由 get_name() 决定，不一定以 _handler 结尾；这里有意不放宽，漏判比误判安全。
var handlerRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}_handler$`)

// underscoreHandlers 名字中间带下划线的内置 handler（MCDR 官方文档列出的）。只单独认这几个名字，
// 不把 handlerRe 放宽成允许任意下划线，免得把别的程序碰巧写了 xx_yy_handler 的 config.yml 认成 MCDR。
var underscoreHandlers = map[string]bool{"cat_server_handler": true}

func isHandlerName(s string) bool { return handlerRe.MatchString(s) || underscoreHandlers[s] }

// Info 只读识别结果。调用方只在认出来时挂上；零值不要写进 JSON。
type Info struct {
	Where            string `json:"where"`
	WorkingDirectory string `json:"workingDirectory,omitempty"` // 相对 MCDR 根，已确认没有跳出该目录
	Handler          string `json:"handler,omitempty"`
	Plugins          int    `json:"plugins,omitempty"`
	PluginsAtLeast   bool   `json:"pluginsAtLeast,omitempty"` // Plugins 是上限，实际可能更多
	HasPermission    bool   `json:"hasPermission,omitempty"`  // 只有 permission.yml 里有 default_level，不含玩家名单
	Note             string `json:"note"`
}

type parsed struct {
	working    string
	workingSet bool
	handler    string
	pluginRels []string
}

// effectiveWorking MCDR 没写 working_directory 时默认指向 server，而不是当前文件夹。
func (p parsed) effectiveWorking() string {
	if p.workingSet && strings.TrimSpace(p.working) != "" {
		return p.working
	}
	return defaultWorkingDir
}

// Inspect 看 serverDir 自己，以及它的上一级，是不是 MCDR 布局。
// serverDir 必须是绝对路径。不写文件，不跟随符号链接或指到目录外的路径，只看 permission.yml 的 default_level、不读名单。
func Inspect(serverDir string) *Info {
	return inspectCore(serverDir, nil)
}

func inspectCore(serverDir string, w *watchSet) *Info {
	serverDir = cleanAbs(serverDir)
	if serverDir == "" {
		return nil
	}
	if p, ok := loadWithWatch(serverDir, w); ok {
		return describeRoot(serverDir, p, w)
	}
	parent := filepath.Dir(serverDir)
	if parent == serverDir {
		return nil
	}
	p, ok := loadWithWatch(parent, w)
	if !ok {
		return nil
	}
	rel, safe := safeRel(p.effectiveWorking())
	if !safe || rel == "." || !pointsAt(parent, rel, serverDir) {
		return nil
	}
	info := baseInfo(parent, p, w)
	info.Where = WhereParent
	info.WorkingDirectory = rel
	info.Note = parentNote
	return info
}

// AdoptBlock 选中的文件夹是 MCDR 根、而游戏服务端在别处（包括未写 working_directory 时默认指向 server）时，
// 返回带 ErrAdoptBlock 的接管拦截错误。不是这种情况（根本不是 MCDR，或 working_directory 为 .）返回 nil。
func AdoptBlock(dir string) error {
	dir = cleanAbs(dir)
	if dir == "" {
		return nil
	}
	p, ok := loadWithWatch(dir, nil)
	if !ok {
		return nil
	}
	rel, safe := safeRel(p.effectiveWorking())
	if !safe {
		return &blockError{msg: "这个文件夹是 MCDReforged（MCDR）的根目录，但 config.yml 里的 working_directory 指向了文件夹外面。MineDeck 不会顺着它去读别的路径，也不会安装或启动 MCDR。请直接选择游戏服务端所在的文件夹"}
	}
	if rel == "." {
		return nil
	}
	_, kind := checkSubdir(dir, rel, nil)
	switch kind {
	case subdirOK:
		if !p.workingSet {
			return &blockError{msg: fmt.Sprintf("这个文件夹是 MCDReforged（MCDR）的根目录，不是游戏服务端本身。config.yml 未写 working_directory，默认指向「%s」。请改选那个文件夹再接管。MineDeck 目前不会安装或启动 MCDR，接管后仍直接启动游戏核心", displayRel(rel))}
		}
		return &blockError{msg: fmt.Sprintf("这个文件夹是 MCDReforged（MCDR）的根目录，不是游戏服务端本身。游戏文件在「%s」。请改选那个文件夹再接管。MineDeck 目前不会安装或启动 MCDR，接管后仍直接启动游戏核心", displayRel(rel))}
	case subdirSymlink:
		return &blockError{msg: fmt.Sprintf("这个文件夹是 MCDReforged（MCDR）的根目录，working_directory（%s）是符号链接。MineDeck 不跟随链接。请直接选择游戏服务端所在的文件夹。MineDeck 目前不会安装或启动 MCDR", displayRel(rel))}
	default:
		if !p.workingSet {
			return &blockError{msg: fmt.Sprintf("这个文件夹是 MCDReforged（MCDR）的根目录，config.yml 未写 working_directory（默认 %s），在这里面找不到该文件夹。请直接选择游戏服务端所在的文件夹。MineDeck 目前不会安装或启动 MCDR", displayRel(rel))}
		}
		return &blockError{msg: fmt.Sprintf("这个文件夹是 MCDReforged（MCDR）的根目录，config.yml 里的 working_directory（%s）在这里面找不到。请直接选择游戏服务端所在的文件夹。MineDeck 目前不会安装或启动 MCDR", displayRel(rel))}
	}
}

// RootWorkingSubdir root 是 MCDR 根目录、working_directory（没写时默认 server）正好是它下面一层的一个子文件夹，
// 而且那个子文件夹在、不是符号链接时，返回子文件夹的名字；别的情况一律返回 false。只读 config.yml，不跟随链接。
// 给远程接管的路径检查用：Linux 远程只收 imports 下一级的文件夹，AdoptBlock 拦下 MCDR 根目录以后叫人改选的游戏文件夹在第二层。
func RootWorkingSubdir(root string) (string, bool) {
	root = cleanAbs(root)
	if root == "" {
		return "", false
	}
	p, ok := loadWithWatch(root, nil)
	if !ok {
		return "", false
	}
	rel, safe := safeRel(p.effectiveWorking())
	if !safe || rel == "." || strings.Contains(rel, "/") {
		return "", false
	}
	if _, kind := checkSubdir(root, rel, nil); kind != subdirOK {
		return "", false
	}
	return rel, true
}

const (
	selfNote   = "这是 MCDReforged（MCDR）工作目录。MineDeck 直接启动游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改，也不接入 !! 指令。"
	parentNote = "上一级文件夹是 MCDReforged（MCDR）根目录，working_directory 指向这里。MineDeck 直接启动游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改，也不接入 !! 指令。"
)

func describeRoot(dir string, p parsed, w *watchSet) *Info {
	info := baseInfo(dir, p, w)
	rel, safe := safeRel(p.effectiveWorking())
	if !safe {
		info.Where = WhereRoot
		info.Note = "这是 MCDReforged（MCDR）根目录，working_directory 指向了文件夹外面。MineDeck 不跟随这条路径，直接启动当前文件夹里的游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改。"
		return info
	}
	if rel == "." {
		info.Where = WhereSelf
		info.WorkingDirectory = "."
		info.Note = selfNote
		return info
	}
	info.Where = WhereRoot
	info.WorkingDirectory = rel
	if !p.workingSet {
		info.Note = "这是 MCDReforged（MCDR）根目录（未写 working_directory，默认指向「" + displayRel(rel) + "」）。MineDeck 直接启动当前文件夹里的游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改。"
		return info
	}
	info.Note = "这是 MCDReforged（MCDR）根目录，working_directory 指向「" + displayRel(rel) + "」。MineDeck 直接启动当前文件夹里的游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改。"
	return info
}

func baseInfo(root string, p parsed, w *watchSet) *Info {
	n, capped := countPlugins(root, p.pluginRels, w)
	return &Info{
		Handler:        p.handler,
		Plugins:        n,
		PluginsAtLeast: capped,
		HasPermission:  hasPermission(root, w),
	}
}

// loadWithWatch 读 dir 下的 config.yml：handler、start_command、plugin_directories 三样都要有才算 MCDR，缺一样就返回 false。
func loadWithWatch(dir string, w *watchSet) (parsed, bool) {
	cfgPath := filepath.Join(dir, configName)
	b, st, err := readLimitedStat(cfgPath, maxFileRead)
	w.record(cfgPath, st, err)
	if err != nil {
		return parsed{}, false
	}
	top := parseTop(string(b))
	var p parsed
	h, ok := top["handler"]
	if !ok || h.kind != ykScalar || !isHandlerName(h.scalar) {
		return parsed{}, false
	}
	p.handler = h.scalar
	stCmd, ok := top["start_command"]
	if !ok || !commandPresent(stCmd) {
		return parsed{}, false
	}
	pl, ok := top["plugin_directories"]
	if !ok {
		return parsed{}, false
	}
	switch pl.kind {
	case ykList:
		p.pluginRels = pl.list
	case ykScalar:
		if strings.TrimSpace(pl.scalar) == "" {
			return parsed{}, false
		}
		p.pluginRels = []string{pl.scalar}
	default:
		return parsed{}, false
	}
	if wd, ok := top["working_directory"]; ok && wd.kind == ykScalar && strings.TrimSpace(wd.scalar) != "" {
		p.workingSet = true
		p.working = wd.scalar
	}
	return p, true
}

func commandPresent(v yval) bool {
	switch v.kind {
	case ykScalar:
		return strings.TrimSpace(v.scalar) != ""
	case ykList:
		for _, s := range v.list {
			if strings.TrimSpace(s) != "" {
				return true
			}
		}
	}
	return false
}

func hasPermission(root string, w *watchSet) bool {
	permPath := filepath.Join(root, permName)
	b, st, err := readLimitedStat(permPath, 64<<10)
	w.record(permPath, st, err)
	if err != nil {
		return false
	}
	v, ok := parseTop(string(b))["default_level"]
	if !ok || v.kind != ykScalar {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v.scalar)) {
	case "guest", "user", "helper", "admin", "owner":
		return true
	default:
		return false
	}
}

type subdirKind byte

const (
	subdirMissing subdirKind = iota
	subdirSymlink
	subdirOK
)

// checkSubdir 逐段用 os.Lstat 校验 root 下的相对子目录 rel：拒绝符号链接（含中间路径段）与非目录，并顺带记录缓存监听。
func checkSubdir(root, rel string, w *watchSet) (os.FileInfo, subdirKind) {
	cur := filepath.Clean(root)
	var last os.FileInfo
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		w.record(cur, st, err)
		if err != nil {
			return nil, subdirMissing
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return st, subdirSymlink
		}
		if !st.IsDir() {
			return st, subdirMissing
		}
		last = st
	}
	if last == nil {
		return nil, subdirMissing
	}
	pinFileID(last)
	return last, subdirOK
}

// pinFileID 立即取下 os.Lstat 结果对应的文件标识。Windows 上 os.SameFile 对 Lstat 得到的 FileInfo
// 是按路径延迟打开去取卷号与文件号的；若等到 Open 之后再比，路径已指向替换后的新文件，会误判为同一个。
// 其他系统上标识随 Lstat 一起取到，这里只是一次廉价比较。
func pinFileID(st os.FileInfo) {
	if st != nil {
		_ = os.SameFile(st, st)
	}
}

func countPlugins(root string, rels []string, w *watchSet) (int, bool) {
	if len(rels) > 8 {
		rels = rels[:8]
	}
	seen := map[string]struct{}{}
	n := 0
	capped := false
	for _, raw := range rels {
		if n >= pluginCap {
			capped = true
			break
		}
		rel, ok := safeRel(raw)
		if !ok || rel == "." {
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if !inside(root, dir) {
			continue
		}
		key := dir
		if runtime.GOOS == "windows" {
			key = strings.ToLower(dir)
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		dirSt, kind := checkSubdir(root, rel, w)
		if kind != subdirOK {
			continue
		}
		ents, err := listCap(dir, dirSt, pluginCap)
		if err != nil {
			w.unusable()
			continue
		}
		if len(ents) >= pluginCap {
			capped = true
		}
		for _, e := range ents {
			if n >= pluginCap {
				capped = true
				break
			}
			name := e.Name()
			if name == "" || strings.HasPrefix(name, ".") || strings.EqualFold(name, "__pycache__") {
				continue
			}
			if isSymlink(e) {
				continue
			}
			low := strings.ToLower(name)
			if strings.HasSuffix(low, ".disabled") {
				continue
			}
			if e.IsDir() {
				subDir := filepath.Join(dir, name)
				subSt, subErr := os.Lstat(subDir)
				w.record(subDir, subSt, subErr)
				if subErr != nil || !subSt.IsDir() || subSt.Mode()&os.ModeSymlink != 0 {
					continue
				}
				meta := filepath.Join(subDir, "mcdreforged.plugin.json")
				metaSt, metaErr := os.Lstat(meta)
				w.record(meta, metaSt, metaErr)
				if metaErr == nil && metaSt.Mode().IsRegular() && inside(root, meta) {
					n++
				}
				continue
			}
			if !isRegularEntry(e) {
				continue
			}
			if strings.HasSuffix(low, ".py") || strings.HasSuffix(low, ".mcdr") || strings.HasSuffix(low, ".pyz") {
				n++
			}
		}
	}
	return n, capped
}

func isSymlink(e os.DirEntry) bool {
	if e.Type()&os.ModeSymlink != 0 {
		return true
	}
	if e.Type() != 0 {
		return false
	}
	info, err := e.Info()
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func isRegularEntry(e os.DirEntry) bool {
	if e.Type() != 0 {
		return false
	}
	info, err := e.Info()
	return err == nil && info.Mode().IsRegular()
}

func listCap(dir string, lstatInfo os.FileInfo, max int) ([]os.DirEntry, error) {
	if readHook != nil {
		readHook()
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fst.IsDir() || (lstatInfo != nil && !os.SameFile(lstatInfo, fst)) {
		return nil, errNotRegular
	}
	ents, err := f.ReadDir(max)
	if errors.Is(err, io.EOF) {
		// ReadDir(n>0) 对空目录返回 io.EOF：空插件目录是正常结果，不应让本次识别变成不可缓存。
		err = nil
	}
	return ents, err
}

// readLimitedStat 读普通文件前的安全校验：先 os.Lstat 拒绝命名管道（FIFO）、符号链接、目录、设备文件等非常规文件，
// os.Open 之后再 f.Stat() + os.SameFile 二次确认打开的句柄仍是同一个普通文件。
func readLimitedStat(p string, max int64) ([]byte, os.FileInfo, error) {
	st, err := os.Lstat(p)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, st, errNotRegular
	}
	pinFileID(st)
	if readHook != nil {
		readHook()
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, st, err
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, st, err
	}
	if !fst.Mode().IsRegular() {
		return nil, fst, errNotRegular
	}
	if !os.SameFile(st, fst) {
		// 打开瞬间被替换：不返回新文件的快照，watchSet.record 因此不缓存本次结果，下次重新检查。
		return nil, nil, errReplaced
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	return b, fst, err
}

func cleanAbs(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	return filepath.Clean(p)
}

// safeRel 只接受相对路径，且任何一段都不能是 ..。绝对路径、盘符、~ 都拒绝。
func safeRel(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || s == "./" || s == `.\` {
		return ".", true
	}
	if strings.ContainsAny(s, "\r\n\x00") || isAbsAny(s) || strings.HasPrefix(s, "~") {
		return "", false
	}
	s = strings.ReplaceAll(s, `\`, `/`)
	if strings.Contains(s, ":") {
		return "", false
	}
	var keep []string
	for _, p := range strings.Split(s, "/") {
		if p == "" || p == "." {
			continue
		}
		if p == ".." || strings.ContainsAny(p, `<>"|?*`) {
			return "", false
		}
		keep = append(keep, p)
	}
	if len(keep) == 0 {
		return ".", true
	}
	if len(keep) > 8 {
		return "", false
	}
	return strings.Join(keep, "/"), true
}

func isAbsAny(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '/' || s[0] == '\\' {
		return true
	}
	if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) {
		return true
	}
	return filepath.IsAbs(s)
}

func pointsAt(root, rel, serverDir string) bool {
	target := filepath.Join(root, filepath.FromSlash(rel))
	return sameDir(target, serverDir)
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	return runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func inside(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func displayRel(rel string) string {
	rel = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, rel)
	if len([]rune(rel)) > 80 {
		rel = string([]rune(rel)[:80]) + "…"
	}
	return rel
}
