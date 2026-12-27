package diag

import (
	"regexp"
	"strings"
)

var (
	fabricEntryRe   = regexp.MustCompile(`^(?:Caused by: )?(?:java\.lang\.RuntimeException: )?Could not execute entrypoint stage '[^']+' due to errors, provided by '([a-z0-9_-]+)'`)
	fabricNoClassRe = regexp.MustCompile(`^(?:Caused by: )?java\.lang\.NoClassDefFoundError: (net[./]minecraft[./][\w$./]+)\s*$`)
)

// Fabric 的 class_NNN 也可能是两端共用的类。只认已核对的客户端类及其内部类。
// 对照 Yarn 1.21.1+build.3 的 net/minecraft/client 映射。
func fabricClientClass(cls string) bool {
	if strings.HasPrefix(cls, "net/minecraft/client/") {
		return true
	}
	base, _, _ := strings.Cut(cls, "$")
	switch strings.TrimPrefix(base, "net/minecraft/class_") {
	case "304", "309", "310", "312", "315", "1041": // 按键、客户端、鼠标、设置、窗口
		return true
	case "327", "329", "332", "340", "368", "437", "465", "4185", "5684", "7919": // 字体与界面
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

// 入口异常可能先于进程退出很久。只关联同一条异常链，不跨越其他日志或被抑制的异常。
func (c *ruleCtx) fabricClientEntry() *Finding {
	if c.in.Core != "fabric" {
		return nil
	}
	entry, mod := -1, ""
	for i, l := range c.ls {
		s := strings.TrimSpace(l.text)
		switch {
		case l.skip || l.level != "":
			entry = -1
		case strings.Contains(s, "Could not execute entrypoint"):
			entry = -1
			if m := fabricEntryRe.FindStringSubmatch(s); m != nil {
				entry, mod = i, m[1]
			}
		case entry < 0 || strings.HasPrefix(s, "at ") || strings.HasPrefix(s, "... "):
			continue
		case strings.Contains(s, "NoClassDefFoundError:"):
			if m := fabricNoClassRe.FindStringSubmatch(s); m != nil && fabricClientClass(slashed(m[1])) {
				return c.clientOnlyFinding(m[1], []int{entry, i}, []string{mod}, nil)
			}
			entry = -1
		case !strings.HasPrefix(s, "Caused by: "):
			entry = -1
		}
	}
	return nil
}
