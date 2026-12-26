package tunnel

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
)

func setupGlobalFrpsBase(t *testing.T) string {
	t.Helper()
	oldBase := app.Base
	oldKeyDir := secret.KeyDir()
	oldCfg := app.GetConfig()
	dir := t.TempDir()
	app.Base = dir
	secret.SetKeyDir(dir)
	// 重置内存里的配置但不落盘，验证「没有老自建隧道时不写 config.json」
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { *c = oldCfg; return nil })
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	return dir
}

func resetMemConfig(t *testing.T) {
	t.Helper()
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestCustomFrpsPortRange(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		base := Tunnel{Name: "自建", Provider: "custom", LocalPort: 1, RemotePort: 65535}
		if legacy {
			base.ServerAddr, base.ServerPort = "frp.example", 65535
		}
		if err := validate(&base); err != nil {
			t.Fatalf("合法端口被拒绝：%v", err)
		}
		for _, port := range []int{0, 65536} {
			bad := base
			bad.LocalPort = port
			if validate(&bad) == nil {
				t.Errorf("接受了无效本地端口 %d，独立服务端 %v", port, legacy)
			}
			bad = base
			bad.RemotePort = port
			if validate(&bad) == nil {
				t.Errorf("接受了无效公网端口 %d，独立服务端 %v", port, legacy)
			}
			if legacy {
				bad = base
				bad.ServerPort = port
				if validate(&bad) == nil {
					t.Errorf("接受了无效服务端端口 %d", port)
				}
			}
		}
	}
}

func TestGlobalFrpsAddUpdateAndPublicAddr(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	setupGlobalFrpsBase(t)
	resetMemConfig(t)

	m := NewManager()
	// 新建一条「用设置里的」自建隧道（serverAddr="", serverPort=0）
	added, err := m.Add(Tunnel{Provider: "custom", Name: "全局自建", RemotePort: 25566, LocalPort: 25565})
	if err != nil {
		t.Fatalf("新建使用全局 frps 的隧道失败：%v", err)
	}
	if !added.UsesGlobalFrps() {
		t.Fatalf("期望 UsesGlobalFrps=true：%+v", added)
	}
	list := m.List()
	if len(list) != 1 || !list[0].ServerFromSettings || list[0].HasCredential {
		t.Fatalf("列表里应标记 serverFromSettings=true 且无单条凭据：%+v", list)
	}

	// 全局未配置时启动应明确提示先去全局设置填
	if err := m.Start(added.ID); err == nil || !strings.Contains(err.Error(), "全局设置") {
		t.Fatalf("全局未配 frps 时启动应报提示去全局设置，实际：%v", err)
	}

	// handleLineMasked 使用 runState.serverAddr 拼出公网地址，而不是空的 t.ServerAddr
	rs := &runState{serverAddr: "frp.example.com"}
	m.handleLine(m.get(added.ID), rs, "[frpc] start proxy success")
	if got := m.List()[0].PublicAddr; got != "frp.example.com:25566" {
		t.Fatalf("公网地址应为 frp.example.com:25566，实际 %q", got)
	}

	// 旧的独立服务端自建隧道可以一键改用全局设置，无需重填凭据
	legacy, err := m.Add(Tunnel{Provider: "custom", Name: "老自建", ServerAddr: "old.example.com", ServerPort: 7001, RemotePort: 25567, LocalPort: 25565, Credential: "tok-old"})
	if err != nil {
		t.Fatalf("新建老自建失败：%v", err)
	}
	empty := ""
	zero := 0
	if err := m.PatchOpt(legacy.ID, Patch{ServerAddr: &empty, ServerPort: &zero}, UpdateOpts{}); err != nil {
		t.Fatalf("老自建切到全局设置不应要求重填凭据：%v", err)
	}
	for _, st := range m.List() {
		if st.ID == legacy.ID && (!st.ServerFromSettings || st.HasCredential || st.ServerAddr != "" || st.ServerPort != 0) {
			t.Fatalf("切到全局设置后的状态不对：%+v", st)
		}
	}
}

