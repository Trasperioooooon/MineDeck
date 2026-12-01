package inst

import (
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

func TestSwitchBuildValidation(t *testing.T) {
	mgr := &Manager{
		Tasks: tasks.NewManager(),
		insts: map[string]*Instance{
			"van":   {Settings: Settings{Name: "van", Core: mcsrc.CoreVanilla, MC: "1.21.4"}, Dir: t.TempDir(), state: "stopped"},
			"oth":   {Settings: Settings{Name: "oth", Core: mcsrc.CoreOther, MC: "1.20.1"}, Dir: t.TempDir(), state: "stopped"},
			"proxy": {Settings: Settings{Name: "proxy", Core: mcsrc.CoreVelocity, MC: "3.4.0"}, Dir: t.TempDir(), state: "stopped"},
			"run":   {Settings: Settings{Name: "run", Core: mcsrc.CorePaper, MC: "1.21.4"}, Dir: t.TempDir(), state: "running"},
			"busy":  {Settings: Settings{Name: "busy", Core: mcsrc.CorePaper, MC: "1.21.4"}, Dir: t.TempDir(), state: "stopped"},
		},
	}

	for _, name := range []string{"van", "oth", "proxy"} {
		if _, err := mgr.SwitchBuildAsync(name, "100"); err == nil || !strings.Contains(err.Error(), "不支持指定构建") {
			t.Fatalf("%s 应拒绝指定构建，实际：%v", name, err)
		}
	}

	if _, err := mgr.SwitchBuildAsync("run", "100"); err == nil || !strings.Contains(err.Error(), "停止服务器") {
		t.Fatalf("运行中服务器应拒绝切换构建，实际：%v", err)
	}

	if _, err := mgr.SwitchBuildAsync("busy", "../100"); err == nil || !strings.Contains(err.Error(), "格式") {
		t.Fatalf("非法构建号应拒绝，实际：%v", err)
	}

	release, err := mgr.BeginWorldChangeInstance(mgr.insts["busy"], "换地图测试占位")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := mgr.SwitchBuildAsync("busy", "100"); err == nil {
		t.Fatalf("存在并发占位时应拒绝切换构建")
	}
}
