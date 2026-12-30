package cases

import (
	"encoding/json"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"minedeck/internal/diag"
	"minedeck/internal/events"
)

// 什么时候算修好：服务器重新启动完成，又跑过了上次出故障的时间，规则不再认出原来的问题，而且确实改过东西。
//   - 上次没启动完就退出的，启动完成后再跑 settle 就算；
//   - 启动完成以后才退出的，要比上次多跑 settle；上次撑得太久（超过 maxAutoWait）就不等了，由人确认；
//   - 什么都没改就好了的不算，那条记录直接删掉：下次再出也说明不了什么。
const (
	settle      = time.Minute
	maxAutoWait = 30 * time.Minute
	staleAfter  = 7 * 24 * time.Hour // 这么久没动静的记录不再往里追加：再出故障时另起一条，旧的丢掉
	reopenAfter = 24 * time.Hour     // 刚算修好、这么短时间内又出同样的故障：没修好，接着记
)

// run 一台服务器的这次运行。
type run struct {
	ready time.Time // 启动完成的时刻；零值是正在启动
	stop  func()    // 取消等着确认的计时
}

func (s *Service) onEvent(e events.Event) {
	inst, _ := e.Data["instance"].(string)
	if inst == "" {
		return
	}
	switch e.Type {
	case "instance.start":
		s.mu.Lock()
		s.endRunLocked(inst)
		s.runs[inst] = &run{}
		delete(s.idle, inst) // 开着以后服务端会改写自己的配置，停下时再记。「重启」来不及等停服的事件，也不能拿旧的比
		s.mu.Unlock()
	case "instance.stop":
		s.mu.Lock()
		s.endRunLocked(inst)
		open := s.openLocked(inst) != nil
		s.mu.Unlock()
		if open {
			s.rememberConfigs(inst)
		}
	case "instance.ready":
		s.onReady(inst)
	case "instance.crash":
		s.onCrash(inst)
	}
}

// endRunLocked 这次运行结束了，返回启动完成以后跑了多久。
func (s *Service) endRunLocked(inst string) time.Duration {
	r := s.runs[inst]
	if r == nil {
		return 0
	}
	delete(s.runs, inst)
	if r.stop != nil {
		r.stop()
	}
	if r.ready.IsZero() {
		return 0
	}
	return s.o.Now().Sub(r.ready)
}

// ruleOnly 程序自己就有处理办法的问题，不值得收：不记这几种。
var ruleOnly = map[string]bool{"eula": true, "port-in-use": true, "start-failed": true}

