package assistant

import (
	"testing"
	"time"

	"minedeck/internal/ai"
)

// 共用一个中转地址和模型的两个账户也必须隔离会话。
func TestProfileSwitchDuringChat(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	before := f.svc.Current()
	release := make(chan struct{})
	f.ai.mu.Lock()
	f.ai.hold = release
	f.ai.mu.Unlock()
	f.ai.queue(textReply("第一条消息"))
	if err := f.as.Send(local, id, "测试", false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(f.ai.requests()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(f.ai.requests()) == 0 {
		close(release)
		t.Fatal("没有收到聊天请求")
	}
	after, err := f.svc.SaveProfile(ai.ProfilePatch{Preset: &before.Preset, Protocol: &before.Protocol, BaseURL: &before.BaseURL, Model: &before.Model, Activate: true})
	close(release)
	if err != nil || after.Active == before.ID {
		t.Fatal("未切换到另一项")
	}
	if v := f.wait(id, nil); v.Stale == "" {
		t.Fatal("地址相同的不同配置不应共用会话")
	}
	if err := f.as.Send(local, id, "第二条消息", false); err == nil || len(f.ai.requests()) != 1 {
		t.Fatal("旧会话发给了另一家")
	}
	if _, err := f.svc.UseProfile(before.ID); err != nil {
		t.Fatal(err)
	}
	if v := f.wait(id, nil); v.Stale != "" {
		t.Fatal("切回原配置应可继续会话")
	}
	f.ai.queue(textReply("继续"))
	if err := f.as.Send(local, id, "继续", false); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	if len(f.ai.requests()) != 2 {
		t.Fatal("切回后没有继续对话")
	}
}
