package serverpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
)

// 客户端文件夹（PCL、HMCL、官方启动器、MultiMC 的游戏目录）的识别。只读，不改用户的文件。

var reMCInRange = regexp.MustCompile(`\b(\d{1,2}\.\d{1,2}(?:\.\d{1,2})?)\b`)

// ResolveGameDir 用户选的文件夹里，真正放 mods 的那一层：选的就是游戏目录（有 mods）的照用；
// 选的是 .minecraft、或者它外面那层，而 versions 下面只有一个带 mods 的版本隔离文件夹时用那个；有好几个时报错让用户直接选。
func ResolveGameDir(dir string) (string, error) {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", errors.New("找不到这个文件夹")
	}
	if isDir(filepath.Join(dir, "mods")) {
		return dir, nil
	}
	for _, cand := range []string{dir, filepath.Join(dir, ".minecraft"), filepath.Join(dir, "minecraft")} {
		vers, _ := os.ReadDir(filepath.Join(cand, "versions"))
		var hits []string
		for _, v := range vers {
			if v.IsDir() && isDir(filepath.Join(cand, "versions", v.Name(), "mods")) {
				hits = append(hits, v.Name())
			}
		}
		switch {
		case len(hits) == 1:
			return filepath.Join(cand, "versions", hits[0]), nil
		case len(hits) > 1:
			sort.Strings(hits)
			return "", fmt.Errorf("这里有 %d 个版本都带模组（%s），请直接选要转换的那个版本文件夹", len(hits), strings.Join(hits, "、"))
		}
		if cand != dir && isDir(filepath.Join(cand, "mods")) {
			return cand, nil
		}
	}
	return "", errors.New("这个文件夹里没有 mods，不像是装了模组的游戏文件夹")
}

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
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("文件太大或不是普通文件")
	}
	return os.ReadFile(p)
}

// touch 把文件的修改时间改成现在（下载缓存按它修剪）。
func touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}
