package inst

import (
	"archive/zip"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"minedeck/internal/linkmode"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
)

// 还原备份时从压缩包里认出世界（RestoreBackup 用）。
//
// 备份列表认得任何放进备份文件夹的 zip。MineDeck 自己做的里面只有世界；把整个服务器文件夹打成的包、别的工具做的备份，
// 里面还有 server.properties、名单、模组和配置。还原只换世界：先在这里认出包里哪个文件夹是世界，算出它的文件换到
// 现在的世界名下面以后各落到哪，别的文件一概不解。
//
// 不改已有世界和备份。少数卷的名称比较在独占的临时空目录内完成。
// internal/worldimport 有一套更细的识别，它依赖本包，这里用不了。

// worldRestore 一份备份里要还原的世界。
type worldRestore struct {
	from    string         // 世界在包里的文件夹，包里的写法
	entries []restoreEntry // 世界里的文件和文件夹，路径已经换到现在的世界名下面
	folders []string       // 要解进去的文件夹：现在的世界名，加上包里有的下界、末地
	skipped int            // 包里不属于世界、不还原的文件个数
}

// planWorldRestore 认出包里的世界，列出还原时要解的东西。level 是现在的世界名（见 LevelNameStrict）。
// 世界名和打包时不一样的，照现在的放：server.properties 不改，服务器开起来读的就是还原出来的这一份。
func planWorldRestore(files []*zip.File, level string, names restoreNames) (*worldRestore, error) {
	p, err := readBackupPack(files, names)
	if err != nil {
		return nil, err
	}
	from, err := p.pickWorld(level)
	if err != nil {
		return nil, err
	}
	return p.take(from, level)
}

// packEntry 包里的一项，path 见 packPath。
type packEntry struct {
	f    *zip.File
	path string
	dir  bool
}

// backupPack 一个包里的条目，和认世界要看的几样东西。文件夹用 worldKey 生成的比较键，"" 是包的最外层：
// Windows 和 Mac 默认的磁盘不分大小写，包里的 World 和现在的 world 是同一个文件夹。
type backupPack struct {
	names  restoreNames
	ents   []packEntry
	levels map[string]string    // 直接装着 level.dat 的文件夹 → 包里的写法
	props  map[string]*zip.File // 直接装着 server.properties 的文件夹 → 那个文件
	eula   map[string]bool      // 直接装着 eula.txt 的文件夹
	chunks map[string]bool      // 有区块文件的世界文件夹（见 chunkWorld）
}

func readBackupPack(files []*zip.File, names restoreNames) (*backupPack, error) {
	p := &backupPack{names: names, levels: map[string]string{}, props: map[string]*zip.File{}, eula: map[string]bool{}, chunks: map[string]bool{}}
	for _, f := range files {
		name, dir, err := packPath(f)
		if err != nil {
			return nil, err
		}
		if name == "" { // 「./」这一项：就是最外层自己
			continue
		}
		p.ents = append(p.ents, packEntry{f: f, path: name, dir: dir})
		if zipguard.MacMetadata(name, dir) {
			continue
		}
		folder := packDir(name)
		if dir {
			folder = name
		}
		if err := p.names.indexWorldName(folder); err != nil {
			return nil, err
		}
		if dir {
			continue
		}
		key := p.names.worldKey(folder)
		switch base := winname.Fold(path.Base(name)); base {
		case "LEVEL.DAT":
			if strings.Contains("/"+key+"/", "/.MINEDECK/") {
				continue // MineDeck 换地图时留下的旧世界，不是这台服务器在用的
			}
			// 只差大小写的两个文件夹落到 Windows、Mac 上是同一个：合起来解会把两个世界混在一起，挑一个又说不清挑的是哪个
			if prev, ok := p.levels[key]; ok && prev != folder {
				return nil, errSeveralWorlds(prev, folder)
			}
			p.levels[key] = folder
		case "SERVER.PROPERTIES":
			// Linux 上打的包里可能另有一份 Server.properties，服务端只认全小写的
			if p.props[key] == nil || path.Base(name) == "server.properties" {
				p.props[key] = f
			}
		case "EULA.TXT":
			p.eula[key] = true
		default:
			if w := chunkWorld(key); w != "" && strings.HasPrefix(base, "R.") {
				p.chunks[w] = true
			}
		}
	}
	return p, nil
}

