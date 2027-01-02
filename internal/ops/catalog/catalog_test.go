package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// newCatalog 临时程序目录里放一个停止的实例「生存服」，建好注册表。
func newCatalog(t *testing.T) (*ops.Registry, string) {
	t.Helper()
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	oldKeyDir := secret.KeyDir()
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(app.ServersDir, "s1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := json.Marshal(inst.Settings{Name: "生存服", Core: "paper", MC: "1.21.4", XmxMB: 2048, XmsMB: 1024})
	props := filepath.Join(dir, "server.properties")
	for p, body := range map[string]string{filepath.Join(dir, "instance.json"): string(s), props: "motd=hello\nmax-players=20\n"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333}), props
}

// stageLevels v3.3.0 阶段 3 到 6 并行开发时各阶段新操作的风险等级，由各自的 *_levels_test.go 的 init 加进来，
// 省得几个阶段同时改下面这张大表（并行约定第四节）。
var stageLevels []map[ops.Level][]string

// stageLocalOnly 同上，各阶段新加的「仅本机」操作名，由各自的 *_levels_test.go 的 init 加进来。
var stageLocalOnly []string

// 风险等级和「仅本机」按设计文档 §3.3、§5.2 定。
func TestLevelsFollowDesign(t *testing.T) {
	reg, _ := newCatalog(t)
	want := map[ops.Level][]string{
		ops.Read: {"app.info", "app.update.check", "instance.list", "task.get", "task.list", "task.wait", "instance.verify", "instance.props.get", "instance.policies.get",
			"instance.backups.list", "instance.players.get", "instance.resources.search", "mc.cores", "mc.versions", "mc.builds",
			"java.list", "java.scan", "tunnel.list", "ops.log",
			// 第三阶段：排错用的读能力
			"instance.console.tail", "instance.logs.read", "instance.crashes", "instance.diag", "instance.diag.pack", "ui.guide", "ui.lookup", "instance.mods.list", "instance.config.read", "port.check"},
		ops.Write: {"instance.create", "instance.start", "instance.settings.set", "instance.props.set", "instance.policies.set",
			"instance.backup.create", "instance.whitelist.add", "instance.whitelist.remove", "instance.whitelist.set", "instance.resources.install", "tunnel.start",
			"instance.java.set", "instance.config.write", "instance.mods.toggle"},
		ops.Danger: {"instance.stop", "instance.kill", "instance.command", "instance.backup.restore", "instance.players.op",
			"instance.players.deop", "instance.players.kick", "instance.players.ban", "instance.players.pardon", "tunnel.stop",
			"instance.restart"},
		ops.HumanOnly: {"app.config.set", "app.shutdown", "app.update.apply", "host.pickdir", "host.openpath", "instance.import", "task.cancel",
			"instance.delete", "instance.starterr.clear", "instance.opendir", "instance.backup.delete", "java.add", "java.remove", "tunnel.add", "tunnel.update", "tunnel.delete",
			// beta.3 R10：插件 / 模组页「已安装」里的删除，同删除备份、删除服务器，只许人点
			"instance.mods.delete",
			// AI 设置（第二阶段）：AI 永远看不到、也改不了自己的设置和 Key（§3.3）
			"ai.settings.get", "ai.profile.save", "ai.profile.use", "ai.profile.remove", "ai.models.list", "ai.test", "ai.quota.set", "ai.prices.set", "ai.prices.refresh",
			"ai.assistant.set",
			// 接管已有服务器：要读主机上任意一个文件夹，只许人在本机操作
			"instance.adopt.scan", "instance.adopt",
			"instance.creating.list", "instance.creating.discard",
			// 整合包导入的待决文件：要收这台电脑上的文件，只许人在本机操作
			"instance.import.pending",
			// 按服务器查、处置没装上的文件（beta.3 R09）：清单是服务器文件夹里读来的不可信文字，不给 AI；处置同上只许本机
			"instance.import.pending.get", "instance.import.pending.resolve",
			// beta.3 R08：新建、导入、接管的表单拿默认端口（MineDeck 里别的服务器都没用的最小端口）。只读，但只给界面用，不进 AI 的工具清单
			"port.suggest",
			// A28：界面「启动与内存」页实时试算保存参数结果。只读且不记操作记录，不进 AI 工具清单
			"instance.settings.preview",
			// 关掉详情页头的 MCDR 提示：只给界面用，进操作记录
			"instance.mcdrnotice.dismiss"},
	}
	// 穿透平台账户：一律只许人操作；除了看连接状态，都只许在本机（要用到或改动平台凭据）
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "account.status", "account.overview", "account.nodes", "account.tunnels",
		"account.openfrp.authorize", "account.openfrp.cancel", "account.natfrp.connect", "account.disconnect",
		"account.tunnel.create", "account.tunnel.import", "account.tunnel.delete", "account.tunnel.remote.delete")

	// 音乐共享（第五阶段）：开始、停止广播这类操作只能由人来（§8.6）
	for level, names := range map[ops.Level][]string{
		ops.Read: {"music.status"}, ops.Write: {"music.bridge.install", "music.svc.install", "music.voicehost.set"},
		ops.HumanOnly: {"music.sources", "music.start", "music.stop", "music.settings.set", "music.settings.open", "music.system.confirm"},
	} {
		want[level] = append(want[level], names...)
	}
	// 游戏内 AI（第四阶段）：游戏里只能调 game.info；「游戏内 AI」标签的操作 AI 永远看不到、也改不了
	want[ops.Read] = append(want[ops.Read], "game.info")
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "gameai.get", "gameai.set", "gameai.test", "gameai.log", "gameai.whitelist")
	// AI 伙伴（第七阶段）：看状态是读；装模组、改设置、刷出、移除、全部停下是写（AI 只能提出）；伙伴的动作只走游戏内 AI 的工具，不是登记的操作
	want[ops.Read] = append(want[ops.Read], "companion.status")
	// 实例交接包：读摘要是读；导出只多写一个 zip，是写（AI 可提出、人确认）；导入解包落任意文件并注册实例，
	// 同 instance.import（导入整合包）的先例，仅人工
	want[ops.Read] = append(want[ops.Read], "instance.transfer.scan")
	want[ops.Write] = append(want[ops.Write], "instance.transfer.export")
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "instance.transfer.import")
	want[ops.Write] = append(want[ops.Write], "companion.install", "companion.settings.set", "companion.spawn", "companion.despawn", "companion.stop")
	// 增减项目直接暂存并记入操作记录，清空和安装都需要提案。
	want[ops.Read] = append(want[ops.Read], "modcart.search", "modcart.list", "modcart.deps", "instance.mods.deps")
	want[ops.Stage] = append(want[ops.Stage], "modcart.add", "modcart.remove", "case.note", "feedback.draft")
	// 故障案例：AI 只能写原因和解决办法；看报告、确认修好、提交、撤回、删除只许人来
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "case.list", "case.report", "case.resolve", "case.hide", "case.submit", "case.withdraw", "case.delete", "feedback.list", "feedback.save")
	want[ops.Write] = append(want[ops.Write], "modcart.clear", "modcart.install")
	// 人从自己电脑上添加、移除 jar：文件是人给的，仅人工（不限本机）
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "modcart.local.add", "modcart.local.remove")
	// 草稿清单记下是给哪台新服务器挑的：只有向导在人点了「创建」以后记，AI 记了能把详情页的提示挂到任意服务器上（A31）
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "modcart.draft.target")
	// 地图导入：世界状态（恢复点列表）是读；读本机文件夹的检测只许人在本机；检测上传、预览、导入、换回、删恢复点都仅人工
	want[ops.Read] = append(want[ops.Read], "world.status")
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "world.import.scanpath", "world.import.scan", "world.import.readme", "world.import.plan",
		"world.import.run", "world.import.cancel", "world.import.discard", "world.restore", "world.point.delete", "world.recover.retry")
	// 工具箱：皮肤包与整合包导出只通过界面使用，仅人工
	want[ops.HumanOnly] = append(want[ops.HumanOnly], "toolbox.skinpack.preview", "toolbox.skinpack.build",
		"toolbox.mrpack.draft.get", "toolbox.mrpack.draft.save", "toolbox.mrpack.preview", "toolbox.mrpack.build", "toolbox.download",
		"toolbox.serverpack.analyze", "toolbox.serverpack.select", "toolbox.serverpack.check", "toolbox.serverpack.get", "toolbox.serverpack.verify", "toolbox.serverpack.build",
		"toolbox.serverpack.save", "toolbox.serverpack.supplement", "toolbox.serverpack.import", "toolbox.serverpack.discard", "toolbox.serverpack.download",
		"toolbox.serverpack.trust")
	// v3.3.0 阶段 3 到 6：各阶段的等级写在各自的 *_levels_test.go 里
	for _, extra := range stageLevels {
		for level, names := range extra {
			want[level] = append(want[level], names...)
		}
	}

	n := 0
	for level, names := range want {
		for _, name := range names {
			n++
			op := reg.Op(name)
			if op == nil {
				t.Errorf("没有登记 %s", name)
				continue
			}
			if op.Level != level {
				t.Errorf("%s 的等级是 %s，应为 %s", name, op.Level, level)
			}
		}
	}
	if got := len(reg.List()); got != n {
		t.Errorf("登记了 %d 个操作，上表列了 %d 个", got, n)
	}
	var local []string
	for _, op := range reg.List() {
		if op.LocalOnly {
			local = append(local, op.Name)
		}
		if op.Title == "" {
			t.Errorf("%s 没有中文标题", op.Name)
		}
		if op.Params != nil {
			if _, err := json.Marshal(op.Params); err != nil {
				t.Errorf("%s 的参数说明编不成 JSON：%v", op.Name, err)
			}
		}
	}
	slices.Sort(local)
	wantLocal := strings.Split("account.disconnect,account.natfrp.connect,account.nodes,account.openfrp.authorize,account.openfrp.cancel,"+
		"account.overview,account.tunnel.create,account.tunnel.delete,account.tunnel.import,account.tunnel.remote.delete,account.tunnels,"+ // 穿透平台账户
		"ai.assistant.set,ai.models.list,ai.prices.refresh,ai.prices.set,ai.profile.save,ai.profile.use,ai.profile.remove,ai.quota.set,ai.test,"+
		"gameai.set,gameai.whitelist,"+ // 第四阶段：授权名单和命令模板只能在本机改（§3.3）
		"host.openpath,host.pickdir,instance.adopt,instance.adopt.scan,instance.creating.discard,instance.creating.list,instance.import,instance.import.pending,instance.import.pending.resolve,instance.opendir,java.add,java.remove"+
		",music.sources,music.start,music.settings.open,music.system.confirm"+ // 第五阶段
		",toolbox.serverpack.import,toolbox.serverpack.save,toolbox.serverpack.supplement,toolbox.serverpack.trust"+
		",world.import.scanpath", ",") // 地图导入：读本机文件夹
	wantLocal = append(wantLocal, stageLocalOnly...)
	slices.Sort(wantLocal)
	if !slices.Equal(local, wantLocal) {
		t.Errorf("仅本机的操作：%v，应为 %v", local, wantLocal)
	}
}

