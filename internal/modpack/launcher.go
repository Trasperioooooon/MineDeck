package modpack

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"minedeck/internal/clientpack"
	"minedeck/internal/winname"
)

const (
	FormatMCBBS      = "mcbbs"
	FormatHMCL       = "hmcl"
	FormatHMCLServer = "hmcl-server"
)

// 这几种清单分发的是客户端文件，先交转换工具处理，不能直接写进服务器。
func (p *Pack) NeedsConversion() bool {
	return p.Format == FormatMCBBS || p.Format == FormatHMCL || p.Format == FormatHMCLServer
}

type launcherMeta struct {
	Name, Version, Description, FileAPI string
	Addons                              []struct{ ID, Version string }
	Files                               []struct {
		Type, Path, Hash  string
		ProjectID, FileID int64
		Force             bool
	}
}

// HMCL 安装后会在版本目录保留分发清单。此时应读取同层的 mods、config。
func (l zipLayout) installedClient(files []*zip.File, dir string) bool {
	if lv := l[dir]; lv != nil {
		for d := range lv.dirs {
			if strings.EqualFold(d, "mods") {
				return hasVersionProfile(files, dir)
			}
		}
	}
	return false
}

// 版本文件夹可能在压缩前改过名，限量读取同层 JSON，按内容识别版本描述。
func hasVersionProfile(files []*zip.File, dir string) bool {
	budget := indexSniffMax
	for _, f := range files {
		base, ok := relUnder(zipNameOf(f), dir)
		if !ok || strings.Contains(base, "/") || !strings.HasSuffix(base, ".json") || !f.Mode().IsRegular() {
			continue
		}
		if _, index := indexKind(base); index || base == "server-manifest.json" {
			continue
		}
		if f.UncompressedSize64 > 4<<20 {
			continue
		}
		cost := max(int64(f.UncompressedSize64), indexSniffMin)
		if cost > budget {
			break
		}
		budget -= cost
		raw, err := readZipEntry(f, 4<<20)
		if err == nil {
			if p := clientpack.ParseProfile(raw); p.MC != "" || p.Core != "" || p.Conflict != "" {
				return true
			}
		}
	}
	return false
}

