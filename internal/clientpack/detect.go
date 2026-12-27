package clientpack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"minedeck/internal/linkmode"
	"minedeck/internal/modinfo"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
)

type Candidate struct {
	Profile
	ID            string `json:"id"`
	Name          string `json:"name"`
	Launcher      string `json:"launcher,omitempty"`
	Isolated      bool   `json:"isolated"`
	ModCount      int    `json:"modCount"`
	DisabledCount int    `json:"disabledCount"`
	WorldCount    int    `json:"worldCount"`
	Game          string `json:"-"`
	Descriptor    string `json:"-"`
}

type scanner struct {
	*Source
	ctx     context.Context
	found   []Candidate
	problem error
	visited int
}

func Discover(ctx context.Context, name string, folder bool) ([]Candidate, error) {
	s, err := Open(ctx, name, folder)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	sc := scanner{Source: s, ctx: ctx}
	sc.search(".", 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sc.found) > 128 || sc.visited > 512 {
		return nil, errors.New("游戏目录过多，请直接选择要转换的版本文件夹")
	}
	if len(sc.found) == 0 {
		if sc.archive != nil && (sc.problem == nil || sc.problem == errNoEnabledMods) && sc.multipleArchives() {
			return nil, errors.New("有多份内层压缩包，请单独选择要导入的文件")
		}
		if sc.problem != nil {
			return nil, sc.problem
		}
		return nil, ErrNoClient
	}
	return sc.found, nil
}

var ErrNoClient = errors.New("未找到客户端游戏文件夹，请选择带 mods 的游戏文件夹或版本文件夹")

var errNoEnabledMods = errors.New("未找到已启用的模组，请检查选择的版本或游戏目录")

// 找不到可用客户端时只看外层和包装文件夹的文件名，不递归解包，也不把资源包当成整合包。
func (sc *scanner) multipleArchives() bool {
	count := 0
	for _, f := range sc.archive.File {
		name := strings.ToLower(f.Name)
		if !f.Mode().IsRegular() || !(strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".mrpack")) {
			continue
		}
		if dir, base, ok := strings.Cut(name, "/"); ok && (strings.Contains(base, "/") || gameContentDir(dir)) {
			continue
		}
		count++
		if count == 2 {
			return true
		}
	}
	return false
}

func gameContentDir(low string) bool {
	switch low {
	case "assets", "libraries", "natives", "java", "jdk", "jre", "runtime", "pcl", "config", "logs", "resourcepacks", "shaderpacks", "saves", "overrides", "__macosx", "kubejs", "plugins", "backups", "mods", "versions":
		return true
	}
	return false
}

func (sc *scanner) search(dir string, depth int) {
	if depth > 4 || sc.ctx.Err() != nil || sc.visited > 512 {
		return
	}
	sc.visited++
	entries := sc.list(dir)
	var wrappers, roots []string
	game := false
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if !linkmode.IsPlainDirEntry(e) {
			if (low == ".minecraft" || low == "minecraft") && linkmode.IsLink(e.Type()) {
				sc.problem = fmt.Errorf("%s 是目录链接，请直接选择该文件夹", e.Name())
			}
			continue
		}
		sub := path.Join(dir, e.Name())
		switch low {
		case "mods", "versions":
			game = true
		case ".minecraft", "minecraft":
			roots = append(roots, sub)
		default:
			if !gameContentDir(low) {
				wrappers = append(wrappers, sub)
			}
		}
	}
	if game {
		sc.inspect(dir, entries)
	}
	for _, r := range roots {
		sc.search(r, depth+1)
	}
	// 本机目录只查启动器根与明确的 .minecraft，不能递归扫描用户的其它文件夹。
	if sc.archive != nil && !game && len(roots) == 0 {
		for _, r := range wrappers {
			sc.search(r, depth+1)
		}
	}
}

