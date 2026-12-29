package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/cases"
	"minedeck/internal/diag"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// caseEndpoint 报告提交到哪里。走查时用 -ldflags "-X minedeck/internal/ops/catalog.caseEndpoint=…" 换成本机的。
var caseEndpoint = "https://minedeck.cn/api/cases"

// NewCases 故障案例（见 internal/cases）：存在 <程序目录>/data/cases/。red 是发给 AI 的那套脱敏，公开前另加一层。
func NewCases(mgr *inst.Manager, tun *tunnel.Manager, red *assistant.Redactor) *cases.Service {
	return cases.New(caseOptions(mgr, tun, red))
}

func caseOptions(mgr *inst.Manager, tun *tunnel.Manager, red *assistant.Redactor) cases.Options {
	red.SkipIPs = true
	instances := map[string]time.Time{}
	folders := map[string]string{}
	broken := map[string]bool{}
	for _, item := range mgr.BrokenInstances() {
		broken[item.ID] = true
	}
	for _, i := range mgr.List() {
		settings := i.SettingsSnapshot()
		instances[settings.Name] = settings.CreatedAt
		folders[settings.Name] = i.DirectoryID()
	}
	return cases.Options{
		Instances: instances,
		Folders:   folders,
		Current: func(name string) (cases.InstanceIdentity, bool) {
			i, err := mgr.Get(name)
			if err != nil {
				return cases.InstanceIdentity{}, false
			}
			key := i.DirectoryID()
			return cases.InstanceIdentity{CreatedAt: i.CreatedAt, FolderID: key, Recovered: i.Adopted && broken[key]}, true
		},
		Dir:      filepath.Join(app.Base, "data", "cases"),
		Ready:    app.StorageReady,
		Redact:   red.Snapshot,
		Endpoint: caseEndpoint,
		Client:   dl.Client,
		Probe:    func(name string) (cases.Probe, error) { return probeInstance(mgr, tun, name) },
		Configs:  func(name string) map[string]string { return configStamps(mgr, name) },
		Common:   func() (cases.Env, cases.Known) { return commonProbe(mgr, tun) },
	}
}

// probeInstance 一台服务器此刻的样子：诊断、控制台、设置，和匿名化要用的已知名字。
func probeInstance(mgr *inst.Manager, tun *tunnel.Manager, name string) (cases.Probe, error) {
	i, err := mgr.Get(name)
	if err != nil {
		return cases.Probe{}, err
	}
	lines, events := i.Console.Snapshot()
	current, events := events.SinceStart(lines)
	set := i.SettingsSnapshot()
	xmx, xms, _ := i.MemSnapshot()
	major, _ := i.JavaSnapshot()
	p := cases.Probe{CreatedAt: set.CreatedAt, FolderID: i.DirectoryID(), Status: i.Status(), Report: diagnose(i), Lines: current, Events: events, Crash: crashExcerpt(i)}
	p.Env = cases.Env{App: app.Version, OS: app.OSVersion(), Core: string(i.Core), Build: set.Build, MC: i.MC, Java: major, XmxMB: xmx, XmsMB: xms,
		RAMMB: app.TotalRAMMB(), JVM: set.ExtraJVM}
	if dir := modsDir(i); dir != "" {
		mods, _ := modinfo.ReadDir(filepath.Join(i.Dir, dir))
		for _, m := range mods {
			p.Env.Mods = append(p.Env.Mods, cases.Mod{ID: m.ID, Version: m.Version, File: m.File, Off: m.Disabled})
			p.Known.Keep = append(p.Known.Keep, m.ID)
		}
	}
	known, props := knownNames(i)
	p.Env.Props = props
	p.Known.Add(known)
	p.Known.Players = append(p.Known.Players, slices.Concat(cases.PlayersIn(lines), cases.PlayersIn(strings.Split(p.Crash, "\n")))...)
	p.Known.Add(machineNames(tun, func(t tunnel.Status) bool { return t.Bound == name }))
	return p, nil
}