// packPath 一项在包里的路径：反斜杠按分隔符算，去掉 ./ 和重复的斜杠。下面几种报错，整包都不还原，哪怕它不在世界里：
//   - 符号链接；
//   - 绝对路径，和绕回上一级的 ..；
//   - 盘符开头的绝对路径；在 Windows 上还要拒绝所有冒号，避免写入备用数据流；
//   - Windows 上有一段以点或空格结尾的：落盘时会去掉，world. 就成了 world，和认世界时比的对不上。
//
// 不用 path.Clean：other/../world/level.dat 化简以后看着就是世界里的文件，看不出它绕回过上一级。
func packPath(f *zip.File) (name string, dir bool, err error) {
	if f.Mode()&fs.ModeSymlink != 0 {
		return "", false, fmt.Errorf("备份内含符号链接: %s", f.Name)
	}
	// 按 GBK 写的名字先认出来：Mac 的磁盘不收不是 UTF-8 的名字，照原样写会停在一半
	n := zipguard.Name(f)
	// 有的工具写的文件夹条目以反斜杠结尾，又不带文件夹属性，标准库当它是文件
	dir = strings.HasSuffix(n, "/") || f.FileInfo().IsDir()
	bad := strings.HasPrefix(n, "/") || strings.ContainsRune(n, 0)
	var segs []string
	for _, s := range strings.Split(n, "/") {
		if s == "" || s == "." {
			continue
		}
		if s == ".." || len(segs) == 0 && len(s) == 2 && hasDrivePrefix(s) {
			bad = true
		}
		if runtime.GOOS == "windows" && (strings.Contains(s, ":") || strings.TrimRight(s, ". ") != s) {
			bad = true
		}
		segs = append(segs, s)
	}
	if bad || len(segs) == 0 && !dir {
		return "", false, fmt.Errorf("备份内含非法路径: %s", f.Name)
	}
	return strings.Join(segs, "/"), dir, nil
}

// packDir 上一级文件夹，已经在最外层时是空串。
func packDir(p string) string {
	return p[:max(strings.LastIndexByte(p, '/'), 0)]
}

// chunkWorld 区块文件（r.0.0.mca 这类）放在文件夹 dir 里时，是哪个世界的主世界；dir 不是放区块的返回空串。
// 主世界的在「世界/region」里，26.1 起在「世界/dimensions/minecraft/overworld/region」里。都是 winname.Fold 的写法。
func chunkWorld(dir string) string {
	w, ok := strings.CutSuffix(dir, "/REGION")
	if !ok {
		return ""
	}
	w, _ = strings.CutSuffix(w, "/DIMENSIONS/MINECRAFT/OVERWORLD")
	return w
}

// isWorld 文件夹 k 是不是一个世界：直接有 level.dat，或者有区块文件。只有区块的是还没存过盘，或者 level.dat 丢了。
// 不能只看有没有这个文件夹：外面那一层服务器文件夹可能正好和世界同名，主世界也可能只剩数据包。
//
// server.properties 和 eula.txt 都在的是服务器文件夹，里面就算误放了一张地图也不算。只有 server.properties 的说不准，照算：
// 地图作者会把它放在世界里，让人照着设（见 insideWorld）。
func (p *backupPack) isWorld(k string) bool {
	if p.props[k] != nil && p.eula[k] {
		return false
	}
	_, saved := p.levels[k]
	return saved || p.chunks[k]
}

