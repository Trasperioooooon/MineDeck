//go:build linux

package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLinuxHeadlessHost(t *testing.T) {
	setDPIAware()
	bridgeIdle()

	oldOut := log.Writer()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	for _, minimized := range []bool{false, true} {
		sig := make(chan os.Signal, 1)
		done := make(chan bool, 1)
		go func() {
			done <- openWebView("http://127.0.0.1:27333/next/?token=abc", sig, minimized)
		}()
		time.Sleep(20 * time.Millisecond)
		sig <- syscall.SIGTERM
		select {
		case ok := <-done:
			if !ok {
				t.Fatalf("minimized=%v: openWebView 应返回 true", minimized)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("minimized=%v: openWebView 未在收到信号后返回", minimized)
		}
	}
	if !strings.Contains(buf.String(), "Linux 无界面服务已就绪") {
		t.Fatalf("日志未说明无界面服务就绪：%q", buf.String())
	}
}