func TestMigrateGlobalFrpsConfigWriteFailureKeepsLegacy(t *testing.T) {
	setupGlobalFrpsBase(t)
	resetMemConfig(t)
	m := NewManager()
	if _, err := m.Add(Tunnel{Provider: "custom", Name: "独立", ServerAddr: "legacy.example", ServerPort: 7000,
		RemotePort: 30001, LocalPort: 25565, Credential: "legacy-token"}); err != nil {
		t.Fatal(err)
	}
	// 模拟全局配置无法替换。迁移失败后重启仍须能读回独立服务端和凭据。
	if err := os.Rename(app.ConfigFile(), app.ConfigFile()+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(app.ConfigFile(), 0o700); err != nil {
		t.Fatal(err)
	}
	m.MigrateGlobalFrps()
	if cfg := app.GetConfig(); cfg.FrpsMigrated || cfg.FrpsAddr != "" || app.FrpsToken() != "" {
		t.Error("全局配置未写入时不应迁移令牌或标记完成")
	}
	for _, manager := range []*Manager{m, NewManager()} {
		list := manager.List()
		if len(list) != 1 || list[0].ServerAddr != "legacy.example" || !list[0].HasCredential {
			t.Error("全局设置保存失败后丢失独立服务端或凭据")
		}
	}
}

func TestMigrateGlobalFrps(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	dir := setupGlobalFrpsBase(t)
	resetMemConfig(t)
	// 先删掉 resetMemConfig 写出的 config.json，验证无自建隧道时不落盘
	_ = os.Remove(filepath.Join(dir, "config.json"))

	m0 := NewManager()
	m0.MigrateGlobalFrps()
	if _, err := os.Stat(filepath.Join(dir, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("没有老自建隧道时 MigrateGlobalFrps 不应写 config.json：%v", err)
	}

	// 准备三条自建隧道：t1 和 t2 同服务端+同令牌，t3 不同服务端，另加一条樱花隧道
	t1, err := m0.Add(Tunnel{Provider: "custom", Name: "一服", ServerAddr: "frp.a.example", ServerPort: 7000, RemotePort: 25565, LocalPort: 25565, Credential: "tok-a"})
	if err != nil {
		t.Fatal(err)
	}
	t2, err := m0.Add(Tunnel{Provider: "custom", Name: "二服", ServerAddr: "frp.a.example", ServerPort: 7000, RemotePort: 25566, LocalPort: 25566, Credential: "tok-a"})
	if err != nil {
		t.Fatal(err)
	}
	t3, err := m0.Add(Tunnel{Provider: "custom", Name: "另台", ServerAddr: "frp.b.example", ServerPort: 7001, RemotePort: 25567, LocalPort: 25567, Credential: "tok-b"})
	if err != nil {
		t.Fatal(err)
	}
	t4, err := m0.Add(Tunnel{Provider: "custom", Name: "同址异密", ServerAddr: "frp.a.example", ServerPort: 7000, RemotePort: 25568, LocalPort: 25568, Credential: "tok-other"})
	if err != nil {
		t.Fatal(err)
	}

	m := NewManager()
	m.MigrateGlobalFrps()

	cfg := app.GetConfig()
	if cfg.FrpsAddr != "frp.a.example" || cfg.FrpsPort != 7000 || !cfg.FrpsMigrated {
		t.Fatalf("全局 frps 应迁移自第一条自建隧道：%+v", cfg)
	}
	if got := app.FrpsToken(); got != "tok-a" {
		t.Fatalf("全局 frps 令牌应为 tok-a，实际 %q", got)
	}
	byID := map[string]Status{}
	for _, st := range m.List() {
		byID[st.ID] = st
	}
	if !byID[t1.ID].ServerFromSettings || !byID[t2.ID].ServerFromSettings {
		t.Fatalf("与全局一致的 t1、t2 应转为 serverFromSettings=true：t1=%+v t2=%+v", byID[t1.ID], byID[t2.ID])
	}
	if byID[t3.ID].ServerFromSettings || byID[t3.ID].ServerAddr != "frp.b.example" {
		t.Fatalf("不同服务端的 t3 不应被迁移：%+v", byID[t3.ID])
	}
	if byID[t4.ID].ServerFromSettings || byID[t4.ID].ServerAddr != "frp.a.example" {
		t.Fatalf("令牌不同的 t4 不应被迁移：%+v", byID[t4.ID])
	}

	// 用户清空全局设置后，再次调用 MigrateGlobalFrps 不得重新把 t3 填回全局设置
	_, _ = app.UpdateConfig(func(c *app.Config) error { c.FrpsAddr = ""; c.FrpsPort = 0; return nil })
	_ = app.SetFrpsToken("")
	m2 := NewManager()
	m2.MigrateGlobalFrps()
	if c2 := app.GetConfig(); c2.FrpsAddr != "" || c2.FrpsPort != 0 {
		t.Fatalf("已迁移过后清空全局设置，重开不应再次回填：%+v", c2)
	}
}