// knownNames 从服务器自己的设置和文件夹里取得到的名字，连同 server.properties 的内容。
func knownNames(i *inst.Instance) (cases.Known, map[string]string) {
	var props map[string]string
	if b, err := readLimited(i.PropsPath(), 1<<20); err == nil {
		props = serverprops.JavaProps(b)
	}
	return cases.Known{Dirs: []string{i.Dir}, Servers: []string{i.Name, filepath.Base(i.Dir), props["motd"], props["server-name"]},
		Worlds: append(worldNames(i.Dir), props["level-name"]), Hosts: []string{props["server-ip"]}, Players: listedPlayers(i.Dir)}, props
}

// machineNames 这台电脑上、和单台服务器无关的：系统用户名、隧道和云服务器的地址与名字。named 决定哪些隧道的名字也算。
func machineNames(tun *tunnel.Manager, named func(tunnel.Status) bool) cases.Known {
	var k cases.Known
	if u, _ := redactIdentity(runtime.GOOS, os.Getenv, os.Hostname); u != "" {
		k.Users = append(k.Users, u)
	}
	if tun != nil {
		for _, t := range tun.List() {
			k.Hosts = append(k.Hosts, t.PublicAddr, hostOf(t.PublicAddr), t.ServerAddr)
			if named(t) {
				k.Servers = append(k.Servers, t.Name)
			}
		}
	}
	cfg := app.GetConfig()
	k.Hosts = append(k.Hosts, cfg.PublicHost, cfg.FrpsAddr, hostOf(cfg.FrpsAddr))
	for _, s := range app.ListCloudServers() {
		k.Servers = append(k.Servers, s.Name)
		k.Hosts = append(k.Hosts, s.SSHHost, s.PublicAddr, hostOf(s.PublicAddr))
		if u, err := url.Parse(s.URL); err == nil {
			k.Hosts = append(k.Hosts, u.Hostname())
		}
		if !slices.Contains([]string{"root", "ubuntu", "debian", "centos", "admin", "ec2-user"}, s.SSHUser) { // 系统镜像自带的，谁都一样
			k.Users = append(k.Users, s.SSHUser)
		}
	}
	return k
}

// commonProbe 和哪台服务器都无关的环境，和全部服务器的名字：反馈里可能提到任何一台。
func commonProbe(mgr *inst.Manager, tun *tunnel.Manager) (cases.Env, cases.Known) {
	k := machineNames(tun, func(tunnel.Status) bool { return true })
	for _, i := range mgr.List() {
		one, _ := knownNames(i)
		k.Add(one)
		if mcsrc.KindOf(i.Core) == mcsrc.KindProxy { // 代理端没有玩家名单文件，进过服的只在控制台里
			k.Players = append(k.Players, cases.PlayersIn(i.Console.Lines())...)
		}
	}
	return cases.Env{App: app.Version, OS: app.OSVersion()}, k
}

func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// crashExcerpt 这次启动写下的崩溃报告的节选；没有时为空。
func crashExcerpt(i *inst.Instance) string {
	for _, r := range crashFiles(i) {
		if !r.ThisStart {
			continue
		}
		path, kind, err := crashPath(i, r.Name)
		if err != nil {
			continue
		}
		b, err := readLimited(path, 4<<20)
		if err != nil {
			continue
		}
		if kind == "jvm" {
			return diag.HsErrSummary(decodeText(b))
		}
		return diag.CrashSummary(decodeText(b))
	}
	return ""
}

// worldNames 服务器文件夹里的存档：多世界插件会建出好几个。
func worldNames(dir string) []string {
	var out []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "level.dat")); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

// listedPlayers 服务器自己的几份名单里的玩家名。
func listedPlayers(dir string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range []string{"usercache.json", "whitelist.json", "ops.json", "banned-players.json"} {
		b, err := readLimited(filepath.Join(dir, f), 4<<20)
		if err != nil {
			continue
		}
		var list []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(b, &list) != nil {
			continue
		}
		for _, x := range list {
			if x.Name != "" && !seen[x.Name] {
				seen[x.Name] = true
				out = append(out, x.Name)
			}
		}
	}
	return out
}

