package inst

import "testing"

func TestPreparingStartDuringHook(t *testing.T) {
	m, list := exitServers(t, "voice")
	i := list[0]
	i.JavaPath = "" // 让启动在回调以后失败，检查登记能否释放
	if m.PreparingStart(i.Name) {
		t.Fatal("尚未请求启动")
	}
	called := false
	m.SetStartHook(func(name string) {
		called = true
		if !m.PreparingStart(name) || i.Status() != "stopped" {
			t.Error("检查启动条件时还没有进程，也应能识别正在启动")
		}
	})
	if err := m.Start(i.Name); err == nil || !called {
		t.Fatalf("预期在回调后因缺少 Java 失败：%v", err)
	}
	if m.PreparingStart(i.Name) {
		t.Fatal("启动失败后仍然保留准备状态")
	}
}
