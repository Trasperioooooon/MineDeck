package inst

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/events"
	"minedeck/internal/fakeserver"
	"minedeck/internal/java"
	"minedeck/internal/mclog"
	"minedeck/internal/mcsrc"
)

// fakeServerEnv 设了它，测试程序就扮演服务器进程（TestMain 里先看，见 internal/fakeserver）：打出 Done，然后按标准输入里的命令行事。
const fakeServerEnv = fakeserver.Env

// fakeSaveEnv 仿真服务端收到 save-all flush 怎么回：world = 回「Saved the world」，silent = 不回，别的 = 回「Saved the game」。
const fakeSaveEnv = fakeserver.SaveEnv

// 控制台发 stop、游戏里的管理员发 stop 都是用户自己要停：退出时发 instance.stop、不走崩溃自动重启；
// 没人要停、进程自己以退出码 0 退了，仍算崩溃，而且不说「正常关闭」（测试报告：控制台 stop 后被崩溃自动重启拉起来）。
func TestConsoleStopIsUserStop(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeServerEnv, "1")
	var mu sync.Mutex
	got := map[string][]string{} // 实例名 → 事件
	events.Subscribe(func(e events.Event) {
		if n, _ := e.Data["instance"].(string); strings.HasPrefix(n, "停服测试") {
			mu.Lock()
			got[n] = append(got[n], e.Type)
			mu.Unlock()
		}
	})
	for _, c := range []struct {
		cmd, event, line string
		crash            bool
	}{
		{"stop", "instance.stop", "[MineDeck] 服务器已正常关闭", false},
		{"/STOP", "", "", false}, // 大小写、前面的 / 也认（假服务器不认这条，进程不会退；只看状态）
		{"opstop", "instance.stop", "[MineDeck] 服务器正在关闭（有人执行了 stop）", false},
		{"crash", "instance.crash", "[MineDeck] 服务器进程已退出（退出码 0，但没人让它停）", true},
	} {
		t.Run(c.cmd, func(t *testing.T) {
			name := "停服测试-" + c.cmd
			dir := t.TempDir()
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port
			ln.Close()
			_ = os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644)
			i := &Instance{Settings: Settings{Name: name, Core: mcsrc.CoreVanilla, JavaPath: exe, XmxMB: 64, XmsMB: 64,
				LaunchTarget: "jar:server.jar", Policies: Policies{CrashRestart: true}}, Dir: dir, Console: newConsole()}
			m := &Manager{insts: map[string]*Instance{name: i}, creating: map[string]bool{}}
			if err := m.Start(name); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, i, "running")
			if err := m.Command(name, c.cmd); err != nil {
				t.Fatal(err)
			}
			if c.event == "" {
				if st := i.Status(); st != "stopping" {
					t.Errorf("发了 %s，状态应是 stopping：%s", c.cmd, st)
				}
				_ = m.Kill(name)
				waitStatus(t, i, "stopped")
				return
			}
			waitStatus(t, i, "stopped")
			deadline := time.Now().Add(3 * time.Second)
			for {
				mu.Lock()
				evs := slices.Clone(got[name])
				mu.Unlock()
				if slices.Contains(evs, c.event) || time.Now().After(deadline) {
					if !slices.Contains(evs, c.event) {
						t.Errorf("事件：%v，应有 %s", evs, c.event)
					}
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			time.Sleep(100 * time.Millisecond) // 崩溃自动重启一开始就往控制台写「检测到服务器异常退出」
			lines, marks := i.Console.Snapshot()
			want := mclog.CleanExit
			if c.crash {
				want = mclog.ProcessExit
			} else if c.cmd == "opstop" {
				want = mclog.CommandStop
			}
			if marks[marks.LastStart(lines)] != mclog.Start || marks[slices.Index(lines, c.line)] != want {
				t.Errorf("进程事件与控制台原文不对应：%v，%q", marks, lines)
			}
			if !slices.Contains(lines, c.line) {
				t.Errorf("控制台里应有 %q：%q", c.line, lines)
			}
			restarting := slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "检测到服务器异常退出") })
			if restarting != c.crash {
				t.Errorf("崩溃自动重启：%v，应为 %v：%q", restarting, c.crash, lines)
			}
			if slices.Contains(lines, "[MineDeck] 服务器已正常关闭") && c.crash {
				t.Error("没人要停服，不能说正常关闭")
			}
			i.procMu.Lock()
			i.runGen++ // 让退避中的那次崩溃重启作废，不再真的拉起进程
			i.procMu.Unlock()
		})
	}
}

