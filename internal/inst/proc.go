package inst

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"minedeck/internal/atomicfile"
	"minedeck/internal/events"
	"minedeck/internal/fakeserver"
	"minedeck/internal/java"
	"minedeck/internal/linkmode"
	"minedeck/internal/mclog"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/procutil"
	"minedeck/internal/serverprops"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Console 与进程工具已提升至 procutil 供 inst/tunnel 共用，此处保留薄别名。

type Console = procutil.Console

func newConsole() *Console { return procutil.NewConsole() }

func assignToJob(p *os.Process) { procutil.AssignToJob(p) }

// 启动服务器和运行核心安装器时都需要 Java 能读写中文路径。
func cleanEnv() []string { return procutil.JavaEnv() }

func hideWindow(cmd *exec.Cmd) { procutil.HideWindow(cmd) }

// ---------- 服务器进程托管 ----------

type proc struct {
	cmd   *exec.Cmd
	stdin *bufio.Writer
	inMu  sync.Mutex

	// 下面两个拿着 Instance.procMu 读写
	stopSent  bool // MineDeck 自己已经发过停服命令，不重复发
	killTimer bool // 已经起了超时强制结束的计时，不另起一个
}

// stopKillAfter 发出停服命令以后最多等多久，还不退出就强制结束（是变量：测试里缩短）。
var stopKillAfter = 30 * time.Second

// startBusyMsg 服务器没停下时又点启动的说法，状态的叫法和界面上的状态标签一致。
func startBusyMsg(state string) error {
	switch state {
	case "running":
		return msg.Errorf("start.running", nil, "服务器已经在运行了")
	case "starting":
		return msg.Errorf("start.starting", nil, "服务器正在启动，等它启动完成")
	case "stopping":
		return msg.Errorf("start.stopping", nil, "服务器正在停止，等它停下来再启动")
	}
	return msg.Errorf("start.status", msg.Args{"state": state}, "服务器现在的状态是 %s，停下来以后才能启动", state)
}

// Start 启动服务器进程。
func (m *Manager) Start(name string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	return m.startInstance(i)
}

