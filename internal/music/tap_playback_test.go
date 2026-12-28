package music

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// 在 synctest 内运行实际的采集循环。等待 goroutine 阻塞后才检查资源和帧通道。
func runTapLoop(s *tapSession) {
	stop := make(chan struct{})
	s.c.stop = func() { close(stop) }
	go s.run(stop)
	synctest.Wait()
}

func advanceTap(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func playingSession(t *testing.T) (*tapSession, *atomic.Bool) {
	t.Helper()
	s := testTapSession()
	var playing atomic.Bool
	playing.Store(true)
	s.snapshot = func(p tapProcess) ([]tapMember, error) {
		if !playing.Load() {
			return nil, nil
		}
		return []tapMember{{p, 42}}, nil
	}
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	return s, &playing
}

func TestTapWaitForOutput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, playing := playingSession(t)
		closed := 0
		s.input.close = func() error { closed++; return nil }
		s.c.info.Warning = tapSilenceWarning
		s.c.frames <- Frame{Seq: 0}
		playing.Store(false)
		runTapLoop(s)
		defer s.c.Stop()
		advanceTap(5 * time.Second)
		if s.input != nil || s.conv != nil || closed != 1 || s.c.Info().Warning != "" {
			t.Fatalf("等待时未清理，关闭次数 %d，警告 %q", closed, s.c.Info().Warning)
		}
		select {
		case <-s.c.Done():
			t.Fatalf("暂停结束了采集，%v", s.c.Err())
		case _, ok := <-s.c.Frames():
			t.Fatalf("等待时帧通道不应可读，通道开启 %v", ok)
		default:
		}
	})
}

func TestTapResumeAfterPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, playing := playingSession(t)
		old := s.input.ring
		publishPacket(old, 1, FrameSamples+1, 4)
		runTapLoop(s)
		defer s.c.Stop()
		advanceTap(10 * time.Millisecond)
		if len(s.c.frames) != 1 || (<-s.c.frames).Seq != 0 {
			t.Fatal("缺少暂停前的首帧")
		}
		playing.Store(false)
		advanceTap(3 * time.Second)
		playing.Store(true)
		advanceTap(100 * time.Millisecond)
		if s.input == nil || s.input.ring == old || len(s.c.frames) != 0 {
			t.Fatalf("恢复时未重新创建输入或残留旧帧，%v", s.c.Err())
		}
		publishPacket(s.input.ring, 2, FrameSamples, 8)
		advanceTap(10 * time.Millisecond)
		if len(s.c.frames) != 1 {
			t.Fatal("未交付恢复后的首帧")
		}
		if f := <-s.c.frames; f.Seq != 1 || f.Samples[0] != 8 {
			t.Fatalf("恢复后序号或采样不符 %d/%d", f.Seq, f.Samples[0])
		}
	})
}

func TestTapExitWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, playing := playingSession(t)
		var exited atomic.Bool
		s.lookup = func(uint32) (tapProcess, error) {
			if exited.Load() {
				return tapProcess{}, ErrProcessExited
			}
			return s.target, nil
		}
		playing.Store(false)
		runTapLoop(s)
		defer s.c.Stop()
		advanceTap(300 * time.Millisecond)
		exited.Store(true)
		advanceTap(100 * time.Millisecond)
		select {
		case <-s.c.Done():
			if !errors.Is(s.c.Err(), ErrProcessExited) {
				t.Fatalf("等待中退出的错误为 %v", s.c.Err())
			}
		default:
			t.Fatal("等待期间没有检查进程退出")
		}
	})
}

// 用设备通知使正在协商的输入失效，记录创建、释放顺序，确保重试期间没有交付。
func changingDevice(t *testing.T, changes int32) (*tapSession, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	s, _ := playingSession(t)
	atomic.StoreUint32(&s.input.ring.invalid, 1)
	create := s.open
	var opened, closed atomic.Int32
	s.open = func(m []tapMember) (*tapInput, error) {
		if opened.Load() != closed.Load() {
			t.Error("新输入打开时上次资源尚未释放")
		}
		in, err := create(m)
		attempt := opened.Add(1)
		in.close = func() error { closed.Add(1); return nil }
		publishPacket(in.ring, 1, FrameSamples, 7)
		if attempt <= changes {
			atomic.StoreUint32(&in.ring.invalid, 1)
		}
		return in, err
	}
	runTapLoop(s)
	return s, &opened, &closed
}

func TestTapDeviceSettles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, opened, closed := changingDevice(t, 2)
		defer s.c.Stop()
		advanceTap(200 * time.Millisecond)
		if opened.Load() != 2 || closed.Load() != 2 || s.c.Stats().Frames != 0 {
			t.Fatalf("两次变化后应等待重试，打开 %d，关闭 %d，错误 %v", opened.Load(), closed.Load(), s.c.Err())
		}
		advanceTap(10 * time.Millisecond)
		if opened.Load() != 3 || closed.Load() != 2 || s.input == nil || len(s.c.frames) != 0 {
			t.Fatal("设备稳定后没有正常重建或交付了旧帧")
		}
		publishPacket(s.input.ring, 2, FrameSamples, 9)
		advanceTap(10 * time.Millisecond)
		if len(s.c.frames) != 1 || (<-s.c.frames).Samples[0] != 9 {
			t.Fatal("设备稳定后没有交付新帧")
		}
	})
}

func TestTapDeviceRetryTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, opened, closed := changingDevice(t, 100)
		defer s.c.Stop()
		// 第一个 5 毫秒采集周期发现失效，随后最多重试三秒。
		advanceTap(3*time.Second + 4*time.Millisecond)
		select {
		case <-s.c.Done():
			t.Fatalf("重试提前结束，%v", s.c.Err())
		default:
		}
		advanceTap(time.Millisecond)
		select {
		case <-s.c.Done():
			err := s.c.Err()
			if err == nil || !strings.Contains(err.Error(), "设备或格式") || opened.Load() != 30 || closed.Load() != opened.Load() || s.c.Stats().Frames != 0 {
				t.Fatalf("最后的错误或清理不符，打开 %d，关闭 %d，错误 %v", opened.Load(), closed.Load(), err)
			}
		default:
			t.Fatal("设备切换重试超过三秒")
		}
	})
}

func TestTapDeviceNotificationAfterRebuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := playingSession(t)
		atomic.StoreUint32(&s.input.ring.invalid, 1)
		create := s.open
		opened, closed := 0, 0
		s.open = func(m []tapMember) (*tapInput, error) {
			in, err := create(m)
			opened++
			in.close = func() error { closed++; return nil }
			// 设备通过了二次核验，但系统在首帧到达前又发出了格式通知。
			time.AfterFunc(time.Millisecond, func() { atomic.StoreUint32(&in.ring.invalid, 1) })
			return in, err
		}
		runTapLoop(s)
		defer s.c.Stop()
		advanceTap(3*time.Second + 5*time.Millisecond)
		select {
		case <-s.c.Done():
			if s.c.Err() == nil || opened < 2 || opened > 30 || closed != opened {
				t.Fatalf("异步通知重试次数或清理不符，打开 %d，关闭 %d，错误 %v", opened, closed, s.c.Err())
			}
		default:
			t.Fatal("异步通知不应重新计算三秒期限")
		}
	})
}

func TestTapStopDuringDeviceRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, opened, closed := changingDevice(t, 10)
		advanceTap(10 * time.Millisecond)
		start := time.Now()
		if err := s.c.Stop(); err != nil || time.Since(start) > 0 || opened.Load() != 1 || closed.Load() != 1 {
			t.Fatalf("主动停止不能等待下次重试，错误 %v", err)
		}
	})
}

func TestTapLateDeviceOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := playingSession(t)
		atomic.StoreUint32(&s.input.ring.invalid, 1)
		create := s.open
		closed := false
		s.open = func(m []tapMember) (*tapInput, error) {
			time.Sleep(3*time.Second + time.Millisecond)
			in, err := create(m)
			in.close = func() error { closed = true; return nil }
			return in, err
		}
		if err := s.step(false); err == nil || !closed || s.input != nil {
			t.Fatalf("超时后不能接收迟到的采集流，错误 %v", err)
		}
	})
}

func TestTapChangeDoesNotRetryIdentityFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := testTapSession()
		create := s.open
		failure := errors.New("不能核验身份")
		attempts, closed := 0, 0
		s.open = func(m []tapMember) (*tapInput, error) {
			attempts++
			in, err := create(m)
			atomic.StoreUint32(&in.ring.invalid, 1)
			in.close = func() error { closed++; return nil }
			s.snapshot = func(tapProcess) ([]tapMember, error) { return nil, failure }
			return in, err
		}
		start := time.Now()
		if err := s.rebuild(); !errors.Is(err, failure) || attempts != 1 || closed != 1 || time.Since(start) != 0 {
			t.Fatalf("身份核验失败后不应重试，打开 %d，关闭 %d，错误 %v", attempts, closed, err)
		}
	})
}

// 浏览器恰好在重建期间新增辅助进程时，核对两次的成员不同。应重试并采用新的成员，不能结束采集。
func TestTapMembersChangeDuringRebuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := testTapSession()
		one := []tapMember{{s.target, 42}}
		two := append(slices.Clone(one), tapMember{tapProcess{pid: s.target.pid + 1, parent: s.target.pid, started: s.target.started + 1}, 43})
		scans := 0
		s.snapshot = func(tapProcess) ([]tapMember, error) {
			if scans++; scans == 1 {
				return one, nil
			}
			return two, nil
		}
		create := s.open
		opened, closed := 0, 0
		s.open = func(m []tapMember) (*tapInput, error) {
			in, err := create(m)
			opened++
			in.close = func() error { closed++; return nil }
			return in, err
		}
		if err := s.rebuild(); err != nil || opened != 2 || closed != 1 || !slices.Equal(s.members, two) {
			t.Fatalf("成员变化后应重试一次，打开 %d，关闭 %d，成员 %v，错误 %v", opened, closed, s.members, err)
		}
		_ = s.close()
	})
}