// fakeWaterfallEnv 和 fakeServerEnv 一起设时，测试程序扮演 Waterfall：停服只认 end，别的命令回一句 Command not found。
const fakeWaterfallEnv = "MINEDECK_FAKE_WATERFALL"

func runFakeWaterfall() int {
	fmt.Println("[12:00:00 INFO]: Listening on /127.0.0.1:25577")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "end" {
			fmt.Println("[12:00:01 INFO]: Closing pending connections")
			return 0
		}
		fmt.Println("[12:00:01 INFO]: Command not found")
	}
	return 0
}

// 停 Waterfall 发的是它认得的 end：自己正常退出，不等满 30 秒被强制结束。两条停服的路（停止按钮、换地图用的 StopAndWait）都是。
func TestStopWaterfallExitsCleanly(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	t.Setenv(fakeWaterfallEnv, "1")
	for name, stop := range map[string]func(m *Manager, name string) error{
		"Stop":        func(m *Manager, name string) error { return m.Stop(name) },
		"StopAndWait": func(m *Manager, name string) error { return m.StopAndWait(name, 20*time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			m, i := portInst(t, "停代理端-"+name, "", mcsrc.CoreWaterfall)
			if err := m.Start(i.Name); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if i.Status() != "stopped" {
					_ = m.Kill(i.Name)
					waitStatus(t, i, "stopped")
				}
			})
			waitStatus(t, i, "running")
			began := time.Now()
			if err := stop(m, i.Name); err != nil {
				t.Fatalf("%v：%q", err, i.Console.Lines())
			}
			for i.Status() != "stopped" && time.Since(began) < 20*time.Second { // 20 秒：比强制结束的 30 秒短，机器忙也够它自己退
				time.Sleep(20 * time.Millisecond)
			}
			if i.Status() != "stopped" || i.LastExit() != "clean" {
				t.Errorf("应自己正常退出：状态 %s，结束方式 %q，控制台 %q", i.Status(), i.LastExit(), i.Console.Lines())
			}
		})
	}
}

// 各核心停服发的命令；自己发的这一条，stopCommand 也要认得出是停服。
func TestStopLine(t *testing.T) {
	for core, want := range map[mcsrc.Core]string{
		mcsrc.CoreVanilla: "stop", mcsrc.CorePaper: "stop", mcsrc.CoreForge: "stop", mcsrc.CoreOther: "stop",
		mcsrc.CoreWaterfall: "end", mcsrc.CoreVelocity: "end",
	} {
		if got := stopLine(core); got != want || !stopCommand(core, got) {
			t.Errorf("%s：停服命令是 %q，应为 %q，而且 stopCommand 要认得", core, got, want)
		}
	}
}

