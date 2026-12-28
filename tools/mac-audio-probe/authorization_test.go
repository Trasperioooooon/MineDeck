package main

import (
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/music"
)

type authorizationStream struct {
	frames chan music.Frame
	stops  *atomic.Int32
}

func (s *authorizationStream) Frames() <-chan music.Frame { return s.frames }
func (s *authorizationStream) Stop() error                { s.stops.Add(1); return nil }

func TestAuthorizationAfterSilentAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var opens, stops atomic.Int32
		var r report
		err := r.waitForAuthorization(func() (probeStream, error) {
			if opens.Load() != stops.Load() {
				t.Error("上次预检尚未停止")
			}
			s := &authorizationStream{frames: make(chan music.Frame, 1), stops: &stops}
			var sample int16
			if opens.Add(1) == 6 {
				sample = 1
			}
			s.frames <- music.Frame{Samples: []int16{sample}}
			return s, nil
		})
		if err != nil || r.AuthorizationWait != 16.25 || stops.Load() != 6 || len(r.Checks) != 0 || r.AuthorizationDetail != "" {
			t.Fatalf("延迟授权后预检应成功且不计分，等待 %.3f 秒，停止 %d 次，%v", r.AuthorizationWait, stops.Load(), err)
		}
	})
}

func TestAuthorizationTimeout(t *testing.T) {
	for _, slow := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := report{Started: time.Now()}
			var opens, stops atomic.Int32
			err := r.waitForAuthorization(func() (probeStream, error) {
				opens.Add(1)
				if slow {
					time.Sleep(95 * time.Second)
				}
				return &authorizationStream{frames: make(chan music.Frame), stops: &stops}, nil
			})
			r.finish(err)
			if !errors.Is(err, errAuthorizationTimeout) || r.AuthorizationWait != 90 || r.Passed || len(r.Checks) != 0 || !strings.Contains(r.Conclusion, permissionHint) {
				t.Fatalf("超时判定错误，%+v，%v", r, err)
			}
			time.Sleep(6 * time.Second)
			synctest.Wait()
			if stops.Load() != opens.Load() {
				t.Fatalf("预检打开 %d 次，停止 %d 次", opens.Load(), stops.Load())
			}
		})
	}
}

func TestProbeObservationsDoNotAffectScore(t *testing.T) {
	r := report{Started: time.Now(), heard: true, AuthorizationWait: 12.5}
	r.add("暂停后恢复", true, metrics{}, nil)
	calls := uint64(0)
	r.Observations = pauseObservations{Callbacks: &calls, ProcessError: "查询失败"}
	r.finish(nil)
	if !r.Passed || len(r.Checks) != 1 || !strings.Contains(r.text(), "查询失败") || !strings.Contains(r.text(), "等待授权 12.500 秒") {
		t.Fatal(r.text())
	}
	dir := t.TempDir()
	if err := r.save(dir); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("报告文件数 %d，%v", len(files), err)
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "MineDeck音频验证-") {
			t.Fatalf("报告文件名 %q", f.Name())
		}
	}
}