// AI 的工具清单里没有仅人工的操作；游戏内 AI 只能调 game.info（第四阶段开放的唯一一个，§6.4）。
func TestAIToolLists(t *testing.T) {
	reg, _ := newCatalog(t)
	for _, op := range reg.Available(ops.Caller{Source: ops.SrcAssistant, Local: true}) {
		if op.Level == ops.HumanOnly {
			t.Errorf("助手的工具清单里有仅人工的操作 %s", op.Name)
		}
	}
	// +4：音乐共享（第五阶段）的读 1 + 写 3；+1：game.info（第四阶段，助手的工具清单里另外去掉了）；+6：AI 伙伴（第七阶段）的读 1 + 写 5；
	// +2：交接包的读摘要 + 写导出（导入是仅人工）；+8：自选模组 + 购物车的读 4 + 暂存 2 + 写 2；+1：地图导入只有世界状态（读）
	// +1：远程语音（#48）只有看状态（读），开启和记「不需要」仅人工
	// +5：等待任务、验收服务器、排错资料包、手动引导、查界面入口；+2：写故障的原因和解决办法、记下 MineDeck 的问题（都是暂存）
	if n := len(reg.Available(ops.Caller{Source: ops.SrcAssistant, Local: true})); n != 24+14+11+4+1+6+2+8+1+1+5+2 {
		t.Errorf("助手能用 %d 个操作，应为读 24 + 写 14 + 危险 11 + 音乐共享 4 + game.info 1 + AI 伙伴 6 + 交接包 2 + 购物车 8 + 地图 1 + 远程语音 1 + AI 底座 5 + 故障案例和反馈 2", n)
	}
	if l := reg.Available(ops.Caller{Source: ops.SrcGameChat, Actor: "Steve"}); len(l) != 1 || l[0].Name != "game.info" {
		t.Errorf("游戏内 AI 只能调 game.info：%v", l)
	}
	if l := reg.Available(ops.Caller{Source: ops.SrcCompanion, Actor: "伙伴"}); len(l) != 1 || l[0].Name != "game.info" {
		t.Errorf("AI 伙伴也只放行 InGame 的读操作：%v", l)
	}
}

