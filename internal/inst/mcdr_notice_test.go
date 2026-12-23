package inst

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readDismissed(t *testing.T, p string) (bool, bool) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		return false, false
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.MCDRNoticeDismissed, true
}

// 关掉 MCDR 提示不走 UseWorldInstance：换地图这类任务占着世界时也能关，存进 instance.json。
func TestDismissMCDRNoticeWhileWorldHeld(t *testing.T) {
	m, dir := tempInstance(t)
	release, err := m.BeginWorldChange("s", "换地图")
	if err != nil {
		t.Fatal(err)
	}
	err = m.DismissMCDRNotice("s")
	release()
	if err != nil {
		t.Fatalf("世界被占着时也应能关：%v", err)
	}
	if v, ok := readDismissed(t, filepath.Join(dir, "instance.json")); !ok || !v {
		t.Fatalf("instance.json 里应记下 mcdrNoticeDismissed：存在 %v，值 %v", ok, v)
	}
	if _, err := os.Stat(filepath.Join(dir, "run.bat")); !os.IsNotExist(err) {
		t.Fatalf("关提示不该写 run.bat：%v", err)
	}
	if err := m.DismissMCDRNotice("不存在"); err == nil {
		t.Fatal("服务器不存在时应报错")
	}
}

// 删除、移出列表占着位时不写 instance.json：不然移出列表改名成 .bak 以后，这里又写回一份，下次启动这台服务器又冒出来。
func TestDismissMCDRNoticeDuringDelete(t *testing.T) {
	m, dir := tempInstance(t)
	i, _ := m.Get("s")
	if err := m.saveInstance(i); err != nil { // 先有一份 instance.json，移出列表才有东西改名
		t.Fatal(err)
	}
	var hookErr error
	deleteHook = func() { hookErr = m.DismissMCDRNotice("s") }
	t.Cleanup(func() { deleteHook = nil })
	if err := m.Delete("s", false); err != nil {
		t.Fatal(err)
	}
	deleteHook = nil
	if hookErr == nil || !strings.Contains(hookErr.Error(), "删除") {
		t.Fatalf("删除占着位时应拒绝关提示：%v", hookErr)
	}
	if _, err := os.Stat(filepath.Join(dir, "instance.json")); !os.IsNotExist(err) {
		t.Fatalf("移出列表以后不该又冒出 instance.json：%v", err)
	}
	if v, ok := readDismissed(t, filepath.Join(dir, settingsBackup)); !ok || v {
		t.Fatalf("留底的 %s 应在、且没被改：存在 %v，值 %v", settingsBackup, ok, v)
	}
}