func (m *Manager) startInstance(i *Instance) error {
	name := i.Name
	release, err := m.UseWorldMessage(i, msg.New("start.preparing", nil, "准备启动"))
	if err != nil {
		return err
	}
	defer release()
	if m.isPacking(name) { // 打的是停机时的完整一份，启动了世界就边写边压了：打完再启
		return msg.Errorf("start.packing", nil, "这台服务器正在打包交接包，等打包完成后再启动")
	}
	m.beforeStart(i) // 不能持有 procMu：回调里会查实例状态
	// 本软件别的服务器各用哪个端口、开着没有：端口被占时拿它说是谁占着、改成哪个（可用性走查 R08）。
	// 要拿别的服务器的锁，所以在拿自己的锁之前查；server-ip 是域名时也在这里先把域名解析完，不在 procMu 里卡最多 3 秒（A05）
	peers := m.portPeers(i)
	var preResolved resolvedBindTarget
	preTarget, preOK := startPort(i, i.ExtraJVMSnapshot())
	if preOK {
		preResolved = resolveBindTarget(preTarget)
	}
	// B5-35：开服前在锁外跑一次 java -version，提前拦住缺失 jvm.dll 等损坏的 Java，不阻塞 procMu。
	// 假服务器测试（MINEDECK_FAKE_SERVER=1）用测试二进制充当 java.exe，跳过此检查。
	var preJavaPath string
	var preJavaCheck *java.CheckResponse
	if os.Getenv(fakeserver.Env) != "1" {
		jMajor, jPath := i.JavaSnapshot()
		if st, serr := os.Stat(jPath); serr == nil && !st.IsDir() {
			chk := java.CheckForStart(context.Background(), jPath, jMajor)
			preJavaPath = jPath
			preJavaCheck = &chk
		}
	}
	i.procMu.Lock()
	defer i.procMu.Unlock()
	checkReadyLocked := func() error {
		if err := m.haltErr(); err != nil {
			return err
		}
		if i.state != "" && i.state != "stopped" {
			return startBusyMsg(i.state)
		}
		// 换地图的占位和封锁在 procMu 里再看一遍：占位也是拿着 procMu 占的，两边不会错开（见 worldhold.go）
		if why := m.WorldBusy(name); why != "" {
			return errors.New(why)
		}
		if m.isPacking(name) {
			return msg.Errorf("start.export", nil, "这台服务器正在打包交接包，等打包完成后再启动")
		}
		// 从这里往下的失败是「这台服务器起不来」，不是「现在不能启动」（已经在运行、正在打包、正在换地图）：
		// 原因写进控制台，并记成「上次启动没成功」，卡片和详情页头常驻显示，下次进程起来或用户关掉提示才清掉（可用性走查 R03、A07）。
		// 右上角的提示一会儿就没了，回来的人只看到一个没反应的「启动」按钮
		if _, err := os.Stat(i.JavaPath); err != nil {
			// 路径不放进报错：界面上的提示遇到路径只写结论，这句「去哪里改」就看不到了。路径记在控制台里，「设置 → 启动与内存」页也看得到
			i.Console.AppendMessage(msg.Sprintf("start.javaLog", msg.Args{"path": i.JavaPath}, "[MineDeck] 找不到 Java：%s", i.JavaPath))
			return i.startFailed(msg.Errorf("start.javaMissing", nil, "找不到这台服务器用的 Java，请到这台服务器详情页的「设置 → 启动与内存」里重新选一个 Java。"), false)
		}
		if preJavaCheck != nil && i.JavaPath == preJavaPath {
			block, note := javaPrecheckMessage(preJavaCheck)
			if block {
				i.Console.AppendMessage(msg.Sprintf("start.javaCheck", msg.Args{"reason": preJavaCheck.ReasonArg()}, "[MineDeck] Java 启动检查失败：%s", preJavaCheck.Reason))
				return i.startFailed(msg.Errorf("start.javaFailed", msg.Args{"reason": preJavaCheck.ReasonArg()}, "这台服务器配置的 Java 无法正常启动（%s），请到「设置 → Java 运行时」或「设置 → 启动与内存」检查或重新下载 Java。", preJavaCheck.Reason), false)
			}
			if note != nil {
				i.Console.AppendMessage(note)
			}
		}
		if err := installerLaunchError(i.Dir, i.LaunchTarget, i.Core); err != nil {
			return i.startFailed(err, true)
		}
		return nil
	}
	if err := checkReadyLocked(); err != nil {
		return err
	}
	// 端口被占着就直接报错，不先起 Java、等它自己报 BindException（检查报告 D-5）。按服务器真正要绑的地址查
	//（server-ip、server-port）；代理端的端口在它自己的配置文件里，不查（见 startPort）
	if err := m.checkStartPort(i, peers, preOK, preResolved, checkReadyLocked); err != nil {
		return err
	}
	// log4shell 防护和现在的做法对不上的（程序启动时那一遍没做成，或者之后才看得出来）：该摘的引用当场摘掉，
	// CraftBukkit 系该换成、补上自带那份的当场换上（不用下载），要下载官方配置的说一声、后台再试，做成了下次启动生效（见 log4j_migrate.go）
	m.log4jBeforeStartLocked(i)

	args := launchArgs(i)
	cmd := exec.Command(i.JavaPath, args...)
	cmd.Dir = i.Dir
	cmd.Env = cleanEnv()
	hideWindow(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return i.startFailed(err, true)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return i.startFailed(err, true)
	}
	cmd.Stderr = cmd.Stdout

	arguments := strings.Join(args, " ")
	i.Console.AppendEventMessage(mclog.Start, "java "+arguments, msg.Sprintf("start.command", msg.Args{"arguments": arguments}, "[MineDeck] 启动: java %s", arguments))
	if err := cmd.Start(); err != nil {
		return i.startFailed(msg.Errorf("start.failed", msg.Args{"error": msg.Cause(err)}, "启动失败: %w", err), true)
	}
	i.startErr, i.startBusy, i.startMsg = "", nil, nil // 进程起来了：上次没启动成功的原因不再算数
	clearStartFail(i.Dir)
	assignToJob(cmd.Process)
	untrack := procutil.TrackChild(cmd)
	pr := &proc{cmd: cmd, stdin: bufio.NewWriter(stdin)}
	i.proc = pr
	i.state = "starting"
	i.captureRunningPortsLocked()
	i.userStop = false
	i.killing = false
	i.worldLoading = false
	i.startedAt = time.Now()
	i.runID.Store(processRuns.Add(1))
	i.LastStartedAt = i.startedAt
	if err := m.saveInstance(i); err != nil {
		i.Console.AppendMessage(msg.Sprintf("start.timestamp", msg.Args{"error": msg.Cause(err)}, "[MineDeck] 没能把启动时间记进 instance.json：%s", err.Error()))
	}
	i.runGen++
	gen := i.runGen // 本次运行的代号：崩溃重启只在无更新的运行发生时才生效
	i.clearOnline()

	go func() {
		sawLevel := false
		readPipeLines(stdout, func(raw []byte) {
			line := pipeLine(raw, i.consoleEnc())
			i.Console.Append(line)
			if !sawLevel && preparingLevel(line) {
				sawLevel = true
				i.procMu.Lock()
				if i.proc == pr && i.state == "starting" {
					i.worldLoading = true
				}
				i.procMu.Unlock()
			}
			if stoppingLineRe.MatchString(line) && !i.markUserStop(pr) {
				// 游戏里的管理员或 RCON 发了 stop（控制台发的在 CommandEcho 里已经记过）
				i.Console.AppendEventMessage(mclog.CommandStop, "", msg.New("start.stop", nil, "[MineDeck] 服务器正在关闭（有人执行了 stop）"))
			}
			i.trackPlayers(line)
			m.noteLine(i, line) // 游戏内 AI：在线名单更新过了再认聊天
			if serverReady(line) {
				i.procMu.Lock()
				became := i.state == "starting"
				if became {
					i.state = "running"
				}
				mc := i.MC
				i.procMu.Unlock()
				if became {
					events.Publish("instance.ready", map[string]any{"instance": i.Name})
					i.syncLanBroadcast()
					if cmd := difficultyCommand(mc, serverprops.JavaPropsOf(i.PropsPath())); cmd != "" {
						i.Console.AppendMessage(msg.Sprintf("start.difficulty", msg.Args{"command": cmd}, "[MineDeck] 26.1 起游戏只在新建世界时读 server.properties 的难度，按设置执行 %s", cmd))
						con := i.Console
						go func() { // 不在读输出的这条线上等写入
							if err := writeLine(pr, cmd); err != nil {
								con.AppendMessage(msg.Sprintf("start.commandFailed", msg.Args{"command": cmd, "error": msg.Cause(err)}, "[MineDeck] 没能发出 %s（%s），难度可能还是游戏里原来的", cmd, err.Error()))
							}
						}()
					}
				}
			}
		})
		err := cmd.Wait()
		untrack()
		i.procMu.Lock()
		wasUser := i.userStop
		crashPolicy := i.Policies.CrashRestart
		switch {
		case i.killing:
			i.lastExit = "killed"
		case wasUser && err == nil:
			i.lastExit = "clean"
		case wasUser:
			i.lastExit = "killed" // 有人要停、退出码却不是 0：多半是被结束的
		default:
			i.lastExit = "crash"
		}
		if !i.startedAt.IsZero() {
			if sec := int64(time.Since(i.startedAt).Seconds()); sec > 0 {
				i.TotalUptimeSec += sec
			}
		}
		i.state = "stopped"
		i.proc = nil
		i.runningPortsSet = false
		i.runningPorts = nil
		if saveErr := m.saveInstance(i); saveErr != nil {
			i.Console.AppendMessage(msg.Sprintf("start.saveTime", msg.Args{"error": msg.Cause(saveErr)}, "[MineDeck] 没能把累计运行时长记进 instance.json：%s", saveErr.Error()))
		}
		i.procMu.Unlock()
		i.stopLanBroadcast()
		i.clearOnline()
		switch {
		case err != nil:
			i.Console.AppendEventMessage(mclog.ProcessExit, err.Error(), msg.Sprintf("start.exit", msg.Args{"error": err.Error()}, "[MineDeck] 服务器进程已退出（%v）", err))
		case wasUser:
			i.Console.AppendEventMessage(mclog.CleanExit, "", msg.New("start.closed", nil, "[MineDeck] 服务器已正常关闭"))
		default: // 模组加载失败时 Java 也是退出码 0：没人要停服，不能说「正常关闭」（测试报告问题 3）
			i.Console.AppendEventMessage(mclog.ProcessExit, "退出码 0，但没人让它停", msg.New("start.unexpected", nil, "[MineDeck] 服务器进程已退出（退出码 0，但没人让它停）"))
		}
		if wasUser {
			events.Publish("instance.stop", map[string]any{"instance": i.Name})
		} else {
			events.Publish("instance.crash", map[string]any{"instance": i.Name})
		}
		if !wasUser && crashPolicy {
			go m.crashRestart(i, gen)
		}
	}()
	events.Publish("instance.start", map[string]any{"instance": i.Name})
	return nil
}

