package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// 清单本身：编号不和页面撞，页面存在，位置以这一页的名称开头。文字和真的界面对不对得上由界面用例核对。
func TestGuideEntriesList(t *testing.T) {
	if len(guideEntries) == 0 {
		t.Fatal("入口清单是空的")
	}
	for _, e := range guideEntries {
		if guidePages[e.ID] != "" || findEntry(e.ID) == nil {
			t.Errorf("%s：编号和页面重复，或者查不到", e.ID)
		}
		if e.Page != "home" && (guidePages[e.Page] == "" || !strings.HasPrefix(e.Where, guidePages[e.Page])) {
			t.Errorf("%s：位置「%s」和页面 %s 对不上", e.ID, e.Where, e.Page)
		}
		if e.Steps == "" || e.Limits == "" || len(e.Find) == 0 || len(e.Topic) == 0 {
			t.Errorf("%s：缺少步骤、限制或者查询用的词", e.ID)
		}
	}
}

func lookup(t *testing.T, q string, c ops.Caller) (lookupResult, string) {
	t.Helper()
	reg := ops.NewRegistry(nil)
	reg.Register(LookupOp())
	out, err := reg.Do(t.Context(), c, "ui.lookup", ops.ArgsOf(map[string]string{"q": q}))
	if err != nil {
		t.Fatalf("查「%s」：%v", q, err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return out.(lookupResult), string(b)
}

// issue #283 反馈的两个问题能查到真实入口和限制，没收的不给步骤。
func TestLookup(t *testing.T) {
	for q, want := range map[string][]string{
		"首页飘雪如何关闭？":             {"window.snow", "标题栏右侧的雪花键", "「设置 → 外观」里没有飘雪开关", "浏览器和手机不下雪"},
		"能查看已绑定樱花隧道启动失败的完整日志吗？": {"tunnel.log", "已绑定和未绑定服务器的隧道都有「日志」按钮", "不另存文件", "AI 助手读不到日志内容", `"tool":"tunnel_list"`},
		"frpc 日志在哪":             {"tunnel.log"},
	} {
		r, text := lookup(t, q, local)
		if len(r.Entries) != 1 || r.Entries[0].Target != want[0] || r.Note != lookupFound {
			t.Fatalf("查「%s」：%+v", q, r)
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("查「%s」应写明「%s」：%s", q, w, text)
			}
		}
	}
	for _, q := range []string{"皮肤站地址", "日志", "隧道"} {
		if r, text := lookup(t, q, local); len(r.Entries) != 0 || !strings.Contains(text, `"entries":[]`) || !strings.Contains(r.Note, "无法确认") {
			t.Errorf("查「%s」：没有核对过的不能给步骤：%s", q, text)
		}
	}
}

// 飘雪开关只在窗口版：局域网设备和 Linux 服务端一定没有，查询时说明，也不出卡。
func TestGuideEntryNeedsWindow(t *testing.T) {
	snow, log := findEntry("window.snow"), findEntry("tunnel.log")
	for _, x := range []struct {
		goos string
		c    ops.Caller
		ok   bool
	}{{"windows", local, true}, {"darwin", local, true}, {"windows", lan, false}, {"linux", local, false}} {
		if why := snow.missing(x.goos, x.c); (why == "") != x.ok {
			t.Errorf("%s，本机 %v：原因是「%s」", x.goos, x.c.Local, why)
		}
		if why := log.missing(x.goos, x.c); why != "" {
			t.Errorf("隧道日志不限窗口版：%s", why)
		}
	}
	if r, _ := lookup(t, "飘雪", lan); len(r.Entries) != 1 || r.Entries[0].Missing == "" {
		t.Error("局域网设备查飘雪，应说明没有这个入口")
	}
	reg := newFixture(t).reg
	if _, err := reg.Do(t.Context(), lan, "ui.guide", ops.ArgsOf(map[string]string{"target": "window.snow", "instruction": "关闭飘雪"})); err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "没有这个入口") {
		t.Errorf("局域网设备不应出飘雪的引导卡：%v", err)
	}
}

// 模型写的步骤和程序拼的标题矛盾、或者说的是核对过的入口时不出卡，原因里带上正确的编号；其余的照常。
func TestGuideTextConflict(t *testing.T) {
	reg := newFixture(t).reg
	do := func(target, inst, text string) error {
		args := map[string]string{"target": target, "instruction": text}
		if inst != "" {
			args["inst"] = inst
		}
		_, err := reg.Do(t.Context(), local, "ui.guide", ops.ArgsOf(args))
		return err
	}
	for _, x := range [][4]string{
		{"settings.tunnels", "", "请点设置 → 隧道里的详情查看日志。", "页面路径由程序给出"},
		{"settings.tunnels", "", "请点隧道里的详情查看日志。", "tunnel.log"},
		{"settings.tunnels", "", "请打开详情，查看完整日志。", "tunnel.log"},
		{"instance.net", "生存服", "请在这里查看隧道日志。", "tunnel.log"},
		{"settings.appearance", "", "请关闭首页飘雪。", "window.snow"},
		{"settings.appearance", "", "请到设置 > 外观关闭雪花。", "页面路径由程序给出"},
	} {
		if err := do(x[0], x[1], x[2]); err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), x[3]) {
			t.Errorf("%s「%s」：应拒绝并提到「%s」，实际 %v", x[0], x[2], x[3], err)
		}
	}
	for _, x := range [][3]string{
		{"settings.appearance", "", "请选择深色主题。"},
		{"settings.tunnels", "", "请填写访问密钥并连接。"},
		{"instance.console", "生存服", "请启动服务器，再查看日志。"},
	} {
		if err := do(x[0], x[1], x[2]); err != nil {
			t.Errorf("%s「%s」应照常出卡：%v", x[0], x[2], err)
		}
	}
}

// 整个来回：先写错步骤，按原因改用入口编号，卡片上只有程序给出的步骤。
func TestGuideEntryCard(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(
		toolReply("", call{"g1", "ui_guide", `{"target":"settings.tunnels","instruction":"请点隧道里的详情查看日志。"}`}),
		toolReply("", call{"g2", "ui_guide", `{"target":"tunnel.log","instruction":"请点隧道里的详情查看日志。"}`}),
		textReply("请按卡片查看日志"),
	)
	if err := f.as.Send(local, id, "能看隧道的完整日志吗", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	var cards []*Guide
	for _, it := range v.Items {
		for _, x := range it.Tools {
			if x.Proposal != nil && x.Proposal.Guide != nil {
				cards = append(cards, x.Proposal.Guide)
			}
		}
	}
	e := findEntry("tunnel.log")
	if !v.Waiting || len(cards) != 1 || *cards[0] != (Guide{Target: "settings.tunnels", Entry: e.ID, Label: e.Where, Instruction: e.Steps}) {
		t.Fatalf("应只有一张由程序写步骤的引导卡：等待 %v，%+v", v.Waiting, cards)
	}
	if body := string(f.ai.requests()[1]); !strings.Contains(body, "target 请改用 tunnel.log") {
		t.Fatal("模型应收到改用入口编号的提示")
	}
}

func TestPromptAsksToLookUp(t *testing.T) {
	if p := sessionPrompt("", true); !strings.Contains(p, "先用 ui_lookup 查") || !strings.Contains(p, "不要编写按钮名") {
		t.Error("能调用工具的会话应先查入口")
	}
	p := advicePrompt("")
	for _, e := range guideEntries {
		if !strings.Contains(p, e.Steps) || !strings.Contains(p, e.Limits) {
			t.Errorf("只能提供建议的会话也应带上 %s 的说明", e.ID)
		}
	}
}
