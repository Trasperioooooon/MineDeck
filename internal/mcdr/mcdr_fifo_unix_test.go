//go:build !windows

package mcdr

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMCDRRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "config.yml")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skip("建不了命名管道：" + err.Error())
	}
	done := make(chan *Info, 1)
	go func() {
		done <- Inspect(dir)
	}()
	select {
	case info := <-done:
		if info != nil {
			t.Fatalf("config.yml 是命名管道时不该认出: %+v", info)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("config.yml 是命名管道时 Inspect 卡住了")
	}
}
