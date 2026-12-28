package inst

import (
	"errors"
	"testing"
	"time"
)

func writableInstall() error { return nil }

func TestUpdateFailureResumesOperations(t *testing.T) {
	m, list := exitServers(t, "update")
	i := list[0]
	startAndWait(t, m, i)
	sentinel := errors.New("更新未完成")
	if err := m.ApplyUpdate(false, time.Second, writableInstall, func() error { t.Fatal("拒绝停服时不应安装"); return nil }); err == nil || m.isClosing() || i.Status() != "running" {
		t.Fatalf("未同意停服时应保持运行：%v %s", err, i.Status())
	}
	err := m.ApplyUpdate(true, 20*time.Second, writableInstall, func() error {
		if i.Status() != "stopped" || !m.isClosing() {
			t.Fatal("安装时应已停止并阻止启动")
		}
		if err := m.Start(i.Name); !errors.Is(err, errUpdating) {
			t.Fatalf("更新期间不应允许启动：%v", err)
		}
		if err := m.ApplyUpdate(true, time.Second, writableInstall, func() error { t.Fatal("不应重复安装"); return nil }); err == nil || !m.isClosing() {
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
	if err := m.ApplyUpdate(true, 0, writableInstall, func() error { t.Fatal("超时后不能更新"); return nil }); err == nil || m.isClosing() {
		t.Fatalf("超时应撤销更新标记：%v", err)
	}
}

func TestUpdateDoesNotUndoExit(t *testing.T) {
	m, _ := exitServers(t, "exit")
	err := m.ApplyUpdate(true, 0, writableInstall, func() error {
		m.ShutdownForExit(0)
		return errors.New("更新失败")
	})
	if err == nil || !m.isClosing() {
		t.Fatal("更新失败不能撤销真正的退出")
	}
}

func TestUpdateSuccessKeepsStartBlocked(t *testing.T) {
	m, list := exitServers(t, "success")
	if err := m.ApplyUpdate(false, 0, writableInstall, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(list[0].Name); !errors.Is(err, errUpdating) {
		t.Fatalf("安装后到退出前不应允许启动：%v", err)
	}
}

func TestUpdatePreflightBeforeStop(t *testing.T) {
	m, list := exitServers(t, "read-only")
	startAndWait(t, m, list[0])
	blocked := errors.New("程序目录只读")
	err := m.ApplyUpdate(true, 10*time.Second, func() error {
		if list[0].Status() != "running" {
			t.Fatalf("检查前就已经停止：%s", list[0].Status())
		}
		return blocked
	}, func() error { return errors.New("不应安装") })
	if !errors.Is(err, blocked) || list[0].Status() != "running" || m.isClosing() || consoleHas(list[0], "正在保存存档并停止服务器") {
		t.Fatalf("只读安装必须在停服前返回：%v %s", err, list[0].Status())
	}
}
