package java

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/msg"
	"minedeck/internal/procutil"
)

// CheckResult 单套 Java 的检查结果（仅保存在内存中，未检查时不返回）。
type CheckResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

// CheckResponse POST /api/javas/check 的回包。
// TimedOut、Inconclusive 仅内部开服前检查使用（不序列化进 JSON）：为真表示没查出结论，不算 Java 坏。
type CheckResponse struct {
	ReasonMsg    *msg.Message `json:"reasonMsg,omitempty"`
	OK           bool         `json:"ok"`
	Major        int          `json:"major,omitempty"`
	Reason       string       `json:"reason,omitempty"`
	TimedOut     bool         `json:"-"`
	Inconclusive bool         `json:"-"`
}

// ReasonArg 供启动消息嵌套预检结果，兼容只有 Reason 的调用方。
func (r CheckResponse) ReasonArg() any {
	if r.ReasonMsg != nil {
		return r.ReasonMsg
	}
	return r.Reason
}

// ErrUnknownJavaPath 要检查的路径不在 MineDeck 已知的便携或本机 Java 列表里。
var ErrUnknownJavaPath = errors.New("只能检查列表中已有的 Java")

var (
	checkMu    sync.RWMutex
	checkCache = map[string]CheckResult{}
)

func checkKey(path string) string {
	clean := filepath.Clean(path)
	if runtime.GOOS == "linux" {
		return clean
	}
	return strings.ToLower(clean)
}

func cachedCheck(path string) *CheckResult {
	checkMu.RLock()
	r, ok := checkCache[checkKey(path)]
	checkMu.RUnlock()
	if !ok {
		return nil
	}
	cp := r
	return &cp
}

func storeCheck(path string, r CheckResult) {
	checkMu.Lock()
	checkCache[checkKey(path)] = r
	checkMu.Unlock()
}

func clearCheck(path string) {
	checkMu.Lock()
	delete(checkCache, checkKey(path))
	checkMu.Unlock()
}

// runJavaVersion 执行 java -version（测试可替换为假实现）。
var runJavaVersion = defaultRunJavaVersion

func defaultRunJavaVersion(ctx context.Context, exePath string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, exePath, "-version")
	cmd.Env = procutil.CleanEnv()
	procutil.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil && errors.Is(cctx.Err(), context.DeadlineExceeded) {
		return out, fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
	}
	return out, err
}

var (
	missingJVMRe  = regexp.MustCompile("(?i)missing\\s+`[^']+'\\s+JVM\\s+at\\s+`([^']+)'")
	missingFileRe = regexp.MustCompile(`(?i)(bin[\\/]server[\\/]jvm\.dll|bin[\\/]java\.dll|lib[\\/](?:server[\\/])?libjvm\.so|lib[\\/]libjava\.so|lib[\\/]jspawnhelper|lib[\\/]jvm\.cfg|lib[\\/]modules|jvm\.dll|java\.dll|libjvm\.so|libjava\.so)`)
)

// portableMajorOf 若 p 是 runtimes/java-N 下的可执行文件或目录，返回 N。
func portableMajorOf(p string) int {
	if app.RuntimesDir == "" {
		return 0
	}
	cleanRoot := filepath.Clean(app.RuntimesDir)
	cleanP := filepath.Clean(p)
	rel, err := filepath.Rel(cleanRoot, cleanP)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return 0
	}
	first := strings.Split(filepath.ToSlash(rel), "/")[0]
	rest, ok := strings.CutPrefix(first, "java-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 8 || n > maxPortableMajor {
		return 0
	}
	return n
}

// PortableAt 若 path 就是 MineDeck 某套便携 Java 的可执行文件（不管文件现在在不在），返回它的大版本；别的返回 0。
func PortableAt(path string) int {
	if n := portableMajorOf(path); n > 0 && strings.EqualFold(filepath.Clean(Exe(n)), filepath.Clean(path)) {
		return n
	}
	return 0
}

