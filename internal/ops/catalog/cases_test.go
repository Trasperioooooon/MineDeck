package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/assistant"
	"minedeck/internal/cases"
	"minedeck/internal/events"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// newCaseBench 一台真的登记过的服务器，控制台里放一次缺前置的启动失败，再由用例发事件。
func newCaseBench(t *testing.T) (*ops.Registry, *inst.Manager, *inst.Instance, func(typ string)) {
	t.Helper()
	newCatalog(t)
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	i := mgr.List()[0]
	var emit func(events.Event)
	red := NewRedactor("", nil)
	red.SkipIPs = true
	svc := cases.New(cases.Options{Dir: t.TempDir(), Redact: red.Snapshot, Subscribe: func(fn func(events.Event)) { emit = fn },
		Probe:   func(n string) (cases.Probe, error) { return probeInstance(mgr, nil, n) },
		Configs: func(n string) map[string]string { return configStamps(mgr, n) }})
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, Cases: svc})
	return reg, mgr, i, func(typ string) {
		emit(events.Event{Type: "instance." + typ, Data: map[string]any{"instance": i.Name}})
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
	reg, _, i, ev := newCaseBench(t)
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
		for _, op := range []string{"case.list", "case.report", "case.resolve", "case.hide", "case.shared", "case.delete"} {
			if _, err := reg.Do(t.Context(), c, op, ops.ArgsOf(map[string]any{"inst": i.Name, "id": id})); ops.CodeOf(err) != 403 {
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

// 名单、存档名、文件夹这些已知的名字从服务器文件夹里取得到，报告里一个不剩；停着时改的配置、经操作改的设置都算改动。
func TestCaseProbeAndReport(t *testing.T) {
	reg, mgr, i, ev := newCaseBench(t)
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
	write("config/big.db", "1")
	crashConsole(i, "[12:00:00] [main/ERROR]: 小红 lost items, needs mekanism 10.4.9.61 version")
	ev("crash")

	if got := configStamps(mgr, i.Name); got["config/a.toml"] == "" || got["plugins/P/config.yml"] == "" || got["config/big.db"] != "" || got["usercache.json"] != "" || got["instance.json"] != "" {
		t.Errorf("配置清单不对：%v", got)
	}
	write("config/a.toml", "x=22222")
	if err := os.Chtimes(filepath.Join(i.Dir, "config", "a.toml"), time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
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