// pickWorld 认出该还原哪个世界，返回它在包里的文件夹。先按名字找，都不在包里时，包里恰好只有一个世界的就是它。名字依次是：
//  1. 包里的 server.properties 写的世界（见 packedLevel）：打包时在用的就是它；
//  2. 现在的世界名：MineDeck 自己做的备份，没改过名字的都在这一步认出来。
//
// 名字正好对上一个单独的下界、末地的照用：原版的世界也可以起这样的名字。
func (p *backupPack) pickWorld(level string) (string, error) {
	worlds, dims := p.worlds()
	names := []string{level}
	if packed, ok := p.packedLevel(); ok {
		names = []string{packed, level}
	}
	for _, name := range names {
		if err := p.names.indexWorldName(name); err != nil {
			return "", err
		}
		key := p.names.worldKey(name)
		for _, w := range slices.Concat(worlds, dims) {
			if p.names.worldKey(w) == key {
				return w, nil
			}
		}
		if !p.isWorld(key) {
			continue // 不在包里，看下一个名字
		}
		// 在包里，却没有列成候选：没有 level.dat，或者是别的世界的下界、末地，或者套在别的世界里面。
		// 包里没有别的世界就用它；有的话不能拿别的顶替它，哪怕那一个和现在的世界同名
		if len(worlds) > 0 {
			return "", errSeveralWorlds(append(worlds, name)...)
		}
		return name, nil
	}
	// 只凭「包里唯一的世界」推断时，排除插件保存的地图模板。
	// 上面已经按明确的世界名匹配过，也保留了只有区块时的多候选保护。
	inPlugins := func(folder string) bool {
		return strings.Contains("/"+p.names.worldKey(folder), "/PLUGINS/")
	}
	worlds = slices.DeleteFunc(worlds, inPlugins)
	dims = slices.DeleteFunc(dims, inPlugins)
	switch {
	case len(worlds) > 1:
		return "", errSeveralWorlds(worlds...)
	case len(worlds) == 1 && worlds[0] == "":
		return "", errors.New("备份里的世界文件直接放在压缩包最外层，没有放在世界文件夹里，没有还原")
	case len(worlds) == 1:
		return worlds[0], nil
	case len(dims) > 0:
		return "", fmt.Errorf("备份里只有「%s」，没有主世界，没有还原", strings.Join(dims, "」「"))
	}
	return "", errors.New("备份里没有找到世界，没有还原")
}

func errSeveralWorlds(names ...string) error {
	shown := make([]string, len(names))
	for k, n := range names {
		shown[k] = cmp.Or(n, "压缩包最外层")
	}
	return fmt.Errorf("备份里有好几个世界（%s），认不出该还原哪一个，没有还原", tasks.ShortNames(shown, 5))
}

// packedLevel 包里的 server.properties 写的世界，在包里应该是哪个文件夹。只看包根上的那一份；读不了、大得不正常的当没有。
//
// 直接在服务器文件夹上打包，外面会多套一层。最外层恰好只有一个文件夹、没有别的东西时，把这一层当包根。
// 只剥这一层：最外层有两样以上，或者还要往里剥的，说不准哪一份 server.properties 才是，不猜。
func (p *backupPack) packedLevel() (string, bool) {
	root := ""
	if p.props[root] == nil {
		root = p.onlyTop()
	}
	f := p.props[p.names.worldKey(root)]
	if f == nil {
		return "", false
	}
	b, ok := readJarMeta(f)
	if !ok {
		return "", false
	}
	// 写了却不能照着用的（../x，指到外面），在用的那个世界不在包里，不猜成 world；没写、留空的才是 world
	if v := serverprops.JavaProps(b)["level-name"]; strings.TrimSpace(v) != "" && !SafeLevelName(v) {
		return "", false
	}
	return path.Join(root, levelNameOf(b)), true
}

// onlyTop 包的最外层恰好只有一样东西时，返回它的名字，有两样以上时返回空串。
func (p *backupPack) onlyTop() string {
	only := ""
	for _, e := range p.ents {
		if zipguard.MacMetadata(e.path, e.dir) {
			continue
		}
		top, _, _ := strings.Cut(e.path, "/")
		if only != "" && p.names.worldKey(top) != p.names.worldKey(only) {
			return ""
		}
		only = top
	}
	return only
}

