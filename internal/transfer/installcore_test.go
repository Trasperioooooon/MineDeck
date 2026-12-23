package transfer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

func writeRelFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 交接包瘦身模式导入 Forge / NeoForge：跑完安装器、定位到启动方式后，同新建服务器一样核对启动文件。
func TestInstallCoreVerify(t *testing.T) {
	orig := runInstaller
	t.Cleanup(func() { runInstaller = orig })

	ctx := context.Background()
	const installer = "forge-1.20.1-47.3.0-installer.jar"
	const argsRel = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"

	t.Run("缺少依赖库时失败", func(t *testing.T) {
		dir := t.TempDir()
		writeRelFile(t, dir, installer, "inst")
		runInstaller = func(_ context.Context, _ *tasks.Task, _, d, _ string) error {
			writeRelFile(t, d, argsRel, "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n")
			writeRelFile(t, d, "libraries/a/a.jar", "a")
			return nil
		}
		tk, _ := tasks.NewManager().New("导入交接包", importSteps)
		_, err := installCore(ctx, tk, "java", dir, installer, mcsrc.CoreForge, "1.20.1", "47.3.0")
		if err == nil {
			t.Fatal("缺少依赖库时应报错")
		}
		msg := err.Error()
		if !strings.Contains(msg, "libraries/b/b.jar") {
			t.Errorf("报错应指明缺少 libraries/b/b.jar：%s", msg)
		}
		if !strings.Contains(msg, "安装没有完成") {
			t.Errorf("报错应含「安装没有完成」：%s", msg)
		}
		if strings.Contains(msg, "没有替换服务器的核心") {
			t.Errorf("导入场景报错不应出现重装核心的说法：%s", msg)
		}
	})

	t.Run("文件齐全时通过并删掉安装器", func(t *testing.T) {
		dir := t.TempDir()
		writeRelFile(t, dir, installer, "inst")
		runInstaller = func(_ context.Context, _ *tasks.Task, _, d, _ string) error {
			writeRelFile(t, d, argsRel, "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n")
			writeRelFile(t, d, "libraries/a/a.jar", "a")
			writeRelFile(t, d, "libraries/b/b.jar", "b")
			return nil
		}
		tk, _ := tasks.NewManager().New("导入交接包", importSteps)
		target, err := installCore(ctx, tk, "java", dir, installer, mcsrc.CoreForge, "1.20.1", "47.3.0")
		if err != nil {
			t.Fatalf("文件齐全应通过：%v", err)
		}
		if target != "args:"+argsRel {
			t.Errorf("启动目标 = %q，应为 %q", target, "args:"+argsRel)
		}
		if _, err := os.Stat(filepath.Join(dir, installer)); !os.IsNotExist(err) {
			t.Errorf("安装完成后应删掉安装器 jar：%v", err)
		}
		logs := strings.Join(tk.Snapshot().Log, "\n")
		if !strings.Contains(logs, "运行官方安装器...") || strings.Contains(logs, "将从网络下载依赖库") {
			t.Errorf("安装器启动日志文案不符：%s", logs)
		}
		if !strings.Contains(logs, "已核对启动要用的") {
			t.Errorf("日志应记录已核对启动文件：%s", logs)
		}
	})
}