func (sc *scanner) inspect(dir string, entries []fs.DirEntry) {
	shared := sc.mods(dir, "")
	var profiles []string
	for _, e := range sc.list(path.Join(dir, "versions")) {
		if linkmode.IsPlainDirEntry(e) && winname.OK(e.Name()) {
			profiles = append(profiles, path.Join(dir, "versions", e.Name()))
		}
	}
	if len(profiles) > 256 {
		sc.problem = errors.New("版本过多，请直接选择版本文件夹")
		return
	}
	start := len(sc.found)
	sharedUsed := false
	for _, vdir := range profiles {
		if sc.ctx.Err() != nil || len(sc.found) > 128 {
			return
		}
		id := path.Base(vdir)
		file := path.Join(vdir, id+".json")
		p := sc.profile(file, path.Join(dir, "versions"))
		local := sc.mods(vdir, p.MC)
		mode, launcher := sc.mode(vdir)
		if mode == "custom" {
			sc.problem = fmt.Errorf("「%s」使用自定义游戏目录，请选择实际的游戏文件夹", id)
			continue
		}
		// HMCL 的全局设置不一定随客户端一起打包。两处都有模组时，两个候选都沿用该版本的描述。
		if mode == "" && launcher == "HMCL" && local.ModCount > 0 {
			if root := sc.mods(dir, p.MC); root.ModCount > 0 {
				sc.add(local, file, id, launcher, p, true)
				sc.add(root, file, id, launcher, p, false)
				sharedUsed = true
				continue
			}
		}
		if mode != "shared" && local.ModCount > 0 {
			sc.add(local, file, id, launcher, p, true)
			continue
		}
		if mode != "isolated" && (shared.ModCount > 0 || p.MC != "") && (p.Core != "" || p.Conflict != "") {
			root := sc.mods(dir, p.MC)
			if root.ModCount > 0 {
				sc.add(root, file, id, launcher, p, false)
				sharedUsed = true
			}
		}
	}
	if sharedUsed || shared.ModCount == 0 && len(sc.found) > start {
		return
	}
	label := path.Base(dir)
	if dir == "." {
		label = sc.label
	}
	if label == ".minecraft" || label == "minecraft" {
		label = path.Base(path.Dir(dir))
		if label == "." {
			label = sc.label
		}
	}
	// 版本目录可以被重命名，不能用 ZIP 文件名推断 Minecraft 版本。
	var files []string
	for _, e := range entries {
		// 分发清单的 addons 也能解析出加载器，但可能与已安装的版本不同。
		low := strings.ToLower(e.Name())
		if low == "server-manifest.json" || low == "manifest.json" || low == "modrinth.index.json" {
			continue
		}
		if !e.IsDir() && strings.HasSuffix(low, ".json") && len(files) < 64 {
			files = append(files, path.Join(dir, e.Name()))
		}
	}
	mmc := path.Join(path.Dir(dir), "mmc-pack.json")
	if dir == "." {
		mmc = "mmc-pack.json"
	}
	if p := ParseProfile(sc.read(mmc, 4<<20)); p.Core != "" || p.MC != "" {
		c := sc.mods(dir, p.MC)
		if c.ModCount > 0 {
			sc.add(c, mmc, label, "MultiMC", p, true)
			return
		}
	}
	before := len(sc.found)
	for _, name := range files {
		p := sc.profile(name, "")
		if p.Core == "" && p.MC == "" && p.Conflict == "" {
			continue
		}
		c := sc.mods(dir, p.MC)
		if c.ModCount > 0 {
			_, launcher := sc.mode(dir)
			sc.add(c, name, strings.TrimSuffix(path.Base(name), path.Ext(name)), launcher, p, true)
		}
	}
	if len(sc.found) == before && shared.ModCount > 0 {
		sc.add(shared, "", label, "", Profile{}, false)
	}
	if len(sc.found) == start && (shared.DisabledCount > 0 || len(profiles) > 0) && sc.problem == nil {
		sc.problem = errNoEnabledMods
	}
}

func (sc *scanner) add(c Candidate, file, label, launcher string, p Profile, isolated bool) {
	if p.Core == "" || p.MC == "" {
		sc.inferMods(c.Game, &p)
	}
	c.Profile = p
	c.ID = fmt.Sprintf("v%d", len(sc.found)+1)
	c.Name, c.Launcher, c.Descriptor, c.Isolated = label, launcher, file, isolated
	for _, d := range sc.list(path.Join(c.Game, "saves")) {
		if linkmode.IsPlainDirEntry(d) && sc.check(path.Join(c.Game, "saves", d.Name(), "level.dat")) == nil {
			if st, err := fs.Stat(sc.tree, path.Join(c.Game, "saves", d.Name(), "level.dat")); err == nil && FileLike(st.Mode()) {
				c.WorldCount++
			}
		}
	}
	sc.found = append(sc.found, c)
}

// ZIP 的只读文件系统区分大小写，使用与识别时相同的目录名。
func (sc *scanner) modsDir(dir string) string {
	for _, e := range sc.list(dir) {
		if linkmode.IsPlainDirEntry(e) && strings.EqualFold(e.Name(), "mods") {
			return path.Join(dir, e.Name())
		}
	}
	return path.Join(dir, "mods")
}

func (sc *scanner) mods(dir, mc string) Candidate {
	c := Candidate{Game: dir}
	count := func(folder string) {
		for _, e := range sc.list(folder) {
			if !FileLike(e.Type()) || !modinfo.IsJar(e.Name()) {
				continue
			}
			if e.Type() == fs.ModeIrregular && sc.check(path.Join(folder, e.Name())) != nil {
				continue
			}
			if strings.HasSuffix(strings.ToLower(e.Name()), ".disabled") {
				c.DisabledCount++
			} else {
				c.ModCount++
			}
		}
	}
	mods := sc.modsDir(dir)
	count(mods)
	if LegacyMods(mc) {
		count(path.Join(mods, mc))
	}
	return c
}

var legacyMC = regexp.MustCompile(`^1\.(7|8|9|10|11|12)(\.\d+)?$`)

func LegacyMods(mc string) bool { return legacyMC.MatchString(mc) }