// worlds 按装着 level.dat 的文件夹认出包里有哪几个世界（包里的写法；"" 是包的最外层）：
//   - 套在别的世界里面的不算，那是玩家、模组在世界里放的副本；
//   - X_nether、X_the_end 算进 X，X 自己没有 level.dat、只有区块的也算。包里没有 X 的，是单独的下界、末地，另放进 dims。
func (p *backupPack) worlds() (worlds, dims []string) {
	found := map[string]bool{}
	for _, k := range slices.Sorted(maps.Keys(p.levels)) { // 排好序：报错里列出来的先后每次都一样
		if !p.isWorld(k) || p.insideWorld(k) {
			continue
		}
		name, main := p.levels[k], mainWorldOf(k)
		if !p.isWorld(main) {
			dims = append(dims, name)
			continue
		}
		if found[main] {
			continue
		}
		found[main] = true
		if orig, ok := p.levels[main]; ok {
			name = orig
		} else {
			name = name[:len(name)-(len(k)-len(main))] // 去掉后缀。后缀都是 ASCII，换大小写不改变长度
		}
		worlds = append(worlds, name)
	}
	return worlds, dims
}

// mainWorldOf k 叫 X_nether、X_the_end 时返回 X，否则返回 k 自己（都是 winname.Fold 的写法）。
func mainWorldOf(k string) string {
	for _, s := range worldSuffixes[1:] {
		if main, ok := strings.CutSuffix(k, winname.Fold(s)); ok {
			return main
		}
	}
	return k
}

// insideWorld 文件夹 k 是不是套在包里另一个世界（或者它的下界、末地文件夹）里面。
//
// 外面那一层是世界、又有 server.properties 的，也可能是误放了地图的服务器文件夹，里面套着的才是世界。
// 这种不算套在里面：两边都当世界列出来，名字对不上时按有好几个世界办，不会拿整个服务器文件夹去换掉现在的世界。
func (p *backupPack) insideWorld(k string) bool {
	for k != "" {
		k = packDir(k)
		for _, w := range []string{k, mainWorldOf(k)} {
			if p.isWorld(w) && p.props[w] == nil {
				return true
			}
		}
	}
	return false
}

// take 列出世界 from 的三个文件夹里的东西，换到现在的世界名 level 下面。
func (p *backupPack) take(from, level string) (*worldRestore, error) {
	into := map[string]string{} // 世界的三个文件夹：包里的 → 现在的
	for _, s := range worldSuffixes {
		into[p.names.worldKey(from+s)] = level + s
	}
	r := &worldRestore{from: from}
	files := 0                                              // 主世界里的
	depth := strings.Count(p.names.worldKey(from), "/") + 1 // 世界名里的反斜杠也算分隔符，和 into 的写法一致
	for _, e := range p.ents {
		// 按段数切，不按字节数切：换大小写会改变个别字符的字节长度
		segs := strings.SplitN(e.path, "/", depth+1)
		folder := ""
		if len(segs) > depth || len(segs) == depth && e.dir {
			folder = into[p.names.worldKey(strings.Join(segs[:depth], "/"))]
		}
		if folder == "" {
			if !e.dir {
				r.skipped++
			}
			continue
		}
		if !e.dir {
			if err := checkReadable(e.f); err != nil {
				return nil, err
			}
			if folder == level {
				files++
			}
		}
		target := path.Join(folder, strings.Join(segs[depth:], "/"))
		r.entries = append(r.entries, restoreEntry{f: e.f, name: target, dir: e.dir, checkSelf: e.dir})
		if !slices.Contains(r.folders, folder) {
			r.folders = append(r.folders, folder)
		}
	}
	// 兜底：认出来的世界本来都有文件，走不到这里。留着它，是因为后面会先删掉旧世界，前面但凡认错一点、一个文件都没取到，
	// 就成了旧世界删了、什么也没还原
	if files == 0 {
		return nil, fmt.Errorf("备份里的世界「%s」是空的，没有还原", from)
	}
	if err := checkClash(r.entries, p.names); err != nil {
		return nil, err
	}
	return r, nil
}

