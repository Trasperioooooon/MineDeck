package portprobe

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ParentPID 查一个进程是谁拉起来的；查不到返回 0。只在需要认出「转接程序拉起的子进程」时用。
func ParentPID(pid int) int {
	if pid <= 0 {
		return 0
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if int(e.ProcessID) == pid {
			return int(e.ParentProcessID)
		}
	}
	return 0
}
