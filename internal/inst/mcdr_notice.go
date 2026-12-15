package inst

import "errors"

// DismissMCDRNotice 用户在详情页头关掉 MCDR 提示：只把这台服务器 instance.json 里的 mcdrNoticeDismissed 记成 true。
//
// 不重写 run.bat，也不走 UseWorldInstance：还原备份、换地图这类任务占着世界时照样能关。那些任务收尾时存的是内存里这一份
// 设置，会带上这一项。只有删除、移出列表占着位时不写：那时 instance.json 正被改名或连文件夹一起删掉，再写一份，
// 这台服务器下次启动又会冒出来。
//
// 锁的顺序同 clearWorldFromHeld：先 procMu 后 m.mu。删除要拿着 procMu 才占得上位，所以从核对到存完盘这段时间它进不来；
// 核对时它已经占上了，就不写。
func (m *Manager) DismissMCDRNotice(name string) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	i.procMu.Lock()
	defer i.procMu.Unlock()
	m.mu.Lock()
	ours := m.insts[name] == i
	deleting := m.worldHold[name] == deleteHold
	m.mu.Unlock()
	if !ours {
		return errors.New("服务器已经删除或重新创建，请刷新后重试")
	}
	if deleting {
		return errors.New("这台服务器正在删除或移出列表")
	}
	if i.MCDRNoticeDismissed {
		return nil
	}
	i.MCDRNoticeDismissed = true
	if err := m.saveInstance(i); err != nil {
		i.MCDRNoticeDismissed = false
		return err
	}
	return nil
}