func (s *Service) onCrash(inst string) {
	s.attach(inst)
	began := s.o.Now()
	s.mu.Lock()
	up := s.endRunLocked(inst)
	open := s.openLocked(inst) != nil
	s.mu.Unlock()

	p, err := s.o.Probe(inst)
	if err != nil {
		log.Println("记故障时没能读到服务器:", err)
		return
	}
	var found []diag.Finding
	for _, f := range p.Report.Findings {
		if f.Severity == "error" && !ruleOnly[f.Rule] {
			found = append(found, f)
		}
	}
	record := p.Report.Crashed && len(found) > 0
	if record || open { // 这一次不记也要留意配置：上一条还没修好，接下来还可能改
		s.rememberConfigs(inst)
	}
	if !record {
		return
	}
	for _, x := range found {
		p.Known.Keep = append(p.Known.Keep, x.Mods...) // 缺的模组不在清单里，也不能换掉
	}
	pub := NewPublic(s.o.Redact(), p.Known)
	f := newFault(pub, p, found, s.o.Now(), up)
	if f.Print == "crash" && f.Crash == "" && !slices.ContainsFunc(f.Log, isTrace) {
		return // 规则没认出、日志里也没有异常，多半是进程被别的程序结束了：没有可分享的内容
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	if t, ok := s.gone[inst]; ok && !t.Before(began) { // 读症状的时候服务器被删了
		return
	}
	c := s.openLocked(inst)
	if c != nil && now.Sub(c.Updated) >= staleAfter {
		if err := s.dropLocked(c); err != nil {
			log.Println("删除故障记录失败:", err)
		}
		c = nil
	}
	if c == nil {
		// 刚说修好又出同样的故障：没修好
		c = s.lastLocked(inst, func(c *Case) bool {
			return c.State == Fixed && !c.sent() && now.Sub(c.FixedAt) < reopenAfter && c.Faults[len(c.Faults)-1].Print == f.Print
		})
		if c != nil {
			c.State, c.After, c.FixedAt, c.FixedBy, c.Hidden = Open, nil, time.Time{}, "", false
		}
	}
	if c == nil {
		c = &Case{V: fileVersion, ID: newID(), Inst: inst, InstCreated: p.CreatedAt, FolderID: p.FolderID, State: Open, Opened: now, Before: publicEnv(pub, p.Env)}
	}
	c.addFault(f)
	s.keepLocked(c)
}

func (c *Case) addFault(f Fault) {
	for i := range c.Faults {
		if old := &c.Faults[i]; old.Print == f.Print {
			// 内容以最近一次为准，挪到最后；次数累加
			f.Count = old.Count + 1
			c.Fix = "" // 又出同样的故障：写过的解决办法没有用
			c.Faults = append(slices.Delete(c.Faults, i, i+1), f)
			return
		}
	}
	c.Faults = append(c.Faults, f)
	if len(c.Faults) > maxFaults { // 第一种留着：它说明一开始是什么问题
		c.Faults = slices.Delete(c.Faults, 1, 2)
	}
}

func newFault(pub *Public, p Probe, found []diag.Finding, now time.Time, up time.Duration) Fault {
	f := Fault{At: now, Count: 1, UpSec: int(up / time.Second)}
	var evidence []string
	for _, x := range found {
		f.Rules = append(f.Rules, Rule{Rule: x.Rule, Title: x.Title, Summary: clip(pub.Text(x.Summary), 800), Details: capped(pub.Lines(x.Details), 20), Mods: capped(x.Mods, 20)})
		evidence = append(evidence, x.Evidence...)
	}
	f.Log = pub.Lines(pickLog(p.Lines, evidence, p.Events))
	f.Crash = strings.Join(pub.Lines(PickCrash(p.Crash)), "\n")
	f.Print = pub.Text(fingerprint(found[0], f.Log))
	return f
}

func capped(in []string, n int) []string {
	if len(in) > n {
		in = in[:n]
	}
	return in
}

var (
	excRe   = regexp.MustCompile(`(?:^|[\s:])((?:[a-z_][\w]*\.)+([A-Z][\w$]*(?:Exception|Error)))\b`)
	frameRe = regexp.MustCompile(`^(?:\[[^\]]*\]:? ?)*\s*(?:at )?(?:[\w.\-+@]+/{1,2})*((?:[\w$]+\.)+[\w$]+)\.([\w$<>]+)\((?:[\w$]+\.\w+:\d+|Native Method|Unknown Source|[\w$]+\.\w+)\)`)
	jdkRe   = regexp.MustCompile(`^(?:java|javax|jdk|sun|com\.sun|net\.minecraft|com\.mojang|cpw\.mods|net\.minecraftforge|net\.neoforged|net\.fabricmc|org\.spongepowered|org\.bukkit|io\.papermc|org\.apache|io\.netty|it\.unimi|joptsimple)\b`)
	lambdaR = regexp.MustCompile(`(?:lambda\$|\$\$Lambda|\$\d|handler\$|modify\$|redirect\$|wrapOperation\$).*$`)
)

// isTrace 这一行是异常或堆栈。
func isTrace(l string) bool { return excRe.MatchString(l) || frameRe.MatchString(l) }

// fingerprint 故障的特征，整理时按它归类。认出了具体模组的用「规则:模组」；认不出的取最里层的异常类和第一处模组代码，
// 不带行号、版本和 lambda 的编号：带了的话，换个版本就成了另一个问题。
func fingerprint(f diag.Finding, lines []string) string {
	if len(f.Mods) > 0 {
		mods := slices.Clone(f.Mods)
		slices.Sort(mods)
		return f.Rule + ":" + strings.Join(capped(slices.Compact(mods), 3), ",")
	}
	if f.Rule != "crash" && f.Rule != "mixin" && f.Rule != "watchdog" {
		return f.Rule
	}
	exc, at := "", ""
	for _, l := range lines {
		if m := excRe.FindStringSubmatch(l); m != nil && !strings.HasPrefix(strings.TrimSpace(l), "at ") {
			exc, at = m[2], "" // 「Caused by」一层层往里，最后一个最接近原因
			continue
		}
		if m := frameRe.FindStringSubmatch(l); m != nil && at == "" && !jdkRe.MatchString(m[1]) {
			at = lambdaR.ReplaceAllString(m[1], "") + "." + lambdaR.ReplaceAllString(m[2], "")
		}
	}
	s := f.Rule
	if exc != "" {
		s += ":" + exc
	}
	if at = strings.TrimRight(at, ".$"); at != "" {
		s += " in " + at
	}
	return s
}

// publicEnv 清单里的文件名、模组编号也过一遍：自己做的模组可能拿服务器名起名。
func publicEnv(pub *Public, e Env) Env {
	e.Mods = slices.Clone(e.Mods)
	for i := range e.Mods {
		m := &e.Mods[i]
		m.ID, m.Version, m.File = pub.Names(m.ID), pub.Names(m.Version), pub.Names(m.File)
	}
	e.JVM = SafeJVM(e.JVM)
	e.Props = SafeProps(e.Props)
	return e
}

func (s *Service) onReady(inst string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endRunLocked(inst)
	r := &run{ready: s.o.Now()}
	s.runs[inst] = r
	c := s.openLocked(inst)
	if c == nil || !c.autoVerifiable() {
		return
	}
	id := c.ID
	r.stop = s.o.AfterFunc(c.wait(), func() { s.verify(inst, id, r) })
}

// wait 启动完成以后要跑多久才算修好。
func (c *Case) wait() time.Duration {
	return time.Duration(c.Faults[len(c.Faults)-1].UpSec)*time.Second + settle
}

func (c *Case) autoVerifiable() bool { return c.wait() <= maxAutoWait }

// verify 跑够时间了：核对一遍，算修好就记下来。
func (s *Service) verify(inst, id string, r *run) {
	s.mu.Lock()
	c := s.findLocked(id)
	if c == nil || c.State != Open || s.runs[inst] != r {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	p, after, err := s.look(inst)
	if err != nil || p.Status != "running" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if c = s.findLocked(id); c == nil || c.State != Open || s.runs[inst] != r {
		return
	}
	for _, f := range p.Report.Findings { // 还认得出原来的问题：开着，但没好
		if f.Severity == "error" && slices.ContainsFunc(c.Faults[len(c.Faults)-1].Rules, func(x Rule) bool { return x.Rule == f.Rule }) {
			return
		}
	}
	if len(c.changes(&after)) == 0 {
		if err := s.dropLocked(c); err != nil {
			log.Println("删除故障记录失败:", err)
		}
		return
	}
	s.fixLocked(c, after, ByAuto)
}

// stepArgs 差异里看不出、要从操作记录里取的几种操作 → 说明文字取哪个参数（空串是只写操作名）。
var stepArgs = map[string]string{
	"instance.config.write":        "path",
	"instance.files.write":         "path",
	"instance.files.delete":        "",
	"instance.files.move":          "",
	"instance.files.rename":        "",
	"instance.files.undo":          "path",
	"instance.files.upload":        "",
	"instance.files.unzip":         "",
	"instance.files.trash.restore": "",
	"instance.backup.restore":      "",
	"instance.core.reinstall":      "",
	"world.import.run":             "",
	"world.restore":                "",
}

// Tracks 这个操作要不要告诉 OnOp。
func Tracks(op string) bool {
	_, ok := stepArgs[op]
	return ok || op == "instance.adopt" || op == "instance.delete"
}

// OnOp 操作做成以后调用（人点的、AI 提出由人确认的都算）；后台任务要等任务做完。
func (s *Service) OnOp(inst, op, title string, args json.RawMessage) {
	if inst == "" {
		return
	}
	if op == "instance.adopt" {
		s.attach(inst)
		return
	}
	if op == "instance.delete" {
		s.Forget(inst)
		return
	}
	key, ok := stepArgs[op]
	if !ok {
		return
	}
	s.mu.Lock()
	open := s.openLocked(inst) != nil
	s.mu.Unlock()
	if !open {
		return
	}
	detail := ""
	if key != "" {
		var m map[string]any
		_ = json.Unmarshal(args, &m)
		v, _ := m[key].(string)
		detail = clip(s.public(inst).Text(strings.ReplaceAll(v, `\`, "/")), 200)
	}
	if key != "" { // 改文件的几种写成一样的，和停服时比出来的不重复
		title = editTitle
	}
	s.addSteps(inst, Step{Op: op, Title: title, Detail: detail})
}

const editTitle = "修改文件"

func (s *Service) addSteps(inst string, steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.openLocked(inst)
	if c == nil {
		return
	}
	n := len(c.Steps)
	for _, st := range steps {
		if len(c.Steps) < maxSteps && !slices.ContainsFunc(c.Steps, func(x Step) bool { return x.Title == st.Title && x.Detail == st.Detail }) {
			st.At = s.o.Now()
			c.Steps = append(c.Steps, st)
		}
	}
	if len(c.Steps) > n {
		s.keepLocked(c)
	}
}

func (s *Service) openLocked(inst string) *Case {
	return s.lastLocked(inst, func(c *Case) bool { return c.State == Open })
}

// rememberConfigs 记下停服那一刻的配置文件。
func (s *Service) rememberConfigs(inst string) {
	m := s.o.Configs(inst)
	s.mu.Lock()
	s.idle[inst] = m
	s.mu.Unlock()
}

// BeforeStart 起进程之前调用：停着的时候配置文件变了的，记成步骤。一定要赶在进程起来之前比：Paper 每次启动都会把
// bukkit.yml、spigot.yml 重写一遍。这次没启动成也不要紧，下次从现在的样子接着比。
// 一次改了太多文件的（换了整合包、解压了一份备份）只记几个。
func (s *Service) BeforeStart(inst string) {
	s.attach(inst)
	s.mu.Lock()
	old, had := s.idle[inst]
	had = had && s.openLocked(inst) != nil
	s.mu.Unlock()
	if !had {
		return
	}
	now := s.o.Configs(inst)
	var steps []Step
	var pub *Public
	add := func(title, name string) {
		if len(steps) >= maxEdits {
			return
		}
		if pub == nil {
			pub = s.public(inst)
		}
		steps = append(steps, Step{Op: "edit", Title: title, Detail: clip(pub.Text(name), 200)})
	}
	for _, k := range slices.Sorted(maps.Keys(old)) {
		if n, still := now[k]; !still {
			add("删除文件", k)
		} else if n != old[k] {
			add(editTitle, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(now)) {
		if _, before := old[k]; !before {
			add("新增文件", k)
		}
	}
	s.mu.Lock()
	s.idle[inst] = now
	s.mu.Unlock()
	s.addSteps(inst, steps...)
}

const maxEdits = 10

// public 按服务器此刻的名单建匿名化，keep 是另外不能换的模组编号。服务器读不到时只剩通用的规则。
func (s *Service) public(inst string, keep ...string) *Public {
	p, err := s.o.Probe(inst)
	if err != nil {
		p.Known = Known{Servers: []string{inst}}
	}
	p.Known.Keep = append(p.Known.Keep, keep...)
	return NewPublic(s.o.Redact(), p.Known)
}
