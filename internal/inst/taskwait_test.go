package inst

import (
	"testing"
	"time"

	"minedeck/internal/tasks"
)

// taskWaitLimit 测试里等一个后台任务（接管、导入、重新安装核心）结束、或者走到要停的那一步，最多等多久。给得宽：任务真卡住照样报，
// 机器忙（整仓的测试一起跑）时不误报。以前各处各给 5 到 15 秒，接管那条用例在 5 秒上挂过好几次（原因见 install_test.go 的 TestMain）。
const taskWaitLimit = 60 * time.Second

// waitTask 等任务结束，返回结束时的快照。等不到就报错，带上各步骤的状态和任务日志，看得出卡在哪一步。
// 每毫秒看一次：有的用例一看到结束就查收尾做完了没有（半成品删了、占位放了），看得勤才抓得到「先标结束、后收尾」。
func waitTask(t *testing.T, m *Manager, id string) tasks.Snapshot {
	t.Helper()
	tk := m.Tasks.Get(id)
	if tk == nil {
		t.Fatalf("找不到任务 %s", id)
	}
	deadline := time.Now().Add(taskWaitLimit)
	for {
		s := tk.Snapshot()
		if s.Ended {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待任务 %s 结束超时（%v）：steps=%+v log=%q", id, taskWaitLimit, s.Steps, s.Log)
		}
		time.Sleep(time.Millisecond)
	}
}
