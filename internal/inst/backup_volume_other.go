//go:build !linux && !darwin

package inst

import "runtime"

func volumeNames(dir string) (restoreNames, error) {
	// 尚不存在的上级文件夹会掩盖末级名称错误，必须逐段检查。
	if runtime.GOOS == "windows" {
		return restoreNames{windows: true, fold: true, probeDir: dir}, nil
	}
	return restoreNames{}, nil
}
