package tunnel

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
	"minedeck/internal/events"
	"minedeck/internal/procutil"
	"minedeck/internal/secret"
)

// Start 启动隧道的 frpc 进程。
func (m *Manager) Start(id string) error { return m.start(id, "启动失败：", nil, nil) }

// start 启动隧道；frpc 起来之前就失败的（凭据解不开、没有 frpc、启动不了），原因前面加上 why 记进 lastErr，
// 卡片上直接显示（手动启动和跟随启动的说法不同）。frpc 起来了就清掉上一次的失败原因。
func (m *Manager) start(id, why string, event *followEvent, trial *Switch) error {
	m.mu.Lock()
	if err := m.retryLoad(); err != nil { // 没读成时说清原因，不报「隧道不存在」；读成了就照常启动
		m.mu.Unlock()
		return err
	}
	if m.trials[id] != trial {
		m.mu.Unlock()
		return errSwitchBusy
	}
	t := m.get(id)
	if t != nil && t.SwitchFrom != "" && trial == nil {
		m.mu.Unlock()
		if event != nil {
			return errSkipStart
		}
		return ErrSwitchPending
	}
	busy := m.running[id] != nil || m.starting[id] != nil
	if event != nil && (busy || m.followEvents[event.instance] != event || t == nil || !t.AutoStart || t.Bound != event.instance) {
		m.mu.Unlock()
		return errSkipStart
	}
	if t == nil {
		m.mu.Unlock()
		return fmt.Errorf("隧道不存在")
	}
	if busy {
		m.mu.Unlock()
		return fmt.Errorf("隧道已在运行")
	}
	pending := &startState{}
	if trial != nil {
		pending.stop = trial.stop
	}
	m.starting[id] = pending // 占位：慢速启动（EnsureFrpc 首次可能联网下载 frpc）期间挡住并发/重复 Start，避免双启 frpc 争同一公网端口
	snap := *t               // 启动参数用锁内拍下的副本，凭据在副本上解开，不写回
	orig := snap             // 凭据解开之前的那份：登记进 running 之前拿它核对配置没变（见下面登记那一步）
	guard := m.guardPort
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.starting[id] == pending {
			delete(m.starting, id)
		}
		m.mu.Unlock()
	}()

	con := m.Console(id)
	fail := func(err error) error {
		con.Append("[MineDeck] ❌ " + err.Error())
		m.setLastErr(id, why+err.Error())
		return err
	}
	// failFrpc 准备或启动 frpc 失败。认得出是被杀毒软件拦下或删掉的，换成中文说明（卡片上、日志里都是这句），
	// 系统给的原文跟在日志里。dir 是 frpc 所在的文件夹。
	failFrpc := func(err error, dir string) error {
		hint, ok := frpcBlockedHint(err, dir)
		if !ok {
			return fail(err)
		}
		e := fail(errors.New(hint))
		con.Append("[MineDeck] 系统报错原文：" + err.Error())
		return e
	}
	// 以前存下的、或者网页端口这次换了（默认端口被占用时随机挑一个）：启动时再查一遍，跟随实例启动也走这里
	if err := checkGuardPort(&snap, guard); err != nil {
		return fail(err)
	}
	// 先解凭据再准备 frpc：解不开就不必下载 frpc
	var cred string
	var err error
	global := snap.UsesGlobalFrps()
	if global {
		snap.ServerAddr, snap.ServerPort, cred, err = app.ReadFrpsSettings()
		snap.ServerAddr = normServerAddr(snap.ServerAddr)
		if snap.ServerAddr == "" || snap.ServerPort < 1 || snap.ServerPort > 65535 {
			return fail(fmt.Errorf("还未配置自建 frps 服务器，请先到「全局设置 → 内网穿透」填写服务器地址与端口"))
		}
		if err := checkServerAddr(snap.ServerAddr); err != nil {
			return fail(err)
		}
	} else {
		cred, err = secret.Unseal(snap.Credential)
	}
	if errors.Is(err, secret.ErrKeyUnusable) {
		if runtime.GOOS == "darwin" {
			return fail(fmt.Errorf("%w恢复后可直接重新启动隧道。", err))
		}
		return fail(fmt.Errorf("%w。请检查数据目录下的 secret.key，将权限改回 0600，属主改回运行 MineDeck 的用户。修复后可直接重新启动隧道", err))
	}
	if (runtime.GOOS == "linux" || runtime.GOOS == "darwin") && !global {
		// 读入时主密钥文件不可用的，可能到这里才知道凭据是否真的解不开。
		m.mu.Lock()
		if err != nil {
			m.broken[id] = true
		} else {
			delete(m.broken, id)
		}
		m.mu.Unlock()
	}
	if err != nil {
		if global {
			return fail(fmt.Errorf("自建 frps 的连接密钥读不出来（%s），请到「全局设置 → 内网穿透」重新填写", secret.UnreadableReason()))
		}
		return fail(fmt.Errorf("这条隧道的凭据读不出来（%s）。请重新填写。也可以删掉这条隧道再加一次。", secret.UnreadableReason()))
	}
	snap.Credential = cred
	p := providerOf(snap.Provider)
	if p == nil {
		return fail(fmt.Errorf("未知服务商: %s", snap.Provider))
	}
	exe, err := p.EnsureFrpc(con)
	if err != nil {
		return failFrpc(err, frpcDir(snap.Provider))
	}
	// 下载期间已经停服的，连进程都不创建。创建进程期间再停服的，在登记前收回。
	m.mu.Lock()
	stop := m.cancelStartLocked(pending, t)
	// 准备期间可能已由另一条隧道接管。跟随启动在创建进程前再检查一次绑定。
	detached := event != nil && (!t.AutoStart || t.Bound != event.instance)
	m.mu.Unlock()
	if detached {
		return errSkipStart
	}
	if stop != nil {
		m.noteFollowStop(id, stop.instance)
		return errStartStopped
	}
	args, env, err := p.Launch(&snap)
	if err != nil {
		return fail(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	// frpc 会读取 HTTP_PROXY 等环境变量并把与 frps 的连接送进 HTTP 代理
	//（且不遵守 NO_PROXY），穿透流量必须直连，故剥离代理变量。
	// env 是服务商要额外传给 frpc 的变量（自定义 frps 的 token 走这里，不落盘）。
	cmd.Env = append(dropProxyEnv(procutil.CleanEnv()), env...)
	procutil.HideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	cmd.Stderr = cmd.Stdout
	con.Append(fmt.Sprintf("[MineDeck] 启动 frpc（%s）...", snap.Provider))
	if err := startFrpc(cmd); err != nil {
		err = goneIfMissing(err) // EnsureFrpc 刚找到它，启动时却说文件不存在：转眼被删了
		return failFrpc(errhint.Wrap(fmt.Errorf("frpc 启动失败: %w", err), "可能被安全软件拦截，请点「详情」或查看日志确认"), filepath.Dir(exe))
	}
	procutil.AssignToJob(cmd.Process)
	untrack := procutil.TrackChild(cmd)
	rs := &runState{cmd: cmd, stdin: bufio.NewWriter(stdin), serverAddr: snap.ServerAddr}
	m.mu.Lock()
	// 准备期间改、删都被拦着（见 errStarting），这里再核对一遍：隧道还在、还是启动时拍下的那份配置，才登记成运行中。
	// 对不上就把刚起来的 frpc 结束掉——它照着旧配置在跑，登记上的话卡片、跟随关系说的都是新的那份
	stop = m.cancelStartLocked(pending, t)
	if cur := m.get(id); stop != nil || cur != t || !sameConfig(*cur, orig) {
		m.mu.Unlock()
		_ = procutil.KillProcess(cmd.Process)
		_ = cmd.Wait()
		untrack()
		if stop != nil {
			m.noteFollowStop(id, stop.instance)
			return errStartStopped
		}
		return fail(fmt.Errorf("启动的这段时间里这条隧道被改过或删掉了，这次没有启动，请再启动一次"))
	}
	m.running[id] = rs
	delete(m.starting, id)
	if trial != nil {
		trial.run = rs
	}
	m.mu.Unlock()
	m.setLastErr(id, "") // 运行起来了：上一次的失败原因不再显示（frpc 再报错时 handleLine 会重新记）

	mask := credMasker(cred)
	go func() {
		m.pumpOutput(t, rs, con, stdout, mask)
		_ = cmd.Wait()
		untrack()
		exitMsg := "frpc 意外退出"
		if ps := cmd.ProcessState; ps != nil {
			exitMsg += fmt.Sprintf("（退出码 %d）", ps.ExitCode())
		}
		gone := frpcGoneHint(exe) // 跑着被杀毒软件掐掉、隔离了，exe 也跟着没了：卡片上说这个，不让人去查凭据
		m.mu.Lock()
		userStopped := rs.stopped
		name := t.Name              // 在锁内取名，避免 delete 后与并发 Update 的 *old=t 竞争读 t.Name
		mine := m.running[id] == rs // 身份判定：只清自己这次运行的登记，避免旧 goroutine 误删并发新运行（对齐 inst.Stop 的 i.proc==p）
		var exitLine string         // 控制台里那一句：和卡片上的失败原因在同一段锁里定下来
		if mine {
			delete(m.running, id)
			// 「意外退出」和撤登记在同一段锁里记：放到锁外，撤登记之后、记错之前新的一次运行可能已经起来，旧的错会记到它头上（Codex 复审发现）
			if !userStopped {
				exitLine = m.noteExitLocked(id, rs, gone, exitMsg)
			} else if rs.online {
				// 连着的时候停的（人停、跟着服务器停）：记着的是连上以后某一刻的错，多半是有人连进来时本机的游戏没开，不是隧道坏了。
				// 停下以后还留着，界面会当成连接失败，连上次的公网地址也不给。没连上就停的不清：那是没连上的原因，绑着服务器的隧道只有卡片上看得到它
				delete(m.lastErr, id)
			}
		}
		m.mu.Unlock()
		if userStopped {
			con.Append("[MineDeck] 隧道已停止")
		} else if mine {
			con.Append("[MineDeck] " + exitLine)
			events.Publish("tunnel.down", map[string]any{"tunnel": name})
		}
	}()
	return nil
}

// noteExitLocked frpc 意外退出（不是人停的）：记下卡片上的失败原因，返回控制台里那一句（不带「[MineDeck] 」）。调用方拿着 m.mu。
//   - exe 也没了的，说被杀毒软件删了：这比 frpc 之前自己报的错要紧（不处理它，再启动也起不来；Codex 复审发现）；
//   - frpc 运行时自己报过具体的错（handleLine 记下的带「失败」「error」的那一行），留着它：比下面猜的说法更具体。
//     例外是这次连上过、最后明说拿不到配置才退出的 OpenFrp：记着的是连上以后某一刻的错（比如本机的游戏当时没开），不是退出的原因；
//   - OpenFrp 拿不到配置退出的，用 openfrpExitReason 的说明；
//   - 别的记「意外退出」，卡片上看得到。
func (m *Manager) noteExitLocked(id string, rs *runState, gone, exitMsg string) string {
	const generic = "frpc 意外退出（检查凭据/隧道 ID 是否正确，或查看上方日志）"
	stale := rs.openfrpNoConfig && rs.online
	switch {
	case gone != "":
		m.lastErr[id] = clipLastErr(gone)
		return exitMsg + "。" + gone
	case m.lastErr[id] != "" && !stale:
		return generic
	}
	if note := openfrpExitReason(rs); note != "" {
		m.lastErr[id] = clipLastErr(note)
		return "frpc 意外退出：" + note
	}
	m.lastErr[id] = exitMsg + "，检查凭据和隧道 ID，或者点「日志」看 frpc 的输出"
	return generic
}

// openfrpExitReason OpenFrp 的 frpc 因为拿不到远程配置退出时，给卡片和日志的说明（rs.online 要在 m.mu 下读，调用方拿着锁）。
// 版本警告和「没有配置」一起出现、这次又一直没连上过时，多半是客户端版本旧了被拒。只是多半：「版本不受支持」这句只说明不是 latest_full，
// 证明不了被拒（2026-12-05 复审：接口上的 latest_msg 是一句固定的话，没有最低版本之类的字段），所以话不说死，
// 换成新版以后还这样，再去查用户密钥和隧道 ID。MineDeck 每次启动前都会核对版本、去换（见 frpcversion.go），这里不叫人手动放。
// 这次连上过的（旧版本也能连上，后来才拿不到配置）、只有「没有配置」没有版本警告的，更像是用户密钥或隧道 ID 不对了。
// 别的退出返回空串，调用方用原来的说法。
func openfrpExitReason(rs *runState) string {
	if rs == nil || !rs.openfrpNoConfig {
		return ""
	}
	if rs.openfrpOutdated && !rs.online {
		return "OpenFrp 没有下发隧道配置，日志里提示客户端版本不受支持：多半是客户端版本旧了被拒。MineDeck 每次启动前会核对版本、换成 OpenFrp 当前的版本，没换成的原因在日志里；换成新版以后还这样，再核对用户密钥和隧道 ID"
	}
	return "OpenFrp 没有返回可用的隧道配置。请核对用户密钥和隧道 ID 是否还在，或点「日志」看 frpc 的输出"
}

// stopWait Stop 结束 frpc 以后最多等「运行中」的登记撤掉多久（测试里改短）。
var stopWait = 3 * time.Second

// Stop 停止隧道，等「运行中」的登记撤掉再返回（frpc 退出以后由等它的那个协程撤，平时几毫秒；最多等 stopWait）。
// 界面上都是「停了紧接着改、紧接着解绑」，登记还在的话下一步会被「请先停止隧道再修改」拒掉：以前 Stop 结束进程就返回，
// 机器忙的时候两步之间赶不上（2026-12-13 在真窗口里改自建 frps 的公网端口时碰到，游戏隧道停了却没改成、也没再起来）。
func (m *Manager) Stop(id string) error {
	return m.stopRun(id, nil, nil)
}

// 跟随停止只处理当时要停的那次运行；在等待前一条退出时，后一条可能已重启或被改绑。
func (m *Manager) stopRun(id string, expected *runState, event *followEvent) error {
	m.mu.Lock()
	rs := m.running[id]
	if expected != nil {
		t := m.get(id)
		if rs != expected || rs.stopped || t == nil || !m.followsStopLocked(t) || t.Bound != event.instance || m.followEvents[event.instance] != event {
			m.mu.Unlock()
			return fmt.Errorf("隧道运行状态或绑定已改变")
		}
	}
	if rs == nil {
		m.mu.Unlock()
		return fmt.Errorf("隧道未在运行")
	}
	rs.stopped = true
	m.mu.Unlock()
	m.terminateRun(id, rs)
	return nil
}

func (m *Manager) terminateRun(id string, rs *runState) {
	_ = procutil.KillProcess(rs.cmd.Process) // frpc 无状态，直接结束
	for end := time.Now().Add(stopWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		gone := m.running[id] != rs
		m.mu.Unlock()
		if gone {
			break
		}
	}
}

// pumpOutput 输出先脱敏再进控制台；原文仅用于状态识别，handleLineMasked 保证保存的文字也脱敏。
// 读到头（frpc 退出）才返回。
func (m *Manager) pumpOutput(t *Tunnel, rs *runState, con *procutil.Console, out io.Reader, mask func(string) string) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		con.Append(mask(line))
		m.handleLineMasked(t, rs, line, mask)
	}
}

