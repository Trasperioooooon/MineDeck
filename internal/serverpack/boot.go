package serverpack

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"minedeck/internal/diag"
	"minedeck/internal/inst"
	"minedeck/internal/modinfo"
	"minedeck/internal/procutil"
)

// 开服验证的后半段：核心已经装进临时文件夹、产物也放进去了，起一次服，看到「启动完成」那一行就算通过，
// 随后发 stop、限时等它退，不退就结束进程。前半段（装核心、放文件、改 server.properties）在 internal/toolbox 里。

// BootOptions 起一次服要的东西。
type BootOptions struct {
	Java     string
	Args     []string
	Dir      string
	Timeout  time.Duration          // 从启动到「启动完成」最多等多久；0 用 10 分钟
	StopWait time.Duration          // 发 stop 以后最多等多久；0 用 60 秒
	FailWait time.Duration          // 服务端自己说启动失败以后，等进程自己退多久；0 用 15 秒
	OnLine   func(line string)      // 每一行输出（可以为 nil）
	Ready    func(line string) bool // 认「启动完成」；nil 用 inst.ServerReady
	Failed   func(line string) bool // 认「启动失败」；nil 用 StartFailed
	MaxLines int                    // 留最后多少行；0 用 4000
}

// BootResult 起服的经过。
type BootResult struct {
	Ready     bool          `json:"ready"`     // 看到了「启动完成」
	TimedOut  bool          `json:"timedOut"`  // 等到超时也没起来
	Cancelled bool          `json:"cancelled"` // 用户取消
	Killed    bool          `json:"killed"`    // 停服时、或者说了启动失败以后等不到它自己退，结束了进程
	Failed    bool          `json:"failed"`    // 服务端自己说启动失败了（StartFailed）
	ExitErr   string        `json:"exitErr,omitempty"`
	Took      time.Duration `json:"took"`      // 从启动到「启动完成」（没起来时是到结束）
	Lines     []string      `json:"-"`         // 最后几行输出
	LineCount int           `json:"lineCount"` // 一共多少行
}

// StartFailed 服务端自己说启动失败了：原版、Forge、NeoForge 的 net.minecraft.server.Main 起不来时都打这一句
// （前面通常是崩溃报告）。有的整合包打完以后 JVM 不退（模组留着非守护线程），光等进程退出就会一直等到超时：
// 2026-12-05 真机开服验证香草纪元（422 个文件）时，17:26 就打了这一句，进程一直挂着，等满了 20 分钟。
func StartFailed(line string) bool {
	return strings.Contains(line, "Failed to start the minecraft server")
}

// startProcess 起进程（测试里可以换掉）。
var startProcess = func(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	procutil.AssignToJob(cmd.Process) // MineDeck 退出时连它一起结束
	return nil
}

// Boot 起一次服。ctx 取消时立刻结束进程（Cancelled）。只在进程退出以后才返回，返回时临时文件夹可以删了。
func Boot(ctx context.Context, opt BootOptions) (BootResult, error) {
	if opt.Timeout <= 0 {
		opt.Timeout = 10 * time.Minute
	}
	if opt.StopWait <= 0 {
		opt.StopWait = 60 * time.Second
	}
	if opt.FailWait <= 0 {
		opt.FailWait = 15 * time.Second
	}
	failed := opt.Failed
	if failed == nil {
		failed = StartFailed
	}
	if opt.MaxLines <= 0 {
		opt.MaxLines = 4000
	}
	ready := opt.Ready
	if ready == nil {
		ready = inst.ServerReady
	}
	cmd := exec.Command(opt.Java, opt.Args...)
	cmd.Dir = opt.Dir
	cmd.Env = procutil.CleanEnv()
	procutil.HideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return BootResult{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return BootResult{}, err
	}
	cmd.Stderr = cmd.Stdout
	start := time.Now()
	if err := startProcess(cmd); err != nil {
		return BootResult{}, fmt.Errorf("启动 Java 失败：%w", err)
	}
	var res BootResult
	var mu sync.Mutex
	readyCh := make(chan struct{})
	var readyOnce sync.Once
	failCh := make(chan struct{})
	var failOnce sync.Once
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			line := strings.TrimRight(decodeLine(sc.Bytes()), "\r")
			mu.Lock()
			res.LineCount++
			res.Lines = append(res.Lines, line)
			if len(res.Lines) > opt.MaxLines {
				res.Lines = res.Lines[len(res.Lines)-opt.MaxLines:]
			}
			mu.Unlock()
			if opt.OnLine != nil {
				opt.OnLine(line)
			}
			if ready(line) {
				readyOnce.Do(func() { close(readyCh) })
			} else if failed(line) {
				failOnce.Do(func() { close(failCh) })
			}
		}
		_, _ = io.Copy(io.Discard, out)
	}()
	exited := make(chan error, 1)
	go func() {
		<-readDone
		exited <- cmd.Wait()
	}()
	kill := func() { _ = cmd.Process.Kill() }
	finish := func(werr error) (BootResult, error) {
		mu.Lock()
		defer mu.Unlock()
		if werr != nil {
			res.ExitErr = werr.Error()
		}
		if !res.Ready {
			res.Took = time.Since(start)
		}
		return res, nil
	}
	timer := time.NewTimer(opt.Timeout)
	defer timer.Stop()
	select {
	case <-readyCh:
		mu.Lock()
		res.Ready, res.Took = true, time.Since(start)
		mu.Unlock()
	case werr := <-exited:
		return finish(werr)
	case <-failCh:
		// 它自己说起不来了：给一点时间写完崩溃报告、自己退，不退就结束进程，不再等到超时
		res.Failed = true
		failTimer := time.NewTimer(opt.FailWait)
		defer failTimer.Stop()
		select {
		case werr := <-exited:
			return finish(werr)
		case <-failTimer.C:
			res.Killed = true
		case <-ctx.Done():
			res.Cancelled = true
		}
		kill()
		return finish(<-exited)
	case <-timer.C:
		res.TimedOut = true
		kill()
		return finish(<-exited)
	case <-ctx.Done():
		res.Cancelled = true
		kill()
		return finish(<-exited)
	}
	// 起来了：发 stop，等它自己退
	_, _ = io.WriteString(stdin, "stop\n")
	stopTimer := time.NewTimer(opt.StopWait)
	defer stopTimer.Stop()
	select {
	case werr := <-exited:
		_ = werr // 起来以后自己退的，退出码不影响结论
		return finish(nil)
	case <-stopTimer.C:
		res.Killed = true
	case <-ctx.Done():
		res.Cancelled = true
	}
	kill()
	return finish(<-exited)
}

