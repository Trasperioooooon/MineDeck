package main

import "fmt"

var (
	cliEUidFn       = defaultCLIEUid
	cliStatOwnerFn  = defaultCLIStatOwner
	cliLookupUserFn = defaultCLILookupUser
)

// ensureDataDirOwnerForRoot 在类 Unix 下保护普通服务用户的数据目录：
// 当有效用户为 root (euid == 0)、数据目录已存在且属主不是 root 时，在触碰 .minedeck.lock 或写任何文件前立即拒绝，
// 防止 root 写盘将 .minedeck.lock / config.json 等文件属主改成 root 导致低权限主服务失效。
// Windows 默认钩子返回非 0 euid，不影响正常使用；纯判断逻辑跨平台编译，供单测在全平台覆盖。
func ensureDataDirOwnerForRoot(dataDir, subcmd string) error {
	if dataDir == "" || cliEUidFn() != 0 {
		return nil
	}
	uid, exists, err := cliStatOwnerFn(dataDir)
	if err != nil || !exists || uid == 0 {
		return nil
	}
	ownerSpec := cliLookupUserFn(uid)
	if ownerSpec == "" {
		ownerSpec = fmt.Sprintf("#%d", uid)
	}
	return fmt.Errorf("检测到数据目录 %q 属于非 root 用户 %s（uid=%d），当前以 root 身份执行 `minedeck %s` 可能会创建或覆盖 root 属主文件；请在加锁与写盘前改用降权执行：sudo -u %s minedeck %s --datadir %s ...",
		dataDir, ownerSpec, uid, subcmd, ownerSpec, subcmd, dataDir)
}
