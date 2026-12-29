//go:build !linux && !darwin

package inst

import "runtime"

func volumeNames(string) (restoreNames, error) {
	// Windows 的冒号已经在 packPath 中拒绝。
	if runtime.GOOS == "windows" {
		return restoreNames{fold: caseUpper}, nil
	}
	return restoreNames{}, nil
}