// checkStartPort 进来时拿着 i.procMu、出去时还拿着 i.procMu，中间解析域名或查保留段、试绑建议端口时会临时放开再重拿。
func (m *Manager) checkStartPort(i *Instance, peers []portPeer, preOK bool, preResolved resolvedBindTarget, checkReadyLocked func() error) error {
	t, ok := startPort(i, i.ExtraJVM) // 拿着 procMu，直接读 ExtraJVM
	if !ok {
		return nil
	}
	withUnlocked := func(fn func()) {
		i.procMu.Unlock()
		relocked := false
		defer func() {
			if !relocked {
				i.procMu.Lock()
			}
		}()
		fn()
		i.procMu.Lock()
		relocked = true
	}
	r := preResolved
	if !preOK || r.target.host != t.host || r.target.network != t.network {
		// 极少见：拿锁前那一下配置刚被改过，放开锁解析完再重新进锁检查，不在 procMu 里解析域名
		withUnlocked(func() { r = resolveBindTarget(t) })
		if err := checkReadyLocked(); err != nil {
			return err
		}
	}
	r.target.port = t.port
	err := probeResolvedBindPort(r)
	if err == nil {
		return nil
	}
	failGen := i.runGen
	// 放开 procMu 再查保留段（netsh 无缓存时最多 6 秒）或试绑建议端口，不挡 Status() 等读操作（A05、A07）
	withUnlocked(func() {
		var busy *portBusyError
		if errors.As(err, &busy) {
			for _, p := range peers {
				if p.live && p.port == t.port {
					busy.owner = p.name
					break
				}
			}
			if busy.owner != "" {
				busy.suggest = freePortFromResolved(r, peers)
			} else if busy.reserved && isTargetPortReserved(t) {
				busy.sysReserved = true
			}
		}
	})
	if i.runGen == failGen && (i.state == "" || i.state == "stopped") {
		return i.startFailed(err, true)
	}
	return err
}

