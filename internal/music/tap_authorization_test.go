package music

import (
	"errors"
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
	feedTap(t, s, 30, 0)
	if s.input == reopened {
		t.Fatal("恢复声音后重试间隔未复位")
	}
	// 已经录到过声音，说明授权有效。之后暂停播放、更换设备都不应再提示授权。
	feedTap(t, s, 60, 0)
	if info := s.c.Info(); info.Warning != "" || info.WarningCode != "" {
		t.Fatalf("录到过声音后，播放器静音不应提示授权，%+v", info)
	}
	if err := s.rebuild(); err != nil {
		t.Fatal(err)
	}
	feedTap(t, s, 30, 0)
	if info := s.c.Info(); info.Warning != "" || info.WarningCode != "" {
		t.Fatalf("更换输入后仍应记得录到过声音，%+v", info)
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
