package cases

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/casewire"
	"minedeck/internal/diag"
	"minedeck/internal/events"
)

// bench 一台假服务器：事件、时钟、计时都由用例拨。
type bench struct {
	t     *testing.T
	s     *Service
	emit  func(events.Event)
	now   time.Time
	probe Probe
	mu    sync.Mutex // New 起的协程会读 now、files、probe，和用例里改它们的那几处错开
	files map[string]string
	timer []*timer
	dir   string
}

type timer struct {
	at   time.Time
	fn   func()
	dead bool
}

func newBench(t *testing.T, dir string) *bench {
	return benchWithInstances(t, dir, nil)
}

func benchWithInstances(t *testing.T, dir string, instances map[string]time.Time) *bench {
	b := &bench{t: t, now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC), dir: dir, files: map[string]string{"config/a.toml": "1"}}
	b.probe.CreatedAt = instances["周末生存服"]
	b.probe.Env = Env{App: "3.5.0", OS: "Windows 11", Core: "forge", Build: "47.4.0", MC: "1.20.1", Java: 17, XmxMB: 4096,
		Mods: []Mod{{ID: "create", Version: "0.5.1", File: "create.jar"}}, Props: map[string]string{"view-distance": "10", "motd": "周末生存服"}}
	b.probe.Known = Known{Players: []string{"Steve_01"}, Servers: []string{"周末生存服"}}
	b.s = New(Options{Dir: dir, Now: b.clock, Instances: instances,
		Subscribe: func(fn func(events.Event)) { b.emit = fn },
		Probe: func(string) (Probe, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.probe, nil
		},
		Configs: func(string) map[string]string {
			b.mu.Lock()
			defer b.mu.Unlock()
			return maps.Clone(b.files)
		},
		AfterFunc: func(d time.Duration, fn func()) func() {
			x := &timer{at: b.now.Add(d), fn: fn}
			b.timer = append(b.timer, x)
			return func() { x.dead = true }
		}})
	return b
}

func (b *bench) clock() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.now
}

// set 改测试桩里的数据。
func (b *bench) set(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn()
}

// write 改一个配置文件。
func (b *bench) write(name, text string) { b.set(func() { b.files[name] = text }) }

func (b *bench) ev(typ string) {
	b.emit(events.Event{Type: "instance." + typ, Data: map[string]any{"instance": "周末生存服"}})
}

// wait 时间往后走，到点的计时照先后执行。
func (b *bench) wait(d time.Duration) {
	b.set(func() { b.now = b.now.Add(d) })
	for _, x := range b.timer {
		if !x.dead && !x.at.After(b.now) {
			x.dead = true
			x.fn()
		}
	}
}

func (b *bench) up() {
	b.set(func() { b.probe.Status, b.probe.Report, b.probe.Lines = "running", diag.Report{}, nil })
	b.s.BeforeStart("周末生存服")
	b.write("spigot.yml", b.files["spigot.yml"]+"Paper 每次启动都重写")
	b.ev("start")
	b.wait(20 * time.Second)
	b.ev("ready")
}

func (b *bench) crash(rule, title string, mods ...string) {
	line := "[12:00:00] [main/ERROR]: " + title + " Steve_01 (/1.2.3.4:5678)"
	b.set(func() { b.probe.Status = "stopped" })
	b.set(func() {
		b.probe.Lines = []string{line, "java.lang.IllegalStateException: x", "[MineDeck] 服务器进程已退出（exit status 1）"}
	})
	b.set(func() {
		b.probe.Report = diag.Report{Crashed: true, Findings: []diag.Finding{{Rule: rule, Title: title, Summary: title, Mods: mods, Evidence: []string{line}, Severity: "error"}}}
	})
	b.ev("crash")
}

func (b *bench) one() Item {
	b.t.Helper()
	l := b.s.List("周末生存服")
	if len(l) != 1 {
		b.t.Fatalf("应有一条记录：%+v", l)
	}
	return l[0]
}

