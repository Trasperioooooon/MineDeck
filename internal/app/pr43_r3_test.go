package app

import (
	"errors"
	"os"
	"testing"
)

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
