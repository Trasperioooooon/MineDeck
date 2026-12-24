// Package clientpack 只读识别启动器游戏目录，ZIP 和本机文件夹使用同一套规则。
package clientpack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"minedeck/internal/mcsrc"
)

// 每个版本各自收集依据。只有明确声明的父版本才参与合并。
type Profile struct {
	MC       string     `json:"mc"`
	Core     mcsrc.Core `json:"core"`
	Loader   string     `json:"loader"`
	Evidence []string   `json:"evidence,omitempty"`
	Conflict string     `json:"conflict,omitempty"`
}

var release = regexp.MustCompile(`^(?:1\.\d{1,2}(?:\.\d+)?|[2-9]\d\.\d+(?:\.\d+)?)(?:-(?:pre|rc|snapshot-)\d+)?$`)

func versionLiteral(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 96 {
		return ""
	}
	return value
}

func (p *Profile) assign(dst *string, value, label, source string) {
	value = versionLiteral(value)
	if value == "" {
		return
	}
	if *dst != "" {
		if *dst != value && p.Conflict == "" {
			p.Conflict = fmt.Sprintf("%s不一致（%s、%s）", label, *dst, value)
		}
		return
	}
	*dst = value
	p.Evidence = append(p.Evidence, source+" · "+value)
}

func (p *Profile) game(v, src string) {
	if release.MatchString(v) {
		p.assign(&p.MC, v, "游戏版本", src)
	}
}

func (p *Profile) component(id, ver, src string) {
	var core mcsrc.Core
	switch strings.ToLower(id) {
	case "game", "minecraft", "net.minecraft":
		p.game(ver, src)
		return
	case "forge", "net.minecraftforge":
		core = mcsrc.CoreForge
	case "neoforge", "net.neoforged":
		core = mcsrc.CoreNeoForge
	case "fabric", "fabric-loader", "net.fabricmc.fabric-loader":
		core = mcsrc.CoreFabric
	case "quilt", "org.quiltmc.quilt-loader":
		core = "quilt"
	case "liteloader":
		// LiteLoader 没有服务端。单独出现时保留它供后续报不支持，与主加载器并存时只用主加载器。
		if p.Core == "" {
			p.Core = "liteloader"
			p.Loader = versionLiteral(ver)
		}
		return
	case "legacyfabric", "cleanroom":
		core = mcsrc.Core(strings.ToLower(id))
	default:
		return
	}
	if p.Core == "liteloader" {
		p.Core, p.Loader = "", ""
	}
	if p.Core != "" && p.Core != core {
		p.Conflict = fmt.Sprintf("加载器不一致（%s、%s）", p.Core, core)
		return
	}
	if p.Core == "" {
		p.Evidence = append(p.Evidence, src+" · "+string(core))
	}
	p.Core = core
	if core == mcsrc.CoreForge {
		if mc, build, ok := strings.Cut(ver, "-"); ok && release.MatchString(mc) {
			p.game(mc, src)
			ver = build
		}
		if p.MC != "" {
			ver = strings.TrimSuffix(ver, "-"+p.MC)
		}
	}
	p.assign(&p.Loader, ver, "加载器版本", src)
}

type library struct{ Name string }
type component struct {
	ID, UID, Version string
	Libraries        []library
	Arguments        struct{ Game []json.RawMessage }
}
type descriptor struct {
	ID, ClientVersion, InheritsFrom, Jar, MainClass string
	Libraries                                       []library
	Patches, Components, Addons                     []component
	Arguments                                       struct{ Game []json.RawMessage }
}

func parseDescriptor(b []byte) (d descriptor, ok bool) {
	if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &d) != nil {
		return d, false
	}
	return d, d.ClientVersion != "" || d.InheritsFrom != "" || d.MainClass != "" || len(d.Arguments.Game)+len(d.Libraries)+len(d.Patches)+len(d.Components)+len(d.Addons) > 0 || release.MatchString(d.ID)
}

// 只取版本字面量，不执行命令、不沿用启动器参数和下载链接。
func (p *Profile) arguments(args []json.RawMessage) {
	for i := 0; i+1 < len(args); i++ {
		var k, v string
		if json.Unmarshal(args[i], &k) != nil || json.Unmarshal(args[i+1], &v) != nil || strings.ContainsAny(v, "$ {}") {
			continue
		}
		switch k {
		case "--fml.mcVersion":
			p.game(v, k)
		case "--fml.forgeVersion":
			if p.Core != mcsrc.CoreNeoForge {
				p.component("forge", v, k)
			}
		case "--fml.neoForgeVersion":
			p.component("neoforge", v, k)
		}
	}
}

func (p *Profile) libraries(libs []library) {
	for _, l := range libs {
		a := strings.Split(l.Name, ":")
		if len(a) < 3 {
			continue
		}
		coord, v := strings.ToLower(a[0]+":"+a[1]), a[2]
		switch coord {
		case "net.minecraftforge:forge", "net.minecraftforge:fmlloader", "net.minecraftforge:minecraftforge":
			p.component("forge", v, coord)
		case "net.neoforged:neoforge":
			p.component("neoforge", v, coord)
		case "net.neoforged:forge":
			p.component("neoforge", v, coord)
		case "net.fabricmc:fabric-loader":
			p.component("fabric", v, coord)
		case "net.fabricmc:intermediary":
			p.game(v, coord)
		case "org.quiltmc:quilt-loader":
			p.component("quilt", v, coord)
		case "net.legacyfabric:intermediary":
			p.component("legacyfabric", v, coord)
		case "com.cleanroommc:cleanroom":
			p.component("cleanroom", v, coord)
		}
	}
}

func (p *Profile) merge(d descriptor) {
	p.game(d.ClientVersion, "clientVersion")
	for _, group := range []struct {
		name  string
		parts []component
	}{{"patches", d.Patches}, {"components", d.Components}, {"addons", d.Addons}} {
		for _, part := range group.parts {
			id := part.ID
			if id == "" {
				id = part.UID
			}
			p.component(id, part.Version, group.name)
			p.libraries(part.Libraries)
			p.arguments(part.Arguments.Game)
		}
	}
	p.libraries(d.Libraries)
	p.arguments(d.Arguments.Game)
	p.game(d.InheritsFrom, "inheritsFrom")
	if p.MC == "" {
		p.game(d.Jar, "jar")
	}
}

// ParseProfile 供旧版 HMCL 和 MultiMC 的独立组件清单使用。
func ParseProfile(b []byte) Profile {
	var p Profile
	if d, ok := parseDescriptor(b); ok {
		p.merge(d)
		if p.MC == "" {
			p.game(d.ID, "id")
		}
	}
	return p
}
