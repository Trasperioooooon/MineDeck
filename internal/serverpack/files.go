package serverpack

import (
	"fmt"
	"sort"
	"strings"

	"minedeck/internal/mcsrc"
)

// RenderVariables 产物里的 variables.txt：只写四项——游戏版本、加载器、加载器版本、给 Java 的参数。
// MineDeck 的「导入整合包」照它装加载器（modpack.DeclaredCore）；别的开服工具读同名的键也认得。
// 值里只留像版本号、像 JVM 参数的字符，不让换行和引号把文件写乱。
func RenderVariables(core mcsrc.Core, mc, loader, javaArgs string) []byte {
	name := map[mcsrc.Core]string{mcsrc.CoreForge: "Forge", mcsrc.CoreNeoForge: "NeoForge", mcsrc.CoreFabric: "Fabric"}[core]
	var b strings.Builder
	b.WriteString("# 这个服务端包用的游戏版本和模组加载器，由 MineDeck 工具箱转换整合包时写下。\n")
	b.WriteString("# 用 MineDeck 导入时照这里下载安装加载器；用别的方式开服，按这几项装同样的版本即可。\n")
	fmt.Fprintf(&b, "MINECRAFT_VERSION=%s\n", keepToken(mc))
	fmt.Fprintf(&b, "MODLOADER=%s\n", name)
	fmt.Fprintf(&b, "MODLOADER_VERSION=%s\n", keepToken(loader))
	b.WriteString("# 建议的内存，按模组数量估的；MineDeck 导入时以导入页上选的内存为准。\n")
	fmt.Fprintf(&b, "JAVA_ARGS=\"%s\"\n", keepArgs(javaArgs))
	return []byte(b.String())
}

func keepToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+-", r) {
			b.WriteRune(r)
		} else {
			break
		}
	}
	return b.String()
}

func keepArgs(s string) string {
	var kept []string
	for _, tok := range strings.Fields(s) {
		ok := true
		for _, r := range tok {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+:=,/-", r)) {
				ok = false
				break
			}
		}
		if ok {
			kept = append(kept, tok)
		}
	}
	return strings.Join(kept, " ")
}

func coreName(c mcsrc.Core) string {
	switch c {
	case mcsrc.CoreForge:
		return "Forge"
	case mcsrc.CoreNeoForge:
		return "NeoForge"
	case mcsrc.CoreFabric:
		return "Fabric"
	}
	return string(c)
}

// FmtSize 给人看的大小。
func FmtSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// renderReadme 产物里的中文说明：是什么、禁用了哪些和为什么、去掉了哪些、缺哪些、怎么开服。
func renderReadme(in PlanInput, p *Plan) []byte {
	var b strings.Builder
	title := strings.TrimSpace(in.Info.Name)
	if title == "" {
		title = "整合包"
	}
	if in.Info.Version != "" {
		title += " " + in.Info.Version
	}
	fmt.Fprintf(&b, "%s 服务端包\n\n", title)
	ver := in.Info.MC + " · " + coreName(in.Info.Core)
	if in.Info.Loader != "" {
		ver += " " + in.Info.Loader
	}
	fmt.Fprintf(&b, "这是用 MineDeck 工具箱从客户端整合包转换出来的服务端包，游戏版本和加载器是 %s（写在 variables.txt 里）。\n", ver)
	b.WriteString("包里没有服务端核心和启动脚本。用 MineDeck 开服时，在「导入整合包」里选这个压缩包，会照 variables.txt 下载安装加载器；")
	b.WriteString("用别的方式开服，先装好同样版本的加载器服务端，再把这里的文件放进服务端文件夹。第一次开服前要同意 Minecraft EULA。\n\n")
	fmt.Fprintf(&b, "模组：留下 %d 个，禁用 %d 个", p.KeptMods, p.DisabledMods)
	if p.PrevDisabled > 0 {
		fmt.Fprintf(&b, "，整合包里本来就禁用的 %d 个", p.PrevDisabled)
	}
	b.WriteString("。\n")
	if len(p.disabledNames) > 0 {
		b.WriteString("\n下面这些判断为只在客户端用，改名成了 .jar.disabled（没有删）。服务端起不来、或者进服时提示缺模组，可以把名字末尾的 .disabled 去掉重新启用：\n")
		ds := append([]ModChoice(nil), p.disabledNames...)
		sort.Slice(ds, func(i, j int) bool { return strings.ToLower(ds[i].File) < strings.ToLower(ds[j].File) })
		for _, d := range ds {
			label := d.File
			if d.Name != "" {
				label = d.Name + "（" + d.File + "）"
			}
			if d.Reason != "" {
				fmt.Fprintf(&b, "  - %s：%s\n", label, d.Reason)
			} else {
				fmt.Fprintf(&b, "  - %s\n", label)
			}
		}
	}
	if p.LevelName != "" {
		fmt.Fprintf(&b, "\n整合包自带的存档放在 %s 文件夹，server.properties 的 level-name 已经指向它；单机存档里的玩家数据和记录去掉了。\n", p.LevelName)
	}
	if p.LevelNote != "" {
		fmt.Fprintf(&b, "\n%s。\n", p.LevelNote)
	}
	if len(p.Removed) > 0 {
		var total int64
		for _, r := range p.Removed {
			total += r.Size
		}
		fmt.Fprintf(&b, "\n去掉了 %d 项服务端用不上的东西（合计 %s）：\n", len(p.Removed), FmtSize(total))
		for i, r := range p.Removed {
			if i >= 60 {
				fmt.Fprintf(&b, "  ……另有 %d 项\n", len(p.Removed)-i)
				break
			}
			fmt.Fprintf(&b, "  - %s：%s\n", r.Path, r.Reason)
		}
	}
	var miss []Missing
	for _, m := range in.Missing {
		if !m.Client {
			miss = append(miss, m)
		}
	}
	if len(miss) > 0 {
		fmt.Fprintf(&b, "\n下面 %d 个文件转换时没能自动下载，包里没有它们；服务端需要的话请自己补进对应的文件夹：\n", len(miss))
		for _, m := range miss {
			line := "  - " + m.Path
			if m.Name != "" {
				line += "（" + m.Name + "）"
			}
			line += "：" + m.Reason
			if m.URL != "" {
				line += "，" + m.URL
			}
			b.WriteString(line + "\n")
		}
	}
	return []byte(strings.ReplaceAll(b.String(), "\n", "\r\n"))
}
