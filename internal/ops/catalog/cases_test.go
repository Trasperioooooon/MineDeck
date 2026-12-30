package catalog

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/cases"
	"minedeck/internal/events"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// newCaseBench 一台真的登记过的服务器，控制台里放一次缺前置的启动失败，再由用例发事件。
func newCaseBench(t *testing.T) (*ops.Registry, *cases.Service, *inst.Manager, *inst.Instance, func(typ string)) {
	t.Helper()
	newCatalog(t)
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	i := mgr.List()[0]
	var emit func(events.Event)
	opts := caseOptions(mgr, nil, NewRedactor("", nil))
	opts.Dir, opts.Ready = t.TempDir(), nil
	opts.Subscribe = func(fn func(events.Event)) { emit = fn }
	opts.Endpoint, opts.Client = "", nil
	svc := cases.New(opts)
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, Cases: svc})
	return reg, svc, mgr, i, func(typ string) {
		emit(events.Event{Type: "instance." + typ, Data: map[string]any{"instance": i.Name}})
	}
}

func TestCaseCreationTimeWiring(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	i := mgr.List()[0]
	created := time.Date(2026, 12, 20, 12, 34, 56, 123, time.UTC)
	i.CreatedAt = created
	opts := caseOptions(mgr, nil, NewRedactor("", nil))
	if !opts.Instances[i.Name].Equal(created) {
		t.Fatalf("启动清单缺少创建时间：%v", opts.Instances)
	}
	current, err := opts.Probe(i.Name)
	if err != nil || !current.CreatedAt.Equal(created) {
		t.Fatalf("运行时读取的创建时间不符：%v，%v", current.CreatedAt, err)
	}
}

func crashConsole(i *inst.Instance, more ...string) {
	for _, l := range append(append([]string{"[MineDeck] 启动: java -Xmx4096M -jar server.jar nogui"}, more...),
		"[12:00:00] [main/ERROR]: Failed to start the minecraft server in "+i.Dir,
		"java.lang.IllegalStateException: Steve_01 broke it",
		"\tat com.example.Foo.bar(Foo.java:1)",
		"[MineDeck] 服务器进程已退出（exit status 1）") {
		i.Console.Append(l)
	}
}

func caseDo[T any](t *testing.T, reg *ops.Registry, c ops.Caller, op string, args any) T {
	t.Helper()
	res, err := reg.Do(t.Context(), c, op, ops.ArgsOf(args))
	if err != nil {
		t.Fatalf("%s：%v", op, err)
	}
	b, _ := json.Marshal(res)
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s：%v", op, err)
	}
	return v
}

var caseUI = ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

// AI 能写原因和解决办法，直接执行、不出确认卡；看报告、确认、分享、删除都不许。
func TestCasePermissions(t *testing.T) {
	reg, _, _, i, ev := newCaseBench(t)
	crashConsole(i)
	ev("crash")
	id := caseDo[[]cases.Item](t, reg, caseUI, "case.list", map[string]any{"inst": i.Name})[0].ID
	for _, c := range []ops.Caller{{Source: ops.SrcAssistant, Local: true}, {Source: ops.SrcMCP, Actor: "Cursor", Local: true}} {
		if !slices.ContainsFunc(assistant.ToolOps(reg, c), func(op *ops.Op) bool { return op.Name == "case.note" }) {
			t.Errorf("%s 的工具里没有 case.note", c.Source)
		}
		caseDo[any](t, reg, c, "case.note", map[string]any{"inst": i.Name, "cause": "Steve_01 装错了 " + string(c.Source)})
		if n := len(reg.Pending("")); n != 0 {
			t.Errorf("不该出确认卡：%d", n)
		}
		for _, op := range []string{"case.list", "case.report", "case.resolve", "case.hide", "case.submit", "case.withdraw", "case.delete"} {
			if _, err := reg.Do(t.Context(), c, op, ops.ArgsOf(map[string]any{"inst": i.Name, "id": id, "digest": strings.Repeat("0", 64)})); ops.CodeOf(err) != 403 {
				t.Errorf("%s 不应能调用 %s：%v", c.Source, op, err)
			}
		}
	}
	for _, src := range []ops.Source{ops.SrcGameChat, ops.SrcCompanion} {
		if _, err := reg.Do(t.Context(), ops.Caller{Source: src}, "case.note", ops.ArgsOf(map[string]any{"inst": i.Name, "cause": "x"})); ops.CodeOf(err) != 403 {
			t.Errorf("%s 不应能写：%v", src, err)
		}
	}
	if _, err := reg.Do(t.Context(), caseUI, "case.report", ops.ArgsOf(map[string]any{"id": "c_000000000000"})); ops.CodeOf(err) != 404 {
		t.Errorf("没有的编号应报 404：%v", err)
	}
	if _, err := reg.Do(t.Context(), caseUI, "case.note", ops.ArgsOf(map[string]any{"inst": i.Name})); ops.CodeOf(err) != 400 {
		t.Errorf("两项都没写应报 400：%v", err)
	}
}

