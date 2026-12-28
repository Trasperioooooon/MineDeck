package diag

import (
	"regexp"
	"strings"

	"minedeck/internal/sidecheck"
)

var (
	fabricEntryRe   = regexp.MustCompile(`^(?:Caused by: |Suppressed: |Exception in thread "[^"]+" )?(?:java\.lang\.RuntimeException: )?Could not execute entrypoint stage '[^']+' due to errors, provided by '([a-z0-9_-]+)'`)
	fabricNoClassRe = regexp.MustCompile(`^Caused by: java\.lang\.NoClassDefFoundError: ([\w$./]+)\s*$`)
)

// Fabric 的 class_NNN 也可能是两端共用的类。只认已核对的客户端类及其内部类。
// 对照 Yarn 1.21.1+build.3 的 net/minecraft/client 映射。
func fabricClientClass(cls string) bool {
	// 名字里带 client 却说明不了问题的两类：itemgroup 在 1.19.2 及以前两端共用，之后移除，缺它是模组和游戏版本不配；
	// Forge、NeoForge 的类在 Fabric 上本来就没有，缺它是装错了加载器的版本。
	if strings.HasPrefix(cls, "net/fabricmc/fabric/api/client/itemgroup/") ||
		strings.HasPrefix(cls, "net/minecraftforge/") || strings.HasPrefix(cls, "net/neoforged/") {
		return false
	}
	if sidecheck.IsHardClientPackage(cls) {
		return true
	}
	base, _, _ := strings.Cut(cls, "$")
	id, ok := strings.CutPrefix(base, "net/minecraft/class_")
	if !ok {
		return false
	}
	switch id {
	case "304", "309", "310", "312", "315", "1041", "3675": // 按键、客户端、鼠标、设置、窗口
		return true
	case "327", "329", "332", "339", "340", "368", "437", "465", "1074", "4185", "5684", "7919": // 字体与界面
		return true
	case "634", "635", "636", "637", "638", "742", "746": // 连接、客户端世界与玩家
		return true
	case "583", "630", "703", "757", "761", "897", "1007", "1921", "4587", "4588", "4730", "5944": // 模型与渲染
		return true
	case "1113", "1144": // 声音
		return true
	}
	return false
}

// Java 先输出 Suppressed，再输出外层 Caused by。按缩进分别记录入口，
// 没有提供者的内层异常不能借用外层模组的名字。
func (c *ruleCtx) fabricClientEntry() *Finding {
	if c.in.Core != "fabric" {
		return nil
	}
	type entry struct {
		mod, class   string
		start, cause int
	}
	var entries []entry
	active := map[int]int{} // 当前异常链在各缩进层级对应的入口下标
	for i, l := range c.ls {
		s := strings.TrimLeft(l.text, " \t")
		depth := len(l.text) - len(s)
		if l.skip || l.level != "" {
			clear(active)
			continue
		}
		if strings.HasPrefix(s, "at ") || strings.HasPrefix(s, "... ") {
			continue
		}
		suppressed := strings.HasPrefix(s, "Suppressed: ")
		if !suppressed && !strings.HasPrefix(s, "Caused by: ") {
			clear(active)
		}
		for d := range active {
			if d > depth || d == depth && suppressed {
				delete(active, d)
			}
		}
		if m := fabricEntryRe.FindStringSubmatch(s); m != nil {
			active[depth] = len(entries)
			entries = append(entries, entry{mod: m[1], start: i})
			continue
		}
		if j, ok := active[depth]; ok && !suppressed {
			if m := fabricNoClassRe.FindStringSubmatch(s); m != nil && fabricClientClass(slashed(m[1])) {
				entries[j].class, entries[j].cause = slashed(m[1]), i
				delete(active, depth)
			}
		}
	}
	var idx []int
	var classes, mods []string
	for _, e := range entries {
		if e.class != "" {
			idx = append(idx, e.start, e.cause)
			classes = append(classes, e.class)
			mods = append(mods, e.mod)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	return c.clientOnlyFinding(strings.Join(uniq(classes), "、"), idx, mods, nil)
}
