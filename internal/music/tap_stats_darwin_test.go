//go:build darwin && cgo

package music

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestMacCallbackStatsAcrossPause(t *testing.T) {
	s, playing := playingSession(t)
	old := s.input.ring
	atomic.StoreUint64(&old.callbacks, 5)
	if st := s.c.Stats(); st.IOCallbacks != 5 || st.Packets != 0 {
		t.Fatalf("空回调计数错误，%+v", st)
	}
	playing.Store(false)
	if err := s.step(true); !errors.Is(err, errNoOutput) {
		t.Fatal(err)
	}
	atomic.AddUint64(&old.callbacks, 1)
	if n := s.c.Stats().IOCallbacks; n != 5 {
		t.Fatalf("等待时仍读取旧设备，计数 %d", n)
	}
	playing.Store(true)
	if err := s.step(true); err != nil {
		t.Fatal(err)
	}
	atomic.StoreUint64(&s.input.ring.callbacks, 2)
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	if n := s.c.Stats().IOCallbacks; n != 7 {
		t.Fatalf("重建后未累计回调，计数 %d", n)
	}
}
