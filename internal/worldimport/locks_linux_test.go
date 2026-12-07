package worldimport

import "testing"

// 【探针，不合并】Linux 无界面版摸底用的最小实现，见 docs/计划/2026-12-07-Linux无界面版-摸底.md。

func skipHold(t *testing.T) func() {
	t.Helper()
	t.Skip("Linux 探针：还没有模拟文件、文件夹被占用的办法")
	return func() {}
}

func lockDirExclusive(t *testing.T, dir string) func()   { t.Helper(); return skipHold(t) }
func lockFileExclusive(t *testing.T, path string) func() { t.Helper(); return skipHold(t) }
func lockFileNoWrite(t *testing.T, path string) func()   { t.Helper(); return skipHold(t) }
