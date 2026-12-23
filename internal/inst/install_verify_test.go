package inst

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

func taskLogsJoined(tk *tasks.Task) string {
	return strings.Join(tk.Snapshot().Log, "\n")
}

// 新建服务器装完 Forge / NeoForge 后核对启动文件：缺依赖库、空参数文件、老 Forge 清单缺文件都拦下并报「安装没有完成」；
// 正常则通过并删安装器；重新安装核心（CoreOnly）不在这里核对，留给 runReinstall 换进去前核对一次。
func TestFinishInstallerVerify(t *testing.T) {
	ctx := context.Background()

	t.Run("少一个依赖库", func(t *testing.T) {
		dir := t.TempDir()
		installer := "forge-1.20.1-47.3.0-installer.jar"
		writeTree(t, dir, map[string]string{
			"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n",
			"libraries/a/a.jar": "a",
			installer:           "inst",
		})
		tk, _ := tasks.NewManager().New("新建", createSteps)
		_, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, dir, installer)
		if err == nil {
			t.Fatal("缺少依赖库时应报错")
		}
		msg := err.Error()
		if !strings.Contains(msg, "libraries/b/b.jar") {
			t.Errorf("报错应指明缺少 libraries/b/b.jar：%s", msg)
		}
		if !strings.Contains(msg, "安装没有完成") {
			t.Errorf("新建场景报错应含「安装没有完成」：%s", msg)
		}
		if strings.Contains(msg, "没有替换服务器的核心") {
			t.Errorf("新建场景报错不应出现重装核心的说法：%s", msg)
		}
	})

	t.Run("参数文件里一个依赖库都没有", func(t *testing.T) {
		dir := t.TempDir()
		installer := "forge-1.20.1-47.3.0-installer.jar"
		writeTree(t, dir, map[string]string{
			"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "--add-modules ALL-MODULE-PATH\n",
			installer: "inst",
		})
		tk, _ := tasks.NewManager().New("新建", createSteps)
		_, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, dir, installer)
		if err == nil {
			t.Fatal("参数文件没列出任何依赖库时应报错")
		}
		msg := err.Error()
		if !strings.Contains(msg, "没有列出") || !strings.Contains(msg, "安装没有完成") {
			t.Errorf("应报「没有列出」与「安装没有完成」：%s", msg)
		}
		if strings.Contains(msg, "没有替换服务器的核心") {
			t.Errorf("新建场景报错不应出现重装核心的说法：%s", msg)
		}
	})

	t.Run("老 Forge 清单里的文件缺了", func(t *testing.T) {
		dir := t.TempDir()
		installer := "forge-1.12.2-14.23.5.2859-installer.jar"
		writeTree(t, dir, map[string]string{
			"forge-1.12.2-14.23.5.2859.jar": "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\nClass-Path: libraries/a/a.jar minecraft_server.1.12.2.jar\r\nMain-Class: net.minecraft.launchwrapper.Launch\r\n",
			"libraries/a/a.jar":             "a",
			installer:                       "inst",
		})
		tk, _ := tasks.NewManager().New("新建", createSteps)
		_, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreForge, MC: "1.12.2", Build: "14.23.5.2859"}, dir, installer)
		if err == nil {
			t.Fatal("Class-Path 里缺少原版服务端时应报错")
		}
		msg := err.Error()
		if !strings.Contains(msg, "minecraft_server.1.12.2.jar") || !strings.Contains(msg, "安装没有完成") {
			t.Errorf("应报缺少 minecraft_server.1.12.2.jar 且含「安装没有完成」：%s", msg)
		}
		if strings.Contains(msg, "没有替换服务器的核心") {
			t.Errorf("新建场景报错不应出现重装核心的说法：%s", msg)
		}
	})

	t.Run("一切正常-Forge", func(t *testing.T) {
		dir := t.TempDir()
		installer := "forge-1.20.1-47.3.0-installer.jar"
		const wantTarget = "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"
		writeTree(t, dir, map[string]string{
			"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n",
			"libraries/a/a.jar": "a",
			"libraries/b/b.jar": "b",
			installer:           "inst",
		})
		tk, _ := tasks.NewManager().New("新建", createSteps)
		target, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, dir, installer)
		if err != nil {
			t.Fatalf("文件齐全应通过：%v", err)
		}
		if target != wantTarget {
			t.Errorf("启动目标 = %q，应为 %q", target, wantTarget)
		}
		if _, err := os.Stat(filepath.Join(dir, installer)); !os.IsNotExist(err) {
			t.Errorf("安装完成后应删掉安装器 jar：%v", err)
		}
		if logs := taskLogsJoined(tk); !strings.Contains(logs, "已核对启动要用的") {
			t.Errorf("日志应记录已核对启动文件：%s", logs)
		}
	})

	t.Run("一切正常-NeoForge", func(t *testing.T) {
		dir := t.TempDir()
		installer := "neoforge-21.1.77-installer.jar"
		const wantTarget = "args:libraries/net/neoforged/neoforge/21.1.77/win_args.txt"
		writeTree(t, dir, map[string]string{
			"libraries/net/neoforged/neoforge/21.1.77/win_args.txt": "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n",
			"libraries/a/a.jar": "a",
			"libraries/b/b.jar": "b",
			installer:           "inst",
		})
		tk, _ := tasks.NewManager().New("新建", createSteps)
		target, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreNeoForge, MC: "1.21.1", Build: "21.1.77"}, dir, installer)
		if err != nil {
			t.Fatalf("NeoForge 文件齐全应通过：%v", err)
		}
		if target != wantTarget {
			t.Errorf("启动目标 = %q，应为 %q", target, wantTarget)
		}
		if _, err := os.Stat(filepath.Join(dir, installer)); !os.IsNotExist(err) {
			t.Errorf("安装完成后应删掉安装器 jar：%v", err)
		}
		if logs := taskLogsJoined(tk); !strings.Contains(logs, "已核对启动要用的") {
			t.Errorf("日志应记录已核对启动文件：%s", logs)
		}
	})

	t.Run("重新安装核心不在这里重复核对", func(t *testing.T) {
		dir := t.TempDir()
		installer := "forge-1.20.1-47.3.0-installer.jar"
		writeTree(t, dir, map[string]string{
			"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "-p libraries/a/a.jar;libraries/b/b.jar --add-modules ALL-MODULE-PATH\n",
			"libraries/a/a.jar": "a",
			installer:           "inst",
		})
		tk, _ := tasks.NewManager().New("重新安装核心", ReinstallSteps)
		target, err := finishInstaller(ctx, tk, CreateReq{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", CoreOnly: true}, dir, installer)
		if err != nil {
			t.Fatalf("CoreOnly 应交由 runReinstall 核对一次，这里不应拦截：%v", err)
		}
		if target != "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt" {
			t.Errorf("启动目标不符：%q", target)
		}
		if logs := taskLogsJoined(tk); strings.Contains(logs, "已核对启动要用的") {
			t.Errorf("CoreOnly 时不应在 finishInstaller 核对：%s", logs)
		}
	})
}