// 短凭据可能碰巧出现在地址、时间里；命中的整行省略，避免替换位置反过来提示凭据。
const minMaskLen = 6

// credMasker 返回一个函数，把这次启动用的凭据从一行输出里遮掉。
//
// frpc 的输出原样进控制台缓冲，带「error」「失败」字样的行还会记成隧道卡片上的报错，局域网登录的设备两处都看得到；
// 而 OpenFrp、樱花的凭据是放在命令行参数里交给 frpc 的。frpc 会不会在报错里把它回显出来没有验证过，
// 所以不赌它不会：每一行进缓冲之前先遮掉，后面的控制台、卡片上的报错、事件都跟着干净（2026-11-14 Codex 复审第 6 条）。
// 除了原样的凭据，也遮它写进 frpc 配置时转义过的样子和放进网址时编码过的样子。
func credMasker(cred string) func(string) string {
	cred = strings.TrimSpace(cred)
	if cred == "" {
		return func(s string) string { return s }
	}
	forms := []string{cred}
	for _, f := range []string{tomlEscape(cred), url.QueryEscape(cred), url.PathEscape(cred)} {
		if !slices.Contains(forms, f) {
			forms = append(forms, f)
		}
	}
	// 长的先换：免得短的先换掉一截，长的就认不出来了
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	return func(s string) string {
		if len(cred) < minMaskLen {
			hit := false
			for _, f := range forms {
				hit = hit || strings.Contains(s, f)
			}
			if !hit {
				return s
			}
			// 两种文字互作退路，提示本身也不能包含凭据；保留错误标志供卡片判断。
			low := strings.ToLower(s)
			failed := strings.Contains(low, "error") || strings.Contains(low, "fail") || strings.Contains(low, "shutdown") || strings.Contains(low, "rejected") || strings.Contains(low, "invalid") || strings.Contains(s, "错误") || strings.Contains(s, "失败")
			choices := []string{"日志含凭据，已隐藏", "credential output hidden", "***", ""}
			if failed {
				choices = []string{"失败：日志含凭据，已隐藏", "error: credential output hidden", "***", ""}
			}
			for _, msg := range choices {
				clean := true
				for _, f := range forms {
					if strings.Contains(msg, f) {
						clean = false
						break
					}
				}
				if clean {
					return msg
				}
			}
		}
		for _, f := range forms {
			s = strings.ReplaceAll(s, f, "***")
		}
		return s
	}
}

// startFrpc 启动 frpc 进程。测试里换掉它，模拟被杀毒软件拦下。
var startFrpc = func(cmd *exec.Cmd) error { return cmd.Start() }

func dropProxyEnv(env []string) []string {
	drop := map[string]bool{
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true,
	}
	out := env[:0]
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return out
}

// StopAll 程序退出前停止全部 frpc。
func (m *Manager) StopAll() {
	m.mu.Lock()
	var ids []string
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.Stop(id)
	}
}