const startFailFileName = "start-fail.json"

type persistedStartFail struct {
	ErrorMsg *msg.Message `json:"errorMsg,omitempty"`
	Error    string       `json:"error"`
	PortBusy *PortBusy    `json:"portBusy,omitempty"`
}

func plainInstDir(p string) bool {
	return linkmode.IsPlainDir(p)
}

func saveStartFail(dir, errMsg string, pb *PortBusy) { saveStartRecord(dir, errMsg, pb, nil) }
func saveStartRecord(dir, errMsg string, pb *PortBusy, m *msg.Message) {
	if dir == "" || !filepath.IsAbs(dir) || !plainInstDir(dir) {
		return
	}
	mdDir := filepath.Join(dir, ".minedeck")
	if st, err := os.Lstat(mdDir); err == nil {
		if !linkmode.IsPlainDirInfo(st) {
			return
		}
	} else if os.IsNotExist(err) {
		if os.MkdirAll(mdDir, 0o755) != nil {
			return
		}
	} else {
		return
	}
	target := filepath.Join(mdDir, startFailFileName)
	if st, err := os.Lstat(target); err == nil && !st.Mode().IsRegular() {
		return
	}
	b, err := json.Marshal(persistedStartFail{Error: errMsg, PortBusy: pb, ErrorMsg: m})
	if err != nil {
		return
	}
	// atomicfile.Write 写临时文件并改名覆盖：即使 target 先前是硬链接也会安全断开、不写穿到外面（A11）。
	_ = atomicfile.Write(target, b, 0o644)
}

func clearStartFail(dir string) {
	if dir == "" || !filepath.IsAbs(dir) || !plainInstDir(dir) {
		return
	}
	mdDir := filepath.Join(dir, ".minedeck")
	if !plainInstDir(mdDir) {
		return
	}
	target := filepath.Join(mdDir, startFailFileName)
	if st, err := os.Lstat(target); err == nil && st.Mode().IsRegular() {
		_ = os.Remove(target)
	}
}

func loadStartFail(dir string) (string, *PortBusy) {
	r := loadStartRecord(dir)
	return r.Error, r.PortBusy
}
func loadStartRecord(dir string) persistedStartFail {
	if dir == "" || !filepath.IsAbs(dir) || !plainInstDir(dir) {
		return persistedStartFail{}
	}
	mdDir := filepath.Join(dir, ".minedeck")
	if !plainInstDir(mdDir) {
		return persistedStartFail{}
	}
	target := filepath.Join(mdDir, startFailFileName)
	st, err := os.Lstat(target)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 64*1024 {
		return persistedStartFail{}
	}
	b, err := os.ReadFile(target)
	if err != nil {
		return persistedStartFail{}
	}
	var rec persistedStartFail
	if json.Unmarshal(b, &rec) != nil || strings.TrimSpace(rec.Error) == "" {
		return persistedStartFail{}
	}
	return rec
}

// javaPrecheckVerdict 判定开服前 Java 检查结果是否应拦截启动。
// 超时或未得出明确结论时仅记日志不拦截，避免系统繁忙或杀毒扫描误伤正常 Java。
func javaPrecheckVerdict(chk *java.CheckResponse) (bool, string) {
	block, note := javaPrecheckMessage(chk)
	if note == nil {
		return block, ""
	}
	return block, note.Text
}
func javaPrecheckMessage(chk *java.CheckResponse) (bool, *msg.Message) {
	if chk == nil || chk.OK {
		return false, nil
	}
	if chk.TimedOut {
		return false, msg.New("start.timeout", nil, "[MineDeck] Java 检查超时（超过 5 秒未响应），照常启动")
	}
	if chk.Inconclusive {
		return false, msg.Sprintf("start.unchecked", msg.Args{"reason": chk.ReasonArg()}, "[MineDeck] Java 检查没有得出结论（%s），照常启动", chk.Reason)
	}
	return true, nil
}

// startFailed 记下这次没启动起来的原因并原样返回 err。调用方拿着 procMu。
// toConsole：控制台里还没有写过原因的（端口被占、进程起不来）补一行；找不到 Java 的那一行带着路径，调用方已经写过了。
func (i *Instance) startFailed(err error, toConsole bool) error {
	i.startErr = err.Error()
	i.startBusy = nil
	var busy *portBusyError
	if errors.As(err, &busy) {
		i.startBusy = &PortBusy{Port: busy.port, Owner: busy.owner, Suggest: busy.suggest}
	}
	i.startMsg = msg.FromError(err)
	saveStartRecord(i.Dir, i.startErr, i.startBusy, i.startMsg)
	if toConsole {
		i.Console.AppendMessage(msg.Sprintf("start.error", msg.Args{"reason": msg.Cause(err)}, "[MineDeck] 无法启动：%s", i.startErr))
	}
	return err
}

