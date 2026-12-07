//go:build linux

package portprobe

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type netSocket struct {
	port  int
	inode string
}

type linuxProbeDeps struct {
	procRoot string
	lookPath func(string) (string, error)
	runLsof  func(bin string, udp bool, targetPort int, fn func(port, pid int))
}

func defaultLinuxProbeDeps() linuxProbeDeps {
	return linuxProbeDeps{
		procRoot: "/proc",
		lookPath: exec.LookPath,
		runLsof:  runLsof,
	}
}

// portTableFor 在 Linux 上优先直接解析 /proc/net/{tcp,tcp6,udp,udp6} 的监听/绑定套接字 inode，
// 并遍历 /proc/<pid>/fd/* 的 socket:[inode] 映射所属 PID；当 /proc/net 不可读或仍有未解析的
// 套接字（例如其他用户进程无权读 /proc/<pid>/fd 或启用了 hidepid）时，再用 PATH 里的 lsof 兜底。
func portTableFor(targetPort int, udp bool, fn func(port, pid int)) {
	linuxPortTable(defaultLinuxProbeDeps(), targetPort, udp, fn)
}

func linuxPortTable(deps linuxProbeDeps, targetPort int, udp bool, fn func(port, pid int)) {
	sockets, procNetReadable := collectProcNetSockets(deps.procRoot, udp, targetPort)
	if procNetReadable && len(sockets) == 0 {
		return
	}

	wanted := make(map[string]bool, len(sockets))
	for _, s := range sockets {
		wanted[s.inode] = true
	}

	var inodePIDs map[string][]int
	if len(wanted) > 0 {
		inodePIDs = scanProcSocketInodes(deps.procRoot, wanted)
	}

	type portPID struct {
		port, pid int
	}
	emitted := map[portPID]bool{}
	resolvedPort := map[int]bool{}
	emit := func(port, pid int) {
		if pid > 0 {
			k := portPID{port, pid}
			if emitted[k] {
				return
			}
			emitted[k] = true
			resolvedPort[port] = true
		}
		fn(port, pid)
	}

	hasUnresolved := false
	for _, s := range sockets {
		pids := inodePIDs[s.inode]
		if len(pids) == 0 {
			hasUnresolved = true
			continue
		}
		for _, pid := range pids {
			emit(s.port, pid)
		}
	}

	if !procNetReadable || hasUnresolved {
		if bin, err := deps.lookPath("lsof"); err == nil {
			deps.runLsof(bin, udp, targetPort, emit)
		}
	}

	// TCPListeners 需要知道被其他用户占用的端口（PID 记为 0），避免推荐或校验时误判空闲。
	if !udp && targetPort == 0 {
		for _, s := range sockets {
			if !resolvedPort[s.port] {
				resolvedPort[s.port] = true
				emit(s.port, 0)
			}
		}
	}
}

func collectProcNetSockets(procRoot string, udp bool, targetPort int) ([]netSocket, bool) {
	files := []string{"net/tcp", "net/tcp6"}
	if udp {
		files = []string{"net/udp", "net/udp6"}
	}
	var sockets []netSocket
	readable := false
	for _, rel := range files {
		list, ok := parseProcNetFile(filepath.Join(procRoot, rel), udp, targetPort)
		if ok {
			readable = true
			sockets = append(sockets, list...)
		}
	}
	return sockets, readable
}

func parseProcNetFile(path string, udp bool, targetPort int) ([]netSocket, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	var out []netSocket
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 || !strings.HasSuffix(fields[0], ":") {
			continue
		}
		colon := strings.LastIndexByte(fields[1], ':')
		if colon < 0 {
			continue
		}
		portU64, err := strconv.ParseUint(fields[1][colon+1:], 16, 16)
		if err != nil || portU64 == 0 {
			continue
		}
		port := int(portU64)
		if targetPort > 0 && port != targetPort {
			continue
		}
		if !udp && !strings.EqualFold(fields[3], "0A") { // 0A = TCP_LISTEN
			continue
		}
		inode := fields[9]
		inoU64, err := strconv.ParseUint(inode, 10, 64)
		if err != nil || inoU64 == 0 {
			continue
		}
		out = append(out, netSocket{port: port, inode: inode})
	}
	return out, sc.Err() == nil
}

func scanProcSocketInodes(procRoot string, wanted map[string]bool) map[string][]int {
	out := map[string][]int{}
	ents, err := os.ReadDir(procRoot)
	if err != nil {
		return out
	}
	for _, e := range ents {
		name := e.Name()
		if !allDigits(name) {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join(procRoot, name, "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			rest, ok := strings.CutPrefix(link, "socket:[")
			if !ok {
				continue
			}
			ino, ok := strings.CutSuffix(rest, "]")
			if !ok || !wanted[ino] {
				continue
			}
			if !slices.Contains(out[ino], pid) {
				out[ino] = append(out[ino], pid)
			}
		}
	}
	return out
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
