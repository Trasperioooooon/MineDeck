//go:build windows

package mcdr

import "testing"

func TestMCDRRejectsFIFO(t *testing.T) {
	t.Skip("Windows 不支持 POSIX 命名管道（mkfifo）")
}