// DismissStartError 用户在界面上关掉「上次启动没成功」的提示：清掉内存记录并删掉 .minedeck 下的落盘文件。
func (m *Manager) DismissStartError(name string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	i.procMu.Lock()
	i.startErr, i.startBusy, i.startMsg = "", nil, nil
	clearStartFail(i.Dir)
	i.procMu.Unlock()
	return nil
}

// LastStartError 上一次启动没起来的原因（端口被占、找不到 Java、进程起不来）；之后成功起过进程、手动关掉提示或从没失败过，是空串。
// 记在服务器自己的 .minedeck/start-fail.json 里，MineDeck 重开后仍在。
func (i *Instance) LastStartError() string {
	text, _ := i.StartFailure()
	return text
}

// StartFailure 在同一临界区读取上次失败原文和消息。
func (i *Instance) StartFailure() (string, *msg.Message) {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	return i.startErr, i.startMsg
}

// LastStartPortBusy 上一次没启动起来是因为端口被占着时，是哪个端口、谁占着、能改成哪个（R08）；别的原因或者没失败过时为 nil。
func (i *Instance) LastStartPortBusy() *PortBusy {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	if i.startBusy == nil {
		return nil
	}
	b := *i.startBusy
	return &b
}

// Stop 优雅停止：发送停服命令（见 stopLine），超时 30 秒后强杀。
func (m *Manager) Stop(name string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	i.procMu.Lock()
	p := i.proc
	if p == nil || i.state == "stopped" {
		i.procMu.Unlock()
		return msg.Errorf("start.notRunning", nil, "服务器未在运行")
	}
	// 只看这个进程有没有起过计时，不看状态：控制台、游戏里发的停服和换地图停服也会变成「停止中」，但它们都不强制结束。
	if p.killTimer || i.killing {
		i.procMu.Unlock()
		return nil
	}
	p.killTimer = true
	send := !p.stopSent
	p.stopSent = true
	i.state = "stopping"
	i.userStop = true
	i.procMu.Unlock()

	limit := stopKillAfter
	// 先开始计时再发命令：服务端卡死、不再读输入时，写命令会一直等下去
	go func() {
		deadline := time.After(limit)
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-deadline:
				// 仅当仍是本次要停止的那个进程时才强杀——否则可能误杀期间已重启的新进程
				i.procMu.Lock()
				if i.proc == p {
					i.Console.AppendEventMessage(mclog.TimeoutStop, "", msg.New("start.stopTimedOut", nil, "[MineDeck] 停止超时，强制结束进程"))
					i.killing = true
					_ = procutil.KillProcess(p.cmd.Process)
				}
				i.procMu.Unlock()
				return
			case <-tick.C:
				i.procMu.Lock()
				gone := i.proc != p // 本次进程已退出（i.proc 置空或已换成新一次运行）
				i.procMu.Unlock()
				if gone {
					return
				}
			}
		}
	}()
	if send {
		i.Console.AppendEventMessage(mclog.Stop, "", msg.New("start.stopRequested", nil, "[MineDeck] 正在保存存档并停止服务器…"))
		_ = writeLine(p, stopLine(i.Core))
	}
	return nil
}

// Kill 立即强制结束进程。
func (m *Manager) Kill(name string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	i.procMu.Lock()
	defer i.procMu.Unlock()
	if i.proc == nil {
		return msg.Errorf("start.notRunning", nil, "服务器未在运行")
	}
	i.userStop = true
	i.killing = true
	i.Console.AppendEventMessage(mclog.ForceStop, "", msg.New("start.stopForced", nil, "[MineDeck] 强制结束进程"))
	return procutil.KillProcess(i.proc.cmd.Process)
}

// Command 向服务器控制台发送命令。命令原样写进服务器的标准输入（Go 的字符串，也就是 UTF-8，不按实例的控制台编码转码），
// 控制台里显示「> 命令」。
func (m *Manager) Command(name, cmd string) error { return m.CommandEcho(name, cmd, "") }

// CommandEcho 同 Command，控制台里显示 echo（空串时照常显示「> 命令」）。游戏内 AI 用它：tellraw 的文字写成了 \uXXXX，
// 原样显示没法看，换成一行「[MineDeck] 游戏内 AI 回复……」。
func (m *Manager) CommandEcho(name, cmd, echo string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	i.procMu.Lock()
	p := i.proc
	i.procMu.Unlock()
	if p == nil {
		return msg.Errorf("start.notRunning", nil, "服务器未在运行")
	}
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil
	}
	if echo == "" {
		echo = "> " + cmd
	}
	if stopCommand(i.Core, cmd) {
		i.markUserStop(p) // 发之前就记下：这次退出是用户要停的，不是崩溃。用户打的命令一律照发，前一条服务端不一定认得（Paper 1.20.1 不认 /stop，原版不认大写的 STOP）
	}
	i.Console.Append(echo)
	return writeLine(p, cmd)
}

