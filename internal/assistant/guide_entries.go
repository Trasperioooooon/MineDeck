package assistant

import (
	"context"
	_ "embed"
	"encoding/json"
	"runtime"
	"slices"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// guide_entries.json 是核对过的界面入口：开关、按钮和日志在哪里、怎么操作、什么情况下没有。
// 模型看不到界面，页面编号里也没有页内的控件，让它自己写步骤会写出不存在的按钮。收进来的入口由程序给出步骤，没收的照实说没有核对过。
// 改了对应的界面，同步改这份文件：tools/ui-dev/tests/assistant-guide-steps.test.js 拿它和真的界面核对。
//
//go:embed guide_entries.json
var guideEntriesJSON []byte

type guideEntry struct {
	ID         string     `json:"id"`     // 稳定编号，和页面编号一起作为 ui.guide 的 target
	Page       string     `json:"page"`   // 「前往」去哪一页
	Where      string     `json:"where"`  // 位置，照界面上的名称写
	Steps      string     `json:"steps"`  // 卡片上的步骤
	Limits     string     `json:"limits"` // 适用范围和限制
	Tool       string     `json:"tool"`   // 能查到相关状态的只读工具
	WindowOnly bool       `json:"windowOnly"`
	Find       [][]string `json:"find"`  // 查询时，任意一组词全部出现就算找到
	Topic      [][]string `json:"topic"` // 自由填写的步骤里出现其中一组，说明写的是这个入口。比 find 窄，免得误伤
}

var guideEntries = func() []guideEntry {
	var out []guideEntry
	if err := json.Unmarshal(guideEntriesJSON, &out); err != nil {
		panic("guide_entries.json：" + err.Error())
	}
	return out
}()

func hasGroup(text string, groups [][]string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(groups, func(g []string) bool {
		return !slices.ContainsFunc(g, func(w string) bool { return !strings.Contains(text, w) })
	})
}

func entryIDs() []string {
	var out []string
	for _, e := range guideEntries {
		out = append(out, e.ID)
	}
	return out
}

func findEntry(id string) *guideEntry {
	for i := range guideEntries {
		if guideEntries[i].ID == id {
			return &guideEntries[i]
		}
	}
	return nil
}

// missing 这个入口在发起方那里一定没有时返回原因。是不是窗口版、日期和半球只有界面知道，由引导卡再判断。
func (e *guideEntry) missing(goos string, c ops.Caller) string {
	if e.WindowOnly && (goos == "linux" || !c.Local) {
		return "当前不是从窗口版打开，没有这个入口。"
	}
	return ""
}

// guide 位置和步骤都由程序给出，模型写的说明不上卡片。
func (e *guideEntry) guide(c ops.Caller) (any, error) {
	if why := e.missing(runtime.GOOS, c); why != "" {
		return nil, ops.Errorf(400, "%s%s", why, e.Limits)
	}
	return &Guide{Target: e.Page, Entry: e.ID, Label: e.Where, Instruction: e.Steps}, nil
}

// checkGuideText 核对模型自己写的步骤：不能另写一条路径，和程序拼的标题打架；说的是核对过的入口时，改用入口编号。
func checkGuideText(label, text string) error {
	if strings.ContainsAny(text, "→»›＞>") {
		return ops.Errorf(400, "页面路径由程序给出，步骤里不要再写「设置 → …」这样的路径")
	}
	for _, e := range guideEntries {
		if hasGroup(label+" "+text, e.Topic) {
			return ops.Errorf(400, "这个入口已经核对过，target 请改用 %s，步骤由程序给出。%s", e.ID, e.Limits)
		}
	}
	return nil
}

// entryFacts 给不能调用工具的模型：全部入口写成几行字，放进系统提示。
func entryFacts() string {
	var b strings.Builder
	for _, e := range guideEntries {
		b.WriteString("- " + e.Where + "。" + e.Steps + e.Limits + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type lookupEntry struct {
	Target  string `json:"target"`
	Where   string `json:"where"`
	Steps   string `json:"steps"`
	Limits  string `json:"limits"`
	Missing string `json:"missing,omitempty"`
	Tool    string `json:"tool,omitempty"`
}

type lookupResult struct {
	Version string        `json:"version"`
	Entries []lookupEntry `json:"entries"`
	Note    string        `json:"note"`
}

const (
	lookupFound = "说明位置时照 where 和 steps 写，并说明 limits。需要用户操作时用 ui_guide，target 填这里的编号。带 missing 的在用户现在打开的界面上没有。带 tool 的可用该工具查询状态。"
	lookupNone  = "没有核对过的说明。请告诉用户无法确认具体按钮，不要编写按钮名、路径或日志文件位置，最多用 ui_guide 指到相关页面。"
)

// LookupOp 查核对过的界面入口。只读程序自带的说明，不读界面、文件和日志。
func LookupOp() *ops.Op {
	return &ops.Op{
		Name: "ui.lookup", Title: "查询界面入口", Level: ops.Read,
		Desc: "查某个开关、按钮或日志在 MineDeck 界面的哪里、怎么操作、什么情况下没有。说明随本版程序核对过。" +
			"查不到时应说明无法确认，不要编写按钮名、路径或日志文件位置。",
		Params: ops.Object(map[string]*ops.Schema{
			"q": ops.String("要找的功能，如「飘雪开关」「隧道日志」").Len(1, 100),
		}, "q"),
		Run: func(_ context.Context, c ops.Caller, a ops.Args) (any, error) {
			var p struct {
				Q string `json:"q"`
			}
			if err := a.Bind(&p); err != nil {
				return nil, ops.Errorf(400, "查询内容应为文本")
			}
			out := lookupResult{Version: app.Version, Entries: []lookupEntry{}, Note: lookupNone}
			for _, e := range guideEntries {
				if hasGroup(p.Q, e.Find) {
					out.Entries = append(out.Entries, lookupEntry{Target: e.ID, Where: e.Where, Steps: e.Steps, Limits: e.Limits, Missing: e.missing(runtime.GOOS, c), Tool: e.Tool})
					out.Note = lookupFound
				}
			}
			return out, nil
		},
	}
}
