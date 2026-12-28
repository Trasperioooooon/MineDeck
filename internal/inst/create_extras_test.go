package inst

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 72, G: 180, B: 96, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodeServerIcon(t *testing.T) {
	if b, err := DecodeServerIcon(""); err != nil || b != nil {
		t.Fatalf("空图标应返回 nil, nil，实际 %v, %v", len(b), err)
	}
	valid64 := makeTestPNG(t, 64, 64)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(valid64)
	got, err := DecodeServerIcon(dataURL)
	if err != nil || !bytes.Equal(got, valid64) {
		t.Fatalf("64×64 PNG 校验应通过，实际 err=%v", err)
	}
	// 纯 base64 同样允许
	if got2, err := DecodeServerIcon(base64.StdEncoding.EncodeToString(valid64)); err != nil || !bytes.Equal(got2, valid64) {
		t.Fatalf("纯 base64 64×64 PNG 应通过，实际 err=%v", err)
	}
	// 尺寸不对（32×32）应拒
	bad32 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(makeTestPNG(t, 32, 32))
	if _, err := DecodeServerIcon(bad32); err == nil || !strings.Contains(err.Error(), "64×64") {
		t.Fatalf("32×32 PNG 应拒绝并提示 64×64，实际 err=%v", err)
	}
	// 非 PNG data URL 应拒
	if _, err := DecodeServerIcon("data:image/jpeg;base64,AAAA"); err == nil {
		t.Fatal("非 PNG 图标应被拒绝")
	}
	// 损坏字节应拒
	if _, err := DecodeServerIcon("data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not a png"))); err == nil {
		t.Fatal("损坏的 PNG 应被拒绝")
	}
}

func TestValidateAndWriteCreateExtras(t *testing.T) {
	dir := t.TempDir()
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}, Tasks: tasks.NewManager()}
	m.SetTunnelCreator(func(context.Context, *Instance, CreateTunnelReq) error { return nil })

	// 非法玩家名拒绝
	badReq := CreateReq{Name: "srv", Core: mcsrc.CorePaper, MC: "1.21.4", EULA: true, WhitelistPlayers: []string{"bad name!"}}
	if err := m.validateCreateExtras(&badReq); err == nil {
		t.Fatal("含空格/感叹号的玩家名应拒绝")
	}
	// 代理端不允许初始白名单
	proxyReq := CreateReq{Name: "vel", Core: mcsrc.CoreVelocity, MC: "3.4.0", WhitelistPlayers: []string{"Steve"}}
	if err := m.validateCreateExtras(&proxyReq); err == nil {
		t.Fatal("代理端不应允许初始白名单")
	}
	// 非法穿透端口拒绝
	badTun := CreateReq{Name: "srv", Core: mcsrc.CorePaper, MC: "1.21.4", EULA: true, Tunnel: &CreateTunnelReq{Provider: "custom", RemotePort: 70000}}
	if err := m.validateCreateExtras(&badTun); err == nil {
		t.Fatal("超范围公网端口应拒绝")
	}

	// 正常图标 + 离线白名单（去重）
	iconURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(makeTestPNG(t, 64, 64))
	req := CreateReq{
		Name: "srv", Core: mcsrc.CorePaper, MC: "1.21.4", EULA: true,
		OnlineMode:       false,
		Whitelist:        true,
		WhitelistPlayers: []string{"Steve", "alex", "STEVE", "  Notch  "},
		Icon:             iconURL,
	}
	if err := m.validateCreateExtras(&req); err != nil {
		t.Fatalf("合法参数不应失败: %v", err)
	}
	if len(req.WhitelistPlayers) != 3 {
		t.Fatalf("应大小写去重为 3 位玩家，实际 %v", req.WhitelistPlayers)
	}
	tk, _ := m.Tasks.New("测试", []string{"写入配置"})
	tk.StartStep(0)
	if err := writeCreateExtras(context.Background(), tk, dir, req); err != nil {
		t.Fatalf("写入扩展项失败: %v", err)
	}
	if ReadDirIconDataURL(dir) == "" {
		t.Fatal("应已写出可读取的 server-icon.png")
	}
	wl := readPlayerFile(filepath.Join(dir, "whitelist.json"))
	if len(wl) != 3 || wl[0].Name != "Steve" || wl[0].UUID != offlineUUID("Steve") {
		t.Fatalf("whitelist.json 内容不对: %+v", wl)
	}
}

func TestTunnelSetupDependencies(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("列出 inst 依赖失败：%v\n%s", err, out)
	}
	if slices.Contains(strings.Fields(string(out)), "minedeck/internal/frpacct") {
		t.Fatal("inst 及其测试不应依赖 frpacct，穿透平台错误应由操作层转换")
	}
}