// stoppingLineRe 服务器执行 stop 时打的那一行：控制台「…]: Stopping the server」，
// 游戏里的管理员或 RCON 发的是「…]: [Steve: Stopping the server]」。聊天「<Steve> Stopping the server」不算。
var stoppingLineRe = regexp.MustCompile(`\]: (?:\[[^\[\]<>]+: )?Stopping the server\]?\s*$`)

// stopLine 要服务器自己存盘退出时往控制台写哪一条。服务端是 stop；代理端是 end：Waterfall 和 BungeeCord 只认它，写 stop 只会回一句
// Command not found，等满 30 秒被强制结束；Velocity 从 1.x 到 4.x 都认 end，stop 是 3.x 才加的别名。
func stopLine(core mcsrc.Core) string {
	if mcsrc.KindOf(core) == mcsrc.KindProxy {
		return "end"
	}
	return "stop"
}

// stopCommand 控制台发的这条命令是不是停服：服务端是 stop；Velocity 是 shutdown（别名 end、stop），Waterfall 是 end。
func stopCommand(core mcsrc.Core, cmd string) bool {
	f := strings.Fields(strings.ToLower(strings.TrimPrefix(cmd, "/")))
	if len(f) == 0 {
		return false
	}
	switch core {
	case mcsrc.CoreVelocity:
		return f[0] == "shutdown" || f[0] == "end" || f[0] == "stop"
	case mcsrc.CoreWaterfall:
		return f[0] == "end"
	}
	return f[0] == "stop"
}

// markUserStop 用户自己要停这次运行（控制台或游戏里发了 stop）：退出时不算崩溃、不触发崩溃自动重启，
// 状态改成 stopping（伙伴、音乐共享据此知道是正常关服）。p 是发命令时的那次运行，已经换了一次运行就不管。
// 返回之前是不是已经记过（或者那次运行已经结束）。
func (i *Instance) markUserStop(p *proc) (already bool) {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	if i.proc != p || p == nil {
		return true
	}
	already = i.userStop
	i.userStop = true
	if i.state == "starting" || i.state == "running" {
		i.state = "stopping"
	}
	return already
}

func writeLine(p *proc, line string) error {
	p.inMu.Lock()
	defer p.inMu.Unlock()
	if _, err := p.stdin.WriteString(line + "\n"); err != nil {
		return err
	}
	return p.stdin.Flush()
}

// UsesServerGameRules 这个 Minecraft 版本是不是已把 pvp、allow-nether、enable-command-block、spawn-monsters
// 四项从 server.properties 迁成了世界游戏规则（1.21.9 起；更老的版本只在 server.properties 里管，不用读存档）。
func UsesServerGameRules(mc string) bool {
	base, _, _ := strings.Cut(strings.TrimSpace(mc), "-")
	return base != "" && !versionLess(base, "1.21.9")
}

// difficultyCommand 开服完成时要不要按 server.properties 补一条 difficulty 命令。26.1 起难度存进了世界数据，
// 服务端只在新建世界时读 server.properties 的 difficulty，已有的世界开服时不再跟着它（2026-11-16 实测：Paper 26.3
// 改成 peaceful 重启后仍是 Hard；Fabric 1.21.11 改了重启就生效）。MineDeck 的设置页写的是 server.properties，
// 标着「重启生效」，所以 26.1 起开好以后补一条命令，和以前的版本一样以设置里的为准。更早的版本、没有这一项、
// 值认不出来（代理端没有 server.properties）时返回空串。极限模式（hardcore=true）也不发：游戏把它锁在困难，
// 命令改不动，却会回一句「已设为某某难度」，反而误导。
func difficultyCommand(mc string, props map[string]string) string {
	// 26.1 的快照、预发布、候选版（26.1-snapshot-6、26.1-pre-1、26.1-rc-1）按 26.1 算：难度存进世界是从快照里开始的，
	// 更早几个快照里多发一条也只是设成同一个难度（Codex 复审 beta.3 第二轮）
	base, _, _ := strings.Cut(mc, "-")
	if base == "" || versionLess(base, "26.1") {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(props["hardcore"]), "true") {
		return ""
	}
	v := strings.ToLower(strings.TrimSpace(props["difficulty"]))
	switch v {
	case "0":
		v = "peaceful"
	case "1":
		v = "easy"
	case "2":
		v = "normal"
	case "3":
		v = "hard"
	}
	switch v {
	case "peaceful", "easy", "normal", "hard":
		return "difficulty " + v
	}
	return ""
}