func waitStatus(t *testing.T, i *Instance, want string) {
	t.Helper()
	// 等到了马上往下走，最多等 30 秒：机器很忙时停假服务端、等它退出 10 秒都不够（12-06 本机压着 CPU 跑时挂过）
	deadline := time.Now().Add(30 * time.Second)
	for i.Status() != want {
		if time.Now().After(deadline) {
			t.Fatalf("等 %s 超时，现在是 %s：%q", want, i.Status(), i.Console.Lines())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 停服那一行：控制台和游戏里管理员发的都认，聊天里有人打这句话不算。
func TestStoppingLine(t *testing.T) {
	for line, want := range map[string]bool{
		"[12:34:03] [Server thread/INFO]: Stopping the server":                                                       true,
		"[02Nov2026 12:34:03.123] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: Stopping the server": true,
		"[12:34:03] [Server thread/INFO]: [Steve: Stopping the server]":                                              true,
		"[12:34:03] [Server thread/INFO]: [Rcon: Stopping the server]":                                               true,
		"[12:34:03] [Server thread/INFO]: <Steve> Stopping the server":                                               false,
		"[12:34:03] [Server thread/INFO]: [Not Secure] <Steve> Stopping the server":                                  false,
		"[12:34:03] [Server thread/INFO]: Stopping server":                                                           false,
	} {
		if got := stoppingLineRe.MatchString(line); got != want {
			t.Errorf("%q：%v，应为 %v", line, got, want)
		}
	}
	for _, c := range []struct {
		core mcsrc.Core
		cmd  string
		want bool
	}{
		{mcsrc.CorePaper, "stop", true}, {mcsrc.CorePaper, "/stop", true}, {mcsrc.CorePaper, "STOP", true},
		{mcsrc.CorePaper, "stopsound @a", false}, {mcsrc.CorePaper, "say stop", false}, {mcsrc.CorePaper, "end", false},
		{mcsrc.CoreVelocity, "shutdown", true}, {mcsrc.CoreVelocity, "end", true},
		{mcsrc.CoreWaterfall, "end", true}, {mcsrc.CoreWaterfall, "stop", false},
	} {
		if got := stopCommand(c.core, c.cmd); got != c.want {
			t.Errorf("stopCommand(%s, %q) = %v，应为 %v", c.core, c.cmd, got, c.want)
		}
	}
}

// instance.json 开头有 UTF-8 BOM（记事本「UTF-8 带 BOM」、PowerShell 5.1 写的）照样读得出来，不让服务器从列表里消失；
// 保存时先写临时文件再改名，不留临时文件。
func TestReadSettingsWithBOM(t *testing.T) {
	dir := t.TempDir()
	body := `{"name":"S1","core":"neoforge","mc":"1.21.1","xmxMb":4096}`
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), append([]byte("\xef\xbb\xbf"), body...), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := readSettings(dir)
	if err != nil || s.Name != "S1" || s.XmxMB != 4096 {
		t.Fatalf("带 BOM 的 instance.json：%+v %v", s, err)
	}
	i := &Instance{Settings: s, Dir: dir}
	i.XmxMB = 5120
	if err := (&Manager{}).saveInstance(i); err != nil {
		t.Fatal(err)
	}
	if s, err := readSettings(dir); err != nil || s.XmxMB != 5120 {
		t.Fatalf("保存后：%+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "instance.json.tmp")); !os.IsNotExist(err) {
		t.Errorf("不该留下临时文件：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), []byte(`{"core":"paper"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readSettings(dir); err == nil {
		t.Error("没有 name 的 instance.json 应报错")
	}
	if _, err := readSettings(t.TempDir()); !os.IsNotExist(err) {
		t.Errorf("没有 instance.json 的目录：%v", err)
	}
}

func TestJavaPrecheckVerdict(t *testing.T) {
	cases := []struct {
		name      string
		chk       *java.CheckResponse
		wantBlock bool
		wantNote  string
	}{
		{
			name:      "nil 不拦",
			chk:       nil,
			wantBlock: false,
		},
		{
			name:      "检查通过不拦",
			chk:       &java.CheckResponse{OK: true, Major: 21},
			wantBlock: false,
		},
		{
			name:      "超时不拦且记日志",
			chk:       &java.CheckResponse{OK: false, TimedOut: true, Inconclusive: true, Reason: "运行 java -version 超时（超过 5 秒未响应）"},
			wantBlock: false,
			wantNote:  "Java 检查超时",
		},
		{
			name:      "其他无结论不拦且记日志",
			chk:       &java.CheckResponse{OK: false, Inconclusive: true, Reason: "运行 java -version 未输出可识别的版本号"},
			wantBlock: false,
			wantNote:  "没有得出结论",
		},
		{
			name:      "缺 jvm.dll 拦截",
			chk:       &java.CheckResponse{OK: false, Reason: `运行 java -version 失败：缺少 bin\server\jvm.dll`},
			wantBlock: true,
		},
		{
			name:      "便携版大版本不匹配拦截",
			chk:       &java.CheckResponse{OK: false, Major: 21, Reason: "报出的版本是 Java 21，与目录预期的 Java 17 不一致"},
			wantBlock: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			block, note := javaPrecheckVerdict(tc.chk)
			if block != tc.wantBlock {
				t.Fatalf("javaPrecheckVerdict() block=%v, want %v (note=%q)", block, tc.wantBlock, note)
			}
			if tc.wantNote != "" && !strings.Contains(note, tc.wantNote) {
				t.Fatalf("note = %q，期望包含 %q", note, tc.wantNote)
			}
			if tc.wantNote == "" && note != "" {
				t.Fatalf("期望无日志，实际 note=%q", note)
			}
		})
	}
}