// 旧压缩工具的 ASCII 回退名可能相同，Unicode Path 扩展却指定不同落点。
// 只有原名和解码后的名称都相同，才按同一份文件重复打包处理。nil 表示目录。
func sameBackupSource(a, b *zip.File) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Name == b.Name && zipguard.Name(a) == zipguard.Name(b)
}

// checkClash 换名以后有没有撞在一起的：包里两个不同的文件落到同一个位置，解的时候后一个会悄悄盖掉前一个；
// 同一个位置既是文件又是文件夹，要到删了旧世界以后才解不出来。Linux 上 World 和 world 可以是两个文件夹，合到一起就会这样。
// 写法一模一样出现两次的，是同一个文件打了两遍，照旧以后一个为准。
func checkClash(ents []restoreEntry, names restoreNames) error {
	type destination struct {
		name   string
		source *zip.File
	}
	seenDirs := map[string]bool{}
	taken := map[string][]destination{}
	// source 为 nil 表示需要一个目录。旧版文件系统上，候选键相同的多个名称仍可能分别保存。
	record := func(name string, source *zip.File) (bool, error) {
		if source == nil {
			if seenDirs[name] {
				return true, nil
			}
			seenDirs[name] = true
		}
		key := names.candidate(name)
		for _, prev := range taken[key] {
			same, err := names.samePath(name, prev.name)
			if err != nil {
				return false, fmt.Errorf("检查备份落点失败: %s（%w）", name, err)
			}
			if !same {
				continue
			}
			if !sameBackupSource(source, prev.source) {
				return false, fmt.Errorf("备份里有不同的内容会还原到同一个位置（%s），没有还原", name)
			}
			return true, nil
		}
		taken[key] = append(taken[key], destination{name, source})
		return false, nil
	}
	for _, e := range ents {
		if err := names.checkName(e.name); err != nil {
			return err
		}
		dir := e.name
		if !e.dir {
			if _, err := record(e.name, e.f); err != nil {
				return err
			}
			dir = packDir(dir)
		}
		for ; dir != ""; dir = packDir(dir) {
			seen, err := record(dir, nil)
			if err != nil {
				return err
			}
			if seen {
				break
			}
		}
	}
	return nil
}

// checkReadable 加了密码的、压缩方式不认识的，标准库解不开。看文件清单就知道，不等删了旧世界才发现。
func checkReadable(f *zip.File) error {
	if f.Flags&0x1 != 0 {
		return errors.New("备份压缩包加了密码，没有还原")
	}
	if f.Method != zip.Store && f.Method != zip.Deflate {
		return fmt.Errorf("备份压缩包用了不支持的压缩方式（%s：方式 %d），没有还原", f.Name, f.Method)
	}
	return nil
}

// checkWorldFolders 要解进去的世界文件夹，和它上面的各级（worlds/main 的 worlds），删旧世界之前看一遍，这几种就停下：
//   - 指向别处的链接。用 Lstat，不跟过去：断掉的链接用 Stat 看是「不存在」，放过去以后旧世界删了，文件夹才建不出来；
//   - 普通文件：旧世界只认文件夹、删的也只是文件夹，删完了才发现这里建不了文件夹，世界就没了。
func checkWorldFolders(dir string, folders []string) error {
	for _, folder := range folders {
		segs := strings.Split(folder, "/")
		for k := range segs {
			rel := strings.Join(segs[:k+1], "/")
			st, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
			switch {
			case errors.Is(err, fs.ErrNotExist):
			case err != nil:
				return fmt.Errorf("看不了服务器文件夹里的「%s」，没有还原：%w", rel, err)
			case linkmode.IsLink(st.Mode()):
				return fmt.Errorf("服务器文件夹里的「%s」是指向别处的链接，没有还原", rel)
			case !st.IsDir():
				return fmt.Errorf("服务器文件夹里的「%s」是一个文件，不是文件夹，没有还原", rel)
			}
		}
	}
	return nil
}
