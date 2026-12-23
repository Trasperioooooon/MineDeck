package inst

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupPathAndCopyBackupTo(t *testing.T) {
	m, _ := tempInstance(t)
	file, err := m.CreateBackup("s", "手动")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}

	src, err := m.BackupPath("s", file)
	if err != nil {
		t.Fatalf("BackupPath valid: %v", err)
	}
	origBytes, err := os.ReadFile(src)
	if err != nil || len(origBytes) == 0 {
		t.Fatalf("读取源备份失败: len=%d err=%v", len(origBytes), err)
	}

	// 路径穿越与非法后缀应报 ErrBadBackupName
	for _, bad := range []string{"", "../" + file, `..\` + file, "a/b.zip", "note.txt"} {
		if _, err := m.BackupPath("s", bad); !errors.Is(err, ErrBadBackupName) {
			t.Fatalf("BackupPath(%q) 应返回 ErrBadBackupName，实际 %v", bad, err)
		}
	}
	if _, err := m.BackupPath("s", "20990101-000000.zip"); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("不存在的备份应返回 ErrBackupNotFound，实际 %v", err)
	}

	// 1. 正常另存为到新路径
	dst := filepath.Join(t.TempDir(), "saved.zip")
	if err := CopyBackupTo(context.Background(), src, dst); err != nil {
		t.Fatalf("CopyBackupTo new: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, origBytes) {
		t.Fatalf("另存为内容不一致: err=%v len=%d/%d", err, len(got), len(origBytes))
	}

	// 2. 覆盖不同路径的已有文件
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CopyBackupTo(context.Background(), src, dst); err != nil {
		t.Fatalf("CopyBackupTo overwrite: %v", err)
	}
	got, err = os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, origBytes) {
		t.Fatalf("覆盖已有目标文件内容不一致: err=%v", err)
	}

	// 3. 选择源备份文件本身（os.SameFile）：不截断、不破坏原文件
	if err := CopyBackupTo(context.Background(), src, src); err != nil {
		t.Fatalf("CopyBackupTo self: %v", err)
	}
	afterSelf, err := os.ReadFile(src)
	if err != nil || !bytes.Equal(afterSelf, origBytes) {
		t.Fatalf("选择原文件自身另存为后内容被破坏: err=%v len=%d/%d", err, len(afterSelf), len(origBytes))
	}
}