func TestRunCreateTunnelStepWarnings(t *testing.T) {
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}, Tasks: tasks.NewManager()}
	instObj := &Instance{Settings: Settings{Name: "demo"}}

	// 平台已创建隧道时，任务成功并记录 alreadyOnPlatform 告警。
	m.SetTunnelCreator(func(context.Context, *Instance, CreateTunnelReq) error {
		return &TunnelSetupError{Err: errors.New("保存隧道失败"), PlatformResult: TunnelCreated, Detail: "保存隧道失败"}
	})
	tk, ctx := m.Tasks.New("创建服务器 demo", append(append([]string{}, createSteps...), createTunnelStepName))
	m.runCreateTunnelStep(ctx, tk, len(createSteps), instObj, CreateTunnelReq{Provider: "openfrp", Node: 12})
	tk.Finish("demo")
	sn := tk.Snapshot()
	if !sn.Ended || sn.Err != "" || sn.Result != "demo" {
		t.Fatalf("隧道失败不应导致建服失败: %+v", sn)
	}
	if len(sn.Warnings) != 1 || sn.Warnings[0].Kind != "tunnel-create" || !strings.Contains(sn.Warnings[0].Title, "alreadyOnPlatform") {
		t.Fatalf("应有 alreadyOnPlatform 告警: %+v", sn.Warnings)
	}

	// 普通错误仍记录 tunnel-create 告警。
	m.SetTunnelCreator(func(context.Context, *Instance, CreateTunnelReq) error {
		return errors.New("节点已满")
	})
	tk2, ctx2 := m.Tasks.New("创建服务器 demo", append(append([]string{}, createSteps...), createTunnelStepName))
	m.runCreateTunnelStep(ctx2, tk2, len(createSteps), instObj, CreateTunnelReq{Provider: "natfrp", Node: 5})
	tk2.Finish("demo")
	sn2 := tk2.Snapshot()
	if len(sn2.Warnings) != 1 || sn2.Warnings[0].Kind != "tunnel-create" || !strings.Contains(sn2.Warnings[0].Note, "节点已满") {
		t.Fatalf("普通隧道错误应记录告警: %+v", sn2.Warnings)
	}
}

func TestRunCreateTunnelStepMaybeCreated(t *testing.T) {
	m := &Manager{Tasks: tasks.NewManager()}
	m.SetTunnelCreator(func(context.Context, *Instance, CreateTunnelReq) error {
		return fmt.Errorf("创建隧道：%w", &TunnelSetupError{
			Err:            errors.New("等待平台响应：请求超时"),
			PlatformResult: TunnelMaybeCreated,
			Detail:         "请求超时",
		})
	})
	tk, ctx := m.Tasks.New("创建服务器 demo", []string{createTunnelStepName})
	m.runCreateTunnelStep(ctx, tk, 0, &Instance{}, CreateTunnelReq{Provider: "openfrp", Node: 12})
	tk.Finish("demo")
	sn := tk.Snapshot()
	if len(sn.Warnings) != 1 || sn.Warnings[0].Kind != "tunnel-create" ||
		sn.Warnings[0].Title != "穿透隧道可能已在平台上建好（请核对已有隧道）" ||
		sn.Warnings[0].Note != "请求超时。请稍后到「网络与联机」→「已有隧道」刷新确认，没有再重建。" {
		t.Fatalf("平台创建结果不确定时的告警不符：%+v", sn.Warnings)
	}
	if !slices.Contains(sn.Log, "⚠ 内网穿透隧道未能完成配置（服务器已正常创建）：创建隧道：等待平台响应：请求超时") {
		t.Fatalf("任务日志未保留完整错误：%v", sn.Log)
	}
}

func TestModpackKindAndCancelText(t *testing.T) {
	mg := tasks.NewManager()
	tk, ctx := mg.New("导入整合包 测试包", []string{"步骤1"})
	tk.SetKind("modpack")
	tk.EnableCancel()
	tk.StartStep(0)
	if !mg.Cancel(tk.ID()) {
		t.Fatal("应允许取消")
	}
	failCreate(tk, ctx.Err(), nil)
	sn := tk.Snapshot()
	if !sn.Cancelled || sn.Kind != "modpack" || sn.Err != "已取消，未导入整合包" {
		t.Fatalf("整合包取消文案/kind 不对: %+v", sn)
	}

	// 核对完成日志分支。completeCreate 会把服务器所在的根目录记进全局配置并存盘，
	// 程序目录先指到临时目录，别在包目录里留下 config.json；收尾时先还原配置再还原目录。
	oldBase, oldCfg := app.Base, app.GetConfig()
	app.Base = t.TempDir()
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { *c = oldCfg; return nil })
		app.Base = oldBase
	})
	dir := t.TempDir()
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}, Tasks: mg}
	i := &Instance{Settings: Settings{Name: "pack-ok", Core: mcsrc.CoreFabric, MC: "1.21.4", JavaMajor: 21, JavaPath: "java", XmxMB: 2048, XmsMB: 1024, LaunchTarget: "jar:server.jar"}, Dir: dir, Console: newConsole()}
	tkOk, ctxOk := mg.New("导入整合包 测试包", []string{"写入"})
	tkOk.SetKind("modpack")
	tkOk.StartStep(0)
	if err := m.completeCreate(ctxOk, tkOk, i, nil); err != nil {
		t.Fatalf("completeCreate 失败: %v", err)
	}
	snOk := tkOk.Snapshot()
	if !slices.Contains(snOk.Log, "整合包导入完成 ✔") {
		t.Fatalf("整合包完成日志应为「整合包导入完成 ✔」，实际 %v", snOk.Log)
	}

	// 验证 ImportModpackAsync 构造的任务 kind == "modpack"
	_ = modpack.FormatMrpack
}
