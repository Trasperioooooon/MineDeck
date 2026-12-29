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
		if sensitive == 1 && err == nil {
			return names, nil
		}
		// Mac 的 FAT 和 exFAT 驱动能读写冒号，并按规范等价的名称查找。
		// APFS 还把 ß 和 ss 视为同名，外接盘未必如此。
		switch unix.ByteSliceToString(fs.Fstypename[:]) {
		case "msdos", "hfs":
			names.fold, names.probeDir = caseUpper, dir
		case "exfat":
			names.fold, names.probeDir = caseSimple, dir
		default:
			names.fold = caseFull
		}
		return names, nil
	}
}
