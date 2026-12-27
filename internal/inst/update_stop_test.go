package inst

import (
	"errors"
	"testing"
	"time"
)

func TestUpdateFailureResumesOperations(t *testing.T) {
	m, list := exitServers(t, "update")
	i := list[0]
	startAndWait(t, m, i)
	sentinel := errors.New("更新未完成")
	if err := m.ApplyUpdate(false, time.Second, func() error { t.Fatal("拒绝停服时不应安装"); return nil }); err == nil || m.isClosing() || i.Status() != "running" {
		t.Fatalf("未同意停服时应保持运行：%v %s", err, i.Status())
	}
	err := m.ApplyUpdate(true, 20*time.Second, func() error {
		if i.Status() != "stopped" || !m.isClosing() {
			t.Fatal("安装时应已停止并阻止启动")
		}
		if err := m.Start(i.Name); !errors.Is(err, errExiting) {
			t.Fatalf("更新期间不应允许启动：%v", err)
		}
		if err := m.ApplyUpdate(true, time.Second, func() error { t.Fatal("不应重复安装"); return nil }); err == nil || !m.isClosing() {
			t.Fatal("不能重复更新或提前放开")
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) || m.isClosing() {
		t.Fatalf("失败后应恢复：%v", err)
	}
	fakeSettleClock(t, func(int) {})
	if !m.waitSettled(i) {
		t.Fatal("失败后定时备份仍然不等待")
	}
	startAndWait(t, m, i)
}

func TestUpdateTimeoutResumesOperations(t *testing.T) {
	m, list := exitServers(t, "timeout")
	i := list[0]
	setState(i, "stopping")
	defer setState(i, "stopped")
	if err := m.ApplyUpdate(true, 0, func() error { t.Fatal("超时后不能更新"); return nil }); err == nil || m.isClosing() {
		t.Fatalf("超时应撤销更新标记：%v", err)
	}
}

func TestUpdateDoesNotUndoExit(t *testing.T) {
	m, _ := exitServers(t, "exit")
	err := m.ApplyUpdate(true, 0, func() error {
		m.ShutdownForExit(0)
		return errors.New("更新失败")
	})
	if err == nil || !m.isClosing() {
		t.Fatal("更新失败不能撤销真正的退出")
	}
}

func TestUpdateSuccessKeepsStartBlocked(t *testing.T) {
	m, list := exitServers(t, "success")
	if err := m.ApplyUpdate(false, 0, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(list[0].Name); !errors.Is(err, errExiting) {
		t.Fatalf("安装后到退出前不应允许启动：%v", err)
	}
}
