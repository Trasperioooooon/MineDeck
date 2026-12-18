package catalog

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/toolbox"
	"minedeck/internal/tunnel"
)

// localOnlyWantFor 两个平台的完整文字写死在调用处：不调 ops.LocalOnlyMsg 算期望，平台分派写反了也查得出来。
func localOnlyWantFor(windows, linux string) string {
	if runtime.GOOS == "linux" {
		return linux
	}
	return windows
}

// 在 Run 里自己回的「仅本机」403（不经 ops.allow 的 LocalMsg）也按平台说去哪儿做：存放文件夹、自定义更新仓库、
// 工具箱「同时保存到本机指定文件夹」。状态码照旧 403；Windows 上一个字不变。
func TestRunLocalOnlyMsgsByPlatform(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.5"}
	check := func(name string, err error, want string) {
		t.Helper()
		if ops.CodeOf(err) != 403 || err == nil || err.Error() != want {
			t.Errorf("%s：应为 403「%s」，实际 %v", name, want, err)
		}
	}

	_, err := reg.Do(ctx, lan, "app.config.set", ops.ArgsOf(map[string]any{"serversDir": ""}))
	check("存放文件夹", err, localOnlyWantFor("存放文件夹仅支持在本机修改", "存放文件夹仅支持在经 SSH 转发打开的管理页里修改"))
	_, err = reg.Do(ctx, lan, "app.config.set", ops.ArgsOf(map[string]any{"backupsDir": "/x"}))
	check("备份文件夹", err, localOnlyWantFor("存放文件夹仅支持在本机修改", "存放文件夹仅支持在经 SSH 转发打开的管理页里修改"))

	// 自定义更新仓库只在 Linux 无界面版上拦（说法跟着程序实际跑在哪个系统上）
	restore := app.SetLinuxHeadlessForTest(true)
	_, err = reg.Do(ctx, lan, "app.config.set", ops.ArgsOf(map[string]any{"updateRepo": "someone/MineDeck"}))
	restore()
	check("自定义更新仓库", err, localOnlyWantFor("自定义更新仓库仅支持在本机修改", "自定义更新仓库仅支持在经 SSH 转发打开的管理页里修改"))

	// 工具箱：两种产物都只许本机指定保存目录
	mgr, err2 := inst.NewManager()
	if err2 != nil {
		t.Fatal(err2)
	}
	tb := toolbox.New(toolbox.Options{Mgr: mgr, CacheDir: filepath.Join(app.CacheDir, "toolbox"), DataDir: filepath.Join(app.Base, "data", "toolbox"), Tasks: tasks.NewManager()})
	treg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Toolbox: tb})
	wantDest := localOnlyWantFor("保存到本机指定文件夹仅支持在本机操作（远程管理时请直接点击下载）",
		"保存到本机指定文件夹仅支持在经 SSH 转发打开的管理页里操作（远程管理时请直接点击下载）")
	_, err = treg.Do(ctx, lan, "toolbox.skinpack.build", ops.ArgsOf(map[string]any{"mc": "1.21.4", "destDir": "/tmp/x"}))
	check("皮肤资源包的保存目录", err, wantDest)
	_, err = treg.Do(ctx, lan, "toolbox.mrpack.build", ops.ArgsOf(map[string]any{"inst": "生存服", "destDir": "/tmp/x"}))
	check("整合包的保存目录", err, wantDest)
}

// 从别的设备调「检测本机的地图」：这句的措辞和「仅支持在本机」不同，按平台另写；Windows 上原样。
func TestWorldScanLocalMsgByOS(t *testing.T) {
	if got := worldScanLocalMsgFor("windows"); got != "选本机的地图文件夹只能在这台电脑上操作；在别的设备上请上传地图的 ZIP 压缩包" {
		t.Errorf("Windows：%q", got)
	}
	if got := worldScanLocalMsgFor("linux"); got != "填服务器上的地图路径仅支持在经 SSH 转发打开的管理页里操作；在别的设备上请上传地图的 ZIP 压缩包" {
		t.Errorf("Linux：%q", got)
	}
}
