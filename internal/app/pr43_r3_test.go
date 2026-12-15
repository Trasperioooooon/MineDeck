package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPR43R3Fix_EnsureDirsErrorMatchesMain 首次同意协议时建标准目录失败：
// UpdateConfig（窗口版走它）和 main 上一样原样返回建目录的错误，不包「写入 config.json 失败」；
// UpdateConfigStrict 包上 ErrConfigWrite，同时用 %w 留住原错误。两者都不改内存配置、不放开落盘。
func TestPR43R3Fix_EnsureDirsErrorMatchesMain(t *testing.T) {
	tempBase(t)
	oldRt, oldCache, oldBak := RuntimesDir, CacheDir, BackupsDir
	oldReady := StorageReady()
	t.Cleanup(func() {
		RuntimesDir, CacheDir, BackupsDir = oldRt, oldCache, oldBak
		SetStorageReady(oldReady)
	})
	// servers 的上一层是个普通文件：MkdirAll 在各平台都会失败
	blocker := filepath.Join(Base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	RuntimesDir, CacheDir, BackupsDir = "", "", ""
	ServersDir = filepath.Join(blocker, "servers")
	SetStorageReady(false)

	_, err := UpdateConfig(func(c *Config) error {
		c.TosAccepted = true
		return nil
	})
	var pe *fs.PathError
	if err == nil || !errors.As(err, &pe) {
		t.Fatalf("UpdateConfig: want raw *fs.PathError from EnsureDirs, got %v", err)
	}
	if errors.Is(err, ErrConfigWrite) || strings.Contains(err.Error(), ErrConfigWrite.Error()) {
		t.Fatalf("UpdateConfig must return the EnsureDirs error unchanged (as on main), got %v", err)
	}
	if GetConfig().TosAccepted || StorageReady() {
		t.Fatalf("UpdateConfig failure must not change config or enable storage")
	}

	_, err = UpdateConfigStrict(func(c *Config) error {
		c.TosAccepted = true
		return nil
	})
	if err == nil || !errors.Is(err, ErrConfigWrite) || !errors.As(err, &pe) {
		t.Fatalf("UpdateConfigStrict: want ErrConfigWrite wrapping *fs.PathError, got %v", err)
	}
	if GetConfig().TosAccepted || StorageReady() {
		t.Fatalf("UpdateConfigStrict failure must not change config or enable storage")
	}
}

// TestPR43R3_S7_UpdateConfigStrictReturnsWriteError 验证 S7：
// 当 config.json 无法落盘（例如路径被目录占位模拟只读/盘满写失败）时，
// UpdateConfigStrict 必须返回包装了 ErrConfigWrite 的错误且不污染内存配置，
// 同时保留原有 UpdateConfig 的兼容行为。
func TestPR43R3_S7_UpdateConfigStrictReturnsWriteError(t *testing.T) {
	tempBase(t)
	oldReady := StorageReady()
	SetStorageReady(true)
	t.Cleanup(func() { SetStorageReady(oldReady) })

	// 正常落盘成功
	if _, err := UpdateConfigStrict(func(c *Config) error {
		c.AccessPasswordHash = "$2a$12$initialhash"
		return nil
	}); err != nil {
		t.Fatalf("initial UpdateConfigStrict failed: %v", err)
	}

	// 用同名目录占位 config.json，跨平台稳定复现原子写盘失败（Windows/Linux 含 root 均失败）
	cfgPath := ConfigFile()
	if err := os.Remove(cfgPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfgPath, 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := UpdateConfigStrict(func(c *Config) error {
		c.AccessPasswordHash = "$2a$12$newhashshouldrollback"
		return nil
	})
	if err == nil || !errors.Is(err, ErrConfigWrite) {
		t.Fatalf("UpdateConfigStrict on unwritable config.json expected ErrConfigWrite, got %v", err)
	}
	if got := GetConfig().AccessPasswordHash; got != "$2a$12$initialhash" {
		t.Fatalf("UpdateConfigStrict write failure must preserve in-memory config, got %q", got)
	}
}