func (b *bench) none(why string) {
	b.t.Helper()
	if l := b.s.List("周末生存服"); len(l) != 0 {
		b.t.Fatalf("%s：%+v", why, l)
	}
}

// 启动过程中退出 → 装上前置 → 启动完成并跑过一分钟：算修好。
func TestFixedAfterStartup(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.ev("start")
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	if it := b.one(); it.State != Open || it.Change != "" || it.Confirm {
		t.Fatalf("刚出故障：%+v", it)
	}
	b.set(func() {
		b.probe.Env.Mods = append(b.probe.Env.Mods, Mod{ID: "flywheel", Version: "0.6.11", File: "f.jar"})
	})
	b.up()
	b.wait(50 * time.Second)
	if it := b.one(); it.State != Open {
		t.Fatalf("还没跑够：%+v", it)
	}
	b.wait(15 * time.Second)
	if it := b.one(); it.State != Fixed || it.Change != "新增 flywheel 0.6.11" {
		t.Fatalf("应算修好：%+v", it)
	}
	// 落盘的内容已经匿名化；重开程序以后还在
	fs, _ := filepath.Glob(filepath.Join(b.dir, "c_*.json"))
	raw, _ := os.ReadFile(fs[0])
	var c Case
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.Inst = ""
	rest, _ := json.Marshal(c)
	for _, bad := range []string{"Steve_01", "1.2.3.4", "周末生存服"} {
		if strings.Contains(string(rest), bad) {
			t.Errorf("存下的内容里有 %s：%s", bad, rest)
		}
	}
	if again := newBench(t, b.dir).one(); again.State != Fixed || again.Change != "新增 flywheel 0.6.11" {
		t.Fatalf("重开以后不对：%+v", again)
	}
}

// 被别的程序结束的：没认出问题，日志里也没有异常，不记。有虚拟机崩溃报告的要记。
func TestKilledFromOutside(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.set(func() {
		b.probe.Lines = []string{"[12:00:00] [main/INFO]: x", "[MineDeck] 服务器进程已退出（exit status 1）"}
	})
	b.set(func() {
		b.probe.Report = diag.Report{Crashed: true, Findings: []diag.Finding{{Rule: "crash", Title: "服务器异常退出", Severity: "error"}}}
	})
	b.ev("crash")
	b.none("没有内容可分享")
	b.set(func() { b.probe.Crash = "# A fatal error has been detected by the Java Runtime Environment:" })
	b.ev("crash")
	b.one()
}

// 什么都没改就好了：不留。
func TestRecoveredWithoutChange(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("crash", "服务器异常退出")
	b.up()
	b.wait(2 * time.Minute)
	b.none("没改过东西的不该留下")
	if fs, _ := os.ReadDir(b.dir); len(fs) != 0 {
		t.Fatal("文件也该删掉")
	}
}

// 修好一个露出下一个：记在同一条里；同样的接连出现只加次数。
func TestSeveralFaultsInOneCase(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("missing-deps", "缺少前置模组", "a")
	b.crash("missing-deps", "缺少前置模组", "a")
	b.crash("mixin", "Mixin 冲突", "b")
	c := b.s.cases[0]
	if b.one().Title != "缺少前置模组等问题" || len(c.Faults) != 2 || c.Faults[0].Count != 2 || c.Faults[0].Print != "missing-deps:a" {
		t.Fatalf("%+v", c.Faults)
	}
}

// 跑了一阵才退出的：要比上次撑得久；中途又退出就重新等。
func TestMustOutlastPreviousRun(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.up()
	b.wait(10 * time.Minute)
	b.crash("out-of-memory", "内存不够")
	b.set(func() { b.probe.Env.XmxMB = 6144 })
	b.up()
	b.wait(5 * time.Minute)
	if it := b.one(); it.State != Open || it.Confirm {
		t.Fatalf("还没撑过上次的时间：%+v", it)
	}
	b.crash("out-of-memory", "内存不够")
	b.up()
	b.wait(7 * time.Minute)
	if it := b.one(); it.State != Fixed || it.Change != "最大内存从 4096 MB 改成 6144 MB" {
		t.Fatalf("%+v", it)
	}
}

