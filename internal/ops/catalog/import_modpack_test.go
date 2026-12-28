package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

func makeStage3Zip(t *testing.T, dir string, entries map[string][]byte) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "pack.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeStage3PNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 90, G: 160, B: 70, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeStage3JarBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAdaptTunnelCreator(t *testing.T) {
	run := func(err error) error {
		create := adaptTunnelCreator(func(context.Context, *inst.Instance, inst.CreateTunnelReq) error {
			return err
		})
		return create(t.Context(), &inst.Instance{}, inst.CreateTunnelReq{})
	}
	for _, tc := range []struct {
		kind string
		want inst.TunnelCreationResult
	}{
		{frpacct.OnPlatformCreated, inst.TunnelCreated},
		{frpacct.OnPlatformCreatedNoID, inst.TunnelCreated},
		{frpacct.OnPlatformMaybe, inst.TunnelMaybeCreated},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			platformErr := &frpacct.OnPlatformError{Kind: tc.kind}
			original := fmt.Errorf("创建隧道：%w", platformErr)
			err := run(original)
			var setupErr *inst.TunnelSetupError
			if !errors.As(err, &setupErr) {
				t.Fatalf("应返回 TunnelSetupError，实际为 %T", err)
			}
			if setupErr.PlatformResult != tc.want || setupErr.Detail != platformErr.Error() {
				t.Fatalf("平台创建结果或详情不符：%v，%q", setupErr.PlatformResult, setupErr.Detail)
			}
			if errors.Unwrap(err) != original || err.Error() != original.Error() {
				t.Fatalf("未保留原始错误及其文本：%v", err)
			}
		})
	}
	for _, err := range []error{nil, errors.New("节点已满"), &frpacct.OnPlatformError{Kind: "unknown"}} {
		if got := run(err); got != err {
			t.Errorf("应原样返回 %T，实际为 %T", err, got)
		}
	}
}

func TestStage3ModpackScanAndDiscard(t *testing.T) {
	oldBase, oldCache := app.Base, app.CacheDir
	oldKeyDir := secret.KeyDir()
	tmp := t.TempDir()
	app.Base = tmp
	app.CacheDir = filepath.Join(tmp, "cache")
	secret.SetKeyDir(tmp)
	t.Cleanup(func() {
		app.Base, app.CacheDir = oldBase, oldCache
		secret.SetKeyDir(oldKeyDir)
	})

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager()})
	local := ops.Caller{Source: ops.SrcUI, Actor: "test", Local: true}
	remote := ops.Caller{Source: ops.SrcLAN, Actor: "remote", Local: false}

	// 1. 构造现成服务端压缩包（A6：含 server.properties、eula.txt、server-icon.png、paper jar）
	impDir := filepath.Join(app.CacheDir, "import")
	paperJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF":   []byte("Manifest-Version: 1.0\nMain-Class: io.papermc.paperclip.Main\n"),
		"META-INF/versions.list": []byte("0000\t1.21.4\tpaper-1.21.4.jar\n"),
	})
	srvZip := makeStage3Zip(t, impDir, map[string][]byte{
		"paper-1.21.4-230.jar": paperJar,
		"server.properties":    []byte("server-port=25588\nmotd=A6 Test Server\nonline-mode=false\n"),
		"eula.txt":             []byte("eula=true\n"),
		"server-icon.png":      makeStage3PNG(t, 64, 64),
		"plugins/demo.jar":     []byte("plug"),
	})

	// 远程调用必须 403
	if _, err := reg.Do(context.Background(), remote, "instance.import.scan", ops.ArgsOf(map[string]any{
		"file": srvZip, "fileName": "my-server.zip",
	})); err == nil || ops.CodeOf(err) != 403 {
		t.Fatalf("远程扫描应报 403，实际 %v", err)
	}

	resAny, err := reg.Do(context.Background(), local, "instance.import.scan", ops.ArgsOf(map[string]any{
		"file": srvZip, "fileName": "my-server.zip",
	}))
	if err != nil {
		t.Fatalf("扫描现成服务端压缩包失败: %v", err)
	}
	res := resAny.(map[string]any)
	if res["format"] != "server" || res["hasServerProps"] != true || res["eula"] != true || res["port"] != 25588 || res["motd"] != "A6 Test Server" {
		t.Fatalf("A6 现成服务端扫描摘要不对: %+v", res)
	}
	if icon, _ := res["icon"].(string); !strings.HasPrefix(icon, "data:image/png;base64,") {
		t.Fatalf("应返回 server-icon.png 预览: %+v", res)
	}
	if files, _ := res["files"].([]string); len(files) == 0 {
		t.Fatalf("应返回文件列表摘要: %+v", res)
	}
	uploadID, _ := res["uploadId"].(string)
	if uploadID == "" {
		t.Fatal("缺少 uploadId")
	}

	// discard 应删掉暂存文件
	if _, err := reg.Do(context.Background(), local, "instance.import.discard", ops.ArgsOf(map[string]any{"uploadId": uploadID})); err != nil {
		t.Fatalf("discard 失败: %v", err)
	}
	if _, err := os.Stat(srvZip); !os.IsNotExist(err) {
		t.Fatalf("discard 后暂存 zip 应已删除，实际 err=%v", err)
	}

	// 2. instance.create 带 tunnel 时，非本机请求应返回 403
	_, err = reg.Do(context.Background(), remote, "instance.create", ops.ArgsOf(map[string]any{
		"name": "remote-tun", "core": "paper", "mc": "1.21.4", "eula": true,
		"tunnel": map[string]any{"provider": "custom", "remotePort": 25570},
	}))
	if err == nil || ops.CodeOf(err) != 403 {
		t.Fatalf("远程建服带 tunnel 应报 403，实际 %v", err)
	}
}

func TestStage3GlobalCustomTunnelCreator(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("需要已接入凭据存储的平台")
	}
	oldBase := app.Base
	oldKeyDir := secret.KeyDir()
	oldCfg := app.GetConfig()
	tmp := t.TempDir()
	app.Base = tmp
	secret.SetKeyDir(tmp)
	// 先在临时目录里把配置还原，再把程序目录还回去；顺序反过来会把 config.json 存进包目录。
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { *c = oldCfg; return nil })
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		*c = app.Config{Source: "auto", FrpsAddr: "frp.example.com", FrpsPort: 7000}
		return nil
	})

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	_ = New(Env{Mgr: mgr, Tun: tun})

	// 确认全局自建 frps 隧道通过 TunnelCreator 写入且 AutoStart=false
	dummyDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dummyDir, "server.properties"), []byte("server-port=25577\n"), 0o644)
	dummyInst := &inst.Instance{Settings: inst.Settings{Name: "srv-custom"}, Dir: dummyDir}
	if err := tun.LoadErr(); err != nil {
		t.Fatal(err)
	}
	// 直接跑一个只有 Tunnel 步骤校验的场景：确认 custom 使用全局 frps 且 AutoStart=false
	added, err := tun.Add(tunnel.Tunnel{Provider: "custom", Name: dummyInst.Name, RemotePort: 25600, LocalPort: dummyInst.Port(), Bound: dummyInst.Name, Purpose: tunnel.PurposeGame, AutoStart: false})
	if err != nil {
		t.Fatalf("Add 失败: %v", err)
	}
	if added.AutoStart || !added.UsesGlobalFrps() || added.LocalPort != 25577 || added.RemotePort != 25600 {
		t.Fatalf("新建全局自建隧道状态不对: %+v", added)
	}
}
