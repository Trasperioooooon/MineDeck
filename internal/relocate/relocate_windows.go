//go:build windows

package relocate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type knownDirs struct {
	Desktop   string
	Downloads string
	Documents string
}

func platformKnownDirs() knownDirs {
	get := func(id *windows.KNOWNFOLDERID) string {
		p, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			return ""
		}
		return p
	}
	return knownDirs{
		Desktop:   get(windows.FOLDERID_Desktop),
		Downloads: get(windows.FOLDERID_Downloads),
		Documents: get(windows.FOLDERID_Documents),
	}
}

func platformDriveInfo(root string) (driveKind, int64) {
	u16, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return driveMissing, 0
	}
	dt := windows.GetDriveType(u16)
	switch dt {
	case windows.DRIVE_UNKNOWN, windows.DRIVE_NO_ROOT_DIR:
		return driveMissing, 0
	case windows.DRIVE_FIXED:
		var avail, total, free uint64
		if err := windows.GetDiskFreeSpaceEx(u16, &avail, &total, &free); err != nil {
			return driveFixed, 0
		}
		return driveFixed, int64(avail)
	default:
		return driveOther, 0
	}
}

// createDesktopShortcut 在系统已知桌面目录创建 MineDeck.lnk 快捷方式。
func createDesktopShortcut(targetExe, workDir string) error {
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil || strings.TrimSpace(desktop) == "" {
		return err
	}
	lnkPath := filepath.Join(desktop, "MineDeck.lnk")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command",
		`$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:MD_LNK_PATH);$s.TargetPath=$env:MD_LNK_EXE;$s.WorkingDirectory=$env:MD_LNK_DIR;$s.Save()`)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(),
		"MD_LNK_PATH="+lnkPath,
		"MD_LNK_EXE="+targetExe,
		"MD_LNK_DIR="+workDir,
	)
	return cmd.Run()
}

// relocateScript 纯 ASCII 批处理脚本，所有路径通过环境变量传入（同 internal/update/run_windows.go）：
// 等旧进程退出后删除旧位置的 exe，从新位置启动 MineDeck.exe，并删除脚本自身。
const relocateScript = `@echo off
setlocal DisableDelayedExpansion
set /a MD_RELOC_WAITS=0
:wait
"%MD_RELOC_SYS%\tasklist.exe" /FI "PID eq %MD_RELOC_PID%" /NH 2>nul | "%MD_RELOC_SYS%\find.exe" "%MD_RELOC_PID%" >nul || goto clean
set /a MD_RELOC_WAITS+=1
if %MD_RELOC_WAITS% lss 60 ("%MD_RELOC_SYS%\ping.exe" -n 2 127.0.0.1 >nul & goto wait)
:clean
set /a MD_RELOC_TRIES=0
:delold
if not exist "%MD_RELOC_OLD%" goto run
del /f /q "%MD_RELOC_OLD%" >nul 2>&1 && goto run
set /a MD_RELOC_TRIES+=1
if %MD_RELOC_TRIES% lss 20 ("%MD_RELOC_SYS%\ping.exe" -n 2 127.0.0.1 >nul & goto delold)
:run
set "MD_RELOC_PID=" & set "MD_RELOC_OLD=" & set "MD_RELOC_NEW=" & set "MD_RELOC_DIR=" & set "MD_RELOC_BAT=" & set "MD_RELOC_SYS=" & set "MD_RELOC_WAITS=" & set "MD_RELOC_TRIES=" & if exist "%MD_RELOC_NEW%" start "" /D "%MD_RELOC_DIR%" "%MD_RELOC_NEW%"
del /f /q "%~f0" >nul 2>&1
`

func startRelocateScript(oldExe, newExe, destDir string, pid int) error {
	f, err := os.CreateTemp("", "minedeck-relocate-*.bat")
	if err != nil {
		return err
	}
	bat := f.Name()
	_, werr := f.WriteString(strings.ReplaceAll(relocateScript, "\n", "\r\n"))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(bat)
		return werr
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil || sys == "" {
		sys = filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	cmdExe := filepath.Join(sys, "cmd.exe")
	c := exec.Command(cmdExe)
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `"` + cmdExe + `" /d /e:on /v:off /s /c ""%MD_RELOC_BAT%""`,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	c.Env = append(os.Environ(),
		"MD_RELOC_PID="+strconv.Itoa(pid),
		"MD_RELOC_OLD="+oldExe,
		"MD_RELOC_NEW="+newExe,
		"MD_RELOC_DIR="+destDir,
		"MD_RELOC_BAT="+bat,
		"MD_RELOC_SYS="+sys,
	)
	return c.Start()
}