// MajorAt 这个路径上现在是哪个大版本的 Java：便携的看文件夹名，本机的看最近一次扫描的结果；不认识的返回 0。
// 只查现成的记录，不运行 java，也不管文件还在不在。用户可能在同一个路径上升级过 Java，服务器里记的大版本不一定还对。
func MajorAt(path string) int {
	if n := PortableAt(path); n > 0 {
		return n
	}
	for _, j := range Cached() {
		if strings.EqualFold(filepath.Clean(j.Path), filepath.Clean(path)) {
			return j.Major
		}
	}
	return 0
}

// CheckKnown 检查列表中已知的一套 Java（便携或本机扫描/添加的），把结果写进内存缓存。
func CheckKnown(ctx context.Context, rawPath string) (CheckResponse, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return CheckResponse{}, fmt.Errorf("请提供 Java 路径")
	}
	p = filepath.Clean(p)
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		p = homeExe(p)
	}
	if !IsExeName(filepath.Base(p)) {
		return CheckResponse{}, fmt.Errorf("%w（仅支持检查 %s）", ErrUnknownJavaPath, exeName)
	}

	known := false
	expectedMajor := 0
	if pm := portableMajorOf(p); pm > 0 && strings.EqualFold(filepath.Clean(Exe(pm)), p) {
		known = true
		expectedMajor = pm
	}
	if !known {
		for _, j := range Installed() {
			if strings.EqualFold(filepath.Clean(j.Path), p) {
				known = true
				expectedMajor = j.Major
				p = j.Path
				break
			}
		}
	}
	if !known {
		for _, j := range Cached() {
			if strings.EqualFold(filepath.Clean(j.Path), p) {
				known = true
				expectedMajor = j.Major
				p = j.Path
				break
			}
		}
	}
	if !known {
		return CheckResponse{}, ErrUnknownJavaPath
	}

	resp := checkExe(ctx, p, expectedMajor, portableMajorOf(p) > 0)
	storeCheck(p, CheckResult{OK: resp.OK, Reason: resp.Reason})
	return resp, nil
}

// CheckForStart 开服前快速检查该服务器配置的 Java 是否能启动，并刷新内存缓存（B5-35）。
// 不限制路径必须在已知列表里（接管进来的服务器可能指向自定义路径）；若是便携 Java 则严格核对大版本。
func CheckForStart(ctx context.Context, exePath string, expectedMajor int) CheckResponse {
	p := filepath.Clean(strings.TrimSpace(exePath))
	pm := portableMajorOf(p)
	want := expectedMajor
	if pm > 0 {
		want = pm
	}
	resp := checkExe(ctx, p, want, pm > 0)
	if !resp.Inconclusive {
		storeCheck(p, CheckResult{OK: resp.OK, Reason: resp.Reason})
	}
	return resp
}

