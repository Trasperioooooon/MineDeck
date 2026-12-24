package serverpack

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"minedeck/internal/zipguard"
)

// 净化：找出工作区里服务端用不上的东西（启动器文件、纯客户端设置、纯资源包、光影）和要提成世界的存档。
// 只看不改：结果交给 BuildPlan，按用户的选项决定产物里放什么。名单来自原工具，样本专属的名字已去掉。

// Item 一个要去掉的文件或文件夹。
type Item struct {
	Path   string `json:"path"` // 相对工作区，斜杠分隔
	Reason string `json:"reason"`
	Size   int64  `json:"size"`
	Dir    bool   `json:"dir,omitempty"`
}

// ResourcePack 一个资源包：带 data/ 的（服务端数据包也放在里面）留着，纯资源的去掉。
type ResourcePack struct {
	Path      string   `json:"path"`
	Size      int64    `json:"size"`
	DataFiles int      `json:"dataFiles"`
	Spaces    []string `json:"spaces,omitempty"` // data/ 下的命名空间
	Keep      bool     `json:"keep"`
	Reason    string   `json:"reason"`
}

// World saves 里的一个存档（带 level.dat）。
type World struct {
	Dir  string `json:"dir"`  // saves 下的文件夹名
	Size int64  `json:"size"` // 去掉单机残留以后的大小
}

// Scan 净化的结果。
type Scan struct {
	Junk          []Item         `json:"junk"`
	ResourcePacks []ResourcePack `json:"resourcePacks"`
	Shaders       []Item         `json:"shaders"`
	Worlds        []World        `json:"worlds"`
	SavesDir      string         `json:"savesDir,omitempty"` // saves 文件夹实际的名字（大小写照磁盘）
	HasProps      bool           `json:"hasProps"`           // 工作区自带 server.properties
}

// rootJunkDirs 游戏目录根上整个去掉的文件夹（小写）。
var rootJunkDirs = map[string]string{
	"pcl":              "PCL 启动器的文件夹",
	"customskinloader": "客户端皮肤加载器的缓存和设置",
	"screenshots":      "截图",
	"logs":             "客户端的运行日志",
	"crash-reports":    "客户端的崩溃报告",
	".mixin.out":       "mixin 调试输出",
	"backups":          "客户端的本地备份",
	"downloads":        "启动器的下载",
	".fabric":          "Fabric 在客户端的缓存",
	"versions":         "启动器的版本文件夹",
	"libraries":        "启动器的依赖库",
	"assets":           "启动器的资源索引和缓存",
	"natives":          "客户端的本地库",
	"minemenu":         "MineMenu 轮盘菜单的客户端文件夹",
}

// modsJunkDirs mods 下面整个去掉的文件夹。
var modsJunkDirs = map[string]string{
	"mcef-libraries": "MCEF 浏览器的运行库（只在客户端用）",
	"mcef-cache":     "MCEF 浏览器的缓存",
}

// rootJunkFiles 游戏目录根上去掉的文件（小写）。整合包清单留在产物里会干扰服务端包的识别。
var rootJunkFiles = map[string]string{
	"hmclversion.cfg":         "HMCL 启动器的记录",
	"pcl.ini":                 "PCL 启动器的设置",
	"options.txt":             "客户端的画面和按键设置",
	"optionsof.txt":           "OptiFine 的客户端设置",
	"optionsshaders.txt":      "光影的客户端设置",
	"servers.dat":             "客户端的多人游戏服务器列表",
	"servers.dat_old":         "客户端的多人游戏服务器列表备份",
	"realms_persistence.json": "Realms 的客户端状态",
	"usercache.json":          "客户端的玩家缓存",
	"usernamecache.json":      "客户端的玩家名缓存",
	"launcher_profiles.json":  "启动器的配置",
	"modlist.html":            "启动器导出的模组列表",
	"modrinth.index.json":     "Modrinth 整合包的清单（留着会被当成客户端整合包）",
	"manifest.json":           "CurseForge 整合包的清单（留着会被当成客户端整合包）",
	"mcbbs.packmeta":          "MCBBS 整合包的清单（留着会被当成客户端整合包）",
	"server-manifest.json":    "HMCL 更新包的清单（留着会被当成客户端整合包）",
	"mmc-pack.json":           "MultiMC 的实例记录",
	"instance.cfg":            "MultiMC 的实例设置",
}

// resourcePackDirs 放资源包的几处（斜杠分隔，小写比对）。
var resourcePackDirs = []string{"resourcepacks", "config/paxi/resourcepacks", "global_packs/required_resources", "global_packs/optional_resources"}

