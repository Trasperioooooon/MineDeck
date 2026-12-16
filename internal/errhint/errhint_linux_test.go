//go:build linux

package errhint

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestFromErrorLinuxEROFS(t *testing.T) {
	err := fmt.Errorf("创建目录失败：%w", &os.PathError{Op: "mkdir", Path: "/mnt/data/servers", Err: syscall.EROFS})
	if !IsReadOnlyFS(err) {
		t.Fatal("IsReadOnlyFS 应识别包装后的 syscall.EROFS")
	}
	got := FromError(err)
	if !strings.Contains(got, "只读文件系统") || !strings.Contains(got, "ReadWritePaths") {
		t.Fatalf("EROFS 提示不符合预期：%q", got)
	}
	AssertValidUIHint(t, got)

	note := ReadOnlyFSSandboxNote(err)
	if !strings.Contains(note, "sudo systemctl edit minedeck") || !strings.Contains(note, "ReadWritePaths=/你的目录") {
		t.Fatalf("ReadOnlyFSSandboxNote 缺少完整可复制命令：%q", note)
	}
}