// doneLineRe 原版、Paper、Forge、NeoForge、Fabric、Velocity 启动完成那一行：
// 行首必须是方括号日志前缀（1–3 段：[时间 级别]、[时间] [线程/级别]、[时间] [线程/级别] [记录器]），
// 「]: 」后面紧接「Done (数字s)!」（秒数带小数点或逗号，如 6.812s、3,456s），末尾只允许跟原版的 For help 提示。
var doneLineRe = regexp.MustCompile(`^\[([^\[\]\r\n]+)\](?: \[([^\[\]\r\n]+)\](?: \[([^\[\]\r\n]*)\])?)?: Done \(\d+(?:[.,]\d+)?s\)!(?: For help, type "help"(?: or "\?")?)?\s*$`)

func doneLoggerOK(logger string) bool {
	if logger == "" {
		return true
	}
	l := strings.ToLower(logger)
	return strings.HasPrefix(l, "minecraft/") ||
		strings.Contains(l, "dedicatedserver") ||
		strings.Contains(l, "minecraftserver") ||
		strings.Contains(l, "velocity")
}

// serverReady 识别各核心的"启动完成"输出。
func serverReady(line string) bool {
	s := mclog.Clean(strings.TrimRight(line, "\r\n"))
	if strings.HasPrefix(s, "> ") || strings.HasPrefix(s, "[MineDeck]") {
		return false
	}
	if m := doneLineRe.FindStringSubmatch(s); m != nil {
		hasInfo := false
		if m[2] == "" {
			hasInfo = strings.HasSuffix(m[1], " INFO") || strings.Contains(m[1], "/INFO")
		} else {
			hasInfo = strings.HasSuffix(m[2], "/INFO") || strings.HasSuffix(m[2], " INFO") || m[2] == "INFO"
		}
		if hasInfo && doneLoggerOK(m[3]) {
			return true
		}
	}
	switch {
	case strings.Contains(s, "Mohist 启动成功"), strings.Contains(s, "Mohist started"): // Mohist 中/英
		return true
	case strings.Contains(s, "Listening on /"): // BungeeCord/Waterfall
		return true
	}
	return false
}

// preparingLevel 认出服务端开始加载存档的那一行（原版和 Paper、Forge、Fabric 这类都由原版的 DedicatedServer 打印
// `Preparing level "world"`），首页「启动中」那张卡据此把「加载存档」标成正在做（见 StartStep）。
// 启动中玩家还连不进来，不用像 serverReady 那样防人在聊天里冒充。
func preparingLevel(line string) bool {
	s := mclog.Clean(strings.TrimRight(line, "\r\n"))
	if strings.HasPrefix(s, "> ") || strings.HasPrefix(s, "[MineDeck]") {
		return false
	}
	return strings.Contains(s, `Preparing level "`)
}

// pipeLine 把服务器输出的一行原始字节变成控制台里显示、拿去识别的那一行：按编码解码，去掉行尾回车符和行首提示符的残迹（见 mclog.StripPrompt）。
func pipeLine(raw []byte, enc string) string {
	return mclog.StripPrompt(strings.TrimRight(decodeConsole(raw, enc), "\r"))
}

// decodeConsole 按实例配置解码服务器输出（解决老 Forge 包 GBK 中文乱码）。
func decodeConsole(b []byte, enc string) string {
	switch enc {
	case "utf-8":
		return string(b)
	case "gbk":
		if d, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
			return string(d)
		}
	default: // auto：优先 UTF-8，非法字节序列则按 GBK 解
		if utf8.Valid(b) {
			return string(b)
		}
		if d, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
			return string(d)
		}
	}
	return string(b)
}

// errExiting 程序要退出了，不能再启动服务器。
var errExiting = msg.Errorf("start.exiting", nil, "MineDeck 正在退出，请重新打开后再操作")

// errUpdating 正在安装新版本。没装成时程序接着用，所以不说成正在退出。
var errUpdating = msg.Errorf("start.updating", nil, "MineDeck 正在更新，请稍后再操作")

// haltErr 正在退出或更新时，不能再启动服务器的原因；都不是时返回 nil。
func (m *Manager) haltErr() error {
	if m.closing.Load() {
		return errExiting
	}
	if m.updating.Load() {
		return errUpdating
	}
	return nil
}

func (m *Manager) isClosing() bool { return m.haltErr() != nil }

// ApplyUpdate 在确定停服名单之前阻止新启动。更新失败（包括停服超时）后恢复，
// 成功时保持到退出；若同时开始真正的退出，绝不撤销退出标记。
func (m *Manager) ApplyUpdate(stopRunning bool, wait time.Duration, preflight, apply func() error) error {
	if m.closing.Load() {
		return errExiting
	}
	if !m.updating.CompareAndSwap(false, true) {
		return errUpdating
	}
	success := false
	defer func() {
		if !success {
			m.updating.Store(false)
		}
	}()
	for _, i := range m.List() {
		if i.Status() == "stopped" {
			continue
		}
		if !stopRunning {
			return fmt.Errorf("服务器「%s」仍在运行，请先停止所有服务器再更新", i.Name)
		}
		// 预检失败时服务器仍在运行。实际安装前更新器还会检查一次。
		if err := preflight(); err != nil {
			return err
		}
		m.ShutdownAll(wait)
		for _, running := range m.List() {
			if running.Status() != "stopped" {
				return fmt.Errorf("服务器「%s」未能及时停止，已取消更新", running.Name)
			}
		}
		break
	}
	if m.closing.Load() {
		return errExiting
	}
	if err := apply(); err != nil {
		return err
	}
	success = true
	return nil
}

