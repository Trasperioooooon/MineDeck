package inst

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"minedeck/internal/launch"
)

func TestSetJavaSaveFailure(t *testing.T) {
	for _, tc := range []struct {
		name          string
		blockSettings bool
	}{
		{"设置保存失败", true},
		{"设置已保存但启动脚本更新失败", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			i, err := m.Get("s")
			if err != nil {
				t.Fatal(err)
			}
			i.JavaMajor, i.JavaPath, i.LaunchTarget = 17, "old-java", "jar:server.jar"
			if err := m.saveInstance(i); err != nil {
				t.Fatal(err)
			}
			script := launch.ScriptName(runtime.GOOS)
			block := script
			if tc.blockSettings {
				block = "instance.json.tmp"
				writeTree(t, dir, map[string]string{script: "original"})
			}
			if err := os.Mkdir(filepath.Join(dir, block), 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "next-java")
			if err := os.WriteFile(path, nil, 0700); err != nil {
				t.Fatal(err)
			}
			if err := m.SetJava("s", 21, path); err == nil {
				t.Fatal("未触发写入失败")
			}
			major, want := 21, path
			if tc.blockSettings {
				major, want = 17, "old-java"
				if mustRead(t, filepath.Join(dir, script)) != "original" {
					t.Fatal("保存失败时不应重写启动脚本")
				}
			}
			var disk Settings
			if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(dir, "instance.json"))), &disk); err != nil {
				t.Fatal(err)
			}
			gotMajor, got := i.JavaSnapshot()
			if gotMajor != major || got != want || disk.JavaMajor != major || disk.JavaPath != want {
				t.Fatalf("期望 %d %q，内存 %d %q，磁盘 %d %q", major, want, gotMajor, got, disk.JavaMajor, disk.JavaPath)
			}
		})
	}
}
