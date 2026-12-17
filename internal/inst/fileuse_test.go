package inst

import (
	"strings"
	"testing"
)

// 文件管理的「修改文件」登记和别的占着服务器的任务互斥（方案 docs/计划/2026-12-16-文件管理.md 第四节「和正在跑的任务互斥」）：
// 登记着的时候换地图、还原、删除、打包交接包都开始不了；反过来它们进行中时登记不上。登记不挡启动（WorldBusy 是空的）。

// 登记着「修改文件」：换地图的占位、换地图的意图、打包、删除都占不上，原因说是在修改文件；保存设置这类登记照常能叠。
// 放掉以后都能占上。
func TestFilesUseBlocksOtherTasks(t *testing.T) {
	m, _ := tempInstance(t)
	i, _ := m.Get("s")
	release, err := m.UseFilesInstance(i)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.BeginWorldChangeInstance(i, "还原备份"); err == nil || !strings.Contains(err.Error(), FilesUse) {
		t.Errorf("修改文件时还原、换地图不该占得上位，原因要说是修改文件：%v", err)
	}
	if _, err := m.BeginWorldChangeInstance(i, FilesJarHold); err == nil {
		t.Error("修改文件时文件管理自己的维护位也占不上（两个写不同时动）")
	}
	if _, err := m.BeginWorldIntentInstance(i, "换图"); err == nil || !strings.Contains(err.Error(), FilesUse) {
		t.Errorf("修改文件时换地图的意图登记不上：%v", err)
	}
	if _, ok := m.BeginPackingInstance(i); ok {
		t.Error("修改文件时不该打包交接包（写到一半的文件会被打进包里）")
	}
	if err := m.Delete("s", false); err == nil {
		t.Error("修改文件时不该删得掉")
	}
	if why := m.WorldBusy("s"); why != "" {
		t.Errorf("修改文件不挡启动：WorldBusy 应当是空的：%q", why)
	}
	if why := m.FilesBusy("s"); why != "" {
		t.Errorf("别的文件管理操作照常能做：%q", why)
	}
	other, err := m.UseWorld("s", "保存设置")
	if err != nil {
		t.Fatalf("修改文件时照常能保存设置：%v", err)
	}
	other()
	second, err := m.UseFilesInstance(i)
	if err != nil {
		t.Fatalf("两个文件管理的写可以同时登记：%v", err)
	}
	release()
	release() // 放两次只算一次
	if _, ok := m.BeginPackingInstance(i); ok {
		t.Error("还有一个登记没撤，仍然不能打包")
	}
	second()
	if got := m.WorldUsers("s"); got != "" {
		t.Errorf("都撤掉以后不该还登记着：%q", got)
	}

	pack, ok := m.BeginPackingInstance(i)
	if !ok {
		t.Fatal("撤掉登记以后应当能打包")
	}
	pack()
	hold, err := m.BeginWorldChangeInstance(i, "还原备份")
	if err != nil {
		t.Fatalf("撤掉登记以后应当能占位：%v", err)
	}
	hold()
}

// 反过来：占位（换地图、还原、删插件……）、换地图的意图、打包交接包、没走完的换地图记录进行中时，「修改文件」登记不上，
// FilesBusy 给出原因（界面据此把改动的按钮灰掉）；完成以后登记得上。
func TestFilesUseRefusedWhileBusy(t *testing.T) {
	m, _ := tempInstance(t)
	i, _ := m.Get("s")

	hold, err := m.BeginWorldChangeInstance(i, "还原备份")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UseFilesInstance(i); err == nil || !strings.Contains(err.Error(), "还原备份") {
		t.Errorf("还原备份时登记不上，原因要说出来：%v", err)
	}
	if why := m.FilesBusy("s"); !strings.Contains(why, "还原备份") {
		t.Errorf("FilesBusy 应当说正在还原备份：%q", why)
	}
	hold()

	w, err := m.BeginWorldIntentInstance(i, "准备换地图")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UseFilesInstance(i); err == nil {
		t.Error("换地图的意图登记着时不该能修改文件")
	}
	if why := m.FilesBusy("s"); !strings.Contains(why, "准备换地图") {
		t.Errorf("FilesBusy 应当说正在准备换地图：%q", why)
	}
	w.Release()

	pack, ok := m.BeginPackingInstance(i)
	if !ok {
		t.Fatal("应当能打包")
	}
	if _, err := m.UseFilesInstance(i); err == nil || !strings.Contains(err.Error(), "打包") {
		t.Errorf("打包交接包时登记不上：%v", err)
	}
	if why := m.FilesBusy("s"); !strings.Contains(why, "打包") {
		t.Errorf("FilesBusy 应当说正在打包：%q", why)
	}
	pack()

	m.SetWorldBlock("s", "上次换地图没有完成（测试）")
	if _, err := m.UseFilesInstance(i); err == nil || !strings.Contains(err.Error(), "上次换地图没有完成") {
		t.Errorf("被封锁时登记不上：%v", err)
	}
	m.SetWorldBlock("s", "")

	if why := m.FilesBusy("s"); why != "" {
		t.Errorf("都完成以后 FilesBusy 应当是空的：%q", why)
	}
	release, err := m.UseFilesInstance(i)
	if err != nil {
		t.Fatalf("都完成以后应当登记得上：%v", err)
	}
	release()
}

// 文件管理占维护位：要求已停止；改存档的（FilesWorldHold）做完清掉 WorldFrom，只改 jar 的（FilesJarHold）不清。
// 删掉以后又新建的同名服务器，拿着旧对象登记不上。
func TestFilesHoldsAndWorldFrom(t *testing.T) {
	m, _ := tempInstance(t)
	i, _ := m.Get("s")
	i.WorldFrom = &WorldFrom{Backup: "b.zip", At: "2026-12-16 09:00:00"}

	jar, err := m.BeginWorldChangeInstance(i, FilesJarHold)
	if err != nil {
		t.Fatal(err)
	}
	if why := m.WorldBusy("s"); why == "" {
		t.Error("占着维护位时不能启动（WorldBusy 不空）")
	}
	jar()
	if i.WorldFromSnapshot() == nil {
		t.Error("只改 jar 不清 WorldFrom")
	}
	world, err := m.BeginWorldChangeInstance(i, FilesWorldHold)
	if err != nil {
		t.Fatal(err)
	}
	world()
	if i.WorldFromSnapshot() != nil {
		t.Error("改过存档以后 WorldFrom 应当清掉")
	}

	i.state = "running"
	if _, err := m.BeginWorldChangeInstance(i, FilesJarHold); err == nil {
		t.Error("开着的服务器占不上文件管理的维护位")
	}
	i.state = "stopped"

	stale := &Instance{Settings: Settings{Name: "s"}, Dir: i.Dir, Console: newConsole()}
	if _, err := m.UseFilesInstance(stale); err == nil || !strings.Contains(err.Error(), "重新创建") {
		t.Errorf("不是列表里的那个对象时登记不上：%v", err)
	}
	if _, err := m.UseFilesInstance(nil); err == nil {
		t.Error("nil 登记不上")
	}
}
