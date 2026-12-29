package inst

import (
	"errors"

	"golang.org/x/sys/unix"
)

func volumeNames(dir string) (restoreNames, error) {
	var fs unix.Statfs_t
	for {
		err := unix.Statfs(dir, &fs)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return restoreNames{}, err
		}
		break
	}
	// Darwin 的 <sys/unistd.h> 定义了 _PC_CASE_SENSITIVE，x/sys/unix 没有导出该常量。
	const pcCaseSensitive = 11
	for {
		sensitive, err := unix.Pathconf(dir, pcCaseSensitive)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		// 某些挂载卷不提供此属性。按可能重名检查，不能因此拒绝所有备份。
		if err != nil && !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOTSUP) {
			return restoreNames{}, err
		}
		names := restoreNames{normalize: true}
		// 非 APFS 卷可能使用不同的规范化与大小写表，区分大小写的 HFS+ 也不例外。
		kind := unix.ByteSliceToString(fs.Fstypename[:])
		if kind != "apfs" {
			names.probeDir = dir
		}
		names.fold = sensitive != 1
		if err != nil || sensitive < 0 {
			names.probeDir = dir
			names.fold, err = sameVolumeName(dir, "map", "Map")
			if err != nil {
				return restoreNames{}, err
			}
		}
		return names, nil
	}
}
