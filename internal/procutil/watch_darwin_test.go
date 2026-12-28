package procutil

import (
	"encoding/json"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// 子进程使用测试程序本身，不启动或寻找用户的 Java。
func init() {
	if WatchdogMode() {
		os.Exit(0)
	}
}

func TestWatchIdentity(t *testing.T) {
	c := childIdentity{111, 555, "/runtime/bin/java", "/games/world"}
	if !c.matches(c) {
		t.Fatal("same identity rejected")
	}
	for _, edit := range []func(*childIdentity){
		func(v *childIdentity) { v.PID++ }, func(v *childIdentity) { v.Started++ },
		func(v *childIdentity) { v.Executable += "2" }, func(v *childIdentity) { v.Directory += "2" },
	} {
		other := c
		edit(&other)
		if c.matches(other) {
			t.Errorf("错误接受 %+v", other)
		}
	}
}

func TestWatchFrpcNames(t *testing.T) {
	for name, want := range map[string]bool{
		"frpc": true, "frpc_darwin_arm64": true, "frpc-darwin-arm64": true, "FRPC-darwin-amd64": true,
		"not-frpc-darwin-arm64": false, "frpc-helper": false, "frpc-darwin-arm64.old": false, "frpc-linux-arm64": false,
	} {
		c := childIdentity{111, 555, filepath.Join("/runtime", name), "/games/world"}
		if c.valid() != want {
			t.Errorf("监护对 %s 的识别应为 %t", name, want)
		}
	}
}

func TestWatchChild(t *testing.T) {
	if os.Getenv("MD_WATCH_ROLE") != "child" {
		return
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	if err := os.WriteFile("ready", nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sig:
		if err := os.WriteFile("saved", nil, 0600); err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no termination")
	}
}

func TestWatchParent(t *testing.T) {
	if os.Getenv("MD_WATCH_ROLE") != "parent" {
		return
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	_ = StartWatchdog(root)
	if guard.writer == nil {
		t.Fatal("missing watcher")
	}
	child := exec.Command(filepath.Join(root, "current", "bin", os.Getenv("MD_WATCH_BIN")), "-test.run=^TestWatchChild$")
	child.Env = append(os.Environ(), "MD_WATCH_ROLE=child")
	child.Dir = root
	HideWindow(child)
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	_ = TrackChild(child)
	if len(guard.children) != 1 {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatal("child not registered")
	}
	if os.Getenv("MD_WATCH_RECOVER") == "yes" {
		// 模拟辅助进程先退出，故意保留磁盘记录。
		if err := json.NewEncoder(guard.writer).Encode(watchState{Finished: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile("registered", nil, 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Second)
}

// 照实际情形布置：Java 经符号链接启动（Homebrew、SDKMAN），服务器文件夹带中文和空格，
// MineDeck 从访达打开，环境里没有区域设置。
func TestWatchOrphan(t *testing.T) {
	for _, tc := range []struct{ name, mode string }{
		{"java", "pipe"}, {"java", "restart"},
		{"frpc-darwin-arm64", "pipe"}, {"frpc-darwin-arm64", "restart"},
	} {
		t.Run(tc.name+"/"+tc.mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "我的 服务器")
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(self)
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(root, "jdk", "bin")
			if err = os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(bin, tc.name), b, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink("jdk", filepath.Join(root, "current")); err != nil {
				t.Fatal(err)
			}
			parent := exec.Command(self, "-test.run=^TestWatchParent$")
			parent.Dir = root
			parent.Env = []string{"HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir(), "MD_WATCH_ROLE=parent", "MD_WATCH_BIN=" + tc.name}
			if tc.mode == "restart" {
				parent.Env = append(parent.Env, "MD_WATCH_RECOVER=yes")
			}
			parent.Stdout = os.Stderr
			parent.Stderr = os.Stderr
			if err = parent.Start(); err != nil {
				t.Fatal(err)
			}
			defer parent.Process.Kill()
			wait := func(name string) {
				t.Helper()
				for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
					if _, err := os.Stat(filepath.Join(root, name)); err == nil {
						return
					}
				}
				t.Fatal("未观察到", name)
			}
			wait("registered")
			wait("ready")
			saved := loadChildren(filepath.Join(root, ".minedeck-children.json"))
			if len(saved) != 1 {
				t.Fatal("missing registration")
			}
			// 转义后的路径两边也能相等，另行确认登记的是实际路径
			if filepath.Base(saved[0].Directory) != "我的 服务器" {
				t.Fatalf("登记的工作目录不是实际路径 %q", saved[0].Directory)
			}
			if saved[0].orphan() {
				t.Fatal("仍由父进程管理")
			}
			if err := parent.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = parent.Wait()
			if tc.mode == "restart" {
				if !saved[0].orphan() {
					t.Fatalf("未认出遗留进程 %+v", saved[0])
				}
				done := StartWatchdog(root)
				defer done()
			}
			wait("saved")
		})
	}
}
