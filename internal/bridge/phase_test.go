package bridge

import (
	"runtime"
	"testing"
)

// State 在锁内读取 st.Phase，Send 判定能否入队时直接读取 phase。
// 状态读者能看到新阶段时，发帧端也要看到同一阶段。
func TestClientPhasePublication(t *testing.T) {
	c := &Client{}
	c.setPhase(PhaseConnecting, "")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10000 {
			c.setPhase(PhaseLive, "")
			c.setPhase(PhaseRetrying, "")
		}
	}()
	for {
		// 持锁比较，排除在两次读取之间恰好开始下一次状态转换的情形。
		c.mu.Lock()
		visible, sender := c.st.Phase, c.phase.Load()
		c.mu.Unlock()
		if visible != sender {
			<-done
			t.Fatalf("状态页看到 %q，发送端仍为 %q", visible, sender)
		}
		select {
		case <-done:
			return
		default:
			runtime.Gosched()
		}
	}
}