// ShutdownForExit 退出程序用：先不让任何服务器再启动，再停掉在运行的，最多等 wait。停哪几台在 ShutdownAll 一开始就定下来了，
// 之后才起来的没人去停，程序一退出就被强行结束。启动请求已经收下、还在检查 Java 的，正在重启的，崩溃以后等着自动重启的，
// 都会碰上；Windows 关机在停服途中被用户取消时，窗口还开着，也点得到「启动」。
// 启动那边拿着 procMu 检查退出和更新标记，过了关的会一直占着锁到进程登记完，所以随后定名单时一定看得到它，两边不会错开。
func (m *Manager) ShutdownForExit(wait time.Duration) {
	m.closing.Store(true)
	m.ShutdownAll(wait)
}

// ShutdownAll 优雅停止所有运行中的服务器。是否退出或更新由调用方分别维护。
func (m *Manager) ShutdownAll(wait time.Duration) {
	var running []string
	for _, i := range m.List() {
		i.stopLanBroadcast()
		if i.Status() != "stopped" {
			running = append(running, i.Name)
		}
	}
	for _, n := range running {
		_ = m.Stop(n)
	}
	if len(running) == 0 {
		return
	}
	deadline := time.After(wait)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			return
		case <-tick.C:
			all := true
			for _, n := range running {
				if i, err := m.Get(n); err == nil && i.Status() != "stopped" {
					all = false
				}
			}
			if all {
				return
			}
		}
	}
}

var openFolder = procutil.OpenFolder

// OpenDir 在资源管理器中打开实例目录，或其白名单子目录（sub，做穿越防护）。
func (m *Manager) OpenDir(name, sub string) error {
	if strings.HasPrefix(name, brokenIDPrefix) {
		if strings.TrimSpace(sub) != "" {
			return msg.Errorf("card.folder.config", nil, "配置读不出来的服务器只能打开服务器文件夹本身")
		}
		dir, ok := m.brokenDirByID(name)
		if !ok {
			return msg.Errorf("card.folder.missing", nil, "找不到这个服务器文件夹")
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return msg.Errorf("card.folder.deleted", nil, "这个文件夹已经不在了")
		}
		return openFolder(dir)
	}
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	target := i.Dir
	if sub = strings.TrimSpace(sub); sub != "" {
		clean := filepath.Clean(sub)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return msg.Errorf("card.folder.outside", nil, "只能打开服务器文件夹里面的文件夹")
		}
		target = filepath.Join(i.Dir, clean)
	}
	if st, err := os.Stat(target); err != nil || !st.IsDir() {
		return msg.Errorf("card.folder.unavailable", nil, "这个文件夹还不存在（服务器可能还没生成它）")
	}
	return openFolder(target)
}

const maxPipeLineBytes = 4 << 20

// readPipeLines 使用 bufio.Reader 持续读取子进程输出，替代 bufio.Scanner 避免超长行（>1 MiB）直接中断整个管道读取（B4-04）。
// 若极端情况下出现超过 4 MiB 仍无换行的连续输出，分段回调而不断流。
func readPipeLines(r io.Reader, fn func([]byte)) {
	br := bufio.NewReaderSize(r, 64*1024)
	var acc []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > 0 {
			if len(acc) == 0 && err != bufio.ErrBufferFull {
				line := frag
				if len(line) > 0 && line[len(line)-1] == '\n' {
					line = line[:len(line)-1]
				}
				fn(line)
			} else {
				acc = append(acc, frag...)
				if err != bufio.ErrBufferFull || len(acc) >= maxPipeLineBytes {
					line := acc
					if len(line) > 0 && line[len(line)-1] == '\n' {
						line = line[:len(line)-1]
					}
					fn(line)
					acc = acc[:0]
				}
			}
		}
		if err != nil && err != bufio.ErrBufferFull {
			if len(acc) > 0 {
				fn(acc)
			}
			return
		}
	}
}

// noteStartFailure 记下「上次没能启动」（没经过 startFailed 的：正在换地图这类，随 MineDeck 启动时进程在启动完成前退出）。
// 已经记着原因（startFailed 刚记的）、或者服务器已经不是停着的（有人又开起来了），都不动。
func (i *Instance) noteStartFailure(reason string) {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	if i.startErr != "" || (i.state != "" && i.state != "stopped") {
		return
	}
	i.startErr, i.startBusy, i.startMsg = reason, nil, nil
	saveStartFail(i.Dir, reason, nil)
	i.Console.AppendMessage(msg.Sprintf("start.error", msg.Args{"reason": reason}, "[MineDeck] 无法启动：%s", reason))
}
