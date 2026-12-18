package inst

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Linux 版的真实路径（对应 realpath_windows.go / realpath_darwin.go，约定与语义完全对齐）。
// 按打开以后的文件描述符读 /proc/self/fd/N 来问内核它实际落到哪里，并核对 fd 的 Fstat 与目标路径的 Lstat 的
// (Dev, Ino) 一致（且非符号链接、普通文件 Nlink > 0），以防文件被删除后的 " (deleted)" 后缀被同名文件冒充，
// 以及 /proc 未挂载或被替换时的误放行。

// realPath 一个文件夹的真实路径；不存在的那几级原样接在还在的上层后面，一级都打不开就原样返回。
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, ok := finalPath(cur); ok {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// ErrRealPath 查不清一个路径的真实落点（见 RealPathStrict）。
var ErrRealPath = errors.New("查不清这个路径实际指到哪里")

// RealPathStrict 和 realPath 一样，但查不清时报 ErrRealPath：只有这一级确实不存在才往上找，
// 条目在、却打不开的（断掉的符号链接、没有权限、/proc 不可用或落点核对不通过）直接报错。
func RealPathStrict(p string) (string, error) {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, ok := finalPath(cur); ok {
			return filepath.Join(r, rest), nil
		}
		if _, err := os.Lstat(cur); !errors.Is(err, fs.ErrNotExist) {
			return "", ErrRealPath
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ErrRealPath
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// finalPath 问系统一个已有的文件或文件夹的真实路径；打不开或核对不过返回 false。
// O_PATH|O_CLOEXEC：只定位路径对象，不需要目标自身的读权限，遇 FIFO 也不阻塞。
func finalPath(p string) (string, bool) {
	var fd int
	err := ignoringEINTR(func() (err error) {
		fd, err = unix.Open(p, unix.O_PATH|unix.O_CLOEXEC, 0)
		return err
	})
	if err != nil {
		return "", false
	}
	defer unix.Close(fd)
	return fdPath(fd)
}

// ignoringEINTR 系统调用被信号打断（EINTR）就重做，直到不是 EINTR 为止。
func ignoringEINTR(fn func() error) error {
	for {
		if err := fn(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

var (
	// procSelfFD 读取打开文件描述符真实路径的 procfs 目录（测试里可替换以模拟 /proc 未挂载或被篡改）。
	procSelfFD = "/proc/self/fd"
	// procReadlinkInitLen 读 /proc/self/fd/N 的初始缓冲区大小，不足时翻倍扩容，绝不截断长路径。
	procReadlinkInitLen = 512
	// procReadlinkMaxLen 防止异常长输出无限分配的上限。
	procReadlinkMaxLen = 1 << 20
)

// fdPath 问系统一个打开着的文件描述符实际对应的绝对路径，并核对 (Dev, Ino) 与非链接状态。
func fdPath(fd int) (string, bool) {
	link := procSelfFD + "/" + strconv.Itoa(fd)
	bufLen := procReadlinkInitLen
	if bufLen <= 0 {
		bufLen = 512
	}
	var target string
	for {
		buf := make([]byte, bufLen)
		var n int
		err := ignoringEINTR(func() error {
			var e error
			n, e = unix.Readlink(link, buf)
			return e
		})
		if err != nil || n <= 0 {
			return "", false
		}
		if n < len(buf) {
			target = string(buf[:n])
			break
		}
		if bufLen >= procReadlinkMaxLen {
			return "", false
		}
		bufLen *= 2
		if bufLen > procReadlinkMaxLen {
			bufLen = procReadlinkMaxLen
		}
	}
	if !strings.HasPrefix(target, "/") || strings.IndexByte(target, 0) >= 0 {
		return "", false
	}
	target = filepath.Clean(target)

	var fdSt, pathSt unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstat(fd, &fdSt) }); err != nil {
		return "", false
	}
	if err := ignoringEINTR(func() error { return unix.Lstat(target, &pathSt) }); err != nil {
		return "", false
	}
	fdType := fdSt.Mode & unix.S_IFMT
	pathType := pathSt.Mode & unix.S_IFMT
	if fdType == unix.S_IFLNK || pathType == unix.S_IFLNK || fdType != pathType {
		return "", false
	}
	if fdType == unix.S_IFREG && (fdSt.Nlink == 0 || pathSt.Nlink == 0) {
		return "", false
	}
	if fdSt.Dev != pathSt.Dev || fdSt.Ino != pathSt.Ino {
		return "", false
	}
	return target, true
}

// OpenReal 打开 p 来读，同时按打开以后的句柄问系统它实际在哪（见 realpath_windows.go / realpath_darwin.go）。
// 带 O_NONBLOCK 打开再查 S_IFREG：遇到命名管道（FIFO）时不会卡住等写入端，确认是普通文件并核对真实路径后
// 再清掉 O_NONBLOCK 恢复常规阻塞读取。
func OpenReal(p string) (*os.File, string, error) {
	var fd int
	err := ignoringEINTR(func() (err error) {
		fd, err = unix.Open(p, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		return err
	})
	if err != nil {
		return nil, "", &os.PathError{Op: "open", Path: p, Err: err}
	}
	var st unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstat(fd, &st) }); err != nil {
		_ = unix.Close(fd)
		return nil, "", &os.PathError{Op: "stat", Path: p, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, "", fmt.Errorf("不是普通文件: %s", filepath.Base(p))
	}
	real, ok := fdPath(fd)
	if !ok {
		_ = unix.Close(fd)
		return nil, "", ErrRealPath
	}
	if err := ignoringEINTR(func() error { return unix.SetNonblock(fd, false) }); err != nil {
		_ = unix.Close(fd)
		return nil, "", &os.PathError{Op: "fcntl", Path: p, Err: err}
	}
	return os.NewFile(uintptr(fd), p), real, nil
}

// InsideReal real 是不是 root 本身或者在它里面。两个都必须是 RealPathStrict 或者按打开的文件问出来的路径，逐字比较。
// 没给根（空串）时和 Windows / Mac 版一样什么都不算在里面；先判断再去掉末尾的斜杠，不然空串会被当成根目录 /。
func InsideReal(root, real string) bool {
	if root == "" {
		return false
	}
	root = strings.TrimRight(root, "/")
	if root == "" { // 根目录 / 本身：所有绝对路径都在它里面
		return strings.HasPrefix(real, "/")
	}
	return real == root || strings.HasPrefix(real, root+"/")
}

// ErrOutside 文件实际落在要求的文件夹外面（见 OpenFileInside）。
var ErrOutside = errors.New("这个文件实际在服务器文件夹外面")
