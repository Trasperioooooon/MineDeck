//go:build linux

package inst

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

var (
	procSelfMountinfo = "/proc/self/mountinfo"
	statDevFn         = statDeviceID
)

func statDeviceID(p string) (uint64, bool) {
	var st unix.Stat_t
	err := ignoringEINTR(func() error { return unix.Stat(p, &st) })
	if err != nil {
		return 0, false
	}
	return uint64(st.Dev), true
}

// isMountPoint 判断 Linux 目录 dir 是否为独立挂载点或 bind mount 挂载点，
// 防止接管整个磁盘或挂载盘后触发「连文件夹一起删除」误清整块盘。
func isMountPoint(dir string) bool {
	return isMountPointWith(dir, procSelfMountinfo, statDevFn)
}

func isMountPointWith(dir, mountinfoPath string, getDev func(string) (uint64, bool)) bool {
	if dir == "" {
		return false
	}
	clean := filepath.Clean(dir)
	if clean == "/" {
		return true
	}
	parent := filepath.Dir(clean)
	if dirDev, ok := getDev(clean); ok {
		if parentDev, pok := getDev(parent); pok && dirDev != parentDev {
			return true
		}
	}
	return hasMountinfoEntry(clean, mountinfoPath)
}

func scanMountinfo(mountinfoPath string, match func(mp string) bool) bool {
	if mountinfoPath == "" {
		return false
	}
	f, err := os.Open(mountinfoPath)
	if err != nil {
		return false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		// mountinfo 格式：mount_id parent_id major:minor root mount_point options [optional...] - fs_type source super_opts
		if len(fields) < 7 || !slices.Contains(fields[5:], "-") {
			continue
		}
		mp := filepath.Clean(unescapeMountinfoField(fields[4]))
		if match(mp) {
			return true
		}
	}
	return false
}

func hasMountinfoEntry(cleanDir, mountinfoPath string) bool {
	return scanMountinfo(mountinfoPath, func(mp string) bool { return mp == cleanDir })
}

// hasNestedMountPoint 判断 dir 内部是否存在任意子挂载点，
// 防止接管或「连文件夹一起删除」误清子挂载盘内的数据。
func hasNestedMountPoint(dir string) bool {
	return hasNestedMountPointWith(dir, procSelfMountinfo)
}

func hasNestedMountPointWith(dir, mountinfoPath string) bool {
	if dir == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	prefix := cleanDir + "/"
	if cleanDir == "/" {
		prefix = "/"
	}
	return scanMountinfo(mountinfoPath, func(mp string) bool {
		return mp != cleanDir && strings.HasPrefix(mp, prefix)
	})
}

// unescapeMountinfoField 解析内核 /proc/self/mountinfo 路径字段里的三位八进制转义（如 \040 空格、\134 反斜杠）。
func unescapeMountinfoField(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigit(s[i+1]) && isOctalDigit(s[i+2]) && isOctalDigit(s[i+3]) {
			val := (s[i+1]-'0')*64 + (s[i+2]-'0')*8 + (s[i+3] - '0')
			out = append(out, val)
			i += 3
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

func isOctalDigit(b byte) bool { return b >= '0' && b <= '7' }
