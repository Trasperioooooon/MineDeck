package music

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// 每批送入 100 毫秒单声道数据，沿用真实采集循环的进程扫描周期。
func feedTap(t *testing.T, s *tapSession, batches int, sample byte) {
	t.Helper()
	for range batches {
		if !publishPacket(s.input.ring, 1, 4800, sample) {
			t.Fatal("环形缓冲已满")
		}
		if err := s.step(true); err != nil {
			t.Fatal(err)
		}
		for len(s.c.frames) > 0 {
			if f := <-s.c.frames; sample == 0 && PeakOf(f.Samples) != 0 {
				t.Fatal("静音期间交付了非零采样")
			}
		}
	}
}

func TestTapAuthorizationRecovery(t *testing.T) {
	s := testTapSession()
	s.c.info.Program = "音乐"
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	defer s.close()
	old := s.input
	feedTap(t, s, 29, 0)
	if s.input != old || s.c.Info().WarningCode != "" {
		t.Fatal("连续静音不足三秒时不应重建或警告")
	}
	feedTap(t, s, 1, 0)
	if s.input == old || s.c.Info().WarningCode != WarningZeroSamples {
		t.Fatal("授权后原输入持续交付静音，应重建并保留提示")
	}
	// 同一帧通道继续交付，恢复后下一次静音从三秒开始计时。
	reopened := s.input
	publishPacket(reopened.ring, 2, FrameSamples, 9)
	if err := s.step(true); err != nil || len(s.c.frames) != 1 {
		t.Fatalf("恢复后没有交付首帧，%v", err)
	}
	if f := <-s.c.Frames(); f.Samples[0] != 9 || f.Seq != 150 {
		t.Fatalf("恢复后采样或帧序号不符，%d/%d", f.Samples[0], f.Seq)
	}
	if info := s.c.Info(); info.Program != "音乐" || info.Warning != "" || info.WarningCode != "" {
		t.Fatalf("恢复后程序名或警告不符，%+v", info)
	}
	// 已经录到过声音，说明授权有效。之后的静音来自播放器，不重建输入，也不再提示授权。
	feedTap(t, s, 600, 0)
	if info := s.c.Info(); s.input != reopened || info.Warning != "" || info.WarningCode != "" {
		t.Fatalf("录到过声音后，播放器静音不应重建或提示授权，%+v", info)
	}
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	reopened = s.input
	feedTap(t, s, 60, 0)
	if info := s.c.Info(); s.input != reopened || info.Warning != "" || info.WarningCode != "" {
		t.Fatalf("更换输入后仍应记得录到过声音，%+v", info)
	}
}

// 第一次打开只有静音，之后系统拒绝重新打开，直到 denied 改为 false。
func deniedSession(t *testing.T) (s *tapSession, playing, denied *atomic.Bool, attempts *atomic.Int32) {
	t.Helper()
	s, playing = playingSession(t)
	denied, attempts = new(atomic.Bool), new(atomic.Int32)
	denied.Store(true)
	create := s.open
	s.open = func(m []tapMember) (*tapInput, error) {
		attempts.Add(1)
		if denied.Load() {
			return nil, errors.New("Core Audio 拒绝")
		}
		return create(m)
	}
	return s, playing, denied, attempts
}

func checkWaiting(t *testing.T, s *tapSession, attempts *atomic.Int32, want int32, code, when string) {
	t.Helper()
	select {
	case <-s.c.Done():
		t.Fatalf("%s，不应结束广播，%v", when, s.c.Err())
	default:
	}
	if info := s.c.Info(); attempts.Load() != want || info.WarningCode != code {
		t.Fatalf("%s，应打开 %d 次、提示 %q，实际 %d 次，%+v", when, want, code, attempts.Load(), info)
	}
}

func checkConnected(t *testing.T, s *tapSession, when string) {
	t.Helper()
	if s.input == nil {
		t.Fatalf("%s，没有接上", when)
	}
	publishPacket(s.input.ring, 2, FrameSamples, 9)
	advanceTap(10 * time.Millisecond)
	if len(s.c.frames) != 1 || s.c.Info().WarningCode != "" {
		t.Fatalf("%s，没有交付声音或仍在提示，%+v", when, s.c.Info())
	}
}

