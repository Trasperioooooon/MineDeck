package java

import (
	"fmt"
	"os"
	"path/filepath"
)

// 【探针，不合并】Linux 无界面版摸底用的最小实现，只为让程序在 Linux 上编得过、跑得起来，照 scan_darwin.go 的形状写。
// 正式实现见 docs/计划/2026-12-07-Linux无界面版-摸底.md。

const exeName = "java"

// IsExeName Linux 的文件系统分大小写。
func IsExeName(base string) bool { return base == "java" }

func homeExe(home string) string { return filepath.Join(home, "bin", "java") }

func seenKey(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

func skipJava(string) bool { return false }

func registeredJavas(func(string)) {}

func commonJavaDirs(add func(string)) {
	home, _ := os.UserHomeDir()
	globs := []string{"/usr/lib/jvm/*", "/usr/lib64/jvm/*", "/opt/java/*", "/opt/jdk*"}
	if home != "" {
		globs = append(globs,
			filepath.Join(home, ".sdkman", "candidates", "java", "*"),
			filepath.Join(home, ".jdks", "*"),
		)
	}
	for _, pat := range globs {
		ms, _ := filepath.Glob(pat)
		for _, m := range ms {
			add(m)
		}
	}
}

var autoInstallOK = false

func autoInstallErr(major int) error {
	if autoInstallOK {
		return nil
	}
	return fmt.Errorf("Linux 版还不能自动下载 Java %d。请先用系统的包管理器装一个（比如 sudo apt install openjdk-%d-jre-headless），"+
		"装好后到「设置 → Java 运行时」里点「重新扫描本机 Java」", major, major)
}
