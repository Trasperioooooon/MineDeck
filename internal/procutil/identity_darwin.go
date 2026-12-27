package procutil

import (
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

func childRecord(cmd *exec.Cmd) (childIdentity, bool) {
	pid := cmd.Process.Pid
	stamp, ok := startStamp(pid, os.Getpid())
	if !ok {
		return childIdentity{}, false
	}
	exe, err := filepath.EvalSymlinks(cmd.Path)
	if err != nil {
		return childIdentity{}, false
	}
	dir, err := filepath.EvalSymlinks(cmd.Dir)
	if err != nil {
		return childIdentity{}, false
	}
	return childIdentity{pid, stamp, exe, dir}, true
}

func (c childIdentity) valid() bool {
	base := filepath.Base(c.Executable)
	return c.PID > 1 && c.Started > 0 && filepath.IsAbs(c.Executable) && filepath.IsAbs(c.Directory) &&
		(base == "java" || base == "frpc" || strings.HasPrefix(base, "frpc_"))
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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pid := strconv.Itoa(c.PID)
	// comm 只取可执行路径，不能读取带令牌的启动参数。cwd 使用 NUL 终止，保留空格。
	exe, err := exec.CommandContext(ctx, "/bin/ps", "-ww", "-p", pid, "-o", "comm=").Output()
	if err != nil {
		return false
	}
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", pid, "-d", "cwd", "-Fn0").Output()
	if err != nil {
		return false
	}
	cwd := ""
	for _, field := range strings.Split(string(out), "\x00") {
		if name, ok := strings.CutPrefix(strings.TrimPrefix(field, "\n"), "n/"); ok {
			cwd = "/" + name
		}
	}
	path := strings.TrimSuffix(string(exe), "\n")
	after, ok := startStamp(c.PID, 1)
	return ok && c.matches(childIdentity{c.PID, after, path, cwd})
}
