//go:build !windows

package web

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"minedeck/internal/app"
)

func TestLocalTokenOpenNonBlockRejectsFIFO(t *testing.T) {
	_ = newSecurityEnv(t)
	tokPath := filepath.Join(app.DataDir(), "local.token")
	if err := unix.Mkfifo(tokPath, 0o600); err != nil {
		t.Fatalf("mkfifo failed: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := ReadLocalTokenForCLI(app.Base)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ReadLocalTokenForCLI must reject FIFO named pipe")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadLocalTokenForCLI blocked on FIFO (missing O_NONBLOCK)")
	}
}