// 几小时才退出的：程序不替人判断，等人确认。
func TestLongRunNeedsConfirm(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.up()
	b.wait(3 * time.Hour)
	b.crash("out-of-memory", "内存不够")
	b.up()
	b.wait(6 * time.Hour)
	if it := b.one(); it.State != Open || it.Confirm {
		t.Fatalf("没改过东西，不该让人确认：%+v", it)
	}
	b.set(func() { b.probe.Env.XmxMB = 6144 })
	it := b.one()
	if !it.Confirm {
		t.Fatalf("应等人确认：%+v", it)
	}
	if err := b.s.Resolve(it.ID); err != nil {
		t.Fatal(err)
	}
	if it := b.one(); it.State != Fixed || b.s.cases[0].FixedBy != ByUser {
		t.Fatalf("%+v", it)
	}
}

// 停服、停着时改了配置：只有停着的时候变的才算，启动以后模组自己重写的不算。
func TestConfigEditedWhileStopped(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("crash", "服务器异常退出")
	b.write("config/a.toml", "2")
	b.up()
	b.write("config/b.toml", "模组自己生成的")
	b.wait(2 * time.Minute)
	if it := b.one(); it.State != Fixed || it.Change != "修改文件 config/a.toml" {
		t.Fatalf("%+v", it)
	}
	// 从 MineDeck 里改同一个文件，不重复记
	b2 := newBench(t, t.TempDir())
	b2.crash("crash", "服务器异常退出")
	b2.s.OnOp("周末生存服", "instance.config.write", "修改模组配置文件", json.RawMessage(`{"path":"config\\a.toml"}`))
	b2.s.OnOp("周末生存服", "instance.start", "启动服务器", nil)
	b2.write("config/a.toml", "2")
	b2.up()
	if n := len(b2.s.cases[0].Steps); n != 1 {
		t.Fatalf("应只有一步：%+v", b2.s.cases[0].Steps)
	}
}

// 刚算修好又出同样的故障：没修好，接着原来那条记。换了别的故障就另起一条。
func TestReopenWhenItComesBack(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	b.set(func() { b.probe.Env.Java = 21 })
	b.up()
	b.wait(2 * time.Minute)
	if b.one().State != Fixed {
		t.Fatal("应先算修好")
	}
	b.crash("mixin", "Mixin 冲突", "a")
	if it := b.one(); it.State != Open {
		t.Fatalf("应重新打开：%+v", it)
	}
	b.up()
	b.wait(10 * time.Minute)
	b.crash("out-of-memory", "内存不够")
	if l := b.s.List("周末生存服"); len(l) != 2 || l[0].State != Open || l[1].State != Fixed {
		t.Fatalf("%+v", l)
	}
}

// 还开着、规则仍认得出原来的问题：不算修好。
func TestStillBroken(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	b.set(func() { b.probe.Env.Java = 21 })
	b.up()
	b.set(func() { b.probe.Report = diag.Report{Findings: []diag.Finding{{Rule: "mixin", Severity: "error"}}} })
	b.wait(2 * time.Minute)
	if it := b.one(); it.State != Open {
		t.Fatalf("%+v", it)
	}
}

// 停服以后计时作废；程序自己有办法处理的、只是提醒的不记。
func TestNotRecorded(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("port-in-use", "端口被占")
	b.crash("eula", "没同意 EULA")
	b.none("这两种不记")
	b.crash("mixin", "Mixin 冲突", "a")
	b.set(func() { b.probe.Env.Java = 21 })
	b.up()
	b.ev("stop")
	b.wait(time.Hour)
	if it := b.one(); it.State != Open {
		t.Fatalf("停了以后不该再算修好：%+v", it)
	}
	b.s.OnOp("周末生存服", "instance.delete", "删除服务器", nil)
	b.none("服务器删了，记录一起删")
}