// decodeLine 服务端的输出按 UTF-8 读（启动参数里要求了），不是合法 UTF-8 的按 GBK 再试（老 Forge）。
func decodeLine(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	if d, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
		return string(d)
	}
	return string(b)
}

// ---------- 判断结果 ----------

// Verdict 验证的结论。
type Verdict struct {
	Passed   bool           `json:"passed"`
	Title    string         `json:"title"`              // 一句话结论
	Reason   string         `json:"reason,omitempty"`   // 没通过的原因
	Findings []diag.Finding `json:"findings,omitempty"` // 本地规则认出来的问题（同控制台的排错）
	Benign   []string       `json:"benign,omitempty"`   // 不影响启动的提示（mixin 跳过了目标类引起的 invalid dist）
	Crash    string         `json:"crash,omitempty"`    // 崩溃报告的摘要
}

// JudgeInput 判断要看的东西。
type JudgeInput struct {
	Result  BootResult
	Core    string
	MC      string
	ModsDir string // 验证文件夹里的 mods（按类名找 jar）
	Crash   string // 崩溃报告全文（有的话）
	Timeout time.Duration
}

// Judge 起服的经过 → 结论。起来了就算通过，本地规则认出来的问题作为提醒；没起来时用本地规则说原因。
func Judge(in JudgeInput) Verdict {
	r := in.Result
	var mods []modinfo.Mod
	if in.ModsDir != "" {
		mods, _ = modinfo.ReadDir(in.ModsDir)
	}
	rep := diag.Analyze(diag.Input{
		Lines: r.Lines, Core: in.Core, MC: in.MC, Mods: mods,
		FindClass: func(class string) string {
			if in.ModsDir == "" {
				return ""
			}
			return modinfo.FindClass(in.ModsDir, class)
		},
	})
	// mixin 跳过了目标类引起的 invalid dist，diag 的客户端模组规则本身就不报（作者 12-05 定的，并进了 diag，和控制台的排错一致），
	// 这里只把那几行单独列成「不影响启动的提示」
	var findings []diag.Finding
	for _, f := range rep.Findings {
		if f.Rule == "crash" && r.Ready {
			continue // 验证完是我们发的 stop，不算异常退出
		}
		findings = append(findings, f)
	}
	v := Verdict{Findings: findings, Benign: diag.BenignDistLines(r.Lines)}
	if in.Crash != "" {
		v.Crash = diag.CrashSummary(in.Crash)
	}
	secs := int(r.Took.Round(time.Second) / time.Second)
	switch {
	case r.Ready:
		v.Passed = true
		v.Title = fmt.Sprintf("启动成功，用时 %d 秒", secs)
	case r.Cancelled:
		v.Title, v.Reason = "验证已取消", "验证中途取消，没有结论"
	case r.TimedOut:
		mins := int(in.Timeout / time.Minute)
		v.Title = "等到超时也没有启动完成"
		v.Reason = fmt.Sprintf("%d 分钟内没有看到「启动完成」。模组很多的包第一次启动会很慢，可以把等待时间调长再验证一次；一直卡在同一处的话看下面的日志", mins)
	default:
		v.Title = "服务端没有起来"
		switch {
		case r.Failed && r.Killed:
			v.Reason = "服务端报告启动失败，进程没有自己退出，已结束进程"
		case r.Failed:
			v.Reason = "服务端报告启动失败"
		default:
			v.Reason = "服务端进程在启动完成之前退出了"
			if r.ExitErr != "" {
				v.Reason += "（" + r.ExitErr + "）"
			}
		}
	}
	if !v.Passed && !r.Cancelled && len(findings) > 0 { // 取消了的照旧说没有结论，不拿取消前日志里认出的问题当原因
		v.Reason = findings[0].Title + "：" + firstNonEmpty(findings[0].Summary, v.Reason)
	}
	return v
}

// LatestCrash 验证文件夹 crash-reports 里最新的一份崩溃报告（最多读 1 MB）。没有就是空串。
func LatestCrash(dir string) string {
	ents, err := os.ReadDir(filepath.Join(dir, "crash-reports"))
	if err != nil {
		return ""
	}
	type f struct {
		name string
		at   time.Time
	}
	var fs []f
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".txt") {
			continue
		}
		if st, err := e.Info(); err == nil {
			fs = append(fs, f{e.Name(), st.ModTime()})
		}
	}
	if len(fs) == 0 {
		return ""
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].at.After(fs[j].at) })
	b, err := readSmall(filepath.Join(dir, "crash-reports", fs[0].name), 1<<20)
	if err != nil {
		return ""
	}
	return string(b)
}

// ErrNoEULA 没有同意 Minecraft EULA。
var ErrNoEULA = errors.New("开服验证前需要同意 Minecraft EULA")
