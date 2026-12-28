package music

import (
	"slices"
	"strings"
)

// PID 可能复用。started 是内核记录的启动时间，单位为微秒。
type tapProcess struct {
	pid, parent uint32
	started     uint64
}

type tapMember struct {
	process tapProcess
	object  uint32
}

// 每次查询单独缓存进程信息。只有启动时间和父进程号均匹配的链才用于选择音源。
type processTree map[uint32]tapProcess

func (tree processTree) load(pid, stop uint32, lookup func(uint32) (tapProcess, error)) {
	for pid > 1 && pid != stop {
		if _, seen := tree[pid]; seen {
			return
		}
		p, err := lookup(pid)
		if err != nil {
			return
		}
		tree[pid] = p
		pid = p.parent
	}
}

func (tree processTree) lineage(pid uint32) []tapProcess {
	var line []tapProcess
	for pid > 1 {
		p, ok := tree[pid]
		if !ok || p.pid != pid || p.started == 0 || slices.Contains(line, p) {
			break
		}
		if len(line) > 0 && p.started > line[len(line)-1].started {
			break
		}
		line = append(line, p)
		pid = p.parent
	}
	return line
}

// 只合并应用包内、确有父子关系的辅助进程。终端启动的播放器不能归到终端。
func appOwner(line []tapProcess, path func(uint32) string) tapProcess {
	owner := line[0]
	exe := path(owner.pid)
	base, _, ok := strings.Cut(exe, ".app/Contents/")
	if !ok {
		return owner
	}
	mainDir := base + ".app/Contents/MacOS/"
	for _, p := range line[1:] {
		if file, ok := strings.CutPrefix(path(p.pid), mainDir); ok && file != "" && !strings.Contains(file, "/") {
			owner = p
		}
	}
	return owner
}

func (tree processTree) members(target tapProcess, outputs map[uint32]uint32) ([]tapMember, error) {
	if !target.matches(tree[target.pid]) {
		return nil, ErrProcessExited
	}
	var members []tapMember
	for pid, object := range outputs {
		line := tree.lineage(pid)
		if object != 0 && slices.ContainsFunc(line, target.matches) {
			members = append(members, tapMember{line[0], object})
		}
	}
	slices.SortFunc(members, func(a, b tapMember) int {
		return int(a.process.pid) - int(b.process.pid)
	})
	return members, nil
}

// 目标本身可能被重新托管给 launchd。父进程号只用于认定子进程。
func (p tapProcess) matches(other tapProcess) bool {
	return p.pid > 1 && p.started > 0 && p.pid == other.pid && p.started == other.started
}