const (
	maxConfigs = 5000
	maxVisits  = 2000 // 一个插件或模组的文件夹里最多看几个条目
)

// configStamps 配置文件 → 大小和修改时间。只看文件夹里的条目，不读内容，不跟着链接走。
// server.properties 不在里面：它的改动从值上比（cases.Env.Props）。
func configStamps(mgr *inst.Manager, name string) map[string]string {
	i, err := mgr.Get(name)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	add := func(rel string, d fs.DirEntry) {
		if len(out) >= maxConfigs {
			return
		}
		ext := strings.ToLower(filepath.Ext(rel))
		// 开服前 MineDeck 自己会写桥接、伙伴模组的配置和语音地址，不是人改的
		if inst.IsControlFile(rel) && rel != "user_jvm_args.txt" || d.Name() == "voicechat-server.properties" || !d.Type().IsRegular() || !configExts[ext] && ext != ".js" && ext != ".zs" { // 后两种是 KubeJS、CraftTweaker 的脚本
			return
		}
		if st, err := d.Info(); err == nil {
			out[filepath.ToSlash(rel)] = st.ModTime().UTC().Format("20060102150405.000000000") + "/" + strconv.FormatInt(st.Size(), 10)
		}
	}
	top, _ := os.ReadDir(i.Dir)
	for _, d := range top {
		// 最上面一层的 json 和 txt 是玩家名单、EULA 和 MineDeck 自己的 instance.json，不是配置
		switch ext := strings.ToLower(filepath.Ext(d.Name())); {
		case ext == ".yml", ext == ".yaml", ext == ".toml", ext == ".conf", d.Name() == "user_jvm_args.txt":
			add(d.Name(), d)
		}
	}
	home, err := inst.RealPathStrict(i.Dir)
	if err != nil {
		return out
	}
	for _, root := range append(configRoots(i), "kubejs", "scripts") {
		root = filepath.FromSlash(root)
		if real, err := inst.RealPathStrict(filepath.Join(i.Dir, root)); err != nil || !inst.InsideReal(home, real) { // 整个文件夹链接到了别处
			continue
		}
		kids, _ := os.ReadDir(filepath.Join(i.Dir, root))
		for _, d := range kids {
			rel := filepath.Join(root, d.Name())
			if !d.IsDir() {
				add(rel, d)
				continue
			}
			// 一个插件或模组一份名额：地图插件的文件夹里有几十万张图，不能把别的挤掉。一层一层往里看，浅的先看到
			left := maxVisits
			for queue := []string{rel}; len(queue) > 0 && left > 0 && len(out) < maxConfigs; queue = queue[1:] {
				sub, _ := os.ReadDir(filepath.Join(i.Dir, queue[0]))
				for _, e := range sub {
					if left--; left < 0 {
						break
					}
					if p := filepath.Join(queue[0], e.Name()); e.IsDir() {
						queue = append(queue, p)
					} else {
						add(p, e)
					}
				}
			}
		}
	}
	return out
}

// trackOp 把可能修好故障的操作记进案例。后台任务等做完再记，失败和取消的不算。
func (c *cat) trackOp(op *ops.Op, name string, args json.RawMessage, res any) {
	if !cases.Tracks(op.Name) {
		return
	}
	t := c.taskOf(res)
	if t == nil {
		c.Cases.OnOp(name, op.Name, op.Title, args)
		return
	}
	go func() {
		<-t.Done()
		if s := t.Snapshot(); s.Err == "" && !s.Cancelled {
			c.Cases.OnOp(cmp.Or(name, s.Inst), op.Name, op.Title, args) // 换地图的参数里没有服务器名，任务上有
		}
	}()
}

// taskOf 操作的结果是后台任务时取那个任务；不是时为 nil。
func (c *cat) taskOf(res any) *tasks.Task {
	id := ""
	switch m := res.(type) {
	case map[string]string:
		id = m["taskId"]
	case map[string]any:
		id, _ = m["taskId"].(string)
	}
	if id == "" || c.Mgr == nil {
		return nil
	}
	return c.Mgr.Tasks.Get(id)
}

