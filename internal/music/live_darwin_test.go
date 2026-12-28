//go:build darwin && cgo

package music

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMacProcessOnly(t *testing.T) {
	if c := Detect(); c.CanSystem || c.Mode != 0 && (!c.CanProcess || c.Mode != ModeProcess || !strings.Contains(c.String(), "macOS")) {
		t.Fatal(c)
	}
	if _, err := ListDevices(); !errors.Is(err, errMacSystem) {
		t.Fatal(err)
	}
	if c, err := Start(Options{Mode: ModeSystem}); c != nil || !errors.Is(err, errMacSystem) {
		t.Fatal(err)
	}
	if _, err := openMacTap(nil); !errors.Is(err, errNoOutput) {
		t.Fatal(err)
	}
}

func TestMacProcessIdentity(t *testing.T) {
	pid := uint32(os.Getpid())
	p, err := macProcess(pid)
	if err != nil || p.pid != pid || p.started == 0 || p.parent != uint32(os.Getppid()) {
		t.Fatalf("无法取得当前进程身份，%v", err)
	}
	if q, err := macProcess(pid); err != nil || !p.matches(q) {
		t.Fatalf("进程身份不稳定，%v", err)
	}
}

func TestMacLiveCapture(t *testing.T) {
	id := os.Getenv("MINEDECK_MAC_AUDIO_PID")
	if id == "" {
		t.Skip("需要授权并设置 MINEDECK_MAC_AUDIO_PID 指向正在播放的测试程序")
	}
	pid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := ListSources()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, src := range sources {
		if src.PID == uint32(pid) && src.Playing && len(src.OutputPIDs) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("测试程序不在活动音源中")
	}
	c, err := Start(Options{Mode: ModeProcess, PID: uint32(pid)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok || len(f.Samples) != FrameSamples {
				t.Fatalf("采集提前结束或帧长异常，%v", c.Err())
			}
			if PeakOf(f.Samples) > 0 {
				if err := c.Stop(); err != nil {
					t.Fatal(err)
				}
				return
			}
		case <-timer.C:
			t.Fatalf("未收到非零采样，%+v，%+v", c.Info(), c.Stats())
		}
	}
}
