package assistant

import (
	"context"
	"maps"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"minedeck/internal/ai"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

// 页面编号只用于导航，不是操作名或路径。新界面还会按自己的白名单拼路由。
var guidePages = map[string]string{
	"settings.tunnels": "设置 → 内网穿透", "settings.download": "设置 → 下载与网络",
	"settings.java": "设置 → Java 运行时", "settings.storage": "设置 → 存储位置",
	"settings.ai": "设置 → AI → 服务商", "settings.ai.tools": "设置 → AI → 外部 AI 工具", "settings.ai.usage": "设置 → AI → 用量与权限",
	"settings.remote": "设置 → 手机远程管理",
	"settings.cloud":  "设置 → 云服务器", "settings.appearance": "设置 → 外观",
	"settings.about":   "设置 → 关于与其他",
	"instance.console": "控制台", "instance.players": "玩家", "instance.net": "联机",
	"instance.world.backups": "世界与备份 → 备份", "instance.world.map": "世界与备份 → 换地图",
	"instance.addons": "模组或插件", "instance.tasks": "定时任务", "instance.files": "文件",
	"instance.settings.common": "设置 → 常用", "instance.settings.jvm": "设置 → 启动与内存",
	"instance.settings.raw": "设置 → 全部配置", "instance.settings.proxy": "设置 → 代理配置",
	"instance.ext.gameai": "扩展 → 游戏内 AI", "instance.ext.companion": "扩展 → AI 伙伴",
	"instance.ext.music": "扩展 → 音乐共享",
	"new":                "新建服务器", "import.modpack": "导入整合包", "import.map": "导入地图存档",
	"import.transfer": "导入交接包", "import.adopt": "接管本地服",
}

type Guide struct {
	Target      string `json:"target"`
	Entry       string `json:"entry,omitempty"` // 核对过的入口编号。有它时步骤由程序给出，没有时是模型写的
	Inst        string `json:"inst,omitempty"`
	Label       string `json:"label"`
	Instruction string `json:"instruction"`
}

// GuideOp 只核对页面和实例，不能执行页面上的操作。MCP 只转告文字，不生成等待状态。
// coreOf 按名称查实例的核心，没有这个实例时第二个值为 false。
func GuideOp(coreOf func(string) (mcsrc.Core, bool)) *ops.Op {
	return &ops.Op{
		Name: "ui.guide", Title: "引导用户手动操作", Level: ops.Read,
		Desc: "需要用户亲自处理时，选择页面并用一两句话说明步骤。只提供导航，不执行操作，也不代表确认或同意条款。" +
			"页面因系统和实例的核心而异，当前没有的页面会返回原因，此时向用户说明限制，不要改指无关的页面。" +
			"用户表示已完成后须用只读操作核对，无法核对时应明确说明。",
		Params: ops.Object(map[string]*ops.Schema{
			"target":      ops.String("页面编号，或 ui_lookup 给出的入口编号。不接受网址或路径").OneOf(append(slices.Sorted(maps.Keys(guidePages)), entryIDs()...)...),
			"inst":        ops.String("仅 instance 开头的页面必填：已有服务器名称").Len(1, 100),
			"instruction": ops.String("请用户手动完成的步骤，不含网址、路径或密钥，不写没有核对过的按钮。target 是入口编号时步骤由程序给出，这里的不显示").Len(1, 200),
		}, "target", "instruction"),
		Run: func(_ context.Context, c ops.Caller, a ops.Args) (any, error) {
			var fields map[string]string
			if err := a.Bind(&fields); err != nil {
				return nil, ops.Errorf(400, "引导参数应为文本")
			}
			for key := range fields {
				if key != "target" && key != "inst" && key != "instruction" {
					return nil, ops.Errorf(400, "引导仅接受页面编号、服务器名称和步骤说明")
				}
			}
			g := &Guide{Target: fields["target"], Inst: fields["inst"], Instruction: strings.TrimSpace(fields["instruction"])}
			if e := findEntry(g.Target); e != nil {
				return e.guide(c)
			}
			g.Label = guidePages[g.Target]
			if g.Label == "" {
				return nil, ops.Errorf(400, "不支持该引导页面")
			}
			var core mcsrc.Core
			if strings.HasPrefix(g.Target, "instance.") {
				found := false
				if coreOf != nil && validGuideName(g.Inst) {
					core, found = coreOf(g.Inst)
				}
				if !found {
					return nil, ops.Errorf(400, "请选择已有的服务器")
				}
				g.Label = "服务器「" + g.Inst + "」 → " + g.Label
			} else if g.Inst != "" {
				return nil, ops.Errorf(400, "此页面不接受服务器名称")
			}
			if why := guideBlocked(g.Target, core, runtime.GOOS, c); why != "" {
				return nil, ops.Errorf(400, "无法前往该页面：%s", why)
			}
			if g.Instruction == "" || strings.IndexFunc(g.Instruction, unicode.IsControl) >= 0 ||
				strings.ContainsAny(g.Instruction, `/\`) || strings.Contains(strings.ToLower(g.Instruction), "javascript:") {
				return nil, ops.Errorf(400, "请用简短的纯文字说明步骤，不要提供网址或路径")
			}
			if err := checkGuideText(guidePages[g.Target], g.Instruction); err != nil {
				return nil, err
			}
			return g, nil
		},
	}
}

func validGuideName(name string) bool {
	return name != "" && name != "." && name != ".." && strings.TrimSpace(name) == name &&
		!strings.ContainsAny(name, `/\:#?%`) && strings.IndexFunc(name, unicode.IsControl) < 0
}

const (
	guideDone    = "用户表示已完成手动步骤。这只是用户自述，不代表程序已验证、批准任何操作或同意任何条款。请用只读操作核对；无法核实时请明确说明。"
	guideSkipped = "用户跳过了手动步骤。不要把该步骤当成已完成。"
	guideStopped = "用户已停止回复，手动引导已取消，未核实结果。"
	guideExpired = "用户已发送新消息，未处理的手动引导已取消，未核实结果。"
)

// guideItem 只匹配本批实际存在的卡片，不能把操作提案或文件读取的编号当作引导。
func (sess *Session) guideItem(id string) (*Item, *ToolItem) {
	w := sess.Wait
	if w == nil || w.Guides[id] == "" {
		return nil, nil
	}
	if it := sess.item(w.Item); it != nil {
		for _, t := range it.Tools {
			p := t.Proposal
			if t.ID == w.Guides[id] && p != nil && p.Kind == "guide" && p.ID == id && p.Guide != nil {
				return it, t
			}
		}
	}
	return nil, nil
}

// finishGuideLocked 只收回引导结果。不使用提案确认接口，不重算额度。调用方持有 sess.mu。
func (sess *Session) finishGuideLocked(id, status, text string) bool {
	it, t := sess.guideItem(id)
	if t == nil || t.Status != "pending" {
		return false
	}
	if _, ok := sess.Wait.Results[t.ID]; ok {
		return false
	}
	t.Status, t.Proposal.Outcome, t.Sent = status, status, text
	sess.Wait.Results[t.ID] = ai.ToolResult{ID: t.ID, Content: text, IsError: status == "canceled"}
	sess.publishItemLocked(it)
	return true
}

func (sess *Session) cancelGuidesLocked(text string) {
	for id := range sess.Wait.Guides {
		sess.finishGuideLocked(id, "canceled", text)
	}
}

// DecideGuide 只有能访问这个会话的人才能回报手动步骤。未处理的其他卡片仍须逐一处理。
func (s *Service) DecideGuide(who ops.Caller, sessionID, id, decision string) error {
	sess, err := s.get(who, sessionID)
	if err != nil {
		return err
	}
	var status, text string
	switch decision {
	case "done":
		status, text = "done", guideDone
	case "skip":
		status, text = "skipped", guideSkipped
	default:
		return ops.Errorf(400, "请选择「已完成」或「跳过」")
	}
	sess.mu.Lock()
	if !sess.finishGuideLocked(id, status, text) {
		sess.mu.Unlock()
		return ops.Errorf(409, "这张引导卡已处理或不存在")
	}
	w := sess.Wait
	all := len(w.Results) == len(w.Calls)
	w.resumePending = all && sess.busy
	resume := all && !sess.busy
	sess.Updated = s.now()
	_ = s.saveLocked(sess)
	sess.mu.Unlock()
	if !all {
		s.publishState(sess)
	} else if resume {
		s.resume(sess)
	}
	return nil
}