func caseErr(err error) error {
	if errors.Is(err, cases.ErrNoCase) {
		return ops.Wrap(404, err)
	}
	if errors.Is(err, cases.ErrEmpty) || errors.Is(err, cases.ErrDrafts) || errors.Is(err, cases.ErrBusy) {
		return ops.Wrap(400, err)
	}
	if errors.Is(err, cases.ErrChanged) {
		return ops.Wrap(409, err)
	}
	return err
}

// caseOps 故障案例。AI 只能写原因和解决办法（case.note）；看报告、确认修好、提交、撤回、删除都只许人来：
// 要发出去的东西，得由人看过再发。
func (c *cat) caseOps() {
	if c.Cases == nil {
		return
	}
	id := ops.String("故障记录编号").Len(1, 32)
	omit := ops.Array("不要的段：cause、fix、change、env、log、mods", ops.String("段的编号").Len(1, 16))
	type idArgs struct {
		ID     string   `json:"id"`
		Omit   []string `json:"omit"`
		Digest string   `json:"digest"`
	}
	c.reg.Register(&ops.Op{
		Name: "case.list", Title: "查看故障记录", Level: ops.HumanOnly, NoLog: true, Params: withInst(nil),
		Desc: "一台实例的故障记录，新的在前。",
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			return c.Cases.List(p.Inst), nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "case.report", Title: "预览故障报告", Level: ops.HumanOnly, NoLog: true,
		Desc:   "把一条故障记录整理成可以公开的报告（已匿名化）。",
		Params: ops.Object(map[string]*ops.Schema{"id": id, "omit": omit}, "id"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[idArgs](a)
			if err != nil {
				return nil, err
			}
			r, err := c.Cases.Report(p.ID, p.Omit)
			return r, caseErr(err)
		},
	})
	c.reg.Register(&ops.Op{
		Name: "case.note", Title: "写下故障原因和解决办法", Level: ops.Stage, HumanParams: []string{"id"},
		Desc: "实例异常退出并修好以后，用一两句话写下原因和解决办法，写进本机的故障记录。用户看过以后可以选择公开分享，不会自动发送。" +
			"只写实际做过、确认有效的；不写玩家名、服务器名、地址和密钥。没有故障记录时返回 404，不必重试。",
		Params: withInst(map[string]*ops.Schema{
			"id":    ops.String("故障记录编号；不传就是这台实例最近的一条").Len(0, 32),
			"cause": ops.String("原因，如「Create 0.5.1 需要单独安装 Flywheel 0.6.11」").Len(0, 500),
			"fix":   ops.String("解决办法，如「安装 Flywheel 0.6.11 后正常启动」").Len(0, 500),
		}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst  string  `json:"inst"`
				ID    string  `json:"id"`
				Cause *string `json:"cause"`
				Fix   *string `json:"fix"`
			}](a)
			if err != nil {
				return nil, err
			}
			if p.Cause == nil && p.Fix == nil {
				return nil, ops.Errorf(400, "原因和解决办法至少写一项")
			}
			return nil, caseErr(c.Cases.Note(p.Inst, p.ID, p.Cause, p.Fix))
		},
	})
	c.reg.Register(&ops.Op{
		Name: "case.submit", Title: "提交故障报告", Level: ops.HumanOnly,
		Desc: "把人看过的这一份报告提交到官网。",
		Params: ops.Object(map[string]*ops.Schema{"id": id, "omit": omit,
			"digest": ops.String("看到的那一份的摘要（case.report 给的）").Len(64, 64)}, "id", "digest"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[idArgs](a)
			if err != nil {
				return nil, err
			}
			return nil, caseErr(c.Cases.Submit(ctx, p.ID, p.Omit, p.Digest))
		},
	})
	plain := func(fn func(string) error) func(context.Context, string) error {
		return func(_ context.Context, id string) error { return fn(id) }
	}
	for _, x := range []struct {
		name, title, desc string
		noLog             bool
		run               func(context.Context, string) error
	}{
		{"case.resolve", "标记故障已解决", "人确认这次故障已经修好。", false, plain(c.Cases.Resolve)},
		{"case.hide", "收起故障提示", "收起控制台上的提示，记录还在。", true, plain(c.Cases.Hide)},
		{"case.withdraw", "撤回故障报告", "从官网撤回提交过的故障报告。", false, c.Cases.Withdraw},
		{"case.delete", "删除故障记录", "删掉一条故障记录。", false, plain(c.Cases.Delete)},
	} {
		c.reg.Register(&ops.Op{
			Name: x.name, Title: x.title, Level: ops.HumanOnly, NoLog: x.noLog, Desc: x.desc,
			Params: ops.Object(map[string]*ops.Schema{"id": id}, "id"),
			Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
				p, err := bind[idArgs](a)
				if err != nil {
					return nil, err
				}
				return nil, caseErr(x.run(ctx, p.ID))
			},
		})
	}
	c.reg.OnExec(c.trackOp)
	c.feedbackOps()
}

