package inst

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// realPath 一个文件夹的真实路径：解开目录联接（junction）、符号链接、subst 出来的盘符、8.3 短名，大小写按磁盘上的来。
// 只用来比较两个路径是不是同一个文件夹、谁在谁里面，不拿来当实例的目录用（映射的网络盘解开后是 UNC 路径，
// 而 run.bat 里的 cd /d 不认 UNC）。
//
// 路径不存在时，解开还在的那一段上层，后面不存在的几级原样接上：不这样的话同一个位置会有两种写法
// （上层一个写短名、一个写长名），比不出谁在谁里面——列表里的服务器目录被挪走、删掉之后就是这种情况。
// 一级都打不开（盘不在、没权限）就原样返回。
//
// 不用 filepath.EvalSymlinks：Go 1.23 起它在 Windows 上不再解开目录联接。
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

// RealPathStrict 和 realPath 一样解开目录联接、符号链接这些，但查不清时报 ErrRealPath，不原样返回：
// 给「查不清就不让做」的检查用，比如写配置之前看落点还在不在服务器文件夹里（v3.1.0 正式版前检查 B-9）。
//
// 返回的是系统内部的设备路径（\Device\HarddiskVolume3\…），只拿来比较两个路径谁在谁里面，不拿来打开文件。
// 不用盘符形式：没在系统的挂载管理里登记的盘（ImDisk 这类内存盘、一些虚拟盘）查盘符形式会失败，
// 查不清就拒绝的话，放在这种盘上的服务器就一个配置都读写不了；设备路径哪种盘都查得到，比较的两边用同一种就行。
//
// p 还不存在时（要新建的文件），解开还在的那一级上层，后面不存在的几级原样接上。只有这一级确实不存在
// （Lstat 说没有）才往上找；条目在、却打不开的（断掉的目录联接、没有权限），直接报错，不当作不存在放过去。
func RealPathStrict(p string) (string, error) {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, ok := finalPathAs(longPath(cur), volumeNameNT); ok {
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

// longPath 很长的绝对路径加上 \\?\ 前缀，CreateFile 才打得开（os 包自己也是这么做的；
// 不加的话路径一过 MAX_PATH，RealPathStrict 就会把在的文件当成查不清）。
func longPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	if filepath.IsAbs(p) {
		return `\\?\` + p
	}
	return p
}

// GetFinalPathNameByHandle 的两种结果：盘符形式（C:\…，0）和系统内部的设备路径（\Device\…）。
const (
	volumeNameDOS = 0x0
	volumeNameNT  = 0x2
)

// finalPath 问系统一个已有的文件或文件夹的最终路径（盘符形式）；打不开返回 false。
func finalPath(p string) (string, bool) { return finalPathAs(p, volumeNameDOS) }

// finalPathAs 同 finalPath，volume 选结果的形式（volumeNameDOS 或 volumeNameNT）。
func finalPathAs(p string, volume uint32) (string, bool) {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	// FILE_FLAG_BACKUP_SEMANTICS：打开的是目录时必须带；访问权限给 0，只为查路径
	h, err := windows.CreateFile(u, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	return handleFinalPath(h, volume)
}

// OpenFileInside 打开 p 来读，并核对打开的这个文件实际落在 dir 里面。按打开以后的句柄问系统它在哪，
// 不是先查路径再打开：中间有人把上一级换成指到外面的目录联接也骗不过去（工具箱导出整合包时读服务器里的文件用，
// Codex 复审 beta.3 第二轮）。查不清、在外面时不返回文件。
func OpenFileInside(p, dir string) (*os.File, error) {
	root, err := RealPathStrict(dir)
	if err != nil {
		return nil, err
	}
	f, real, err := OpenReal(p)
	if err != nil {
		return nil, err
	}
	if !InsideReal(root, real) {
		f.Close()
		return nil, ErrOutside
	}
	return f, nil
}

// OpenReal 打开 p 来读，同时按打开以后的句柄问系统它实际在哪：目录联接、符号链接、8.3 短名、末尾的点都解开，
// 写法和 RealPathStrict 一样（设备路径，只拿来比较和认名字，不拿来打开、不给人看）。拿这个位置做检查、再从同一个
// 句柄读，中间有人把上一级换成指到别处的目录联接也骗不过去。查不清时报 ErrRealPath，不返回文件。
func OpenReal(p string) (*os.File, string, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, "", err
	}
	real, ok := handleFinalPath(windows.Handle(f.Fd()), volumeNameNT)
	if !ok {
		f.Close()
		return nil, "", ErrRealPath
	}
	return f, real, nil
}

// InsideReal real 是不是 root 本身或者在它里面。两个都必须是 RealPathStrict 或者按句柄问出来的规范路径（每一级的
// 大小写都按磁盘上的），所以逐字比较。不用 filepath.Rel：它在 Windows 上不分大小写，打开了「区分大小写」的文件夹里
// Foo 和 foo 是两个不同的文件夹，外面的 foo 会被当成在 Foo 里面（Codex 复审 beta.3 第三轮）。
func InsideReal(root, real string) bool {
	root = strings.TrimRight(root, `\`)
	return root != "" && (real == root || strings.HasPrefix(real, root+`\`))
}

// ErrOutside 文件实际落在要求的文件夹外面（见 OpenFileInside）。
var ErrOutside = errors.New("这个文件实际在服务器文件夹外面")

// handleFinalPath 问系统一个已经打开的句柄的最终路径。
func handleFinalPath(h windows.Handle, volume uint32) (string, bool) {
	buf := make([]uint16, 512)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), volume) // FILE_NAME_NORMALIZED 是 0，不用另加
		if err != nil || n == 0 {
			return "", false
		}
		if int(n) < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]uint16, n+1)
	}
	s := windows.UTF16ToString(buf)
	if rest, ok := strings.CutPrefix(s, `\\?\UNC\`); ok {
		s = `\\` + rest
	} else {
		s = strings.TrimPrefix(s, `\\?\`)
	}
	return filepath.Clean(s), true
}
