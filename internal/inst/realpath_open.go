//go:build windows || darwin || linux

package inst

import (
	"os"
	"strings"
)

// OpenFileInside 打开 p 来读，并核对打开的这个文件实际落在 dir 里面。按打开以后的句柄问系统它在哪（OpenReal），
// 不是先查路径再打开：中间有人把上一级换成指到外面的目录联接也骗不过去（工具箱导出整合包时读服务器里的文件用，
// Codex 复审 beta.3 第二轮）。查不清、在外面、不是普通文件时不返回文件。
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

// SameReal 两个按句柄问出来的落点（OpenReal、RealPathStrict 的写法）是不是同一个位置，逐字比较（同 InsideReal）。
// Windows 的设备路径里卷的编号（\Device\HarddiskVolumeN）重启、插拔硬盘以后可能变，只比卷后面的部分：
// 存下来的落点隔了一次重启再比，同一个文件不会因为卷换了编号就对不上。
func SameReal(a, b string) bool { return afterVolume(a) == afterVolume(b) }

// afterVolume 设备路径去掉「\Device\卷名」那一段；不是设备路径（Mac 上的路径）原样返回。
func afterVolume(p string) string {
	if rest, ok := strings.CutPrefix(p, `\Device\`); ok {
		if i := strings.IndexByte(rest, '\\'); i >= 0 {
			return rest[i:]
		}
	}
	return p
}