// feedbackOps 反馈 MineDeck 自己的问题。AI 只能写草稿；看、改、提交都只许人来，提交和撤回用 case.submit、case.withdraw。
func (c *cat) feedbackOps() {
	type bugArgs struct {
		ID      string  `json:"id"`
		Inst    string  `json:"inst"`
		Problem *string `json:"problem"`
		Steps   *string `json:"steps"`
		Expect  *string `json:"expect"`
	}
	fields := func(more map[string]*ops.Schema) map[string]*ops.Schema {
		m := map[string]*ops.Schema{
			"problem": ops.String("问题：哪里不对，一两句话").Len(0, 200),
			"steps":   ops.String("复现步骤").Len(0, 800),
			"expect":  ops.String("预期结果").Len(0, 300),
		}
		maps.Copy(m, more)
		return m
	}
	c.reg.Register(&ops.Op{
		Name: "feedback.draft", Title: "记下 MineDeck 的问题", Level: ops.Stage,
		Desc: "发现 MineDeck 这个程序自身有问题（界面、设置不生效、报错说法不对等）时写成草稿，用户看过以后可以选择提交给作者，不会自动发送。" +
			"模组、服务端、网络和用户设置造成的问题不要写；不确定的不要写；同一问题只写一次。不写玩家名、服务器名、地址和密钥。",
		Params: ops.Object(fields(map[string]*ops.Schema{"inst": ops.String("和哪台实例有关；无关就不传").Len(0, 100)}), "problem"),
		Run: func(_ context.Context, cl ops.Caller, a ops.Args) (any, error) {
			p, err := bind[bugArgs](a)
			if err != nil {
				return nil, err
			}
			if p.Inst != "" {
				if _, err := c.get(p.Inst); err != nil {
					return nil, err
				}
			}
			by := ""
			if cl.Source == ops.SrcMCP {
				by = cl.Actor
			}
			return nil, caseErr(c.Cases.DraftBug(p.Inst, by, cl.Session, cases.BugEdit{Problem: p.Problem, Steps: p.Steps, Expect: p.Expect}))
		},
	})
	c.reg.Register(&ops.Op{
		Name: "feedback.list", Title: "查看反馈", Level: ops.HumanOnly, NoLog: true, Desc: "反馈草稿、已提交的反馈，以及原实例不在列表中时仍可撤回的故障报告。新的在前。",
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) { return c.Cases.Feedback(), nil },
	})
	c.reg.Register(&ops.Op{
		Name: "feedback.save", Title: "填写反馈", Level: ops.HumanOnly, NoLog: true, Desc: "新建或修改一条反馈的草稿，返回编号。",
		Params: ops.Object(fields(map[string]*ops.Schema{"id": ops.String("编号，不传是新的一条").Len(0, 32)})),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[bugArgs](a)
			if err != nil {
				return nil, err
			}
			id, err := c.Cases.SaveBug(p.ID, cases.BugEdit{Problem: p.Problem, Steps: p.Steps, Expect: p.Expect})
			if err != nil {
				return nil, caseErr(err)
			}
			return map[string]string{"id": id}, nil
		},
	})
}
