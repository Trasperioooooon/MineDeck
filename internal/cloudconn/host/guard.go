// Package host 为主程序提供云服务器框的宿主检查。
package host

// CloudFrameGuard 在无窗口模式下禁用开框。正常启动时保留回调，不能在建注册表时
// 采样，因为此时还没创建 WebView，关窗和回退浏览器后也需要重新判断。
func CloudFrameGuard(nogui bool, installed func() bool) func() bool {
	if nogui {
		return nil
	}
	return installed
}