// launcherIndex 限于原有的包装层，不能把模组私有目录里的同名文件认成整合包。
// HMCL 同时写 MCBBS 和兼容的 CurseForge 清单，必须先收齐这一层再判定。
func launcherIndex(file string, files []*zip.File, l zipLayout) (*Pack, error) {
	groups := map[string]map[string]*zip.File{}
	deep := l.wrapped()
	for _, f := range files {
		if !f.Mode().IsRegular() {
			continue
		}
		n := zipNameOf(f)
		dir, base := path.Split(n)
		dir = strings.TrimSuffix(dir, "/")
		if base == "pack.json" && path.Base(dir) == "minecraft" {
			dir = path.Dir(dir)
			if dir == "." {
				dir = ""
			}
			base = "minecraft/pack.json"
		}
		switch base {
		case "manifest.json", "modrinth.index.json", "mcbbs.packmeta", "server-manifest.json", "modpack.json", "minecraft/pack.json":
		default:
			continue
		}
		if dir != "" {
			if _, _, ok := wrapperLevel(dir+"/index", deep); !ok || l.looksLikeServer("") {
				continue
			}
		}
		if groups[dir] == nil {
			groups[dir] = map[string]*zip.File{}
		}
		if groups[dir][base] == nil {
			groups[dir][base] = f
		}
	}
	var result *Pack
	budget := indexSniffMax
	for dir, g := range groups {
		if dir != "" {
			root := groups[""]
			if root["modrinth.index.json"] != nil || root["manifest.json"] != nil || root["mcbbs.packmeta"] != nil || root["server-manifest.json"] != nil || root["modpack.json"] != nil && root["minecraft/pack.json"] != nil {
				continue
			}
		}
		kind, meta := FormatMCBBS, g["mcbbs.packmeta"]
		if meta == nil && g["server-manifest.json"] != nil {
			kind, meta = FormatHMCLServer, g["server-manifest.json"]
		}
		if meta == nil && g["modpack.json"] != nil && g["minecraft/pack.json"] != nil {
			kind, meta = FormatHMCL, g["modpack.json"]
		}
		legacy := meta == nil
		if legacy {
			meta = g["manifest.json"]
		}
		if meta == nil {
			continue
		}
		cost := max(int64(meta.UncompressedSize64), indexSniffMin)
		if cost > budget || meta.UncompressedSize64 > uint64(indexSniffMax) {
			if legacy {
				continue
			}
			return nil, errors.New("启动器整合包清单过大")
		}
		budget -= cost
		raw, err := readZipEntry(meta, cost)
		raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
		if legacy && !bytes.Contains(raw, []byte(`"addons"`)) {
			continue
		}
		if l.installedClient(files, dir) {
			return nil, unrecognizedPackError()
		}
		var m launcherMeta
		if err != nil || json.Unmarshal(raw, &m) != nil || legacy && len(m.Addons) == 0 {
			if legacy {
				continue
			}
			return nil, fmt.Errorf("无法读取整合包清单 %s", path.Base(meta.Name))
		}
		if result != nil || g["modrinth.index.json"] != nil || g["mcbbs.packmeta"] != nil && g["server-manifest.json"] != nil {
			return nil, errors.New("存在多份不同的整合包清单，请只保留一份")
		}
		p := &Pack{Format: kind, Name: m.Name, Version: m.Version, Summary: m.Description, ZipPath: file, Root: dir, OverrideDirs: []string{joinRoot(dir, "overrides")}}
		if kind == FormatHMCL {
			raw, err = readZipEntry(g["minecraft/pack.json"], 4<<20)
			if err != nil {
				return nil, errors.New("无法读取 HMCL 游戏版本描述")
			}
			p.OverrideDirs = []string{joinRoot(dir, "minecraft")}
		}
		profile := clientpack.ParseProfile(raw)
		if profile.Conflict != "" {
			return nil, errors.New(profile.Conflict)
		}
		p.MC, p.Core, p.Loader = profile.MC, profile.Core, profile.Loader
		if p.MC == "" || p.Core == "" {
			return nil, errors.New("启动器整合包缺少游戏版本或加载器信息")
		}
		if err := applyLauncherFiles(p, m, files); err != nil {
			return nil, err
		}
		if cf := g["manifest.json"]; kind == FormatMCBBS && cf != nil && !legacy {
			other, err := parseCurseForge(file, cf, dir)
			if err != nil {
				return nil, fmt.Errorf("兼容清单有误：%w", err)
			}
			if p.MC != other.MC || p.Core != other.Core || p.Loader != "" && other.Loader != "" && p.Loader != other.Loader {
				return nil, errors.New("MCBBS 与 CurseForge 清单的游戏版本或加载器不一致")
			}
			if p.Loader == "" {
				p.Loader = other.Loader
			}
			seen := map[[2]int64]bool{}
			for _, r := range p.CFRefs {
				seen[[2]int64{r.ProjectID, r.FileID}] = true
			}
			for _, r := range other.CFRefs {
				key := [2]int64{r.ProjectID, r.FileID}
				if !seen[key] {
					seen[key] = true
					p.CFRefs = append(p.CFRefs, r)
				}
			}
		}
		result = p
	}
	return result, nil
}

func applyLauncherFiles(p *Pack, m launcherMeta, files []*zip.File) error {
	present := map[string]bool{}
	for _, f := range files {
		rel, err := EntryRel(f, p.OverrideDirs[0])
		if err != nil {
			return err
		}
		if rel == "" {
			continue
		}
		key := winname.Fold(rel)
		if present[key] {
			return fmt.Errorf("整合包内有重复的覆盖文件：%s", rel)
		}
		present[key] = true
	}
	p.OverrideHashes = map[string]string{}
	for _, f := range m.Files {
		if f.Type == "curse" {
			if f.ProjectID <= 0 || f.FileID <= 0 {
				return errors.New("MCBBS 的 CurseForge 文件编号无效")
			}
			p.CFRefs = append(p.CFRefs, CFRef{ProjectID: f.ProjectID, FileID: f.FileID, Required: f.Force})
			continue
		}
		if f.Type != "" && f.Type != "addon" {
			return fmt.Errorf("暂不支持整合包文件类型 %q", f.Type)
		}
		rel, err := safeRelPath(f.Path)
		if err != nil || !winname.PathOK(rel) {
			return errors.New("整合包文件清单包含无效路径")
		}
		key := winname.Fold(rel)
		if !present[key] {
			// 更新地址属于启动器，不能将它当作可直接下载的模组文件。
			return fmt.Errorf("整合包缺少 %s，请先用启动器补齐，再选择客户端游戏文件夹", rel)
		}
		if f.Hash != "" {
			b, err := hex.DecodeString(f.Hash)
			if err != nil || len(b) != 20 {
				return fmt.Errorf("文件校验值无效：%s", rel)
			}
			p.OverrideHashes[key] = f.Hash
		}
	}
	if len(present) == 0 && len(p.CFRefs) == 0 && m.FileAPI != "" {
		return errors.New("这是启动器更新清单，请在启动器内安装后再选择游戏文件夹")
	}
	return nil
}
