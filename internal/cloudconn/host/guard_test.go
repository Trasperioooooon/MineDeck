package host

import "testing"

func TestCloudFrameGuard(t *testing.T) {
	installed := false
	check := func() bool { return installed }
	if CloudFrameGuard(true, check) != nil || CloudFrameGuard(false, nil) != nil {
		t.Fatal("无窗口或未传过滤检查时不应支持开框")
	}
	guard := CloudFrameGuard(false, check)
	if guard() {
		t.Fatal("安装前不应支持开框")
	}
	installed = true
	if !guard() {
		t.Fatal("安装后应实时生效")
	}
	installed = false
	if guard() {
		t.Fatal("关闭窗口后应再次拒绝")
	}
}
