//go:build !linux

package update

// CheckInstallLocation 非 Linux 平台沿用现有的程序内更新支持范围。
func CheckInstallLocation() error { return ensureSelfUpdateSupported() }
