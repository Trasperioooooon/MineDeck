package serverpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
)

// 客户端文件夹（PCL、HMCL、官方启动器、MultiMC 的游戏目录）的识别。只读，不改用户的文件。

var reMCInRange = regexp.MustCompile(`\b(\d{1,2}\.\d{1,2}(?:\.\d{1,2})?)\b`)

// ResolveGameDir 用户选的文件夹里，真正放 mods 的那一层：选的就是游戏目录（有 mods）的照用；
// 选的是 .minecraft、或者它外面那层，而 versions 下面只有一个带 mods 的版本隔离文件夹时用那个；有好几个时报错让用户直接选。
//
// 用户亲手选的文件夹本身可以是目录联接（把 .minecraft 挪到了别的盘），跟进去；里面的链接一律不跟（同 internal/worldimport、
// 接管已有服务器）。往下找的每一层都单独查是不是真文件夹：Lstat 只不跟最后一段，前面哪一层是联接都会被穿过去。
func ResolveGameDir(dir string) (string, error) {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", errors.New("找不到这个文件夹")
	}
	if linkmode.IsPlainDir(filepath.Join(dir, "mods")) {
		return dir, nil
	}
	var linked string // 因为是链接没进去的 .minecraft
	for _, cand := range []string{dir, filepath.Join(dir, ".minecraft"), filepath.Join(dir, "minecraft")} {
		if cand != dir && !linkmode.IsPlainDir(cand) {
			if st, err := os.Lstat(cand); err == nil && linkmode.IsLink(st.Mode()) && linked == "" {
				linked = filepath.Base(cand)
			}
			continue
		}
		versions := filepath.Join(cand, "versions")
		var hits []string
		if linkmode.IsPlainDir(versions) {
			vers, _ := os.ReadDir(versions)
			for _, v := range vers {
				if linkmode.IsPlainDirEntry(v) && linkmode.IsPlainDir(filepath.Join(versions, v.Name(), "mods")) {
					hits = append(hits, v.Name())
				}
			}
		}
		switch {
		case len(hits) == 1:
			return filepath.Join(versions, hits[0]), nil
		case len(hits) > 1:
			sort.Strings(hits)
			return "", fmt.Errorf("这里有 %d 个版本都带模组（%s），请直接选要转换的那个版本文件夹", len(hits), strings.Join(hits, "、"))
		}
		if cand != dir && linkmode.IsPlainDir(filepath.Join(cand, "mods")) {
			return cand, nil
		}
	}
	if linked != "" {
		return "", fmt.Errorf("这个文件夹里没有 mods。里面的 %s 是指向别处的链接（目录联接），不会跟进去找：请直接选 %s 本身", linked, linked)
	}
	return "", errors.New("这个文件夹里没有 mods，不像是装了模组的游戏文件夹")
}

// isDir 工作区（MineDeck 自己摆出来的）里的文件夹在不在。
func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// InspectFolder 认游戏文件夹的 Minecraft 版本和加载器：先看版本 JSON（启动器写的），再看 MultiMC 的 mmc-pack.json，
// 最后看模组自己的声明。认不全、或者写进 variables.txt 以后导入装不了的报错。
func InspectFolder(gameDir string) (PackInfo, error) {
	info := PackInfo{Format: FormatFolder, Name: filepath.Base(gameDir)}
	if strings.EqualFold(info.Name, ".minecraft") || strings.EqualFold(info.Name, "minecraft") {
		info.Name = filepath.Base(filepath.Dir(gameDir))
	}
	fromVersionJSON(gameDir, &info)
	if info.MC == "" || info.Core == "" {
		fromMMC(gameDir, &info)
	}
	if info.MC == "" || info.Core == "" {
		fromMods(filepath.Join(gameDir, "mods"), &info)
	}
	if info.Core == "" {
		return info, errors.New("认不出这个游戏文件夹用的是哪个模组加载器")
	}
	if info.MC == "" {
		return info, errors.New("认不出这个游戏文件夹的 Minecraft 版本")
	}
	if err := CheckDeclarable(info.Core, info.MC, info.Loader); err != nil {
		return info, err
	}
	return info, nil
}

