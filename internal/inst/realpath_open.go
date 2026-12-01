//go:build windows || darwin

package inst

import "os"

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
