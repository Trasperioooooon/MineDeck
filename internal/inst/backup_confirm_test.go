package inst

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/diskguard"
	"minedeck/internal/mcsrc"
)

// 备份排队等写盘名额的时候还没有登记「正在备份」：这时候换地图占得上位；
// 换地图占着位，名额到手的备份登记不上、明说原因；位放掉以后备份照常完成。
//
// 第三轮修复里是先登记再等名额：备份排在一次地图暂存后面时一直登记着，暂存一结束备份开始，
// 导入走到提交那一步看到有人在备份就放弃，复制好的地图白做（2026-11-14 第三轮修复的复审，发现 2）。
func TestBackupQueuesForVolumeBeforeRegistering(t *testing.T) {
	m, _ := tempInstance(t)
	if err := os.MkdirAll(backupDirOf("s"), 0o755); err != nil {
		t.Fatal(err)
	}
	queued := func() (chan error, func()) {
		lease, err := diskguard.Acquire(context.Background(), backupDirOf("s"), diskguard.Options{AllowUnknown: true})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := m.CreateBackup("s", "queued"); done <- err }()
		select {
		case err := <-done:
			lease.Close()
			t.Fatalf("名额被占着时备份不该结束：%v", err)
		case <-time.After(200 * time.Millisecond):
		}
		if who := m.WorldUsers("s"); who != "" {
			lease.Close()
			t.Fatalf("排队等名额时不该已经登记：%s", who)
		}
		return done, func() { lease.Close() }
	}
	// 排队期间换地图占上了位：名额到手以后备份登记不上
	done, free := queued()
	release, err := m.BeginWorldChange("s", "换地图")
	if err != nil {
		free()
		t.Fatalf("备份还在排队，换地图应当占得上位：%v", err)
	}
	free()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "换地图") {
		t.Fatalf("换地图占着位时备份应当明说原因：%v", err)
	}
	release()
	if n := len(backupFiles(t, m)); n != 0 {
		t.Fatalf("没做成的备份不该留下文件：%d", n)
	}
	// 没人占位：名额到手就照常备份
	done, free = queued()
	free()
	if err := <-done; err != nil {
		t.Fatalf("名额放出来以后备份应当完成：%v", err)
	}
	if n := len(backupFiles(t, m)); n != 1 {
		t.Fatalf("应当正好有一份备份：%d", n)
	}
}

// 热备等「保存完了」的确认：老版本的说法也认；等不到不作废，照常备份并在控制台留一句。
//
// 第三轮修复里，等不到「Saved the game」就整份作废：保存得慢的大服务器、确认语不同的 1.12.2 服务器，
// 只要开着就一份备份都拿不到（2026-11-14 第三轮修复的复审，发现 3）。
func TestHotBackupSaveConfirmation(t *testing.T) {
	for _, mode := range []string{"world", "silent"} {
		t.Run(mode, func(t *testing.T) {
			m, dir := tempInstance(t)
			i, _ := m.Get("s")
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port
			ln.Close()
			i.Core, i.MC, i.JavaPath, i.LaunchTarget = mcsrc.CoreVanilla, "1.20.1", exe, "jar:server.jar"
			if err := os.WriteFile(i.PropsPath(), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv(fakeServerEnv, "1")
			t.Setenv(fakeSaveEnv, mode)
			if mode == "silent" { // 不回确认的那种要等满时间，调短；world 用默认的 15 秒，认不出来就会等满、下面按用时判
				old := saveConfirmWait
				saveConfirmWait = 300 * time.Millisecond
				t.Cleanup(func() { saveConfirmWait = old })
			}
			if err := m.Start("s"); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, i, "running")
			t.Cleanup(func() {
				if i.Status() != "stopped" {
					_ = m.Kill("s")
					waitStatus(t, i, "stopped")
				}
			})
			started := time.Now()
			if _, err := m.CreateBackup("s", mode); err != nil {
				t.Fatalf("热备应当成功：%v", err)
			}
			if n := len(backupFiles(t, m)); n != 1 {
				t.Fatalf("应当正好有一份备份：%d", n)
			}
			if got := readLevel(t, dir); got != "current" {
				t.Fatalf("原世界不应变化：%s", got)
			}
			log := strings.Join(i.Console.Lines(), "\n")
			noted := strings.Contains(log, "没有等到服务器保存完成的确认")
			switch mode {
			case "world":
				if took := time.Since(started); took > 5*time.Second || noted {
					t.Errorf("「Saved the world」应当被认作保存完成：用时 %v，提示=%v", took, noted)
				}
			case "silent":
				if !noted {
					t.Error("没有等到确认时要在控制台说明一句")
				}
			}
			if !strings.Contains(log, "已恢复自动保存") {
				t.Error("备份完要把自动保存开回来")
			}
		})
	}
}

