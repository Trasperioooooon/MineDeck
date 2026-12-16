package catalog

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/hostdlg"
	"minedeck/internal/ops"
)

// 选择文件夹对话框的标题用界面传来的（新界面各处都传了，如引导页的「选择 MineDeck 存放位置」）；没传、只有空白时用「选择文件夹」。
// 以前写死成「选择文件夹」，传来的都没用上（2026-12-03 真窗口走查发现）。
func TestPickDirUsesTitleFromUI(t *testing.T) {
	reg, _ := newCatalog(t)
	var got []string
	old := pickFolder
	t.Cleanup(func() { pickFolder = old })
	pickFolder = func(title string, _ func(string, ...any)) (string, error) {
		got = append(got, title)
		return `D:\MC`, nil
	}
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if runtime.GOOS == "linux" {
		if _, err := reg.Do(context.Background(), local, "host.pickdir", ops.ArgsOf(map[string]any{"title": "选择文件夹"})); ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "Linux 无界面") {
			t.Fatalf("Linux 无界面下 host.pickdir 应报 400 不支持：%v", err)
		}
		if len(got) != 0 {
			t.Fatalf("Linux 无界面下不应调用桌面选文件夹回调，实际 %q", got)
		}
		return
	}
	cases := []struct {
		name string
		args ops.Args
		want string
	}{
		{"传了标题", ops.ArgsOf(map[string]any{"title": "选择 MineDeck 存放位置"}), "选择 MineDeck 存放位置"},
		{"首尾有空白", ops.ArgsOf(map[string]any{"title": "  选择服务器存放文件夹\n"}), "选择服务器存放文件夹"},
		{"夹着控制字符", ops.ArgsOf(map[string]any{"title": "选择\x07地图\r存档文件夹"}), "选择地图存档文件夹"},
		{"太长的截掉", ops.ArgsOf(map[string]any{"title": strings.Repeat("长", maxPickDirTitle+20)}), strings.Repeat("长", maxPickDirTitle)},
		{"只有空白", ops.ArgsOf(map[string]any{"title": " \t "}), "选择文件夹"},
		{"空对象", ops.ArgsOf(map[string]any{}), "选择文件夹"},
		{"没带参数（旧界面）", nil, "选择文件夹"},
	}
	for _, c := range cases {
		got = nil
		res, err := reg.Do(context.Background(), local, "host.pickdir", c.args)
		if err != nil {
			t.Fatalf("%s：%v", c.name, err)
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s：对话框标题应为 %q，实际 %q", c.name, c.want, got)
		}
		if m, ok := res.(map[string]string); !ok || m["path"] != `D:\MC` {
			t.Errorf("%s：应原样返回选中的路径，实际 %#v", c.name, res)
		}
	}

	// 标题不是字符串：按参数说明报 400，不弹对话框
	got = nil
	if _, err := reg.Do(context.Background(), local, "host.pickdir", ops.ArgsOf(map[string]any{"title": 5})); ops.CodeOf(err) != 400 || len(got) != 0 {
		t.Errorf("标题不是字符串应报 400、不弹对话框：err=%v，弹了 %q", err, got)
	}

	// 对话框已经开着：照旧报 409
	pickFolder = func(string, func(string, ...any)) (string, error) { return "", hostdlg.ErrBusy }
	if _, err := reg.Do(context.Background(), local, "host.pickdir", ops.ArgsOf(map[string]any{"title": "选择文件夹"})); ops.CodeOf(err) != 409 || !errors.Is(err, hostdlg.ErrBusy) {
		t.Errorf("对话框已经开着时应报 409：%v", err)
	}
}