// 拒绝授权后，重新打开输入可能直接失败。广播和提示都要保留，用户到系统设置里允许以后才能接上。
func TestTapReopenFailureKeepsBroadcast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, denied, attempts := deniedSession(t)
		feedTap(t, s, 30, 0)
		runTapLoop(s)
		defer s.c.Stop()
		start := time.Now()
		for i, seconds := range []int{6, 18, 42, 72, 102} { // 间隔依次为 6、12、24、30、30 秒
			due := start.Add(time.Duration(seconds) * time.Second)
			advanceTap(time.Until(due.Add(-500 * time.Millisecond)))
			checkWaiting(t, s, attempts, int32(i+1), WarningZeroSamples, "间隔未到")
			advanceTap(time.Until(due.Add(500 * time.Millisecond)))
			checkWaiting(t, s, attempts, int32(i+2), WarningZeroSamples, "到了下一个间隔")
		}
		denied.Store(false)
		advanceTap(31 * time.Second)
		checkConnected(t, s, "允许以后")
	})
}

// 用户常先暂停音乐，再去系统设置里允许。暂停时收起提示，恢复播放后马上再试，不等剩余的间隔。
func TestTapPauseDuringReopenWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, playing, denied, attempts := deniedSession(t)
		feedTap(t, s, 30, 0)
		runTapLoop(s)
		defer s.c.Stop()
		checkWaiting(t, s, attempts, 1, WarningZeroSamples, "第一次重新打开失败")
		playing.Store(false)
		advanceTap(time.Minute)
		checkWaiting(t, s, attempts, 1, "", "暂停播放")
		playing.Store(true)
		advanceTap(200 * time.Millisecond)
		checkWaiting(t, s, attempts, 2, WarningZeroSamples, "没有允许就恢复播放")
		playing.Store(false)
		advanceTap(200 * time.Millisecond)
		denied.Store(false)
		playing.Store(true)
		advanceTap(200 * time.Millisecond)
		checkConnected(t, s, "允许以后恢复播放")
	})
}

// 还没有录到声音时换耳机、播放器增减辅助进程，同样要容忍打开失败。已经在出声的广播仍按原规则结束。
func TestTapChangeWithoutAuthorization(t *testing.T) {
	for _, device := range []bool{true, false} {
		for _, heard := range []bool{false, true} {
			synctest.Test(t, func(t *testing.T) {
				s, _, denied, attempts := deniedSession(t)
				var object atomic.Uint32
				object.Store(42)
				s.snapshot = func(p tapProcess) ([]tapMember, error) { return []tapMember{{p, object.Load()}}, nil }
				s.heard = heard
				ring := s.input.ring
				runTapLoop(s)
				defer s.c.Stop()
				if device {
					atomic.StoreUint32(&ring.invalid, 1)
				} else {
					object.Store(43)
				}
				advanceTap(200 * time.Millisecond)
				if heard {
					select {
					case <-s.c.Done():
						if s.c.Err() == nil {
							t.Fatal("应保留打开失败的原因")
						}
					default:
						t.Fatal("已经授权的广播打开失败后应结束")
					}
					return
				}
				checkWaiting(t, s, attempts, 1, WarningZeroSamples, "变化后打开失败")
				advanceTap(6 * time.Second)
				checkWaiting(t, s, attempts, 2, WarningZeroSamples, "到了下一个间隔")
				denied.Store(false)
				advanceTap(12 * time.Second)
				checkConnected(t, s, "允许以后")
			})
		}
	}
}

// 旧输入没有关闭成功时不能再打开新的，照常结束采集。
func TestTapReopenStopsWhenCloseFails(t *testing.T) {
	s := testTapSession()
	create := s.open
	opened := 0
	failure := errors.New("设备没有停止")
	s.open = func(m []tapMember) (*tapInput, error) {
		opened++
		in, err := create(m)
		in.close = func() error { return failure }
		return in, err
	}
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	feedTap(t, s, 29, 0)
	publishPacket(s.input.ring, 1, 4800, 0)
	if err := s.step(true); err == nil || !strings.Contains(err.Error(), failure.Error()) || opened != 1 {
		t.Fatalf("关闭失败后不应重试，已打开 %d 次，错误 %v", opened, err)
	}
}