// 后台任务列表是读操作：界面、局域网设备、应用内助手和外部 AI（MCP）都能直接查，游戏里不能；
// 一个任务都没有时是 []，有了以后新建的在前，每项是列表摘要（不带日志）。
func TestTaskList(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := context.Background()
	list := func(c ops.Caller) string {
		t.Helper()
		res, err := reg.Do(ctx, c, "task.list", nil)
		if err != nil {
			t.Fatalf("%s 查任务列表：%v", c.Source, err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if got := list(ui); got != "[]" {
		t.Fatalf("没有任务时应是 []：%s", got)
	}
	first, _ := mgr.Tasks.New("创建服务器 测试服（paper 1.21.4）", []string{"下载服务端核心"})
	first.Logf("这行日志不该进列表")
	first.Fail(errors.New("下载失败"))
	second, _ := mgr.Tasks.New("导出交接包 生存服（paper 1.21.4）", []string{"收集清单"})
	second.SetKind("transfer-out")
	second.StartStep(0)
	want := `[{"id":"` + second.ID() + `","title":"导出交接包 生存服（paper 1.21.4）","kind":"transfer-out","step":"收集清单","ended":false},` +
		`{"id":"` + first.ID() + `","title":"创建服务器 测试服（paper 1.21.4）","ended":true,"error":"下载失败"}]`
	for _, c := range []ops.Caller{ui, {Source: ops.SrcLAN, Actor: "192.168.1.23"}, {Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}, {Source: ops.SrcMCP, Actor: "外部 AI"}} {
		if got := list(c); got != want {
			t.Errorf("%s 查到的列表：\n%s\n应为：\n%s", c.Source, got, want)
		}
	}
	if _, err := reg.Do(ctx, ops.Caller{Source: ops.SrcGameChat, Actor: "Steve"}, "task.list", nil); ops.CodeOf(err) != 403 {
		t.Errorf("游戏内 AI 不能查任务列表：%v", err)
	}
	if recs, _ := reg.Log.Query(ops.Query{Op: "task.list"}); len(recs) != 0 {
		t.Errorf("读操作不写操作记录：%+v", recs)
	}
}

// 真实操作上的提案：AI 提出改 server.properties，预览列出改前改后；确认前文件被别人改过，提案作废；
// 重新提出、文件没变时确认，按提案里的参数原样写进文件，操作记录写明提案编号和确认人。
func TestPropsProposalFlow(t *testing.T) {
	reg, props := newCatalog(t)
	ctx := context.Background()
	ai := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	args := ops.Args(`{"inst":"生存服","pairs":[{"key":"max-players","value":"10"},{"key":"motd","value":"hello"}]}`)
	propose := func() *ops.Proposal {
		t.Helper()
		res, err := reg.Do(ctx, ai, "instance.props.set", args)
		if err != nil {
			t.Fatal(err)
		}
		return res.(*ops.Proposal)
	}
	p := propose()
	if len(p.Plan.Changes) != 1 || p.Plan.Changes[0] != (ops.Change{What: "max-players", Before: "20", After: "10"}) {
		t.Fatalf("预览的改动不对（motd 没变不该列出来）：%+v", p.Plan.Changes)
	}
	read := func() string { b, _ := os.ReadFile(props); return string(b) }
	if !strings.Contains(read(), "max-players=20") {
		t.Fatal("没确认就改了文件")
	}
	// 确认前有人在别处改了这个文件
	if err := os.WriteFile(props, []byte("motd=changed elsewhere\nmax-players=20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Confirm(ctx, ui, p.ID, false); ops.CodeOf(err) != 409 || !strings.Contains(err.Error(), "server.properties") {
		t.Fatalf("文件变了，提案应作废：%v", err)
	}
	if !strings.Contains(read(), "max-players=20") {
		t.Fatal("作废的提案不该改文件")
	}
	p = propose()
	if _, err := reg.Confirm(ctx, ui, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "max-players=10") || !strings.Contains(got, "motd=hello") {
		t.Fatalf("没有按提案的参数写：%s", got)
	}
	// 记录（新的在前）：执行、第二次提出、作废（文件变了）、第一次提出
	recs, _ := reg.Log.Query(ops.Query{})
	var events []string
	for _, r := range recs {
		events = append(events, r.Event)
	}
	if strings.Join(events, ",") != ",propose,void,propose" {
		t.Fatalf("操作记录的节点：%q", events)
	}
	if recs[0].Proposal != p.ID || recs[0].ApprovedBy != "本机" || recs[0].Src != ops.SrcAssistant || recs[0].Inst != "生存服" || !recs[0].OK {
		t.Fatalf("操作记录：%+v", recs[0])
	}
	if v := recs[2]; v.OK || !strings.Contains(v.Err, "server.properties") || v.ApprovedBy != "本机" {
		t.Errorf("作废的记录应写明原因：%+v", v)
	}
	// 危险操作的预览带上警告；实例不存在时连提案都不生成
	res, err := reg.Do(ctx, ai, "instance.kill", ops.Args(`{"inst":"生存服"}`))
	if err != nil || res.(*ops.Proposal).Plan.Warning == "" {
		t.Fatalf("强杀的提案应带警告：%v %+v", err, res)
	}
	if _, err := reg.Do(ctx, ai, "instance.stop", ops.Args(`{"inst":"没有这个服"}`)); ops.CodeOf(err) != 404 {
		t.Fatalf("实例不存在时应直接报 404：%v", err)
	}
}

// 隧道跟着实例自动启停也写操作记录（测试报告第五轮）：来源 schedule、actor「跟随实例」、带实例名，失败的带上错误。
// 这里是樱花还没有 frpc 时的跟随启动：测试里不连外网（见 TestMain），查樱花的下载信息马上失败。
func TestTunnelFollowWritesOpLog(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("需要已接入凭据存储的平台")
	}
	newCatalog(t) // 只用它准备好临时程序目录
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	tt, err := tun.Add(tunnel.Tunnel{Provider: "natfrp", Name: "游戏", Credential: "k", ProxyID: "10", Bound: "生存服", AutoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Env{Mgr: mgr, Tun: tun, Port: 27333})
	tun.StartBound("生存服")
	deadline := time.Now().Add(8 * time.Second)
	for {
		recs, _ := reg.Log.Query(ops.Query{Inst: "生存服", Op: "tunnel."})
		if len(recs) > 0 {
			r := recs[0]
			errOK := strings.Contains(r.Err, "没能向樱花穿透查到 frpc 的版本和下载地址") ||
				(runtime.GOOS == "linux" && strings.Contains(r.Err, "内网穿透目前只支持 Windows"))
			if r.Op != "tunnel.start" || r.Src != ops.SrcSchedule || r.Actor != "跟随服务器" || r.OK || !errOK ||
				!strings.Contains(string(r.Args), `"id":"`+tt.ID+`"`) || !strings.Contains(string(r.Args), `"tunnel":"游戏"`) {
				t.Fatalf("跟随启动的操作记录：%+v（args %s）", r, r.Args)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("跟随启动失败没有写操作记录")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// 服务器启动时隧道配置读不出来（这里是内容坏了）：跟随的隧道一条也拉不起来，以前只记一行程序日志。
// 现在操作记录里记一条（来源 schedule、带实例名、带原因），服务器的控制台里也说一句（A59）。
func TestTunnelFollowLoadErrorWritesOpLogAndConsole(t *testing.T) {
	newCatalog(t)
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(`{"seq":1,"tunnels":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	if tun.LoadErr() == nil {
		t.Fatal("坏了的 tunnels.json 应读不出来")
	}
	reg := New(Env{Mgr: mgr, Tun: tun, Port: 27333})
	tun.StartBound("生存服")
	recs, _ := reg.Log.Query(ops.Query{Inst: "生存服", Op: "tunnel."})
	if len(recs) != 1 || recs[0].Op != "tunnel.start" || recs[0].Src != ops.SrcSchedule || recs[0].Actor != "跟随服务器" || recs[0].OK ||
		!strings.Contains(recs[0].Err, "这次没有拉起跟随启动的隧道") || !strings.Contains(recs[0].Err, "tunnels.json 的内容坏了") {
		t.Fatalf("操作记录：%+v", recs)
	}
	i, err := mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	// 控制台局域网里也看得到：说给人看的那句，不带 tunnels.json 的完整路径和解析器的原话（原文在操作记录里）
	if lines := strings.Join(i.Console.Lines(), "\n"); !strings.Contains(lines, "[MineDeck] 隧道配置读不出来，有隧道跟随这台服务器启动的话，这次没有拉起") ||
		!strings.Contains(lines, (&tunnel.LoadError{Corrupt: true}).Hint()) || strings.Contains(lines, app.Base) || strings.Contains(lines, "JSON") {
		t.Fatalf("服务器控制台里应说一句短的：%q", lines)
	}
}

// tunnels.json 里有以前撞了号的隧道（A58）：程序启动时读它换的号，那时操作层还没建（main 里 tunnel.NewManager 在
// catalog.New 之前），登记回调时补记一条：来源 schedule、op 为 tunnel.renumber，带换了哪几条和备份的文件名，不带凭据。
func TestTunnelRenumberAtStartupWritesOpLog(t *testing.T) {
	newCatalog(t)
	data := `{"seq":1,"tunnels":[{"id":"tun1","provider":"natfrp","name":"游戏","credential":"dpapi:QUFBQS1mYWtlLXR3bw==","proxyId":"10","autoStart":false},` +
		`{"id":"tun1","provider":"natfrp","name":"语音","credential":"dpapi:RkFLRS1ub3QtYS1yZWFsLWNyZWQ+Lz0=","proxyId":"11","autoStart":false}]}`
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	reg := New(Env{Mgr: mgr, Tun: tun, Port: 27333})
	recs, _ := reg.Log.Query(ops.Query{Op: "tunnel.renumber"})
	if len(recs) != 1 {
		t.Fatalf("启动时换了号，应补记一条操作记录：%+v", recs)
	}
	r, args := recs[0], string(recs[0].Args)
	if r.Src != ops.SrcSchedule || r.Actor != "读取隧道配置" || !r.OK || !strings.Contains(args, `"from":"tun1","to":"tun2"`) ||
		!strings.Contains(args, `"tunnel":"语音"`) || !strings.Contains(args, `"backup":"tunnels.json.bak-`) || strings.Contains(args, "dpapi:") {
		t.Fatalf("换号的操作记录：%+v（args %s）", r, args)
	}
}
