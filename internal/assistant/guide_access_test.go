package assistant

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

// 各核心没有哪些页面和界面用例核对同一张表：界面加减了标签、这里没有跟着改，两边总有一边会失败。
func TestGuidePagesByCore(t *testing.T) {
	b, err := os.ReadFile("../../tools/ui-dev/tests/guide-pages.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Missing map[string][]string `json:"missing"`
	}
	if err := json.Unmarshal(b, &table); err != nil {
		t.Fatal(err)
	}
	c := ops.Caller{Source: ops.SrcAssistant, Local: true}
	cores := []mcsrc.Core{mcsrc.CoreOther}
	for _, i := range mcsrc.Cores() {
		cores = append(cores, i.ID)
	}
	for _, core := range cores {
		missing, ok := table.Missing[string(core)]
		if !ok {
			t.Errorf("guide-pages.json 里没有核心 %s", core)
			continue
		}
		for target := range guidePages {
			if !strings.HasPrefix(target, "instance.") {
				continue
			}
			if why := guideBlocked(target, core, "windows", c); (why != "") != slices.Contains(missing, target) {
				t.Errorf("%s 的 %s：原因是「%s」，和 guide-pages.json 不一致", core, target, why)
			}
		}
	}
}

func TestGuidePagesBySystem(t *testing.T) {
	local, lan := ops.Caller{Source: ops.SrcAssistant, Local: true}, ops.Caller{Source: ops.SrcAssistant}
	for _, x := range []struct {
		target, goos string
		core         mcsrc.Core
		caller       ops.Caller
		ok           bool
	}{
		{"settings.cloud", "windows", "", local, true},
		{"settings.cloud", "windows", "", lan, false},
		{"settings.cloud", "darwin", "", local, false},
		{"settings.cloud", "linux", "", local, false},
		{"settings.tunnels", "darwin", "", lan, true},
		{"instance.ext.music", "windows", mcsrc.CoreNeoForge, local, true},
		{"instance.ext.music", "linux", mcsrc.CoreNeoForge, local, false},
	} {
		if why := guideBlocked(x.target, x.core, x.goos, x.caller); (why == "") != x.ok {
			t.Errorf("%s 在 %s 上（本机 %v）：原因是「%s」，应可用 %v", x.target, x.goos, x.caller.Local, why, x.ok)
		}
	}
}

// 没有这个页面时不出引导卡，模型收到原因，能改口说明限制。
func TestGuideMissingPageGoesBackToModel(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", call{"guide", "ui_guide", `{"target":"instance.addons","inst":"原版服","instruction":"请添加模组。"}`}), textReply("原版服务器不能装模组"))
	if err := f.as.Send(local, id, "怎么装模组", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	g := tool(v, "ui_guide")
	if v.Waiting || g == nil || g.Status != "error" || g.Proposal != nil {
		t.Fatalf("不应挂出引导卡：等待 %v，%+v", v.Waiting, g)
	}
	if reqs := f.ai.requests(); len(reqs) != 2 || !strings.Contains(string(reqs[1]), "原版服务器不能安装模组或插件") {
		t.Fatal("模型应收到页面不可用的原因")
	}
}