// ScanStage 看一遍工作区。
func ScanStage(ctx context.Context, stageDir string) (*Scan, error) {
	sc := &Scan{}
	ents, err := os.ReadDir(stageDir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, low := e.Name(), strings.ToLower(e.Name())
		full := filepath.Join(stageDir, name)
		if e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		if e.IsDir() {
			switch {
			case low == "shaderpacks":
				size, _ := dirSize(full)
				sc.Shaders = append(sc.Shaders, Item{Path: name, Reason: "光影包（只在客户端用）", Size: size, Dir: true})
			case low == "saves":
				sc.SavesDir = name
				sc.Worlds = findWorlds(full)
			case low == "__macosx":
				size, _ := dirSize(full)
				sc.Junk = append(sc.Junk, Item{Path: name, Reason: "macOS 压缩时带的元数据", Size: size, Dir: true})
			default:
				if why, ok := rootJunkDirs[low]; ok {
					size, _ := dirSize(full)
					sc.Junk = append(sc.Junk, Item{Path: name, Reason: why, Size: size, Dir: true})
				}
			}
			continue
		}
		if low == "server.properties" {
			sc.HasProps = true
		}
		if why, ok := junkFile(low); ok {
			st, _ := e.Info()
			var size int64
			if st != nil {
				size = st.Size()
			}
			sc.Junk = append(sc.Junk, Item{Path: name, Reason: why, Size: size})
		}
	}
	if mods := filepath.Join(stageDir, "mods"); isDir(mods) {
		sub, _ := os.ReadDir(mods)
		for _, e := range sub {
			if why, ok := modsJunkDirs[strings.ToLower(e.Name())]; ok && e.IsDir() {
				size, _ := dirSize(filepath.Join(mods, e.Name()))
				sc.Junk = append(sc.Junk, Item{Path: "mods/" + e.Name(), Reason: why, Size: size, Dir: true})
			}
		}
	}
	for _, rp := range resourcePackDirs {
		dir, rel, ok := foldedDir(stageDir, rp)
		if !ok {
			continue
		}
		packs, err := scanResourcePacks(ctx, dir, rel)
		if err != nil {
			return nil, err
		}
		sc.ResourcePacks = append(sc.ResourcePacks, packs...)
	}
	sort.Slice(sc.Junk, func(i, j int) bool { return sc.Junk[i].Path < sc.Junk[j].Path })
	return sc, nil
}

func junkFile(low string) (string, bool) {
	if why, ok := rootJunkFiles[low]; ok {
		return why, true
	}
	switch {
	case low == ".ds_store" || low == "thumbs.db" || strings.HasPrefix(low, "._"):
		return "系统生成的缩略图和目录记录", true
	case strings.HasPrefix(low, ".hmcl"):
		return "HMCL 启动器的记录", true
	case (strings.HasPrefix(low, "plain craft launcher") || strings.HasPrefix(low, "hmcl")) && (strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, ".jar")):
		return "启动器程序", true
	}
	return "", false
}

// foldedDir 按不分大小写找工作区里的 rel（斜杠分隔），返回实际的路径和相对路径。
func foldedDir(root, rel string) (string, string, bool) {
	cur, actual := root, []string{}
	for _, seg := range strings.Split(rel, "/") {
		ents, err := os.ReadDir(cur)
		if err != nil {
			return "", "", false
		}
		found := ""
		for _, e := range ents {
			if e.IsDir() && e.Type()&fs.ModeSymlink == 0 && strings.EqualFold(e.Name(), seg) {
				found = e.Name()
				break
			}
		}
		if found == "" {
			return "", "", false
		}
		cur = filepath.Join(cur, found)
		actual = append(actual, found)
	}
	return cur, strings.Join(actual, "/"), true
}

func scanResourcePacks(ctx context.Context, dir, rel string) ([]ResourcePack, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []ResourcePack
	for _, e := range ents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		full := filepath.Join(dir, e.Name())
		rp := ResourcePack{Path: rel + "/" + e.Name()}
		spaces := map[string]bool{}
		note := func(name string) {
			name = strings.ReplaceAll(name, "\\", "/")
			if rest, ok := strings.CutPrefix(name, "data/"); ok && !strings.HasSuffix(name, "/") {
				rp.DataFiles++
				if ns, _, ok := strings.Cut(rest, "/"); ok && ns != "" {
					spaces[ns] = true
				}
			}
		}
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			continue
		case e.IsDir():
			_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !d.Type().IsRegular() {
					return nil
				}
				if st, err := d.Info(); err == nil {
					rp.Size += st.Size()
				}
				r, _ := filepath.Rel(full, p)
				note(filepath.ToSlash(r))
				return nil
			})
		case strings.HasSuffix(strings.ToLower(e.Name()), ".zip"):
			if st, err := e.Info(); err == nil {
				rp.Size = st.Size()
			}
			zr, err := zipguard.OpenContext(ctx, full, zipguard.Default)
			if err != nil {
				rp.Keep, rp.Reason = true, "压缩包打不开，按原样留着"
				out = append(out, rp)
				continue
			}
			for _, f := range zr.File {
				if f.Mode().IsRegular() {
					note(f.Name)
				}
			}
			zr.Close()
		default:
			continue // 不是资源包（说明文字之类），不动
		}
		for ns := range spaces {
			rp.Spaces = append(rp.Spaces, ns)
		}
		sort.Strings(rp.Spaces)
		if rp.DataFiles > 0 {
			rp.Keep, rp.Reason = true, fmt.Sprintf("带 %d 个服务端数据文件", rp.DataFiles)
		} else {
			rp.Reason = "纯资源包（只在客户端用）"
		}
		out = append(out, rp)
	}
	return out, nil
}

// worldResidue 存档里单机才有的东西，提成服务端的世界时去掉。
func worldResidue(rel string) bool {
	low := strings.ToLower(rel)
	first, _, _ := strings.Cut(low, "/")
	return first == "playerdata" || first == "stats" || first == "advancements" || low == "session.lock"
}

func findWorlds(saves string) []World {
	ents, err := os.ReadDir(saves)
	if err != nil {
		return nil
	}
	var out []World
	for _, e := range ents {
		if !e.IsDir() || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		dir := filepath.Join(saves, e.Name())
		if st, err := os.Lstat(filepath.Join(dir, "level.dat")); err != nil || !st.Mode().IsRegular() {
			continue
		}
		w := World{Dir: e.Name()}
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			r, _ := filepath.Rel(dir, p)
			if !worldResidue(filepath.ToSlash(r)) {
				if st, err := d.Info(); err == nil {
					w.Size += st.Size()
				}
			}
			return nil
		})
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out
}

func dirSize(dir string) (int64, int) {
	var size int64
	var n int
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if st, err := d.Info(); err == nil {
			size += st.Size()
			n++
		}
		return nil
	})
	return size, n
}
