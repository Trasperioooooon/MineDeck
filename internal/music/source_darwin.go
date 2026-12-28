//go:build darwin && cgo

package music

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=13.0
#cgo LDFLAGS: -framework AppKit -framework CoreAudio
#include <libproc.h>
#include <sys/proc.h>
#include "tap_darwin.h"
*/
import "C"

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Source 的 PID 是可选择的主程序。OutputPIDs 列出当前实际发声的进程，可能包括主程序。
type Source struct {
	PID        uint32
	Exe        string
	Path       string
	Name       string
	Playing    bool
	Peak       float32
	Devices    []string
	OutputPIDs []uint32
}

// Stats 是采集统计。I/O 回调即使没有交付有效音频包也会计数。
type Stats struct {
	Packets         uint64
	InFrames        uint64
	SilentPackets   uint64
	Discontinuities uint64
	Frames          uint64
	Dropped         uint64
	IOCallbacks     uint64
}

func (s Stats) withCallbacks(r *tapRing) Stats {
	if r != nil {
		s.IOCallbacks += atomic.LoadUint64(&r.callbacks)
	}
	return s
}

var (
	errMacVersion = errors.New("按程序采集需要 macOS 14.2 或更高版本")
	errMacSystem  = errors.New("Mac 上不提供整机录音")
)

func Detect() Capability {
	var version [3]C.uint32_t
	if C.MDTapVersion(&version[0]) == 0 {
		return Capability{}
	}
	return captureModes(uint32(version[0]), uint32(version[1]), uint32(version[2]), true, false)
}

func ListDevices() ([]Device, error) { return nil, errMacSystem }

func macProcess(pid uint32) (tapProcess, error) {
	if pid <= 1 || pid > math.MaxInt32 {
		return tapProcess{}, ErrProcessExited
	}
	var info C.struct_proc_bsdinfo
	n, err := C.proc_pidinfo(C.int(pid), C.PROC_PIDTBSDINFO, 0, unsafe.Pointer(&info), C.int(unsafe.Sizeof(info)))
	if n != C.int(unsafe.Sizeof(info)) {
		if err == nil || errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.ENOENT) {
			return tapProcess{}, ErrProcessExited
		}
		return tapProcess{}, fmt.Errorf("无法核验进程 %d 的启动时间：%w", pid, err)
	}
	if uint32(info.pbi_pid) != pid || info.pbi_status == C.SZOMB || info.pbi_start_tvsec == 0 {
		return tapProcess{}, ErrProcessExited
	}
	return tapProcess{pid, uint32(info.pbi_ppid), uint64(info.pbi_start_tvsec)*1000000 + uint64(info.pbi_start_tvusec)}, nil
}

func macPath(pid uint32) string {
	var buf [C.PROC_PIDPATHINFO_MAXSIZE]byte
	n := int(C.proc_pidpath(C.int(pid), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf))))
	if n <= 0 || n >= len(buf) {
		return ""
	}
	return string(buf[:n])
}

// 只查询有活动输出的进程及其祖先。不读取进程命令行和环境。
func macOutputs() (processTree, map[uint32]uint32, error) {
	var ptr *C.MDOutput
	var count C.uint32_t
	if status := C.MDPlayingProcesses(&ptr, &count); status != 0 {
		return nil, nil, fmt.Errorf("无法列出音频进程（Core Audio %d）", status)
	}
	defer C.free(unsafe.Pointer(ptr))
	tree := make(processTree)
	outputs := make(map[uint32]uint32)
	self := uint32(os.Getpid())
	for _, output := range unsafe.Slice(ptr, int(count)) {
		pid := uint32(output.pid)
		if pid <= 1 || pid == self {
			continue
		}
		outputs[pid] = uint32(output.object)
		tree.load(pid, self, macProcess)
	}
	return tree, outputs, nil
}

func macMembers(target tapProcess) ([]tapMember, error) {
	tree, outputs, err := macOutputs()
	if err != nil {
		return nil, err
	}
	// 即使当前没有任何输出，也要区分目标退出与音频流关闭。
	p, err := macProcess(target.pid)
	if err != nil {
		return nil, err
	}
	tree[target.pid] = p
	return tree.members(target, outputs)
}

func macProgramName(pid uint32) string {
	name := C.MDProgramName(C.int(pid))
	if name == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(name))
	return C.GoString(name)
}

func ListSources() ([]Source, error) {
	if Detect().Mode == 0 {
		return nil, errMacVersion
	}
	tree, outputs, err := macOutputs()
	if err != nil {
		return nil, err
	}
	byPID := make(map[uint32]*Source)
	for pid := range outputs {
		line := tree.lineage(pid)
		if len(line) == 0 {
			continue
		}
		owner := appOwner(line, macPath)
		src := byPID[owner.pid]
		if src == nil {
			src = &Source{PID: owner.pid, Playing: true, Path: macPath(owner.pid), Devices: []string{}}
			if src.Path != "" {
				src.Exe = filepath.Base(src.Path)
			}
			src.Name = macProgramName(owner.pid)
			byPID[owner.pid] = src
		}
		src.OutputPIDs = append(src.OutputPIDs, pid)
	}
	list := make([]Source, 0, len(byPID))
	for _, src := range byPID {
		p, err := macProcess(src.PID)
		if err != nil || !tree[src.PID].matches(p) {
			continue
		}
		slices.Sort(src.OutputPIDs)
		list = append(list, *src)
	}
	slices.SortFunc(list, func(a, b Source) int {
		return cmp.Or(cmp.Compare(a.Exe, b.Exe), cmp.Compare(a.PID, b.PID))
	})
	return list, nil
}
