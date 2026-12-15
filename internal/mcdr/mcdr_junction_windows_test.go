//go:build windows

package mcdr

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mkJunction 建目录联接（mklink /J）。它不要特权，没有符号链接权限的电脑上也能验证「不跟随」。
// 同 internal/inst 的 skipOrFailJunction：只在明确缺权限或文件系统不支持时跳过，其余失败直接判错。
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err == nil {
		return
	}
	low := strings.ToLower(string(out))
	if strings.Contains(low, "privilege") || strings.Contains(low, "not support") || strings.Contains(low, "权限") || strings.Contains(low, "不支持") {
		t.Skipf("建不了目录联接：%v %s", err, out)
	}
	t.Fatalf("建不了目录联接：%v %s", err, out)
}

// TestMCDRJunctionNotFollowed 符号链接那几条用例在没有特权的 Windows 上会跳过，这里用目录联接补上：
// 插件目录本身是联接、插件目录里的一项是联接，都不数；working_directory 是联接时，选中根照样拦下。
func TestMCDRJunctionNotFollowed(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "escape.mcdr"), "x")
	writeFile(t, filepath.Join(outside, "pkg", "mcdreforged.plugin.json"), `{"id":"pkg"}`)

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "config.yml"), "working_directory: .\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n- linked\n")
	writeFile(t, filepath.Join(root, "plugins", "ok.mcdr"), "ok")
	mkJunction(t, filepath.Join(root, "linked"), outside)
	mkJunction(t, filepath.Join(root, "plugins", "jpkg"), filepath.Join(outside, "pkg"))

	info := Inspect(root)
	if info == nil || info.Where != WhereSelf || info.Plugins != 1 {
		t.Fatalf("目录联接不该跟随，只应数到 plugins 里的 ok.mcdr: %+v", info)
	}

	cache := NewCache()
	if got := cache.Inspect(root); got == nil || got.Plugins != 1 {
		t.Fatalf("带缓存的识别也不该跟随目录联接: %+v", got)
	}

	jroot := t.TempDir()
	writeFile(t, filepath.Join(jroot, "config.yml"), "working_directory: server\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories: [plugins]\n")
	realServer := t.TempDir()
	writeFile(t, filepath.Join(realServer, "server.properties"), "server-port=25565\n")
	mkJunction(t, filepath.Join(jroot, "server"), realServer)
	err := AdoptBlock(jroot)
	if !errors.Is(err, ErrAdoptBlock) {
		t.Fatalf("working_directory 是目录联接时，选中 MCDR 根也应拦下: %v", err)
	}
	if strings.Contains(err.Error(), realServer) {
		t.Fatalf("拦截说明不该带出联接指向的路径: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(jroot, "server")); statErr != nil {
		t.Fatalf("联接本身应还在（识别只读）: %v", statErr)
	}
}
