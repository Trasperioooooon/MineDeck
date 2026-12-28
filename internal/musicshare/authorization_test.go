package musicshare

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"minedeck/internal/bridge"
	"minedeck/internal/music"
)

// 模拟系统询问期间不返回的原生调用。取消不需要等用户作答，迟到的流也不能接入后来的广播。
func TestCancelPendingBroadcast(t *testing.T) {
	for _, how := range []string{"stop", "instance.stop", "instance.crash", "stopping", "shutdown", "request"} {
		t.Run(how, func(t *testing.T) {
			e := newEnv(t)
			e.setCap(macTap)
			mod := e.ready()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			finished := make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
				<-finished
				e.s.Shutdown("退出")
			}()
			late := &fakeCap{frames: make(chan music.Frame)}
			e.s.d.StartCapture = func(o music.Options) (Capturer, error) {
				if o.PID == 42 {
					close(entered)
					<-release
					return late, nil
				}
				return e.caps.start(o)
			}
			req := StartReq{Inst: instName, Mode: "process", PID: 42}
			result := make(chan error, 1)
			go func() {
				defer close(finished)
				_, err := e.s.StartContext(ctx, req)
				result <- err
			}()
			select {
			case <-entered:
			case err := <-result:
				t.Fatalf("未开始等待授权，%v", err)
			case <-time.After(3 * time.Second):
				t.Fatal("未进入采集")
			}
			if st := e.status(); !st.Starting || st.Broadcast != nil {
				t.Fatal("应显示等待授权，尚未开始广播")
			}
			if err := e.s.Stop("另一台"); codeOf(err) != 400 {
				t.Fatal("不能停止其他服务器的启动请求")
			}
			if _, err := e.s.Start(req); codeOf(err) != 409 {
				t.Fatalf("授权期间重复启动应拒绝，%v", err)
			}
			switch how {
			case "stop":
				if err := e.s.Stop(instName); err != nil {
					t.Fatalf("等待授权时应能停止，%v", err)
				}
			case "instance.stop", "instance.crash":
				e.s.HandleEvent(eventOf(how, instName))
			case "stopping":
				e.inst.setStatus(instName, "stopping")
			case "shutdown":
				e.s.Shutdown("退出")
			case "request":
				cancel()
			}
			select {
			case err := <-result:
				if codeOf(err) != 409 {
					t.Fatalf("取消时启动请求应返回冲突，%v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("取消后启动请求仍等待授权")
			}
			if st := e.status(); st.Starting || st.Broadcast != nil || st.Settings.Mode != "" || len(mod.Hellos()) != 0 {
				t.Fatal("取消后仍建立连接或覆盖了用户设置")
			}
			e.inst.setStatus(instName, "running")
			req.PID = 43
			if _, err := e.s.Start(req); err != nil {
				t.Fatal(err)
			}
			close(release)
			waitFor(t, "释放迟到的流", 2*time.Second, late.stopped)
			if e.s.Current() != instName || e.caps.last().stopped() {
				t.Fatal("迟到的流干扰了新广播")
			}
		})
	}
}

// Mac 上游戏进程的文件名是 java，没有扩展名。录进去好友会听到自己的回声，音乐暂停时还会被默认选中。
func TestMacSourcesHideGame(t *testing.T) {
	e := newEnv(t)
	e.setCap(macTap)
	e.s.d.ListSources = func() ([]music.Source, error) {
		return []music.Source{{PID: 7, Exe: "java", Playing: true}, {PID: 8, Exe: "NeteaseMusic", Name: "网易云音乐", Playing: true}}, nil
	}
	if sv := e.s.Sources(); len(sv.Sources) != 1 || sv.Sources[0].PID != 8 {
		t.Fatalf("不应列出游戏本身：%+v", sv.Sources)
	}
}

// 采集返回和接管之间服务器停了，不能开始广播。
func TestServerStopsBeforeHandoff(t *testing.T) {
	e := newEnv(t)
	e.setCap(macTap)
	mod := e.ready()
	defer e.s.Shutdown("退出")
	e.s.d.clientOpts = func(*bridge.Options) { e.inst.setStatus(instName, "stopping") }
	_, err := e.s.Start(StartReq{Inst: instName, Mode: "process", PID: 42})
	if codeOf(err) != 409 || !e.caps.last().stopped() || e.s.Current() != "" || len(mod.Hellos()) > 0 {
		t.Fatalf("服务器已停止，不应接管采集流，%v", err)
	}
}

// 采集已返回、广播尚未接管时取消，不能连接桥接模组或留下采集流。
func TestCancelBeforeBroadcastHandoff(t *testing.T) {
	e := newEnv(t)
	e.setCap(macTap)
	mod := e.ready()
	defer e.s.Shutdown("退出")
	e.s.d.clientOpts = func(*bridge.Options) {
		if err := e.s.Stop(instName); err != nil {
			t.Fatal(err)
		}
	}
	_, err := e.s.Start(StartReq{Inst: instName, Mode: "process", PID: 42})
	if codeOf(err) != 409 || !e.caps.last().stopped() || e.s.Current() != "" || len(mod.Hellos()) > 0 {
		t.Fatalf("取消后仍接管采集流，%v", err)
	}
}

func TestCaptureModeAndErrors(t *testing.T) {
	e := newEnv(t)
	e.ready()
	defer e.s.Shutdown("退出")
	// 从 Windows 迁移过来的确认记录不能使 Mac 开启整机录音。
	if err := e.s.ConfirmSystem(); err != nil {
		t.Fatal(err)
	}
	e.setCap(macTap)
	if err := e.s.ConfirmSystem(); codeOf(err) != 400 {
		t.Fatalf("只支持按程序采集时不应接受整机录音确认，%v", err)
	}
	for _, tc := range []struct {
		cap        music.Capability
		mode, want string
	}{
		{macTap, "system", "本机仅支持按程序采集音频"},
		{macTap, "other", "本机仅支持按程序采集音频"},
		{music.Capability{}, "process", "本机不支持音频采集"},
		{win10, "process", "单程序采集需要 Windows 11"},
	} {
		e.setCap(tc.cap)
		_, err := e.s.Start(StartReq{Inst: instName, Mode: tc.mode, PID: 42})
		if codeOf(err) != 400 || !strings.Contains(err.Error(), tc.want) || e.caps.count() != 0 {
			t.Fatalf("未拒绝不支持的采集方式 %s，%v", tc.mode, err)
		}
	}
	e.setCap(macTap)
	e.caps.setFail(errors.New("Core Audio"))
	_, err := e.s.Start(StartReq{Inst: instName, Mode: "process", PID: 42})
	if codeOf(err) != 400 || err.Error() != "无法采集该程序的音频：Core Audio。可选择其他程序重试。" {
		t.Fatalf("Mac 采集失败不应建议整机录音，%v", err)
	}
}

func TestBroadcastCaptureWarning(t *testing.T) {
	e := newEnv(t)
	e.setCap(macTap)
	mod := e.ready()
	defer e.s.Shutdown("退出")
	c := &fakeCap{frames: make(chan music.Frame, 2), info: music.StreamInfo{Mode: music.ModeProcess, Program: "网易云音乐"}}
	e.s.d.StartCapture = func(music.Options) (Capturer, error) { return c, nil }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	v, err := e.s.StartContext(ctx, StartReq{Inst: instName, Mode: "process", PID: 42, Exe: "NeteaseMusic"})
	if err != nil || v.Source != "网易云音乐" || v.Warning != "" || v.WarningCode != "" {
		t.Fatalf("开始时的音源和警告，%+v，%v", v, err)
	}
	cancel() // 启动请求已经返回，连接关闭不应再影响广播。
	waitFor(t, "连接桥接模组", 3*time.Second, func() bool {
		b := e.status().Broadcast
		return b != nil && b.Phase == "live"
	})
	c.mu.Lock()
	c.info.Warning, c.info.WarningCode = "静音", music.WarningZeroSamples
	c.mu.Unlock()
	c.push(0)
	waitFor(t, "过滤静音帧", time.Second, func() bool { return e.status().Broadcast.Silent == 1 })
	if b := e.status().Broadcast; b.Warning != "静音" || b.WarningCode != music.WarningZeroSamples || b.Sent != 0 {
		t.Fatalf("未同步静音状态或发送了静音帧，%+v", b)
	}
	c.mu.Lock()
	c.info.Warning, c.info.WarningCode = "", ""
	c.info.Input = "float32 2 声道 44100Hz"
	c.mu.Unlock()
	c.push(123)
	waitFor(t, "恢复广播", 3*time.Second, func() bool { return len(mod.Samples()) > 0 })
	if b := e.status().Broadcast; b.Warning != "" || b.WarningCode != "" || b.Input != "float32 2 声道 44100Hz" || b.Since != v.Since {
		t.Fatalf("未同步恢复后的采集流，%+v", b)
	}
	if labels := mod.Hellos(); len(labels) != 1 || labels[0] != "MineDeck：网易云音乐" || mod.Samples()[0][0] != 123 {
		t.Fatalf("恢复后应使用原广播交付首帧，连接 %v", labels)
	}
}