// checkExe 跑一次 java -version 并核对退出码和大版本（strictMajor 为真时要求报出的大版本等于 expectedMajor）。
func checkExe(ctx context.Context, exePath string, expectedMajor int, strictMajor bool) CheckResponse {
	st, err := os.Stat(exePath)
	if err != nil || st.IsDir() {
		reason := msg.Sprintf("start.java.missing", msg.Args{"file": filepath.Base(exePath)}, "找不到可执行文件 %s（文件可能已被删除或移动）", filepath.Base(exePath))
		return CheckResponse{
			OK:     false,
			Major:  expectedMajor,
			Reason: reason.Text, ReasonMsg: reason,
		}
	}
	out, err := runJavaVersion(ctx, exePath)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			reason := javaCheckErrorMessage(out, err)
			return CheckResponse{
				OK:     false,
				Major:  expectedMajor,
				Reason: reason.Text, ReasonMsg: reason,
				TimedOut:     true,
				Inconclusive: true,
			}
		}
		text := strings.TrimSpace(string(out))
		knownBad := missingJVMRe.MatchString(text) || missingFileRe.MatchString(text) || text != ""
		reason := javaCheckErrorMessage(out, err)
		return CheckResponse{
			OK:     false,
			Major:  expectedMajor,
			Reason: reason.Text, ReasonMsg: reason,
			Inconclusive: !knownBad,
		}
	}
	m := verRe.FindSubmatch(out)
	if m == nil {
		reason := msg.New("start.java.exec", nil, "运行 java -version 未输出可识别的版本号")
		return CheckResponse{
			OK:     false,
			Major:  expectedMajor,
			Reason: reason.Text, ReasonMsg: reason,
			Inconclusive: true,
		}
	}
	gotMajor := runtimeMajor(string(m[1]))
	if gotMajor <= 0 {
		reason := msg.Sprintf("start.java.version", msg.Args{"version": string(m[1])}, "无法识别 java -version 输出的版本号：%s", string(m[1]))
		return CheckResponse{
			OK:     false,
			Major:  expectedMajor,
			Reason: reason.Text, ReasonMsg: reason,
			Inconclusive: true,
		}
	}
	if strictMajor && expectedMajor > 0 && gotMajor != expectedMajor {
		reason := msg.Sprintf("start.java.reported", msg.Args{"reportedMajor": msg.ID(gotMajor), "expectedMajor": msg.ID(expectedMajor)}, "报出的版本是 Java %d，与目录预期的 Java %d 不一致", gotMajor, expectedMajor)
		return CheckResponse{
			OK:     false,
			Major:  gotMajor,
			Reason: reason.Text, ReasonMsg: reason,
		}
	}
	return CheckResponse{OK: true, Major: gotMajor}
}

// javaFilesLostWhy Java 的文件缺了时猜的原因：Windows 上常是杀毒软件删的；Linux 上没有这回事，只说误删或磁盘异常。
func javaFilesLostWhy(goos string) string { return lostFilesMessage(goos).Text }
func lostFilesMessage(goos string) *msg.Message {
	if goos == "linux" || goos == "darwin" {
		return msg.New("start.java.lost", nil, "文件可能被误删或磁盘异常")
	}
	return msg.New("start.java.quarantined", nil, "文件可能已被杀毒软件删除或磁盘异常")
}

func formatJavaCheckErr(out []byte, err error) string { return javaCheckErrorMessage(out, err).Text }
func javaCheckErrorMessage(out []byte, err error) *msg.Message {
	if errors.Is(err, context.DeadlineExceeded) {
		return msg.New("start.java.denied", nil, "运行 java -version 超时（超过 5 秒未响应）")
	}
	text := strings.TrimSpace(string(out))
	if m := missingJVMRe.FindStringSubmatch(text); m != nil {
		part := extractMissingRel(m[1])
		cause := lostFilesMessage(javaPlat.OS)
		return msg.Sprintf("start.java.broken", msg.Args{"file": part, "cause": cause}, "运行 java -version 失败：缺少 %s（%s）", part, cause)
	}
	if m := missingFileRe.FindStringSubmatch(text); m != nil {
		cause := lostFilesMessage(javaPlat.OS)
		return msg.Sprintf("start.java.architecture", msg.Args{"file": m[1], "cause": cause}, "运行 java -version 失败：缺少 %s（%s）", m[1], cause)
	}
	if text != "" {
		first := strings.TrimSpace(strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")[0])
		if r := []rune(first); len(r) > 140 {
			first = string(r[:140]) + "…"
		}
		return msg.Sprintf("start.java.system", msg.Args{"first": first}, "运行 java -version 失败：%s", first)
	}
	return msg.Sprintf("start.java.failed", msg.Args{"error": msg.Cause(err)}, "运行 java -version 失败：%v", err)
}

func extractMissingRel(full string) string {
	norm := strings.ReplaceAll(full, `\`, "/")
	lowBytes := []byte(norm)
	for i, b := range lowBytes {
		if b >= 'A' && b <= 'Z' {
			lowBytes[i] = b + ('a' - 'A')
		}
	}
	low := string(lowBytes)
	for _, anchor := range []string{"/bin/", "/lib/"} {
		if idx := strings.LastIndex(low, anchor); idx >= 0 {
			return full[idx+1:]
		}
	}
	return path.Base(norm)
}
