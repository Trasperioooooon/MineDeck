package worldimport

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMoveFileNoReplaceLinux(t *testing.T) {
	dir := t.TempDir()

	// 1. replace=false 时目标文件已存在：必须报 ErrExist 且不动目标与源文件
	fromFile := filepath.Join(dir, "from.txt")
	toFile := filepath.Join(dir, "to.txt")
	if err := os.WriteFile(fromFile, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(toFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := moveFile(fromFile, toFile, false)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("replace=false 目标文件已存在应报 ErrExist，实际：%v", err)
	}
	if got := read(t, toFile); got != "keep" {
		t.Fatalf("已有目标文件不应被覆盖：%q", got)
	}
	if got := read(t, fromFile); got != "new" {
		t.Fatalf("源文件应仍在：%q", got)
	}

	// 2. replace=false 时目标空目录已存在（普通 rename(2) 会悄悄覆盖空目录！）：RENAME_NOREPLACE 必须拒绝
	fromDir := filepath.Join(dir, "world-new")
	toEmptyDir := filepath.Join(dir, "world-existing-empty")
	if err := os.MkdirAll(filepath.Join(fromDir, "region"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fromDir, "level.dat"), []byte("NEW"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(toEmptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := moveFile(fromDir, toEmptyDir, false); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("replace=false 目标空目录已存在应报 ErrExist，实际：%v", err)
	}
	if got := read(t, filepath.Join(fromDir, "level.dat")); got != "NEW" {
		t.Fatalf("源目录应仍在：%q", got)
	}

	// 3. replace=false 目标不存在：成功移动目录
	toNewDir := filepath.Join(dir, "world-dest")
	if err := moveFile(fromDir, toNewDir, false); err != nil {
		t.Fatalf("moveFile 正常移动目录失败：%v", err)
	}
	if exists(fromDir) || read(t, filepath.Join(toNewDir, "level.dat")) != "NEW" {
		t.Fatalf("移动结果不对：fromExists=%v level=%q", exists(fromDir), read(t, filepath.Join(toNewDir, "level.dat")))
	}

	// 4. replace=true 覆盖已有文件（记录文件写回场景）
	if err := moveFile(fromFile, toFile, true); err != nil {
		t.Fatalf("replace=true 覆盖文件失败：%v", err)
	}
	if exists(fromFile) || read(t, toFile) != "new" {
		t.Fatalf("replace=true 覆盖结果不对：fromExists=%v to=%q", exists(fromFile), read(t, toFile))
	}
}

func TestDirIdentityLinux(t *testing.T) {
	dir := t.TempDir()
	w1 := filepath.Join(dir, "world")
	if err := os.MkdirAll(w1, 0o755); err != nil {
		t.Fatal(err)
	}
	id1, err := directoryIdentity(w1)
	if err != nil || id1 == "" {
		t.Fatalf("directoryIdentity(w1) 失败：%q %v", id1, err)
	}
	w2 := filepath.Join(dir, "world-moved")
	if err := os.Rename(w1, w2); err != nil {
		t.Fatal(err)
	}
	id2, err := directoryIdentity(w2)
	if err != nil || id2 != id1 {
		t.Fatalf("目录改名后身份应保持一致：before=%q after=%q err=%v", id1, id2, err)
	}
	// 原位新建同名目录：身份必须不同
	if err := os.MkdirAll(w1, 0o755); err != nil {
		t.Fatal(err)
	}
	idNew, err := directoryIdentity(w1)
	if err != nil || idNew == id1 {
		t.Fatalf("新建同名目录身份不应与原目录相同：old=%q new=%q err=%v", id1, idNew, err)
	}
	// 非目录、符号链接与断链必须报错
	reg := filepath.Join(dir, "file")
	if err := os.WriteFile(reg, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := dirIdentity(reg); err == nil {
		t.Fatal("普通文件调用 dirIdentity 应报错")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(w2, link); err != nil {
		t.Fatal(err)
	}
	if _, err := dirIdentity(link); err == nil {
		t.Fatal("符号链接调用 dirIdentity 应报错")
	}
}

func TestErrorMappingLinux(t *testing.T) {
	if !busyErr(unix.EBUSY) || busyErr(unix.EEXIST) {
		t.Error("busyErr 映射不对")
	}
	if !crossDeviceErr(unix.EXDEV) || crossDeviceErr(unix.EEXIST) {
		t.Error("crossDeviceErr 映射不对")
	}
	if !diskFullErr(unix.ENOSPC) || !diskFullErr(unix.EDQUOT) || diskFullErr(unix.EACCES) {
		t.Error("diskFullErr 映射不对")
	}
	if !diskFullErrno(syscall.ENOSPC) || !diskFullErrno(syscall.EDQUOT) || diskFullErrno(syscall.EACCES) {
		t.Error("diskFullErrno 映射不对")
	}
}