// 目标退出时照常结束，不能因为等待重试而留着广播。
func TestTapReopenStopsWhenTargetExits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := playingSession(t)
		s.open = func([]tapMember) (*tapInput, error) { return nil, errors.New("Core Audio 拒绝") }
		lookup := s.lookup
		var exited atomic.Bool
		s.lookup = func(pid uint32) (tapProcess, error) {
			if exited.Load() {
				return tapProcess{}, ErrProcessExited
			}
			return lookup(pid)
		}
		feedTap(t, s, 30, 0)
		runTapLoop(s)
		advanceTap(time.Second)
		exited.Store(true)
		advanceTap(200 * time.Millisecond)
		select {
		case <-s.c.Done():
			if !errors.Is(s.c.Err(), ErrProcessExited) {
				t.Fatal(s.c.Err())
			}
		default:
			t.Fatal("目标退出后没有结束")
		}
	})
}

// 用户考虑系统询问的时间不计入重试期限，期间设备或发声进程变化后仍要重试。
func TestTapSlowAuthorizationThenChange(t *testing.T) {
	for _, running := range []bool{false, true} { // 首次启动，以及广播中设备失效后重新打开
		synctest.Test(t, func(t *testing.T) {
			s := testTapSession()
			create := s.open
			if running {
				if err := s.rebuild(); err != nil {
					t.Fatal(err)
				}
				atomic.StoreUint32(&s.input.ring.invalid, 1)
			}
			opened, closed := 0, 0
			s.open = func(m []tapMember) (*tapInput, error) {
				in, err := create(m)
				if opened++; opened == 1 {
					time.Sleep(30 * time.Second)
					atomic.StoreUint32(&in.ring.invalid, 1)
				}
				in.close = func() error { closed++; return nil }
				return in, err
			}
			if err := s.rebuild(); err != nil || opened != 2 || closed != 1 {
				t.Fatalf("广播中 %v，允许得慢也应重试成功，打开 %d，关闭 %d，错误 %v", running, opened, closed, err)
			}
			_ = s.close()
		})
	}
}

func TestTapAuthorizationSilenceBackoff(t *testing.T) {
	s := testTapSession()
	create := s.open
	opened, closed := 0, 0
	s.open = func(m []tapMember) (*tapInput, error) {
		if opened != closed || len(m) != 1 || m[0].process != s.target {
			t.Fatal("重建时旧输入未关闭或更改了目标进程")
		}
		opened++
		in, err := create(m)
		in.close = func() error { closed++; return nil }
		return in, err
	}
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	for i, seconds := range []int{3, 6, 12, 24, 30, 30} {
		feedTap(t, s, seconds*10-1, 0)
		if opened != i+1 || i > 0 && s.c.Info().WarningCode != WarningZeroSamples {
			t.Fatalf("提前重试或警告消失，已打开 %d 次", opened)
		}
		feedTap(t, s, 1, 0)
		if info := s.c.Info(); opened != i+2 || info.Warning != tapSilenceWarning || info.WarningCode != WarningZeroSamples {
			t.Fatalf("连续静音 %d 秒后重建或警告不符，已打开 %d 次，%+v", seconds, opened, info)
		}
	}
	s.snapshot = func(tapProcess) ([]tapMember, error) { return nil, nil }
	if err := s.step(true); !errors.Is(err, errNoOutput) || s.input != nil || opened != closed || s.c.Info().WarningCode != "" {
		t.Fatalf("暂停播放未清理资源和警告，%v", err)
	}
}

func TestTapStopDuringAuthorizationRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := playingSession(t)
		create := s.open
		allowed := make(chan struct{})
		closed := 0
		s.open = func(m []tapMember) (*tapInput, error) {
			<-allowed
			in, err := create(m)
			in.close = func() error { closed++; return nil }
			return in, err
		}
		feedTap(t, s, 29, 0)
		publishPacket(s.input.ring, 1, 4800, 0)
		runTapLoop(s)
		advanceTap(100 * time.Millisecond)
		if s.input != nil {
			t.Fatal("未进入重建")
		}
		if err := s.c.Stop(); err != nil {
			t.Fatal(err)
		}
		close(allowed)
		synctest.Wait()
		if closed != 1 || len(s.c.frames) > 0 {
			t.Fatalf("迟到的输入未释放或仍有帧，关闭次数 %d", closed)
		}
	})
}
