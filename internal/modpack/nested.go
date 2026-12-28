package modpack

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"minedeck/internal/diskguard"
	"minedeck/internal/zipguard"
)

// UnwrapLauncher 只处理已暂存的副本。只取根或一层包装中的指定分发文件，
// 不递归探测模组、存档、资源包，找到多份时也不猜。
func UnwrapLauncher(file string) (bool, error) {
	return unwrapLauncher(file, diskguard.Free)
}

func unwrapLauncher(file string, query func(string) (int64, error)) (bool, error) {
	z, err := zipguard.Open(file, zipguard.Default)
	if err != nil {
		return false, err
	}
	defer z.Close()
	var target = -1
	for i, f := range z.File {
		name := zipNameOf(f)
		base := strings.ToLower(path.Base(name))
		if base != "modpack.zip" && base != "modpack.mrpack" || !f.Mode().IsRegular() {
			continue
		}
		if strings.Contains(name, "/") {
			dir, _, ok := oneLevel(name)
			if !ok || !isWrapperDir(dir) {
				continue
			}
		}
		if target >= 0 {
			return false, errors.New("有多份内层整合包，请单独选择要导入的文件")
		}
		target = i
	}
	if target < 0 {
		return false, nil
	}
	inner := z.File[target]
	const limit = 4 << 30
	if inner.UncompressedSize64 > limit {
		return false, errors.New("内层整合包超过 4 GB")
	}
	// 扫描请求同步写入上传暂存目录，与接收上传一样只查余量，不排队。
	lease, err := diskguard.Acquire(context.Background(), filepath.Dir(file), diskguard.Options{
		Shared: true, Need: int64(inner.UncompressedSize64), AllowUnknown: true, Query: query,
	})
	if err != nil {
		return false, err
	}
	defer lease.Close()
	r, err := inner.Open()
	if err != nil {
		return false, err
	}
	defer r.Close()
	out, err := os.CreateTemp(filepath.Dir(file), "nested-*.zip")
	if err != nil {
		return false, err
	}
	defer os.Remove(out.Name())
	n, err := io.Copy(lease.Writer(out), io.LimitReader(r, limit+1))
	closeErr := out.Close()
	if err != nil {
		return false, err
	}
	if closeErr != nil {
		return false, closeErr
	}
	if n > limit || n != int64(inner.UncompressedSize64) {
		return false, errors.New("内层整合包不完整")
	}
	if err := z.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(out.Name(), file); err != nil {
		return false, err
	}
	return true, nil
}
