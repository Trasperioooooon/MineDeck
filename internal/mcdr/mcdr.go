// Package mcdr 只读识别已经存在的 MCDReforged（MCDR）目录。
//
// 不安装 Python，不下载 MCDR，不启动它的进程，不改 config.yml / permission.yml，
// 也不把 !! 指令接进操作层。认出来只是为了告诉界面：MineDeck 仍直接启动游戏核心，
// MCDR 的插件这次不会加载。范围见 docs/设计与参考/MCDR探索.md。
package mcdr

import (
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
	// WhereParent 上一级是 MCDR 根，working_directory 指向这台服务器的目录。
	WhereParent = "parent"
	// WhereRoot 当前目录是 MCDR 根，但 working_directory 不是这里（游戏文件在下一级，或路径不安全）。
	WhereRoot = "root"
	// WhereUnset 有 MCDR 的 config.yml，但没有写 working_directory。
	WhereUnset = "unset"

	configName  = "config.yml"
	permName    = "permission.yml"
	maxFileRead = 256 << 10
)

// pluginCap 每个插件目录最多看这么多项，总数也到此为止。超出时 PluginsAtLeast 为 true。
var pluginCap = 400

// handlerRe MCDR 自带的 handler 都以 _handler 结尾（vanilla_handler、bukkit14_handler 等）。
var handlerRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}_handler$`)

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
	hasPlugins bool
	hasStart   bool
}

// Inspect 看 serverDir 自己，以及它的上一级，是不是 MCDR 布局。
// serverDir 必须是绝对路径。不写文件，不跟随指到目录外的路径，不读 permission.yml 里的名字。
func Inspect(serverDir string) *Info {
	serverDir = cleanAbs(serverDir)
	if serverDir == "" {
		return nil
	}
	if p, ok := load(serverDir); ok {
		return describeRoot(serverDir, p)
	}
	parent := filepath.Dir(serverDir)
	if parent == serverDir {
		return nil
	}
	p, ok := load(parent)
	if !ok || !p.workingSet {
		return nil
	}
	rel, safe := safeRel(p.working)
	if !safe || rel == "." || !pointsAt(parent, rel, serverDir) {
		return nil
	}
	info := baseInfo(parent, p)
	info.Where = WhereParent
	info.WorkingDirectory = rel
	info.Note = parentNote
	return info
}

// AdoptBlock 选中的文件夹是 MCDR 根、而游戏服务端在别处时，返回接管扫描用的错误。
// 不是这种情况（包括根本不是 MCDR、或 working_directory 就是这个文件夹）返回 nil。
func AdoptBlock(dir string) error {
	dir = cleanAbs(dir)
	if dir == "" {
		return nil
	}
	p, ok := load(dir)
	if !ok || !p.workingSet {
		return nil
	}
	rel, safe := safeRel(p.working)
	if !safe {
		return fmt.Errorf("这个文件夹是 MCDReforged（MCDR）的根目录，但 config.yml 里的 working_directory 指向了文件夹外面。MineDeck 不会顺着它去读别的路径，也不会安装或启动 MCDR。请直接选择游戏服务端所在的文件夹")
	}
	if rel == "." {
		return nil
	}
	target := filepath.Join(dir, filepath.FromSlash(rel))
	st, err := os.Lstat(target)
	if err != nil || !st.IsDir() {
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("这个文件夹是 MCDReforged（MCDR）的根目录，working_directory（%s）是符号链接。MineDeck 不跟随链接。请直接选择游戏服务端所在的文件夹。MineDeck 目前不会安装或启动 MCDR", displayRel(rel))
		}
		return fmt.Errorf("这个文件夹是 MCDReforged（MCDR）的根目录，config.yml 里的 working_directory（%s）在这里面找不到。请直接选择游戏服务端所在的文件夹。MineDeck 目前不会安装或启动 MCDR", displayRel(rel))
	}
	return fmt.Errorf("这个文件夹是 MCDReforged（MCDR）的根目录，不是游戏服务端本身。游戏文件在「%s」。请改选那个文件夹再接管。MineDeck 目前不会安装或启动 MCDR，接管后仍直接启动游戏核心", displayRel(rel))
}

const (
	selfNote   = "这是 MCDReforged（MCDR）的工作目录。MineDeck 直接启动游戏核心，不会启动 MCDR，!! 插件不会加载。不读取、不修改 permission.yml，也不会把 !! 指令交给 AI 助手或操作层。"
	parentNote = "上一级文件夹是 MCDReforged（MCDR）根目录，它的 working_directory 指向这里。MineDeck 直接启动游戏核心，不会启动 MCDR，!! 插件不会加载。不读取、不修改 permission.yml，也不会把 !! 指令交给 AI 助手或操作层。"
	unsetNote  = "这个文件夹里有 MCDReforged（MCDR）的 config.yml，但没有写 working_directory。MineDeck 按当前文件夹识别，直接启动游戏核心，不会启动 MCDR，!! 插件不会加载。不读取、不修改 permission.yml。"
)

func describeRoot(dir string, p parsed) *Info {
	info := baseInfo(dir, p)
	if !p.workingSet {
		info.Where = WhereUnset
		info.Note = unsetNote
		return info
	}
	rel, safe := safeRel(p.working)
	if !safe {
		info.Where = WhereRoot
		info.Note = "这个文件夹是 MCDReforged（MCDR）的根目录，working_directory 指向了文件夹外面。MineDeck 不跟随这条路径，直接启动当前文件夹里的游戏核心，不会启动 MCDR。"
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
	info.Note = "这个文件夹是 MCDReforged（MCDR）的根目录，working_directory 指向「" + displayRel(rel) + "」，不是当前文件夹。MineDeck 直接启动当前文件夹里的游戏核心，不会启动 MCDR，!! 插件不会加载。"
	return info
}

func baseInfo(root string, p parsed) *Info {
	n, capped := countPlugins(root, p.pluginRels)
	return &Info{
		Handler:        p.handler,
		Plugins:        n,
		PluginsAtLeast: capped,
		HasPermission:  hasPermission(root),
	}
}

func load(dir string) (parsed, bool) {
	b, err := readLimited(filepath.Join(dir, configName), maxFileRead)
	if err != nil {
		return parsed{}, false
	}
	top := parseTop(string(b))
	var p parsed
	h, ok := top["handler"]
	if !ok || h.kind != ykScalar || !handlerRe.MatchString(h.scalar) {
		return parsed{}, false
	}
	p.handler = h.scalar
	st, ok := top["start_command"]
	if !ok || !commandPresent(st) {
		return parsed{}, false
	}
	p.hasStart = true
	pl, ok := top["plugin_directories"]
	if !ok {
		return parsed{}, false
	}
	switch pl.kind {
	case ykList:
		p.hasPlugins = true
		p.pluginRels = pl.list
	case ykScalar:
		if strings.TrimSpace(pl.scalar) == "" {
			return parsed{}, false
		}
		p.hasPlugins = true
		p.pluginRels = []string{pl.scalar}
	default:
		return parsed{}, false
	}
	if w, ok := top["working_directory"]; ok && w.kind == ykScalar {
		p.workingSet = true
		p.working = w.scalar
	}
	return p, p.hasStart && p.hasPlugins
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

func hasPermission(root string) bool {
	b, err := readLimited(filepath.Join(root, permName), 64<<10)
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

func countPlugins(root string, rels []string) (int, bool) {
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
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		ents, err := listCap(dir, pluginCap)
		if err != nil {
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
				meta := filepath.Join(dir, name, "mcdreforged.plugin.json")
				if st, err := os.Lstat(meta); err == nil && st.Mode().IsRegular() && inside(root, meta) {
					n++
				}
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

func listCap(dir string, max int) ([]os.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(max)
}

func readLimited(p string, max int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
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
