// Package macpath 为应用启动和服务器管理提供一致的真实路径解析。
package macpath

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
	"golang.org/x/text/unicode/norm"
)

// Mac 版的真实路径（对应 realpath_windows.go，函数的用法和约定一样，这里只写和 Windows 不同的地方）。
// 按打开后的文件确认真实路径，解开所有符号链接，并保留磁盘上每一级的大小写。

// realPath 一个文件夹的真实路径；不存在的那几级原样接在还在的上层后面，一级都打不开就原样返回。
func RealPath(p string) string {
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
// 条目在、却打不开的（断掉的符号链接、没有权限）直接报错。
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

// finalPath 问系统一个已有的文件或文件夹的真实路径；打不开返回 false。
// O_EVTONLY：只为查路径，不要读权限，也不挡着卷被推出；O_NONBLOCK：碰上命名管道不卡住。
func finalPath(p string) (string, bool) {
	fd, st, err := openPath(p, unix.O_EVTONLY)
	if err != nil {
		return "", false
	}
	defer unix.Close(fd)
	return openedPath(p, fd, &st)
}

func openPath(p string, flags int) (int, unix.Stat_t, error) {
	var fd int
	var st unix.Stat_t
	err := ignoringEINTR(func() (err error) {
		fd, err = unix.Open(p, flags|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		return err
	})
	if err != nil {
		return -1, st, &os.PathError{Op: "open", Path: p, Err: err}
	}
	if err := ignoringEINTR(func() error { return unix.Fstat(fd, &st) }); err != nil {
		_ = unix.Close(fd)
		return -1, st, &os.PathError{Op: "stat", Path: p, Err: err}
	}
	return fd, st, nil
}

// 同一文件有多个硬链接时，F_GETPATH 可能返回其他线程最近查找的名字。
// 因此只用它解析父目录，末级按解开符号链接后的名字查找。
func openedPath(p string, fd int, st *unix.Stat_t) (string, bool) {
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink == 1 {
		return fdPath(uintptr(fd))
	}
	if st.Nlink == 0 {
		return "", false
	}
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	dir, err := os.OpenFile(filepath.Dir(target), os.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return "", false
	}
	defer dir.Close()
	name, ok := diskName(dir, filepath.Base(target))
	if !ok {
		return "", false
	}
	parent, ok := fdPath(dir.Fd())
	if !ok {
		return "", false
	}

	// 打开后目录项可能已被替换。核对最终路径本身，不能跟随新出现的符号链接。
	real := filepath.Join(parent, name)
	var current unix.Stat_t
	err = ignoringEINTR(func() error { return unix.Lstat(real, &current) })
	if err != nil || current.Mode&unix.S_IFMT != unix.S_IFREG || current.Dev != st.Dev || current.Ino != st.Ino {
		return "", false
	}
	return real, true
}

// 区分大小写的卷上，同一目录内可能有仅大小写不同的硬链接。
// 优先使用逐字匹配的目录项，只有唯一匹配时才接受大小写或 Unicode 规范形式的差异。
func diskName(dir *os.File, base string) (string, bool) {
	want := norm.NFD.String(base)
	var match string
	count := 0
	for {
		names, err := dir.Readdirnames(128)
		if err == io.EOF {
			return match, count == 1
		}
		if err != nil {
			return "", false
		}
		for _, name := range names {
			if name == base {
				return name, true
			}
			if strings.EqualFold(norm.NFD.String(name), want) {
				match = name
				count++
			}
		}
	}
}

// ignoringEINTR 系统调用被信号打断（EINTR）就重做，直到不是 EINTR 为止，和 os 包内部的做法一样：网络盘（SMB、NFS）上 open 会被
// Go 运行时的抢占信号打断，不重做的话在的文件会被当成打不开，RealPathStrict 就把它报成查不清（Gemini 4 Argon 复审 PR #32）。
func ignoringEINTR(fn func() error) error {
	for {
		if err := fn(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

// pathBufLen F_GETPATH 的缓冲区大小。写成变量：make 的长度不是常量，缓冲区一定分配在堆上，
// 下面把地址当整数交给系统调用时不会因为栈扩张被搬走。
var pathBufLen = unix.PathMax

// fdPath 问系统一个打开着的文件的路径。
func fdPath(fd uintptr) (string, bool) {
	buf := make([]byte, pathBufLen)
	err := ignoringEINTR(func() error {
		_, err := unix.FcntlInt(fd, unix.F_GETPATH, int(uintptr(unsafe.Pointer(&buf[0]))))
		return err
	})
	runtime.KeepAlive(buf)
	if err != nil {
		return "", false
	}
	n := bytes.IndexByte(buf, 0)
	if n <= 0 {
		return "", false
	}
	return filepath.Clean(string(buf[:n])), true
}

// OpenReal 打开 p 来读，同时按打开以后的文件问系统它实际在哪（见 realpath_windows.go）。
// 带 O_NONBLOCK 打开再查 S_IFREG：遇到命名管道（FIFO）时直接打开会一直卡住等写入端，先非阻塞打开并用 Fstat
// 确认是普通文件、问到落点后，再清掉 O_NONBLOCK 恢复常规读取行为。
func OpenReal(p string) (*os.File, string, error) {
	fd, st, err := openPath(p, unix.O_RDONLY)
	if err != nil {
		return nil, "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, "", fmt.Errorf("不是普通文件: %s", filepath.Base(p))
	}
	real, ok := openedPath(p, fd, &st)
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
// 没给根（空串）时和 Windows 版一样什么都不算在里面；先判断再去掉末尾的斜杠，不然空串会被当成根目录 /。
func InsideReal(root, real string) bool {
	if root == "" {
		return false
	}
	root = strings.TrimRight(root, "/")
	if root == "" { // 根目录 / 本身：什么都在它里面
		return strings.HasPrefix(real, "/")
	}
	return real == root || strings.HasPrefix(real, root+"/")
}

// ErrOutside 文件实际落在要求的文件夹外面（见 OpenFileInside）。
var ErrOutside = errors.New("这个文件实际在服务器文件夹外面")
