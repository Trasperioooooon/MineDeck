//go:build !windows

package main

// WebViewMessageGuardEnabled 只有 Windows 窗口版有宿主来源过滤（webviewmessage_windows.go）；
// 别的平台没有能装云服务器框的窗口，一律不许开框。
func WebViewMessageGuardEnabled() bool { return false }
