package procutil

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type childIdentity struct {
	PID        int
	Started    int64
	Executable string
	Directory  string
}

// 仅管理由 MineDeck 启动、独占进程组且属于当前用户的进程。
// 读路径前后均核对内核的微秒级启动时间，拒绝进程号复用。
func startStamp(pid, parent int) (int64, bool) {
	if pid <= 1 || pid == os.Getpid() {
		return 0, false
	}
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(info.Proc.P_pid) != pid || int(info.Eproc.Pgid) != pid ||
		int(info.Eproc.Ppid) != parent || int(info.Eproc.Ucred.Uid) != os.Geteuid() {
		return 0, false
	}
	ts := info.Proc.P_starttime
	return ts.Sec*1000000 + int64(ts.Usec), ts.Sec > 0
}

// processPaths 向系统查询进程的程序路径和工作目录。登记和核对都用它，两边的写法才一致：
// Homebrew、SDKMAN 的 Java 经符号链接启动。从访达打开的 MineDeck 没有区域设置，lsof 会转义中文路径。
func processPaths(pid int) (exe, dir string, ok bool) {
	// 开头 4 个字节是参数个数，随后是程序路径。再往后的启动参数可能带令牌，不读取。
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) <= 4 {
		return "", "", false
	}
	path, _, found := bytes.Cut(raw[4:], []byte{0})
	if !found {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn0")
	cmd.Env = []string{"LC_ALL=en_US.UTF-8"}
	out, err := cmd.Output()
	if err != nil {
		return "", "", false
	}
	// 各字段以 NUL 结尾，保留路径中的空格。
	for _, field := range strings.Split(string(out), "\x00") {
		if name, ok := strings.CutPrefix(strings.TrimPrefix(field, "\n"), "n/"); ok {
			dir = "/" + name
		}
	}
	return string(path), dir, dir != ""
}

func childRecord(cmd *exec.Cmd) (childIdentity, bool) {
	pid := cmd.Process.Pid
	before, ok := startStamp(pid, os.Getpid())
	if !ok {
		return childIdentity{}, false
	}
	exe, dir, ok := processPaths(pid)
	if !ok {
		return childIdentity{}, false
	}
	after, ok := startStamp(pid, os.Getpid())
	return childIdentity{pid, before, exe, dir}, ok && before == after
}

func (c childIdentity) valid() bool {
	base := filepath.Base(c.Executable)
	// 手动放入的 Mac 客户端也可能用连字符。只补上这两个平台名，
	// 不能照隧道扫描候选文件的规则，把名字里含 frpc 的其他进程也算进来。
	frpc := base == "frpc" || strings.HasPrefix(base, "frpc_") ||
		strings.EqualFold(base, "frpc-darwin-arm64") || strings.EqualFold(base, "frpc-darwin-amd64")
	return c.PID > 1 && c.Started > 0 && filepath.IsAbs(c.Executable) && filepath.IsAbs(c.Directory) &&
		(base == "java" || frpc)
}

func (c childIdentity) matches(actual childIdentity) bool {
	return c.valid() && c.PID == actual.PID && c.Started == actual.Started &&
		c.Executable == actual.Executable && c.Directory == actual.Directory
}

func (c childIdentity) orphan() bool {
	before, ok := startStamp(c.PID, 1)
	if !ok || before != c.Started || !c.valid() {
		return false
	}
	exe, dir, ok := processPaths(c.PID)
	if !ok {
		return false
	}
	after, ok := startStamp(c.PID, 1)
	return ok && c.matches(childIdentity{c.PID, after, exe, dir})
}
