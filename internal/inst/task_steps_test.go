package inst

import (
	"context"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
	"strings"
	"testing"
)

// 从实际的登记入口取得任务。包名特意与目标不同，避免完成后跳到源服务器。
func TestDeploymentTaskSteps(t *testing.T) {
	m := &Manager{Tasks: tasks.NewManager()}
	req := CreateReq{Name: "target", Core: mcsrc.CoreVanilla, MC: "1.21.4"}
	pack := &modpack.Pack{Name: "source"}
	adopt := AdoptReq{Name: req.Name, Core: req.Core, MC: req.MC}
	const base = "resolveVersion:解析版本信息|prepareJava:准备 Java 运行时|downloadCore:下载服务端核心|installCore:安装服务端"
	const create = base + "|writeConfig:写入配置文件|writeScripts:生成启动脚本"
	const register = "checkServer:检查服务器文件夹|prepareJava:准备 Java 运行时|registerServer:登记到 MineDeck"
	for _, tc := range []struct {
		name, kind, steps string
		makeTask          func() (*tasks.Task, context.Context)
	}{
		{"create", "", create, func() (*tasks.Task, context.Context) { return m.newCreateTask(req) }},
		{"modpack", "modpack", create + "|downloadPack:下载整合包文件|applyOverrides:应用整合包覆盖", func() (*tasks.Task, context.Context) { return m.newModpackTask(req, pack) }},
		{"serverPack", "server-in", create + "|unpackServer:解压服务端文件", func() (*tasks.Task, context.Context) { return m.newServerPackTask(req, pack) }},
		{"server", "server-in", "unpackServer:解压服务端文件|detectCore:识别核心和版本|prepareJava:准备 Java|registerServer:登记到 MineDeck", func() (*tasks.Task, context.Context) { return m.newServerImportTask(req, pack) }},
		{"copy", "adopt", "copyServer:复制服务器文件|" + register, func() (*tasks.Task, context.Context) { return m.newAdoptCopyTask(adopt) }},
		{"adopt", "adopt", register, func() (*tasks.Task, context.Context) { return m.newAdoptTask(adopt) }},
		{"reinstall", "core", base + "|replaceCore:替换核心文件", func() (*tasks.Task, context.Context) {
			return m.newReinstallTask(Settings{Name: req.Name, Core: req.Core, MC: req.MC})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, tunnel := range []bool{false, true} {
				req.Tunnel = nil
				want := tc.steps
				if tunnel {
					if tc.kind == "adopt" || tc.kind == "core" {
						continue
					}
					req.Tunnel = &CreateTunnelReq{Provider: "custom"}
					want += "|setupTunnel:配置内网穿透隧道"
				}
				task, _ := tc.makeTask()
				snap := task.WebSnapshot()
				var got []string
				for _, st := range snap.Steps {
					got = append(got, st.ID+":"+st.Name)
					if st.NameMsg != nil && st.NameMsg.Text != st.Name {
						t.Errorf("步骤消息不符 %+v", st)
					}
				}
				if snap.Inst != "target" || task.Summary().Inst != "target" || snap.Kind != tc.kind || strings.Join(got, "|") != want {
					t.Fatalf("任务登记不符 %+v", snap)
				}
				if tc.name == "create" && (snap.TitleMsg == nil || snap.TitleMsg.Text != snap.Title || snap.Steps[0].NameMsg == nil) {
					t.Fatal("缺少标题或步骤消息")
				}
				task.Finish(req.Name)
			}
		})
	}
}