func setLoader(info *PackInfo, core mcsrc.Core, ver string) {
	if core == "" {
		return
	}
	if info.Core == "" {
		info.Core = core
	}
	if info.Core == core && info.Loader == "" {
		info.Loader = strings.TrimSpace(ver)
	}
}

// fromVersionJSON 版本隔离文件夹里的 <名字>.json，或游戏目录下 versions/*/*.json（启动器写的版本描述）。
func fromVersionJSON(gameDir string, info *PackInfo) {
	cands := []string{filepath.Join(gameDir, filepath.Base(gameDir)+".json")}
	if vers, err := os.ReadDir(filepath.Join(gameDir, "versions")); err == nil {
		for _, v := range vers {
			if v.IsDir() {
				cands = append(cands, filepath.Join(gameDir, "versions", v.Name(), v.Name()+".json"))
			}
		}
	}
	for _, p := range cands {
		b, err := readSmall(p, 4<<20)
		if err != nil {
			continue
		}
		var vj struct {
			ID           string `json:"id"`
			InheritsFrom string `json:"inheritsFrom"`
			ClientVer    string `json:"clientVersion"`
			Libraries    []struct {
				Name string `json:"name"`
			} `json:"libraries"`
			Patches []struct {
				ID      string `json:"id"`
				Version string `json:"version"`
			} `json:"patches"`
		}
		if json.Unmarshal(b, &vj) != nil {
			continue
		}
		for _, pt := range vj.Patches {
			switch strings.ToLower(pt.ID) {
			case "game", "net.minecraft":
				if info.MC == "" {
					info.MC = pt.Version
				}
			case "forge", "net.minecraftforge":
				setLoader(info, mcsrc.CoreForge, pt.Version)
			case "neoforge", "net.neoforged":
				setLoader(info, mcsrc.CoreNeoForge, pt.Version)
			case "fabric", "net.fabricmc.fabric-loader":
				setLoader(info, mcsrc.CoreFabric, pt.Version)
			case "quilt", "org.quiltmc.quilt-loader":
				setLoader(info, "quilt", pt.Version)
			}
		}
		for _, lib := range vj.Libraries {
			gradleCoord(lib.Name, info)
		}
		if info.MC == "" {
			info.MC = strings.TrimSpace(firstNonEmpty(vj.InheritsFrom, vj.ClientVer))
		}
		if info.MC == "" {
			if m := reMCInRange.FindStringSubmatch(vj.ID); m != nil {
				info.MC = m[1]
			}
		}
		if info.MC != "" && info.Core != "" {
			return
		}
	}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// gradleCoord 版本 JSON 里依赖库的坐标（net.minecraftforge:forge:1.20.1-47.4.29）。
func gradleCoord(coord string, info *PackInfo) {
	parts := strings.Split(coord, ":")
	if len(parts) < 3 {
		return
	}
	group, artifact, ver := strings.ToLower(parts[0]), strings.ToLower(parts[1]), strings.TrimSpace(parts[2])
	switch {
	case group == "net.minecraftforge" && (artifact == "forge" || artifact == "fmlloader"):
		if mc, fv, ok := strings.Cut(ver, "-"); ok {
			if info.MC == "" {
				info.MC = mc
			}
			setLoader(info, mcsrc.CoreForge, fv)
		}
	case group == "net.neoforged" && artifact == "neoforge":
		setLoader(info, mcsrc.CoreNeoForge, ver)
	case group == "net.fabricmc" && artifact == "fabric-loader":
		setLoader(info, mcsrc.CoreFabric, ver)
	case group == "org.quiltmc" && artifact == "quilt-loader":
		setLoader(info, "quilt", ver)
	}
}

// fromMMC MultiMC / Prism 的实例：游戏目录外面那层的 mmc-pack.json。
func fromMMC(gameDir string, info *PackInfo) {
	for _, p := range []string{filepath.Join(gameDir, "mmc-pack.json"), filepath.Join(filepath.Dir(gameDir), "mmc-pack.json")} {
		b, err := readSmall(p, 1<<20)
		if err != nil {
			continue
		}
		var mmc struct {
			Components []struct {
				UID     string `json:"uid"`
				Version string `json:"version"`
			} `json:"components"`
		}
		if json.Unmarshal(b, &mmc) != nil {
			continue
		}
		for _, c := range mmc.Components {
			switch strings.ToLower(c.UID) {
			case "net.minecraft":
				if info.MC == "" {
					info.MC = c.Version
				}
			case "net.minecraftforge":
				setLoader(info, mcsrc.CoreForge, c.Version)
			case "net.neoforged":
				setLoader(info, mcsrc.CoreNeoForge, c.Version)
			case "net.fabricmc.fabric-loader":
				setLoader(info, mcsrc.CoreFabric, c.Version)
			case "org.quiltmc.quilt-loader":
				setLoader(info, "quilt", c.Version)
			}
		}
		return
	}
}

// fromMods 最后的办法：看模组自己的声明（前 64 个 jar），加载器看描述文件的种类，版本看对 minecraft 的依赖写的范围。
func fromMods(modsDir string, info *PackInfo) {
	ents, err := os.ReadDir(modsDir)
	if err != nil {
		return
	}
	n := 0
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".jar") {
			continue
		}
		if n++; n > 64 {
			return
		}
		m := modinfo.Read(filepath.Join(modsDir, e.Name()))
		switch m.Loader {
		case "neoforge", "neoforge+forge":
			setLoader(info, mcsrc.CoreNeoForge, "")
		case "forge":
			setLoader(info, mcsrc.CoreForge, "")
		case "fabric":
			setLoader(info, mcsrc.CoreFabric, "")
		}
		if info.MC == "" {
			for _, d := range m.Deps {
				if strings.EqualFold(d.ID, "minecraft") {
					if mm := reMCInRange.FindStringSubmatch(d.Range); mm != nil {
						info.MC = mm[1]
					}
				}
			}
		}
		if info.Core != "" && info.MC != "" {
			return
		}
	}
}

