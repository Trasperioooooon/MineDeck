//go:build !windows

package host

// WebViewMessageGuardEnabled 仅在没有 Windows 宿主实现的平台提供，默认拒绝。
func WebViewMessageGuardEnabled() bool { return false }
