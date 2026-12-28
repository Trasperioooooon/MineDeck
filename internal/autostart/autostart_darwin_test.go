package autostart

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// 临时主目录既覆盖用户目录的选取，又不会读取或写入本机实际登录项。
func testLoginPath(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return filepath.Join(home, "Library", "LaunchAgents", "com.minedeck.app.plist")
}

func checkLoginItem(t *testing.T, path, exe string) {
	t.Helper()
	raw, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", path).CombinedOutput()
	if err != nil {
		t.Fatalf("系统无法读取登录项：%v %s", err, raw)
	}
	var got map[string]any
	want := map[string]any{
		"Label": "com.minedeck.app", "RunAtLoad": true, "ProcessType": "Interactive",
		"ProgramArguments": []any{exe, "-minimized"},
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		// 内核会将临时目录中的系统链接展开，os.Executable 可能保留原写法。
		real, err := filepath.EvalSymlinks(exe)
		want["ProgramArguments"] = []any{real, "-minimized"}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("登录项不符：%s %v", raw, err)
		}
	}
}

func TestLoginItemLifecycle(t *testing.T) {
	path := testLoginPath(t)
	if Enabled() || Set(false) != nil {
		t.Fatal("初始状态应为关闭，可重复关闭")
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("查询和关闭不应创建文件夹：%v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := Set(true); err != nil || !Enabled() {
		t.Fatalf("开启失败：%v", err)
	}
	checkLoginItem(t, path, exe)
	if err := Set(false); err != nil || Enabled() {
		t.Fatalf("关闭失败：%v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("关闭后登录项仍在：%v", err)
	}
}

func TestRefreshMovedLoginItem(t *testing.T) {
	path := testLoginPath(t)
	old := filepath.Join(t.TempDir(), "应用 & <测试> \"旧版\".app", "Contents", "MacOS", "MineDeck")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, loginPlist(old), 0600); err != nil {
		t.Fatal(err)
	}
	checkLoginItem(t, path, old)
	if !Enabled() {
		t.Fatal("移动应用后仍应能识别旧登录项")
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("关闭后仍有旧登录项：%v", err)
	}
	if err := os.WriteFile(path, loginPlist(old), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Set(true); err != nil {
			t.Fatal(err)
		}
		checkLoginItem(t, path, exe)
	}
}

func TestForeignLoginItemUntouched(t *testing.T) {
	own := loginPlist(filepath.Join(t.TempDir(), "MineDeck"))
	for name, content := range map[string][]byte{
		"空文件":       nil,
		"其他程序":      []byte("other"),
		"同一标识的不同参数": bytes.Replace(own, []byte("-minimized"), []byte("-nogui"), 1),
		"额外设置":      bytes.Replace(own, []byte("</dict>"), []byte("<key>KeepAlive</key><true/></dict>"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			path := testLoginPath(t)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, content, 0600); err != nil {
				t.Fatal(err)
			}
			checkConflict(t, path)
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, content) {
				t.Fatalf("同名文件内容变更：%v", err)
			}
		})
	}
	t.Run("链接", func(t *testing.T) {
		path := testLoginPath(t)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(t.TempDir(), "other.plist")
		if err := os.WriteFile(other, own, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, path); err != nil {
			t.Fatal(err)
		}
		checkConflict(t, path)
		if dst, err := os.Readlink(path); err != nil || dst != other {
			t.Fatal("同名链接被改动")
		}
	})
}

func checkConflict(t *testing.T, path string) {
	t.Helper()
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if Enabled() {
		t.Fatal("外来登录项不应显示为已开启")
	}
	for _, on := range []bool{true, false} {
		if err := Set(on); !errors.Is(err, errForeignLoginItem) {
			t.Fatalf("同名冲突应拒绝切换至 %v：%v", on, err)
		}
		if after, err := os.Lstat(path); err != nil || !os.SameFile(before, after) {
			t.Fatalf("同名条目被替换或删除：%v", err)
		}
	}
}
