package music

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

func testTapSession() *tapSession {
	p := tapProcess{pid: 20, parent: 1, started: 100}
	stop := make(chan struct{})
	return &tapSession{
		c:        &Capture{frames: make(chan Frame, 2), done: make(chan struct{}), stop: func() { close(stop) }},
		target:   p,
		lookup:   func(uint32) (tapProcess, error) { return p, nil },
		snapshot: func(tapProcess) ([]tapMember, error) { return []tapMember{{p, 42}}, nil },
		open: func([]tapMember) (*tapInput, error) {
			return &tapInput{ring: &tapRing{}, format: sampleFormat{Channels: 1, Rate: 48000, Bits: 16}, close: func() error { return nil }}, nil
		},
	}
}

func TestTapRebuildOrder(t *testing.T) {
	s := testTapSession()
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	previous := s.input.ring
	publishPacket(previous, 1, FrameSamples+1, 1)
	if err := s.drain(); err != nil {
		t.Fatal(err)
	}
	publishPacket(previous, 2, FrameSamples, 2)
	atomic.StoreUint32(&previous.invalid, 1)
	if err := s.drain(); err != nil || len(s.c.frames) != 1 {
		t.Fatal("格式失效后仍在交付")
	}
	var steps []string
	s.input.close = func() error {
		if len(s.c.frames) != 0 {
			t.Fatal("停流前未丢弃已排队的帧")
		}
		steps = append(steps, "关闭")
		return nil
	}
	s.snapshot = func(p tapProcess) ([]tapMember, error) {
		steps = append(steps, "核验")
		return []tapMember{{p, 43}}, nil
	}
	create := s.open
	s.open = func(m []tapMember) (*tapInput, error) {
		steps = append(steps, "打开")
		in, err := create(m)
		publishPacket(in.ring, 3, FrameSamples, 3)
		return in, err
	}
	if err := s.step(false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(steps, []string{"关闭", "核验", "打开", "核验"}) {
		t.Fatalf("重建顺序 %v", steps)
	}
	if len(s.conv.pending) != 0 || s.input.ring.next() != nil {
		t.Fatal("新设备仍有积压数据")
	}
	publishPacket(s.input.ring, 4, FrameSamples, 4)
	if err := s.drain(); err != nil || len(s.c.frames) != 1 {
		t.Fatalf("恢复后未交付，%v", err)
	}
	if f := <-s.c.frames; f.Seq != 1 || f.Samples[0] != 4 {
		t.Fatalf("序号或首个采样错误 %d/%d", f.Seq, f.Samples[0])
	}
}

func TestTapChildChanges(t *testing.T) {
	s := testTapSession()
	tree := processTree{20: s.target, 21: {21, 20, 120}, 22: {22, 21, 130}}
	outputs := map[uint32]uint32{20: 42}
	s.lookup = func(pid uint32) (tapProcess, error) { return tree[pid], nil }
	s.snapshot = func(p tapProcess) ([]tapMember, error) { return tree.members(p, outputs) }
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	old := s.input.ring
	outputs[22] = 43
	if err := s.step(true); err != nil || len(s.members) != 2 || s.input.ring == old {
		t.Fatalf("新子进程未纳入采集，%v", err)
	}
	old = s.input.ring
	publishPacket(old, 1, FrameSamples, 1)
	tree[21] = tapProcess{21, 1, 120}
	if err := s.step(false); err != nil || len(s.members) != 1 || s.input.ring == old || len(s.c.frames) > 0 {
		t.Fatalf("父链失效后仍在交付，%v", err)
	}
	delete(outputs, 20)
	if err := s.step(true); !errors.Is(err, errNoOutput) || s.input != nil {
		t.Fatalf("没有活动音源后仍保留 tap，%v", err)
	}
}

func TestTapSilentStreamAndQueue(t *testing.T) {
	s := testTapSession()
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	for range 150 {
		publishPacket(s.input.ring, 1, FrameSamples, 0)
		if err := s.step(false); err != nil {
			t.Fatal(err)
		}
	}
	if st := s.c.Stats(); st.Frames != 2 || st.Dropped != 148 || st.Packets != 150 || s.c.Info().Warning != tapSilenceWarning {
		t.Fatalf("静音和队列统计不符，%+v，%+v", st, s.c.Info())
	}
	publishPacket(s.input.ring, 2, FrameSamples, 1)
	if err := s.step(false); err != nil || s.c.Info().Warning != "" {
		t.Fatalf("恢复声音后应清除警告，%v", err)
	}
}

func TestTapFailsClosed(t *testing.T) {
	s := testTapSession()
	create := s.open
	closes := 0
	s.open = func(m []tapMember) (*tapInput, error) {
		if len(m) == 0 {
			t.Fatal("不得创建空 tap")
		}
		in, err := create(m)
		in.close = func() error { closes++; return nil }
		return in, err
	}
	s.snapshot = func(tapProcess) ([]tapMember, error) { return nil, nil }
	if err := s.rebuild(); !errors.Is(err, errNoOutput) {
		t.Fatal(err)
	}
	checked := false
	s.snapshot = func(p tapProcess) ([]tapMember, error) {
		if checked {
			return nil, ErrProcessExited
		}
		checked = true
		return []tapMember{{p, 42}}, nil
	}
	if err := s.rebuild(); !errors.Is(err, ErrProcessExited) {
		t.Fatal(err)
	}
	if err := s.close(); err != nil || closes != 1 || len(s.c.frames) != 0 {
		t.Fatal("二次核验失败后应只关闭一次且没有交付")
	}
}

func TestTapExitAndRepeatStop(t *testing.T) {
	for _, exit := range []bool{false, true} {
		s := testTapSession()
		if err := s.rebuild(); err != nil {
			t.Fatal(err)
		}
		var closed atomic.Int32
		s.input.close = func() error { closed.Add(1); return nil }
		stop := make(chan struct{})
		s.c.stop = func() { close(stop) }
		if exit {
			s.lookup = func(pid uint32) (tapProcess, error) { return tapProcess{pid: pid, started: 200}, nil }
			s.c.frames <- Frame{}
			publishPacket(s.input.ring, 1, FrameSamples, 1)
		}
		go s.run(stop)
		if exit {
			<-s.c.Done()
		}
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if err := s.c.Stop(); errors.Is(err, ErrProcessExited) != exit || !exit && err != nil {
					t.Errorf("Stop 返回 %v", err)
				}
			})
		}
		wg.Wait()
		if _, ok := <-s.c.Frames(); ok || closed.Load() != 1 || s.c.Stats().Frames != 0 {
			t.Fatal("退出后仍有帧或重复清理")
		}
	}
}
