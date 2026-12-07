package inst

import "testing"

// 【探针，不合并】Linux 无界面版摸底用的最小实现，见 docs/计划/2026-12-07-Linux无界面版-摸底.md。
// Linux 上没有不要权限的「改不了、换不掉、删不掉」标记（chattr +i 要 root），这几个辅助函数先整条跳过。

func lockExclusive(t *testing.T, path string) func() {
	t.Helper()
	t.Skip("Linux 探针：还没有模拟文件被占用的办法")
	return func() {}
}

func shortPath(p string) string { return p }

func makeUnreplaceable(t *testing.T, path string) {
	t.Helper()
	t.Skip("Linux 探针：还没有模拟文件换不掉的办法")
}