// 反馈 MineDeck 的问题：AI 只能写草稿，看、改都只许人来；没说是哪台服务器，也认得全部服务器的名字、玩家和存档。
func TestFeedback(t *testing.T) {
	reg, _, _, i, _ := newCaseBench(t)
	for name, s := range map[string]string{"usercache.json": `[{"name":"Steve_01"}]`, "server.properties": "motd=阿飞和朋友们\nlevel-name=skyland_2"} {
		if err := os.WriteFile(filepath.Join(i.Dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.AddCloudServer(app.CloudServerInput{Name: "老王的云", Method: "ssh", SSHHost: "wangmc.me", SSHPort: 22, SSHUser: "laowang", SSHAuth: "password"}); err != nil {
		t.Fatal(err)
	}
	text := "云服务器老王的云（laowang，wangmc.me）；Steve_01 在 " + i.Name + "（阿飞和朋友们）点「还原」没反应，存档 skyland_2，文件夹 " + i.Dir
	for _, c := range []ops.Caller{{Source: ops.SrcAssistant, Local: true, Session: "s1"}, {Source: ops.SrcMCP, Actor: "Cursor", Local: true}} {
		caseDo[any](t, reg, c, "feedback.draft", map[string]any{"problem": string(c.Source) + "：" + text})
		for _, op := range []string{"feedback.list", "feedback.save"} {
			if _, err := reg.Do(t.Context(), c, op, ops.ArgsOf(map[string]any{})); ops.CodeOf(err) != 403 {
				t.Errorf("%s 不应能调用 %s：%v", c.Source, op, err)
			}
		}
	}
	if _, err := reg.Do(t.Context(), ops.Caller{Source: ops.SrcGameChat}, "feedback.draft", ops.ArgsOf(map[string]any{"problem": "x"})); ops.CodeOf(err) != 403 {
		t.Errorf("游戏里不应能写：%v", err)
	}
	l := caseDo[[]cases.BugItem](t, reg, caseUI, "feedback.list", nil)
	if len(l) != 2 || l[0].By != "Cursor" || l[1].By != "" || l[1].Session != "s1" {
		t.Fatalf("%+v", l)
	}
	r := caseDo[cases.Report](t, reg, caseUI, "case.report", map[string]any{"id": l[0].ID})
	for _, w := range []string{"老王", "laowang", "wangmc", "Steve_01", i.Name, "阿飞", "skyland_2", i.Dir, filepath.Base(i.Dir)} {
		if strings.Contains(r.Text, w) {
			t.Errorf("没有隐去 %q：\n%s", w, r.Text)
		}
	}
	if !strings.Contains(r.Text, "点「还原」没反应") || !strings.Contains(r.Text, "MineDeck：") {
		t.Error(r.Text)
	}
}

// 名单、存档名、文件夹这些已知的名字从服务器文件夹里取得到，报告里一个不剩；停着时改的配置、经操作改的设置都算改动。
func TestCaseProbeAndReport(t *testing.T) {
	reg, svc, mgr, i, ev := newCaseBench(t)
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(i.Dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("usercache.json", `[{"name":"Steve_01","uuid":"x"}]`)
	write("whitelist.json", `[{"name":"小红"}]`)
	write("config/a.toml", "x=1")
	write("plugins/P/config.yml", "x: 1")
	write("world/serverconfig/create-server.toml", "x=1")
	write("config/minedeck/companion.properties", "x=1")
	write("config/voicechat/voicechat-server.properties", "voice_host=")
	write("config/big.db", "1")
	for n := range maxVisits + 50 { // 地图插件的图再多，也不能把排在后面的插件挤掉
		write("plugins/BlueMap/web/"+strconv.Itoa(n)+".json", "")
	}
	crashConsole(i, "[12:00:00] [main/ERROR]: 小红 lost items, needs mekanism 10.4.9.61 version")
	ev("crash")

	if got := configStamps(mgr, i.Name); got["config/a.toml"] == "" || got["plugins/P/config.yml"] == "" || got["world/serverconfig/create-server.toml"] == "" ||
		got["config/minedeck/companion.properties"] != "" || got["config/voicechat/voicechat-server.properties"] != "" || got["config/big.db"] != "" || got["usercache.json"] != "" || got["instance.json"] != "" {
		t.Errorf("配置清单不对：%v", got)
	}
	write("config/a.toml", "x=22222")
	if err := os.Chtimes(filepath.Join(i.Dir, "config", "a.toml"), time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	svc.BeforeStart(i.Name)
	ev("start")
	ev("ready")
	it := caseDo[[]cases.Item](t, reg, caseUI, "case.list", map[string]any{"inst": i.Name})[0]
	if it.State != cases.Open || it.Change != "修改文件 config/a.toml" {
		t.Fatalf("%+v", it)
	}
	caseDo[any](t, reg, caseUI, "case.resolve", map[string]any{"id": it.ID})
	r := caseDo[cases.Report](t, reg, caseUI, "case.report", map[string]any{"id": it.ID, "omit": []string{"mods"}})
	for _, bad := range []string{"Steve_01", "小红", i.Dir, filepath.Base(i.Dir), i.Name} {
		if strings.Contains(strings.ReplaceAll(r.Text, `\`, ""), strings.ReplaceAll(bad, `\`, "")) {
			t.Errorf("报告里有 %q：\n%s", bad, r.Text)
		}
	}
	if !strings.Contains(r.Text, "crash:IllegalStateException in com.example.Foo.bar") || !strings.Contains(r.Text, "由用户确认已解决") || !strings.Contains(r.Text, "<玩家> lost items, needs mekanism 10.4.9.61 version") {
		t.Errorf("%s", r.Text)
	}
}

// 局域网登录的人能看、能分享；AI 传的编号去掉，写进这台实例最近的一条；验收时的提醒只给 AI。
func TestCaseCallers(t *testing.T) {
	reg, svc, mgr, i, ev := newCaseBench(t)
	crashConsole(i)
	ev("crash")
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}
	id := caseDo[[]cases.Item](t, reg, lan, "case.list", map[string]any{"inst": i.Name})[0].ID
	caseDo[any](t, reg, bot, "case.note", map[string]any{"inst": i.Name, "id": "latest", "cause": "原因在这"})
	if r := caseDo[cases.Report](t, reg, lan, "case.report", map[string]any{"id": id}); !strings.Contains(r.Text, "原因在这") {
		t.Error("AI 写的没进去")
	}

	// 后台任务做完才算一步，失败的不算；换地图的服务器名从任务上取
	c := &cat{Env: Env{Mgr: mgr, Cases: svc}}
	change := func() string {
		return caseDo[[]cases.Item](t, reg, lan, "case.list", map[string]any{"inst": i.Name})[0].Change
	}
	failed, _ := mgr.Tasks.New("重新安装核心", nil)
	failed.Fail(os.ErrInvalid)
	c.trackOp(reg.Op("instance.core.reinstall"), i.Name, nil, map[string]string{"taskId": failed.ID()})
	task, _ := mgr.Tasks.New("换地图", nil)
	task.SetInst(i.Name)
	c.trackOp(reg.Op("world.import.run"), "", nil, map[string]string{"taskId": task.ID()})
	if got := change(); got != "" {
		t.Errorf("没做成的、还没做完的不算：%q", got)
	}
	task.Finish("")
	for end := time.Now().Add(5 * time.Second); change() == "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if got := change(); got != "导入并替换当前地图" {
		t.Errorf("做完了要算：%q", got)
	}
	if v, ok := reg.Do(t.Context(), caseUI, "instance.verify", ops.ArgsOf(map[string]any{"inst": i.Name})); ok != nil || v.(verification).Note != "" {
		t.Errorf("给人看的不带提醒：%v %v", v, ok)
	}
}

// 存档或配置文件夹链接到别处的不看：那不在这台服务器的文件夹里。
func TestConfigStampsSkipsLinks(t *testing.T) {
	_, _, mgr, i, _ := newCaseBench(t)
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(out, "serverconfig"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.toml", "serverconfig/b.toml"} {
		if err := os.WriteFile(filepath.Join(out, f), []byte("x=1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"world", "config"} {
		link := filepath.Join(i.Dir, name)
		_ = os.RemoveAll(link)
		var err error
		if runtime.GOOS == "windows" {
			err = exec.Command("cmd", "/c", "mklink", "/J", link, out).Run()
		} else {
			err = os.Symlink(out, link)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for f := range configStamps(mgr, i.Name) {
		if strings.HasPrefix(f, "world/") || strings.HasPrefix(f, "config/") {
			t.Errorf("跟着链接出去了：%s", f)
		}
	}
}

// 启动时该文件夹未登记，进入程序以后才接管。两种情况都要在同一次运行里找回旧记录。
func TestCaseAfterActualAdopt(t *testing.T) {
	for _, broken := range []bool{false, true} {
		label := "移出列表再接管"
		if broken {
			label = "设置损坏后原地接管"
		}
		t.Run(label, func(t *testing.T) {
			newCatalog(t)
			old, err := inst.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			i := old.List()[0]
			dir := i.Dir
			oldTime := time.Now().UTC().Add(-72 * time.Hour)
			cfg := i.SettingsSnapshot()
			cfg.CreatedAt = oldTime
			data, _ := json.Marshal(cfg)
			path := filepath.Join(dir, "instance.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			writeTestJar(t, filepath.Join(dir, "server.jar"), map[string]string{
				"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
				"version.json":         `{"id":"1.21.1","java_version":21}`,
			})
			old, err = inst.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			i = old.List()[0]
			var emit func(events.Event)
			db := t.TempDir()
			service := func(mgr *inst.Manager) *cases.Service {
				opt := caseOptions(mgr, nil, NewRedactor("", nil))
				opt.Dir, opt.Ready = db, nil
				opt.Subscribe = func(cb func(events.Event)) { emit = cb }
				opt.Configs = func(string) map[string]string { return nil }
				return cases.New(opt)
			}
			first := service(old)
			crashConsole(i)
			emit(events.Event{Type: "instance.crash", Data: map[string]any{"instance": i.Name}})
			original := first.List(i.Name)
			if len(original) != 1 {
				t.Fatalf("没有生成故障记录：%+v", original)
			}
			if err := first.Resolve(original[0].ID); err != nil {
				t.Fatal(err)
			}
			if broken {
				if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Rename(path, path+".bak"); err != nil {
				t.Fatal(err)
			}
			mgr, err := inst.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			now := service(mgr)
			if len(now.List(i.Name)) != 0 {
				t.Fatal("接管前不能显示")
			}
			exe := "java"
			if runtime.GOOS == "windows" {
				exe = "java.exe"
			}
			javaPath := filepath.Join(t.TempDir(), exe)
			if err := os.WriteFile(javaPath, []byte("test"), 0700); err != nil {
				t.Fatal(err)
			}
			id, err := mgr.AdoptAsync(inst.AdoptReq{Name: i.Name, Dir: dir, Core: "vanilla", MC: "1.21.1", LaunchTarget: "jar:server.jar", XmxMB: 2048, JavaMajor: 21, JavaPath: javaPath, EULA: true})
			if err != nil {
				t.Fatal(err)
			}
			if snap := waitTask(t, mgr, id); snap.Err != "" {
				t.Fatal(snap.Err)
			}
			if got := now.List(i.Name); len(got) != 1 || got[0].ID != original[0].ID {
				t.Fatalf("没有找回原故障：%+v", got)
			}
			if got := service(mgr).List(i.Name); len(got) != 1 || got[0].ID != original[0].ID {
				t.Fatalf("重启后丢失原故障：%+v", got)
			}
		})
	}
}
