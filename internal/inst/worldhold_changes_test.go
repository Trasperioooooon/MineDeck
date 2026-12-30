package inst

import "testing"

// WorldChanges 每占上一次位加一：直接占位的在占上时算，换地图的意图要到升级成占位（Change）才算。
// 没占上的、已经占着又调一次 Change 的不算。别处靠它判断早先为这台服务器记下的东西还作不作数。
func TestWorldChangesCountsEveryHold(t *testing.T) {
	m, _ := tempInstance(t)
	i, _ := m.Get("s")
	if n := i.WorldChanges(); n != 0 {
		t.Fatalf("一开始应为 0：%d", n)
	}
	release, err := m.BeginWorldChangeInstance(i, "还原备份")
	if err != nil {
		t.Fatal(err)
	}
	if n := i.WorldChanges(); n != 1 {
		t.Errorf("占上一次位应为 1：%d", n)
	}
	if _, err := m.BeginWorldChangeInstance(i, "换回旧地图"); err == nil {
		t.Fatal("测试自己没摆对：已经占着，不该再占得上")
	}
	if n := i.WorldChanges(); n != 1 {
		t.Errorf("没占上的不算：%d", n)
	}
	release()

	w, err := m.BeginWorldIntentInstance(i, "准备换地图")
	if err != nil {
		t.Fatal(err)
	}
	if n := i.WorldChanges(); n != 1 {
		t.Errorf("只有意图、还没占位时不算：%d", n)
	}
	if err := w.Change(); err != nil {
		t.Fatal(err)
	}
	if err := w.Change(); err != nil {
		t.Fatal(err)
	}
	if n := i.WorldChanges(); n != 2 {
		t.Errorf("意图升级成占位算一次，再调一次不重复算：%d", n)
	}
	w.Release()
}
