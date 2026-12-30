package assistant

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// 同一批有一张读取卡和一张写操作卡。用脱敏和撤销通知分别暂停先到的一方。
func TestReadAndNewMessageHandoff(t *testing.T) {
	// 模拟桌面版的读取卡。服务版禁用本机文件读取，另有独立用例覆盖。
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	for _, first := range []string{"读取已开始", "消息已接受"} {
		t.Run(first, func(t *testing.T) {
			readFirst := first == "读取已开始"
			f, _, home, _ := newFileReadFixture(t)
			path := filepath.Join(home, "latest.log")
			if err := os.WriteFile(path, []byte("demo-file-content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			id := f.open(local)
			f.ai.queue(toolReply("", call{"read", "file_read", js(map[string]string{"path": path, "reason": "核对测试日志"})}, call{"write", "t_localw", "{}"}), textReply("已处理"))
			var pause atomic.Bool
			base := f.as.redact.Secrets
			f.as.redact.Secrets = func() []string {
				if pause.CompareAndSwap(true, false) {
					if err := f.as.Send(local, id, "另一窗口", false); ops.CodeOf(err) != 409 {
						t.Errorf("已决定的读取不应被新消息撤销：%v", err)
					}
				}
				return base()
			}
			if err := f.as.Send(local, id, "查看日志并修改", false); err != nil {
				t.Fatal(err)
			}
			v := waitCards(f, id)
			read := tool(v, "file_read")
			if read == nil || read.Proposal == nil {
				t.Fatal("没有读取确认卡")
			}
			decide := func() error { _, err := f.as.DecideFileRead(local, id, read.Proposal.ID, "once"); return err }
			if readFirst {
				pause.Store(true)
				if err := decide(); err != nil {
					t.Fatal(err)
				}
				if pause.Load() {
					t.Fatal("没有到达读取阶段")
				}
				if err := f.as.Send(local, id, "另一窗口", false); err != nil {
					t.Fatal(err)
				}
			} else {
				var notified bool
				f.reg.OnResolve(func(r ops.Resolution) {
					if r.Outcome != ops.OutCanceled {
						return
					}
					notified = true
					if err := decide(); ops.CodeOf(err) != 409 {
						t.Errorf("已接受消息后不能再批准旧读取：%v", err)
					}
				})
				if err := f.as.Send(local, id, "另一窗口", false); err != nil {
					t.Fatal(err)
				}
				if !notified {
					t.Fatal("缺少提案撤销通知")
				}
			}
			f.wait(id, nil)
			reqs := f.ai.requests()
			if len(reqs) != 2 || strings.Contains(string(reqs[1]), "demo-file-content") != readFirst {
				t.Error("交给 AI 的内容与实际读取结果不一致")
			}
		})
	}
}