func readSmall(p string, max int64) ([]byte, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fileLike(st.Mode()) || st.Size() > max {
		return nil, errors.New("文件太大或不是普通文件")
	}
	return os.ReadFile(p)
}

// fileLike 按文件读得了的模式：普通文件，或者只带 ModeIrregular 的。后者是 OneDrive 这类云同步的文件：Go 1.23 起它在
// Windows 上报 ModeIrregular（Windows 11 的桌面、文档默认就在 OneDrive 里），os.Stat 也一样，读起来和普通文件没有两样。
func fileLike(m fs.FileMode) bool { return m.Type()&^fs.ModeIrregular == 0 }

// cloudFileModes 遍历时报的类型 typ、跟着查（os.Stat）到的模式 followed：是不是云同步的文件。遍历时它和目录联接一样只报
// ModeIrregular、分不开（见 internal/linkmode 和 internal/inst/backup.go 的说明）；跟着查一次，联接跟过去是文件夹，
// 云同步的文件跟过去还是它自己。
func cloudFileModes(typ, followed fs.FileMode) bool {
	return typ.Type() == fs.ModeIrregular && fileLike(followed)
}

// cloudFile 遍历到的 p（类型 typ）是不是云同步的文件，见 cloudFileModes。
func cloudFile(p string, typ fs.FileMode) bool {
	if typ.Type() != fs.ModeIrregular {
		return false // 别的样子不用跟着查
	}
	st, err := os.Stat(p)
	return err == nil && cloudFileModes(typ, st.Mode())
}

// touch 把文件的修改时间改成现在（下载缓存按它修剪）。
func touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}