func (sc *scanner) mode(dir string) (mode, launcher string) {
	read := func(rel string) []byte { return sc.read(path.Join(dir, rel), 1<<20) }
	if b := read("PCL/Setup.ini"); b != nil {
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(strings.Replace(line, ":", "=", 1), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "VersionArgumentIndieV2") {
				switch strings.ToLower(strings.TrimSpace(v)) {
				case "true", "1":
					return "isolated", "PCL"
				case "false", "0":
					return "shared", "PCL"
				}
			}
		}
		launcher = "PCL"
	}
	if read("modpack.cfg") != nil {
		return "isolated", "HMCL"
	}
	var cfg struct {
		RunningDirectory   *string
		OverrideProperties []string
	}
	if json.Unmarshal(read(".hmcl/config/instance-game-settings.json"), &cfg) == nil {
		for _, k := range cfg.OverrideProperties {
			if k == "runningDirectory" {
				if cfg.RunningDirectory != nil && strings.TrimSpace(*cfg.RunningDirectory) != "" {
					return "custom", "HMCL"
				}
				return "isolated", "HMCL"
			}
		}
		launcher = "HMCL"
	}
	var version struct {
		UsesGlobal  bool
		GameDir     string
		GameDirType any
	}
	if json.Unmarshal(read("hmclversion.cfg"), &version) == nil {
		if version.UsesGlobal {
			return "", "HMCL"
		}
		switch strings.ToUpper(fmt.Sprint(version.GameDirType)) {
		case "CUSTOM", "2":
			if version.GameDir != "" {
				return "custom", "HMCL"
			}
		case "VERSION_FOLDER", "1":
			return "isolated", "HMCL"
		case "ROOT_FOLDER", "0":
			return "shared", "HMCL"
		}
		launcher = "HMCL"
	}
	return "", launcher
}

func (sc *scanner) profile(file, versions string) Profile {
	var p Profile
	seen := map[string]bool{}
	current := file
	for depth := 0; current != ""; depth++ {
		if depth >= 8 || seen[current] {
			p.Conflict = "版本继承关系循环或层数过多"
			break
		}
		seen[current] = true
		d, ok := parseDescriptor(sc.read(current, 4<<20))
		if !ok {
			break
		}
		p.merge(d)
		if p.MC == "" && release.MatchString(d.ID) {
			p.game(d.ID, "id")
		}
		if versions == "" || !winname.OK(d.InheritsFrom) {
			break
		}
		current = path.Join(versions, d.InheritsFrom, d.InheritsFrom+".json")
	}
	if p.MC == "" && p.Core != "" {
		if b := sc.read(strings.TrimSuffix(file, ".json")+".jar", 48<<20); len(b) > 0 {
			if z, err := zipguard.NewReader(bytes.NewReader(b), int64(len(b)), zipguard.Default); err == nil {
				if r, err := z.Open("version.json"); err == nil {
					defer r.Close()
					var meta struct{ ID, Name string }
					if json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&meta) == nil {
						p.game(meta.ID, "JAR version.json")
						if p.MC == "" {
							p.game(meta.Name, "JAR version.json")
						}
					}
				}
			}
		}
	}
	return p
}

// 没有可用版本描述时，只采纳模组一致声明的加载器与精确游戏版本。
// 范围下界、整合包名称、Fabric API 的版本都不能当成游戏版本。
func (sc *scanner) inferMods(game string, p *Profile) {
	cores := map[string]bool{}
	versions := map[string]bool{}
	count := 0
	mods := sc.modsDir(game)
	for _, f := range sc.list(mods) {
		if count >= 64 || sc.budget <= 0 || sc.ctx.Err() != nil {
			break
		}
		if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), ".jar") {
			continue
		}
		count++
		b := sc.read(path.Join(mods, f.Name()), 16<<20)
		if len(b) == 0 {
			continue
		}
		z, err := zipguard.NewReaderContext(sc.ctx, bytes.NewReader(b), int64(len(b)), zipguard.Default)
		if err != nil {
			continue
		}
		m := modinfo.FromZip(z.File, f.Name(), int64(len(b)))
		switch m.Loader {
		case "forge", "neoforge", "fabric", "quilt":
			cores[m.Loader] = true
		}
		for _, d := range m.Deps {
			if d.ID != "minecraft" || !d.Required || d.Kind != "" {
				continue
			}
			ver := strings.TrimSpace(d.Range)
			switch {
			case strings.HasPrefix(ver, "[") && strings.HasSuffix(ver, "]"):
				ver = ver[1 : len(ver)-1]
			case m.Loader == "fabric":
				ver = strings.TrimPrefix(ver, "=")
			default:
				continue
			}
			if release.MatchString(ver) {
				versions[ver] = true
			}
		}
	}
	if p.Core == "" && len(cores) == 1 {
		for core := range cores {
			p.component(core, "", "模组声明")
		}
	}
	if p.MC == "" && len(versions) == 1 {
		for v := range versions {
			p.game(v, "模组声明")
		}
	}
}
