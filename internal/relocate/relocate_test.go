package relocate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"minedeck/internal/app"
)

func TestCheckWithEnvLocationsAndDriveFallback(t *testing.T) {
	baseEnv := envProbe{
		tempDir:      `C:\Users\alice\AppData\Local\Temp`,
		desktopDir:   `C:\Users\alice\Desktop`,
		downloadsDir: `C:\Users\alice\Downloads`,
		documentsDir: `C:\Users\alice\Documents`,
		oneDriveDirs: []string{`C:\Users\alice\OneDrive`},
		dDriveKind:   driveFixed,
		dDriveFree:   50 << 30,
	}

	cases := []struct {
		name     string
		mutate   func(*envProbe)
		wantSug  bool
		wantLoc  string
		wantDest string
		wantDD   string
	}{
		{
			name:     "临时目录（压缩包内直接双击）触发 temp",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\AppData\Local\Temp\Temp1_MineDeck.zip` },
			wantSug:  true,
			wantLoc:  "temp",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "下载目录子文件夹也触发 downloads",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Downloads\MineDeck-3.3.0` },
			wantSug:  true,
			wantLoc:  "downloads",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "OneDrive 任意子层触发 onedrive",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\OneDrive\Documents\MC` },
			wantSug:  true,
			wantLoc:  "onedrive",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "直接放在桌面触发 desktop",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Desktop` },
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "桌面自建子文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Desktop\MyMC` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "直接放在文档触发 documents",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Documents` },
			wantSug:  true,
			wantLoc:  "documents",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "文档自建子文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Users\alice\Documents\MineDeck` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "盘根目录触发 root",
			mutate:   func(e *envProbe) { e.currentDir = `E:\` },
			wantSug:  true,
			wantLoc:  "root",
			wantDest: `D:\MineDeck`,
		},
		{
			name:     "专门文件夹不触发",
			mutate:   func(e *envProbe) { e.currentDir = `C:\Games\MineDeck` },
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name: "已有 config.json 的老目录不提示搬家",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.hadConfigOnStart = true
			},
			wantSug:  false,
			wantLoc:  "",
			wantDest: `D:\MineDeck`,
		},
		{
			name: "无 D 盘时回退 C 盘并标 none",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveKind = driveMissing
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "none",
		},
		{
			name: "D 盘为移动盘时回退 C 盘并标 usb",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveKind = driveOther
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "usb",
		},
		{
			name: "D 盘剩余不足 10 GiB 时回退 C 盘并标 low",
			mutate: func(e *envProbe) {
				e.currentDir = `C:\Users\alice\Desktop`
				e.dDriveFree = 6 << 30
			},
			wantSug:  true,
			wantLoc:  "desktop",
			wantDest: `C:\MineDeck`,
			wantDD:   "low",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := baseEnv
			tc.mutate(&e)
			got := checkWithEnv(e)
			if got.ShouldSuggest != tc.wantSug || got.Loc != tc.wantLoc || got.DestDir != tc.wantDest || got.FallbackReason != tc.wantDD {
				t.Fatalf("checkWithEnv() = %+v; want suggest=%v loc=%q dest=%q dd=%q",
					got, tc.wantSug, tc.wantLoc, tc.wantDest, tc.wantDD)
			}
		})
	}
}

func TestExecuteRejectsExistingCopyAndHadConfig(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("relocate.Execute 仅在 Windows 上支持")
	}

	oldHad, oldShortcut, oldScript := hadConfigOnStart, createShortcut, startScript
	scriptCalled := false
	hadCfg := false
	hadConfigOnStart = func() bool { return hadCfg }
	createShortcut = func(string, string) error { return nil }
	startScript = func(string, string, string, int) error {
		scriptCalled = true
		return nil
	}
	t.Cleanup(func() {
		hadConfigOnStart, createShortcut, startScript = oldHad, oldShortcut, oldScript
	})

	t.Run("目标已有 config.json 时拒绝且不改原文件", func(t *testing.T) {
		scriptCalled = false
		hadCfg = false
		dest := t.TempDir()
		cfgPath := filepath.Join(dest, "config.json")
		orig := `{"marker":"keep-config"}`
		if err := os.WriteFile(cfgPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Execute(Request{DestDir: dest})
		if !errors.Is(err, ErrDestHasCopy) {
			t.Fatalf("期望返回 ErrDestHasCopy，实际：%v", err)
		}
		got, err := os.ReadFile(cfgPath)
		if err != nil || string(got) != orig {
			t.Fatalf("目标 config.json 不应被改动：got=%q err=%v", got, err)
		}
		if _, err := os.Stat(filepath.Join(dest, "MineDeck.exe")); !os.IsNotExist(err) {
			t.Fatalf("不应向目标复制 MineDeck.exe：err=%v", err)
		}
		if scriptCalled {
			t.Fatal("拒绝搬家后不应启动搬家脚本")
		}
	})

	t.Run("目标已有 MineDeck.exe 时拒绝且不改原文件", func(t *testing.T) {
		scriptCalled = false
		hadCfg = false
		dest := t.TempDir()
		exePath := filepath.Join(dest, "MineDeck.exe")
		orig := "fake-existing-exe-marker"
		if err := os.WriteFile(exePath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Execute(Request{DestDir: dest})
		if !errors.Is(err, ErrDestHasCopy) {
			t.Fatalf("期望返回 ErrDestHasCopy，实际：%v", err)
		}
		got, err := os.ReadFile(exePath)
		if err != nil || string(got) != orig {
			t.Fatalf("目标 MineDeck.exe 不应被改动：got=%q err=%v", got, err)
		}
		if _, err := os.Stat(filepath.Join(dest, "config.json")); !os.IsNotExist(err) {
			t.Fatalf("不应向目标写入 config.json：err=%v", err)
		}
		if scriptCalled {
			t.Fatal("拒绝搬家后不应启动搬家脚本")
		}
	})

	// 搬家这一下就是同意协议：新位置的 config.json 里记着同意了、下载源，首次引导的排除项那一页记成还没走（新位置上打开以后先出那一页）
	t.Run("搬过去的配置记着同意了，排除项那一页还没走", func(t *testing.T) {
		scriptCalled = false
		hadCfg = false
		dest := filepath.Join(t.TempDir(), "MineDeck")
		res, err := Execute(Request{DestDir: dest, Source: "mirror", ModSource: "mirror", UpdateSource: "site"})
		if err != nil {
			t.Fatalf("搬家失败：%v", err)
		}
		if !scriptCalled || res.DestDir != dest {
			t.Fatalf("应启动搬家脚本、回新位置：%+v %v", res, scriptCalled)
		}
		b, err := os.ReadFile(filepath.Join(dest, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg app.Config
		if err := json.Unmarshal(b, &cfg); err != nil {
			t.Fatal(err)
		}
		if !cfg.Onboarded || !cfg.TosAccepted || cfg.TosVersion != app.CurrentTosVersion || cfg.Source != "mirror" || cfg.UpdateSource != "site" {
			t.Errorf("新位置的配置应记着同意了和下载源：%s", b)
		}
		ents, err := os.ReadDir(dest)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		if want := []string{"MineDeck.exe", "backups", "cache", "config.json", "runtimes", "servers"}; !slices.Equal(names, want) {
			t.Errorf("新位置里应只有这几样（不留写到一半的临时文件）：%q，应为 %q", names, want)
		}
		if cfg.DefenderAsk != app.DefenderAskPending {
			t.Errorf("新位置的配置里排除项那一页应是还没走（%q），实际 %q", app.DefenderAskPending, cfg.DefenderAsk)
		}
	})

	t.Run("程序目录启动时已有 config.json 时拒绝搬家", func(t *testing.T) {
		scriptCalled = false
		hadCfg = true
		dest := t.TempDir()
		_, err := Execute(Request{DestDir: dest})
		if err == nil {
			t.Fatal("hadConfigOnStart 为真时应拒绝搬家")
		}
		for _, name := range []string{"config.json", "MineDeck.exe"} {
			if _, serr := os.Stat(filepath.Join(dest, name)); !os.IsNotExist(serr) {
				t.Fatalf("拒绝搬家后目标不应出现 %s：err=%v", name, serr)
			}
		}
		if scriptCalled {
			t.Fatal("拒绝搬家后不应启动搬家脚本")
		}
	})
}