// 热备发哪条存盘命令：1.9 以前的 CraftBukkit 系（Spigot、Paper，包括 paperclip 还没生成过服务端的、看不出是什么服务端的）
// 发不带 flush 的 save-all（收到 flush 会卡死主线程、被看门狗关掉，A02 之后才碰得上）；原版、Forge、1.9 起、判断不了版本的照旧 flush。
func TestHotSaveCommand(t *testing.T) {
	for _, c := range []struct {
		name  string
		mc    string
		setup func(t *testing.T, dir string)
		plain bool
	}{
		{"Spigot 1.8", "1.8.9", func(t *testing.T, dir string) { plainServerJar(t, dir, "2.8.1") }, true},
		{"老 Paper 1.8（paperclip）", "1.8.9", func(t *testing.T, dir string) { paperclipServer(t, dir, "1.8.9", "", true) }, true},
		{"Paper 1.8，paperclip 还没生成过服务端", "1.8.9", func(t *testing.T, dir string) {
			if err := os.Remove(paperclipServer(t, dir, "1.8.9", "2.17.0", false)); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"1.8，看不出是什么服务端", "1.8.9", func(t *testing.T, dir string) {}, true},
		{"原版 1.8.9", "1.8.9", func(t *testing.T, dir string) { vanillaServerJar(t, dir) }, false},
		{"Forge 1.7.10", "1.7.10", func(t *testing.T, dir string) {
			writeJar(t, filepath.Join(dir, "server.jar"), map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: cpw.mods.fml.relauncher.ServerLaunchWrapper\r\n\r\n"})
		}, false},
		{"Spigot 1.9", "1.9", func(t *testing.T, dir string) { plainServerJar(t, dir, "2.8.1") }, false},
		{"Spigot 1.12.2", "1.12.2", func(t *testing.T, dir string) { plainServerJar(t, dir, "2.8.1") }, false},
		{"判断不了版本", "9.9-unknown", func(t *testing.T, dir string) { plainServerJar(t, dir, "2.8.1") }, false},
	} {
		dir := t.TempDir()
		c.setup(t, dir)
		cmd, plain := hotSaveCommand(Settings{MC: c.mc, LaunchTarget: "jar:server.jar"}, dir)
		if want := map[bool]string{true: "save-all", false: "save-all flush"}[c.plain]; cmd != want || plain != c.plain {
			t.Errorf("%s：%q %v，应为 %q", c.name, cmd, plain, want)
		}
	}
}

// 实例文件夹、世界名带方括号（国内老服常叫「[1.8.8]起床战争」），还有没配对的方括号：regionStamp 照样看得到 .mca 的变化，
// 只改了修改时间（原地覆写、大小不变）也算变。以前用 filepath.Glob 拼路径，方括号被当成通配符，一个文件也找不到，
// 等存档文件写完退化成固定等两秒（2026-12-05 复审）。
func TestRegionStampBracketDirs(t *testing.T) {
	for _, c := range []struct{ inst, world string }{
		{"[1.8.8]起床战争", "world"},
		{"[Spigot", "world"},
		{"server", "[空岛]world"},
	} {
		dir := filepath.Join(t.TempDir(), c.inst)
		region := filepath.Join(dir, c.world, "region", "r.0.0.mca")
		if err := os.MkdirAll(filepath.Dir(region), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(region, make([]byte, 8192), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, c.world, "region", "r.0.0.mca.tmp"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		before, err := regionStamp(dir, []string{c.world})
		if err != nil || before[0] != 1 || before[1] != 8192 {
			t.Errorf("%s/%s：应看到一个 8192 字节的 .mca（没有下界、末地的文件夹不算错）：%v %v", c.inst, c.world, before, err)
			continue
		}
		fi, err := os.Stat(region)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(region, fi.ModTime(), fi.ModTime().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if after, err := regionStamp(dir, []string{c.world}); err != nil || after == before {
			t.Errorf("%s/%s：只改了修改时间也该看得出来：%v %v", c.inst, c.world, after, err)
		}
	}
}

// 1.8 的 Spigot 热备（整条路，假服务端）：发的是不带 flush 的 save-all，认到确认语以后还要等 region 文件不再变才开始压缩；
// 原版 1.8.9 照旧 flush、不用等。
func TestHotBackupWaitsForRegionWrites(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, dir string)
		plain bool
	}{
		{"Spigot 1.8", func(t *testing.T, dir string) { plainServerJar(t, dir, "2.8.1") }, true},
		{"原版 1.8.9", func(t *testing.T, dir string) { vanillaServerJar(t, dir) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			i, _ := m.Get("s")
			c.setup(t, dir)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port
			ln.Close()
			i.Core, i.MC, i.JavaPath, i.LaunchTarget = mcsrc.CorePaper, "1.8.9", exe, "jar:server.jar"
			if err := os.WriteFile(i.PropsPath(), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
				t.Fatal(err)
			}
			region := filepath.Join(dir, "world", "region", "r.0.0.mca")
			if err := os.MkdirAll(filepath.Dir(region), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(region, make([]byte, 8192), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv(fakeServerEnv, "1")
			t.Setenv(fakeSaveEnv, "world")
			oldQuiet, oldPoll := regionQuiet, regionPoll
			regionQuiet, regionPoll = 300*time.Millisecond, 20*time.Millisecond
			t.Cleanup(func() { regionQuiet, regionPoll = oldQuiet, oldPoll })
			if err := m.Start("s"); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, i, "running")
			t.Cleanup(func() {
				if i.Status() != "stopped" {
					_ = m.Kill("s")
					waitStatus(t, i, "stopped")
				}
			})
			// 服务端「后台线程」：备份开始以后的 600 毫秒里一直在往 region 文件里写
			var lastWrite atomic.Int64
			stop := make(chan struct{})
			go func() {
				end := time.Now().Add(600 * time.Millisecond)
				for n := 1; time.Now().Before(end); n++ {
					select {
					case <-stop:
						return
					default:
					}
					if err := os.WriteFile(region, make([]byte, 8192+n*4096), 0o644); err == nil {
						lastWrite.Store(time.Now().UnixNano())
					}
					time.Sleep(50 * time.Millisecond)
				}
			}()
			t.Cleanup(func() { close(stop) })
			var zipAt atomic.Int64
			oldHook := backupHook
			backupHook = func() { zipAt.Store(time.Now().UnixNano()) }
			t.Cleanup(func() { backupHook = oldHook })
			if _, err := m.CreateBackup("s", "等写完"); err != nil {
				t.Fatalf("热备应当成功：%v", err)
			}
			log := strings.Join(i.Console.Lines(), "\n")
			if got := strings.Contains(log, "Saving..."); got != c.plain { // 假服务端只在收到不带 flush 的 save-all 时说 Saving...
				t.Fatalf("发的命令不对（不带 flush 应为 %v）：\n%s", c.plain, log)
			}
			waitedNote := strings.Contains(log, "等存档文件写完才开始压缩")
			gap := time.Duration(zipAt.Load() - lastWrite.Load())
			if c.plain && (!waitedNote || gap < regionQuiet) {
				t.Fatalf("要等 region 文件不再变（%v）才开始压缩：最后一次写到开始压缩隔了 %v，控制台：\n%s", regionQuiet, gap, log)
			}
			if !c.plain && waitedNote {
				t.Fatalf("原版照旧 flush，不用等：\n%s", log)
			}
			if !strings.Contains(log, "已恢复自动保存") {
				t.Error("备份完要把自动保存开回来")
			}
		})
	}
}