func TestLimitsAndEdits(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	id := b.one().ID
	long, fix := strings.Repeat("长", 400), "让 Steve_01 换 Java，\n\n再连 1.2.3.4"
	if err := b.s.Note("周末生存服", "", &long, &fix); err != nil {
		t.Fatal(err)
	}
	if c := b.s.cases[0]; len(c.Cause) > maxNote || c.Fix != "让 <玩家> 换 Java，\n再连 <IP 地址>" {
		t.Fatalf("%d %q", len(c.Cause), c.Fix)
	}
	for range maxCases + 5 {
		if err := b.s.Resolve(b.s.cases[len(b.s.cases)-1].ID); err != nil {
			t.Fatal(err)
		}
		b.now = b.now.Add(reopenAfter + time.Hour) // 每次都另起一条
		b.crash("mixin", "Mixin 冲突", "a")
	}
	if fs, _ := os.ReadDir(b.dir); len(b.s.cases) != maxCases || len(fs) != maxCases {
		t.Fatalf("记录 %d 条、文件 %d 个", len(b.s.cases), len(fs))
	}
	if err := b.s.Hide(id); err != ErrNoCase {
		t.Fatalf("最早的应已丢掉：%v", err)
	}
	for _, fn := range []func(string) error{b.s.Hide, b.s.Delete} {
		if err := fn(b.s.cases[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.s.Delete("c_../../x"); err != ErrNoCase {
		t.Fatal(err)
	}
}

func TestReport(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.set(func() {
		b.probe.Env.Mods = append(b.probe.Env.Mods, Mod{ID: "jei", Version: "15.2.0.27", File: "jei.jar"}, Mod{ID: "mekanism", Version: "10.4.9.61", File: "Mekanism-1.20.1-10.4.9.61.jar"})
	})
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	b.set(func() {
		b.probe.Env.Mods = append(b.probe.Env.Mods, Mod{ID: "flywheel", Version: "0.6.11", File: "f.jar"})
	})
	b.set(func() { b.probe.Env.Mods[1].Version = "15.3.0.4" }) // 四段的版本号不能当成地址
	b.set(func() { b.probe.Env.Props = map[string]string{"view-distance": "8", "motd": "新名字"} })
	b.up()
	b.wait(2 * time.Minute)
	id := b.one().ID
	cause := "*缺* flywheel，问过 @someone 和 NewGuy"
	if err := b.s.Note("别的服务器", id, &cause, nil); err != ErrNoCase {
		t.Fatalf("服务器名和编号对不上时不该写进去：%v", err)
	}
	if err := b.s.Note("周末生存服", id, &cause, nil); err != nil {
		t.Fatal(err)
	}
	b.set(func() { b.probe.Known.Players = append(b.probe.Known.Players, "NewGuy") }) // 记下以后才认得的名字
	r, err := b.s.Report(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### 故障", "特征：missing-deps:flywheel", "jei 从 15.2.0.27 换成 15.3.0.4", "mekanism 10.4.9.61\n", "新增 flywheel 0.6.11", "server.properties：view-distance 从 10 改成 8", "server.properties：改了 motd",
		"由程序确认", `\*缺\* flywheel，问过 @` + "\u200b" + `someone 和 \<玩家\>`, "<玩家> (/<IP 地址>:5678)", "核心：forge 47.4.0", "<!-- minedeck.case/v1 -->"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("报告里没有 %q：\n%s", want, r.Text)
		}
	}
	for _, bad := range []string{"Steve_01", "NewGuy", "1.2.3.4", "周末生存服", "新名字", "### 解决办法"} {
		if strings.Contains(r.Text, bad) {
			t.Errorf("报告里有 %q", bad)
		}
	}
	if len(r.Masked) != 2 || r.Masked[0].Count != 2 {
		t.Errorf("换掉的处数：%+v", r.Masked)
	}
	r2, _ := b.s.Report(id, []string{"problem", "env", "log", "mods"})
	if !strings.Contains(r2.Text, "### 故障") || strings.Contains(r2.Text, "### 环境") || strings.Contains(r2.Text, "### 关键日志") {
		t.Errorf("去掉几段以后不对：%s", r2.Text)
	}
	if r.Digest == r2.Digest || len(r.Digest) != 64 {
		t.Errorf("摘要要跟着内容变：%s", r.Digest)
	}
	b.s.cases[0].Faults[0].Log = []string{strings.Repeat("x", 90000), "```"}
	if r, _ := b.s.Report(id, nil); len(r.Text) > maxText+500 || !strings.Contains(r.Text, "````text") {
		t.Errorf("全文没截住或代码块没加长：%d", len(r.Text))
	}
}

// 重复模组：删掉或禁用旧的那份，编号没变也要看得出来，不能当成没改动。
func TestDiffMods(t *testing.T) {
	a, z, n := Mod{ID: "jei", Version: "15.2.0", File: "a-jei.jar"}, Mod{ID: "jei", Version: "15.3.0", File: "z-jei.jar"}, Mod{File: "noid.jar"}
	off := func(m Mod) Mod { m.File, m.Off = m.File+".disabled", true; return m }
	for _, x := range []struct {
		from, to []Mod
		want     string
	}{
		{[]Mod{a, z}, []Mod{z}, "移除 jei 15.2.0（a-jei.jar）"},
		{[]Mod{a, z}, []Mod{a}, "移除 jei 15.3.0（z-jei.jar）"},
		{[]Mod{a, z}, []Mod{off(a), z}, "禁用 jei 15.2.0（a-jei.jar）"},
		{[]Mod{off(a), z}, []Mod{a, z}, "启用 jei 15.2.0（a-jei.jar）"},
		{[]Mod{off(a), z}, []Mod{z}, ""},
		{[]Mod{a}, []Mod{z}, "jei 从 15.2.0 换成 15.3.0"},
		{[]Mod{a}, []Mod{{ID: "jei", Version: "15.2.0", File: "b.jar"}}, "jei 换了文件：b.jar"},
		{[]Mod{a}, []Mod{a, n}, "新增 noid.jar"},
		{[]Mod{a, n}, []Mod{a}, "移除 noid.jar"},
		{[]Mod{a, n}, []Mod{a, off(n)}, "禁用 noid.jar"},
		{nil, []Mod{off(a)}, ""},
		{[]Mod{a, n}, []Mod{n, a}, ""},
		{[]Mod{a, off(a)}, []Mod{a, off(a)}, ""},
		{[]Mod{a, off(a)}, []Mod{off(a)}, "移除 jei 15.2.0（a-jei.jar）"},
		{[]Mod{off(a)}, []Mod{z}, "新增 jei 15.3.0"},
	} {
		if got := strings.Join(diffMods(x.from, x.to), "|"); got != x.want {
			t.Errorf("%v → %v：得到 %q，应为 %q", x.from, x.to, got, x.want)
		}
	}
}

// 中间夹着一次不记的故障（端口被占），停服时改的配置照样看得出来。
func TestConfigBaselineSurvivesIgnoredCrash(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("crash", "服务器异常退出")
	b.s.BeforeStart("周末生存服")
	b.crash("port-in-use", "端口被占")
	b.write("config/a.toml", "2")
	b.up()
	b.wait(2 * time.Minute)
	if it := b.one(); it.State != Fixed || it.Change != "修改文件 config/a.toml" {
		t.Fatalf("%+v", it)
	}
}

// 提醒 AI 写原因：只在正在修或刚修好的时候；写过以后又出故障的要重写，没用的解决办法清掉。
func TestNeedNote(t *testing.T) {
	b := newBench(t, t.TempDir())
	need := func(want, why string) {
		t.Helper()
		if got := b.s.NeedNote("周末生存服"); got != want {
			t.Fatalf("%s：得到 %q，应为 %q", why, got, want)
		}
	}
	need("", "没有故障")
	b.crash("mixin", "Mixin 冲突", "a")
	need("", "还什么都没改")
	b.set(func() { b.probe.Env.XmxMB = 6000 })
	need("Mixin 冲突", "改过东西")
	x := "写了"
	b.now = b.now.Add(time.Second)
	_ = b.s.Note("周末生存服", "", &x, &x)
	need("", "都写了")
	b.now = b.now.Add(time.Second)
	b.crash("mixin", "Mixin 冲突", "a")
	need("Mixin 冲突", "又出同样的故障")
	if c := b.s.cases[0]; c.Cause != x || c.Fix != "" {
		t.Fatalf("解决办法没用，应清掉：%+v", c)
	}
	b.set(func() { b.probe.Env.Java = 21 })
	b.up()
	b.wait(2 * time.Minute)
	need("Mixin 冲突", "刚修好")
	b.now = b.now.Add(time.Hour)
	need("", "修好很久了，不该让不知情的 AI 来写")
	b.crash("out-of-memory", "内存不够")
	b.set(func() { b.probe.Env.XmxMB = 7000 })
	need("内存不够", "又一种故障")
	b.now = b.now.Add(3 * time.Hour)
	need("", "搁了很久")
}

// 太久没动静的旧记录，再出故障时丢掉，不拿今天的样子去比几周前的。
func TestStaleCaseReplaced(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	id := b.one().ID
	b.now = b.now.Add(staleAfter + time.Hour)
	b.set(func() { b.probe.Env.Java = 21 })
	if it := b.one(); it.Change != "" || it.Confirm {
		t.Fatalf("搁了很久的不比：%+v", it)
	}
	b.crash("mixin", "Mixin 冲突", "a")
	if it := b.one(); it.ID == id {
		t.Fatal("应另起一条，旧的丢掉")
	}
}

// 首次同意协议以前一个字都不落盘；坏掉的记录不加载，也不删。
func TestStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cases")
	b := newBench(t, dir)
	b.s.o.Ready = func() bool { return false }
	b.crash("mixin", "Mixin 冲突", "a")
	b.one()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("不该建文件夹：%v", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ok := `"rules":[{"rule":"mixin","title":"x"}]`
	for n, body := range map[string]string{"1": `{`, "2": `{"v":1,"id":"c_000000000002","inst":"周末生存服","faults":[{"print":"x"}]}`, "3": `{"v":9,"id":"c_000000000003","inst":"周末生存服","faults":[{` + ok + `}]}`,
		"4": `{"v":1,"id":"c_别人的编号00","inst":"周末生存服","faults":[{` + ok + `}]}`, "5": `{"v":1,"id":"c_000000000005","faults":[{` + ok + `}]}`, "6": `{"v":1,"id":"c_000000000006","inst":"周末生存服","state":"fixed","faults":[{` + ok + `}]}`} {
		if err := os.WriteFile(filepath.Join(dir, "c_00000000000"+n+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b2 := newBench(t, dir)
	if it := b2.one(); it.ID != "c_000000000006" {
		t.Fatalf("%+v", it)
	}
	if _, err := b2.s.Report("c_000000000006", nil); err != nil {
		t.Fatal(err)
	}
	if fs, _ := os.ReadDir(dir); len(fs) != 6 {
		t.Fatalf("读不懂的文件要留着：%d", len(fs))
	}
}

// 边列边崩：列表拿到的是复制出来的一份。用 -race 跑才看得出问题，平时只保证不崩。
func TestListWhileCrashing(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			for _, c := range b.s.List("周末生存服") {
				_ = c.Title
			}
		}
	}()
	for range 40 {
		b.ev("crash")
	}
	<-done
}

// 提交：发出去的就是看过的那一份；内容变了不发；没收到回应再发还是同一个凭证；撤回以后再提交换一个。
func TestSubmitAndWithdraw(t *testing.T) {
	var got []casewire.Submission
	var gone []string
	code, body := 200, `{"ok":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			gone = append(gone, r.Header.Get(casewire.TokenHeader))
		} else {
			var s casewire.Submission
			_ = json.NewDecoder(r.Body).Decode(&s)
			got = append(got, s)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	b := newBench(t, t.TempDir())
	b.s.o.Endpoint = srv.URL
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	id := b.one().ID
	if err := b.s.Resolve(id); err != nil {
		t.Fatal(err)
	}
	omit := []string{"mods"}
	r, _ := b.s.Report(id, omit)
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err != ErrChanged || len(got) != 0 {
		t.Fatalf("和看过的不一样，不该发：%v", err)
	}
	for _, x := range []struct {
		code   int
		body   string
		want   string
		unsure bool
	}{{429, "", "太频繁", false}, {503, `{"ok":false,"error":"暂时不能接收"}`, "暂时不能接收", false}, {502, "<html>", "HTTP 502", false},
		{504, "<html>", "未确认", true}, {200, "<html>", "未确认", true}, {429, "", "太频繁", true}} { // 说不准的在前，后来被拒绝也还是说不准
		code, body = x.code, x.body
		err := b.s.Submit(t.Context(), id, omit, r.Digest)
		if it := b.one(); err == nil || !strings.Contains(err.Error(), x.want) || it.Submitted != x.unsure || it.Unsure != x.unsure {
			t.Fatalf("%d：%v %+v", x.code, err, it)
		}
	}
	again := got[len(got)-1].Token
	code, body = 200, `{"ok":true}`
	if err := b.s.Submit(t.Context(), id, omit, r.Digest); err != nil || !b.one().Submitted || b.one().Unsure {
		t.Fatal(err)
	}
	last := got[len(got)-1]
	if last.Text != r.Text || last.Check() != nil || last.Token != again {
		t.Fatalf("%v %+v", last.Check(), last)
	}
	if raw, _ := json.Marshal(b.one()); strings.Contains(string(raw), last.Token) {
		t.Error("凭证不该给界面")
	}
	// 重开程序以后还能撤回
	b2 := newBench(t, b.dir)
	b2.s.o.Endpoint = srv.URL
	if err := b2.s.Withdraw(t.Context(), id); err != nil || b2.one().Submitted || len(gone) != 1 || gone[0] != last.Token {
		t.Fatalf("%v %v", err, gone)
	}
	r, _ = b2.s.Report(id, nil)
	if err := b2.s.Submit(t.Context(), id, nil, r.Digest); err != nil || got[len(got)-1].Token == last.Token {
		t.Fatalf("撤回以后再提交要换凭证：%v", err)
	}
	srv.Close()
	if err := b2.s.Withdraw(t.Context(), id); err == nil || !b2.one().Submitted {
		t.Fatalf("连不上时不能当成撤回了：%v", err)
	}
	if err := b2.s.Submit(t.Context(), "c_none", nil, ""); err != ErrNoCase {
		t.Fatal(err)
	}
}

// 发出去了、回应断在路上：官网可能已经收下。同样的故障再出也另记一条，留着这条好撤回。根本没连上的不算提交过。
func TestSubmitUnsure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
	}))
	b := newBench(t, t.TempDir())
	b.s.o.Endpoint = srv.URL
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	id, inst := b.one().ID, b.one().Inst
	if err := b.s.Resolve(id); err != nil {
		t.Fatal(err)
	}
	r, _ := b.s.Report(id, nil)
	b.s.o.Endpoint = "http://127.0.0.1:1"
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err == nil || b.one().Submitted {
		t.Fatalf("没连上不算：%v", err)
	}
	b.s.o.Endpoint = srv.URL
	if err := b.s.Submit(t.Context(), id, nil, r.Digest); err == nil || !b.one().Unsure {
		t.Fatalf("说不准的要记着：%v", err)
	}
	srv.Close()
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	if l := b.s.List(inst); len(l) != 2 || l[0].State != Open || l[1].ID != id || !l[1].Unsure {
		t.Fatalf("%+v", l)
	}
}

// 提交还没回来时撤回、再提交、删除都不做：交错着来会把凭证弄丢，官网上的那份再也撤不回。
func TestSubmitBusy(t *testing.T) {
	in, out := make(chan bool), make(chan bool)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 { // 只拦第一个：别的真发出来了，要报错而不是卡住
			in <- true
			<-out
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	b := newBench(t, t.TempDir())
	b.s.o.Endpoint = srv.URL
	b.crash("missing-deps", "缺少前置模组", "flywheel")
	id := b.one().ID
	if err := b.s.Resolve(id); err != nil {
		t.Fatal(err)
	}
	r, _ := b.s.Report(id, nil)
	res := make(chan error)
	go func() { res <- b.s.Submit(t.Context(), id, nil, r.Digest) }()
	<-in
	for name, err := range map[string]error{"撤回": b.s.Withdraw(t.Context(), id), "再提交": b.s.Submit(t.Context(), id, nil, r.Digest), "删除": b.s.Delete(id)} {
		if err != ErrBusy {
			t.Errorf("%s：%v", name, err)
		}
	}
	out <- true
	if err := <-res; err != nil || !b.one().Submitted {
		t.Fatal(err)
	}
	if err := b.s.Delete(id); err != nil {
		t.Errorf("做完了就能删：%v", err)
	}
}

// 「重启」：停服的事件还没处理就又启动了。开着的时候服务端改写的配置不能算成人改的。
func TestRestartIsNotAnEdit(t *testing.T) {
	b := newBench(t, t.TempDir())
	b.crash("mixin", "Mixin 冲突", "a")
	b.up()
	b.write("spigot.yml", b.files["spigot.yml"]+"运行中又改写")
	b.up() // 中间没有 stop 事件
	b.wait(2 * time.Minute)
	b.none("什么都没改")
}

func TestFingerprint(t *testing.T) {
	log := []string{"java.lang.RuntimeException: outer", "\tat net.minecraft.Foo.a(Foo.java:1)", "Caused by: java.lang.NullPointerException: x",
		"\tat java.base/java.util.List.of(List.java:3)", "\tat TRANSFORMER/create@0.5.1/com.simibubi.create.Foo.lambda$tick$3(Foo.java:99)", "\tat com.other.Bar.b(Bar.java:2)"}
	if got := fingerprint(diag.Finding{Rule: "crash"}, log); got != "crash:NullPointerException in com.simibubi.create.Foo" {
		t.Error(got)
	}
	paper := []string{"[12:05:00 ERROR]: Current Thread: Server thread", "[12:05:00 ERROR]: \t\tjava.base@21.0.4/java.lang.Thread.sleep0(Native Method)", "[12:05:00 ERROR]: \t\tExamplePlugin.jar//com.example.slow.Main.tick(Main.java:42)"}
	if got := fingerprint(diag.Finding{Rule: "watchdog"}, paper); got != "watchdog in com.example.slow.Main.tick" {
		t.Error(got)
	}
	if got := fingerprint(diag.Finding{Rule: "duplicate-mods", Mods: []string{"b", "a", "b"}}, nil); got != "duplicate-mods:a,b" {
		t.Error(got)
	}
	if got := fingerprint(diag.Finding{Rule: "out-of-memory"}, log); got != "out-of-memory" {
		t.Error(got)
	}
}
