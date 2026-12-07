package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

func TestRemoteAdminAllowlistMatrix(t *testing.T) {
	reg, _ := newCatalog(t)
	NewMCP(reg, "test-token")
	ctx := context.Background()

	wantAllowed := []string{
		"account.overview", "account.nodes", "account.tunnels",
		"account.openfrp.authorize", "account.openfrp.cancel", "account.natfrp.connect",
		"account.disconnect", "account.tunnel.create", "account.tunnel.import", "account.tunnel.delete",
		"tunnel.move",
		"instance.import.scan", "instance.import.discard", "instance.import.create",
		"instance.import.pending", "instance.import.pending.resolve",
		"toolbox.serverpack.import", "toolbox.serverpack.trust",
		"app.trustedhost.remove",
		"ai.provider.set", "ai.models.list", "ai.test", "ai.quota.set",
		"ai.assistant.set", "ai.prices.set", "ai.prices.refresh",
		"gameai.set", "gameai.whitelist",
		"java.check", "java.redownload", "java.download", "java.remove",
		"app.cache.clean", "instance.creating.list", "instance.creating.discard",
		"instance.adopt.scan", "instance.adopt",
	}
	wantStrictLocal := []string{
		"mcp.set", "mcp.token.reset", "mcp.config",
		"world.import.scanpath", "world.launchers.list", "world.launchers.add", "world.launchers.remove",
		"java.add", "ai.readfiles.set", "toolbox.serverpack.save",
		"app.relocate.execute", "host.pickdir", "host.openpath",
		"instance.opendir", "instance.backup.saveas",
		"music.sources", "music.start", "music.system.confirm",
	}
	slices.Sort(wantAllowed)
	slices.Sort(wantStrictLocal)

	var gotAllowed, gotStrict []string
	for _, op := range reg.List() {
		if !op.LocalOnly {
			if op.AllowRemoteAdmin {
				t.Errorf("%s 未标 LocalOnly 却设了 AllowRemoteAdmin=true", op.Name)
			}
			continue
		}
		if op.AllowRemoteAdmin {
			gotAllowed = append(gotAllowed, op.Name)
		} else {
			gotStrict = append(gotStrict, op.Name)
		}
	}
	slices.Sort(gotAllowed)
	slices.Sort(gotStrict)
	if !slices.Equal(gotAllowed, wantAllowed) {
		t.Fatalf("AllowRemoteAdmin 清单不符：\ngot:  %v\nwant: %v", gotAllowed, wantAllowed)
	}
	if !slices.Equal(gotStrict, wantStrictLocal) {
		t.Fatalf("严格仅本机清单不符：\ngot:  %v\nwant: %v", gotStrict, wantStrictLocal)
	}

	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-rem", RemoteAdmin: true}
	plainLAN := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.99"}

	// 全部严格 LocalOnly 对 RemoteAdmin 必须声明式直接 403（解析坏参数之前就拦）
	for _, name := range wantStrictLocal {
		if err := reg.Check(remoteAdmin, name); ops.CodeOf(err) != 403 {
			t.Errorf("Check(remoteAdmin, %s) = %v, want 403", name, err)
		}
		if _, err := reg.Do(ctx, remoteAdmin, name, ops.Args(`{bad`)); ops.CodeOf(err) != 403 {
			t.Errorf("Do(remoteAdmin, %s) = %v, want 403", name, err)
		}
	}
	// 普通未认证 LAN 对全部 LocalOnly（含 AllowRemoteAdmin）必须 403
	for _, opName := range append(slices.Clone(wantAllowed), wantStrictLocal...) {
		if _, err := reg.Do(ctx, plainLAN, opName, ops.Args(`{bad`)); ops.CodeOf(err) != 403 {
			t.Errorf("Do(plainLAN, %s) = %v, want 403", opName, err)
		}
	}
	// AllowRemoteAdmin 对 RemoteAdmin 通过 Check
	for _, name := range wantAllowed {
		if err := reg.Check(remoteAdmin, name); err != nil {
			t.Errorf("Check(remoteAdmin, %s) = %v, want nil", name, err)
		}
	}
}

func TestLinuxHeadlessDisabledOpsAndAppInfo(t *testing.T) {
	oldForce := testForceLinuxPlatform
	testForceLinuxPlatform = true
	t.Cleanup(func() { testForceLinuxPlatform = oldForce })

	reg, _ := newCatalog(t)
	ctx := context.Background()

	v, err := reg.Do(ctx, localUI, "app.info", nil)
	if err != nil {
		t.Fatal(err)
	}
	info := v.(map[string]any)
	if info["platform"] != runtime.GOOS || info["headless"] != true {
		t.Fatalf("app.info 缺少或错误 platform/headless：platform=%v headless=%v", info["platform"], info["headless"])
	}

	headlessBlocked := []struct {
		name string
		args string
	}{
		{"host.pickdir", `{}`},
		{"host.openpath", `{"path":"."}`},
		{"instance.opendir", `{"inst":"生存服"}`},
		{"instance.backup.saveas", `{"inst":"生存服","file":"a.zip"}`},
		{"music.sources", `{}`},
		{"music.start", `{"inst":"生存服","mode":"system"}`},
		{"music.system.confirm", `{}`},
		{"app.relocate.check", `{}`},
		{"app.relocate.execute", `{"destDir":"."}`},
	}
	for _, tc := range headlessBlocked {
		if _, err := reg.Do(ctx, localUI, tc.name, ops.Args(tc.args)); err == nil || !strings.Contains(err.Error(), "Linux 无界面") {
			t.Errorf("Linux 无界面下 %s 应明确报错不支持，实际：%v", tc.name, err)
		}
	}
}

func TestRemoteAdminConfigPasswordStrengthAndShutdown(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI 测试仅在 Windows 上运行")
	}
	reg, _ := newCatalog(t)
	ctx := context.Background()

	// 先由本机测密码强度与 bcrypt cost=12
	weakPasswords := []string{
		"short1!",
		strings.Repeat("a", 73),
		"onlylowercase",
		"aaaaaaaaaaaaaaaa",
		"abababababababab",
		"123456789012",
		"987654321098",
		"qwertyuiop12",
		"minedeck1234",
		"minecraft2026",
		"password1234",
		"admin12345678",
	}
	for _, pw := range weakPasswords {
		if _, err := reg.Do(ctx, localUI, "app.config.set", ops.ArgsOf(map[string]any{"lanPassword": pw})); err == nil {
			t.Errorf("弱密码 %q 应被拒绝", pw)
		}
	}

	goodPW := "MineDeck!Strong99"
	if _, err := reg.Do(ctx, localUI, "app.config.set", ops.ArgsOf(map[string]any{"lanPassword": goodPW})); err != nil {
		t.Fatalf("强密码应通过：%v", err)
	}
	cost, err := bcrypt.Cost([]byte(app.GetConfig().AccessPasswordHash))
	if err != nil || cost != 12 {
		t.Fatalf("访问密码应使用 bcrypt cost=12，实际 cost=%d err=%v", cost, err)
	}

	var verifyCalls int
	remoteAdmin := ops.Caller{
		Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-1", RemoteAdmin: true,
		VerifyCurrentPassword: func(pw string) error {
			verifyCalls++
			if pw != goodPW {
				return ops.Errorf(401, "当前密码不对")
			}
			return nil
		},
	}

	// updateRepo / serversDir / backupsDir / defenderAsk 死锁 local
	for _, body := range []map[string]any{
		{"updateRepo": "evil/repo"},
		{"serversDir": t.TempDir()},
		{"backupsDir": t.TempDir()},
		{"defenderAsk": app.DefenderAskDone},
	} {
		if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(body)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 修改 %v 应回 403，实际：%v", body, err)
		}
	}

	// frps* / tosAccepted / onboarded 放行给 RemoteAdmin
	if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(map[string]any{
		"frpsAddr": "frp.example.com", "frpsPort": 7000, "frpsToken": "tok-remote-1",
		"tosAccepted": true, "onboarded": true,
	})); err != nil {
		t.Fatalf("RemoteAdmin 修改 frps/tos/onboarded 失败：%v", err)
	}

	// lanPassword / listenLan / app.shutdown 对 RemoteAdmin 必须核验 currentPassword
	for _, body := range []map[string]any{
		{"listenLan": true},
		{"listenLan": true, "currentPassword": "wrong-password"},
		{"lanPassword": "Another!Strong99", "currentPassword": "wrong-password"},
	} {
		if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(body)); ops.CodeOf(err) != 403 && ops.CodeOf(err) != 401 {
			t.Errorf("未核验通过 currentPassword 时 %v 应拒绝：%v", body, err)
		}
	}
	if _, err := reg.Do(ctx, remoteAdmin, "app.shutdown", ops.Args(`{}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("RemoteAdmin 缺 currentPassword 停服务应回 403：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "app.shutdown", ops.Args(`{"currentPassword":"bad"}`)); ops.CodeOf(err) != 401 {
		t.Fatalf("RemoteAdmin 错 currentPassword 停服务应回 401：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(map[string]any{
		"listenLan": true, "lanPassword": "Another!Strong99", "currentPassword": goodPW,
	})); err != nil {
		t.Fatalf("核验通过后应允许 RemoteAdmin 改密码与 listenLan：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "app.shutdown", ops.ArgsOf(map[string]any{"currentPassword": goodPW})); err != nil {
		t.Fatalf("核验通过后应允许 RemoteAdmin 停服务：%v", err)
	}
	if verifyCalls < 5 {
		t.Fatalf("VerifyCurrentPassword 应被实际调用多次，实际 %d", verifyCalls)
	}
}

func TestRemoteAdminAdoptAndPendingAndPortGuards(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	app.SetLocalAdminPort(17333)
	t.Cleanup(func() { app.SetLocalAdminPort(0) })

	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-rem", RemoteAdmin: true}

	// 1. imports/ 受控接管校验
	importsDir := filepath.Join(app.Base, "imports")
	srvSub := filepath.Join(importsDir, "my-old-srv")
	writeTestJar(t, filepath.Join(srvSub, "server.jar"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
		"version.json":         `{"id":"1.21.1","java_version":21}`,
	})
	_ = os.WriteFile(filepath.Join(srvSub, "eula.txt"), []byte("eula=true\n"), 0o644)

	outside := filepath.Join(t.TempDir(), "outside-srv")
	_ = os.MkdirAll(outside, 0o755)
	nested := filepath.Join(importsDir, "a", "b")
	_ = os.MkdirAll(nested, 0o755)

	for _, badDir := range []string{outside, importsDir, nested, app.Base, filepath.Join(app.Base, "servers", "生存服"), "relative-dir"} {
		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": badDir})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 扫描越界目录 %q 应回 403，实际：%v", badDir, err)
		}
		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
			"dir": badDir, "name": "bad", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar",
		})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 接管越界目录 %q 应回 403，实际：%v", badDir, err)
		}
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": srvSub, "root": t.TempDir()})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt.scan 传 root 应回 403：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": srvSub, "name": "ok1", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar", "place": "inplace",
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt 传 place=inplace 应回 403：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": srvSub})); err != nil {
		t.Fatalf("RemoteAdmin 扫描 imports/ 一级子目录失败：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": srvSub, "name": "ok-adopt", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar", "port": 25566,
	})); err != nil {
		t.Fatalf("RemoteAdmin 接管 imports/ 一级子目录应放行（默认复制进 servers）：%v", err)
	}
	if runtime.GOOS != "windows" {
		symDir := filepath.Join(importsDir, "sym-escape")
		_ = os.Symlink(outside, symDir)
		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": symDir})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 扫描 imports/ 符号链接目录应回 403，实际：%v", err)
		}
		badSub := filepath.Join(importsDir, "sub-with-link")
		_ = os.MkdirAll(badSub, 0o755)
		_ = os.Symlink(outside, filepath.Join(badSub, "escape"))
		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": badSub})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 扫描含外指符号链接的子目录应回 403，实际：%v", err)
		}
	}

	// 2. pending 与 pending.resolve 禁用 local/path
	for _, opName := range []string{"instance.import.pending", "instance.import.pending.resolve"} {
		var body map[string]any
		if opName == "instance.import.pending" {
			body = map[string]any{"taskId": "t-nope", "items": []map[string]any{{"id": "p1", "act": "local", "path": "/etc/passwd"}}}
		} else {
			body = map[string]any{"inst": "生存服", "items": []map[string]any{{"id": "p1", "act": "local", "path": "/etc/passwd"}}}
		}
		if _, err := reg.Do(ctx, remoteAdmin, opName, ops.ArgsOf(body)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin %s act=local 应回 403，实际：%v", opName, err)
		}
		body["items"] = []map[string]any{{"id": "p1", "act": "skip", "path": "/etc/passwd"}}
		if _, err := reg.Do(ctx, remoteAdmin, opName, ops.ArgsOf(body)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin %s 带非空 path 应回 403，实际：%v", opName, err)
		}
	}

	// 3. 统一隧道目标守卫（tunnel.add / tunnel.update / tunnel.start / instance.props.set）
	badTunnelCases := []string{
		`{"provider":"custom","name":"bad1","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localIp":"192.168.1.50","localPort":25565}`,
		`{"provider":"openfrp","name":"bad2","credential":"k","proxyId":"12345"}`,
		`{"provider":"custom","name":"bad3","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":22}`,
		`{"provider":"custom","name":"bad4","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":27333}`,
		`{"provider":"custom","name":"bad5","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":17333}`,
		`{"provider":"custom","name":"bad6","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":3306}`,
	}
	for _, raw := range badTunnelCases {
		if _, err := reg.Do(ctx, remoteAdmin, "tunnel.add", ops.Args(raw)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin tunnel.add %s 应回 403，实际：%v", raw, err)
		}
	}
	// 匹配实例「生存服」默认 25565 端口且 localIp 为空/127.0.0.1 应放行
	added, err := reg.Do(ctx, remoteAdmin, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"ok-mc","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localIp":"127.0.0.1","localPort":25565}`))
	if err != nil {
		t.Fatalf("合规 tunnel.add 应放行：%v", err)
	}
	tunID := added.(*tunnel.Tunnel).ID

	for _, badPatch := range []string{
		`{"id":"` + tunID + `","localPort":22}`,
		`{"id":"` + tunID + `","localPort":3306}`,
		`{"id":"` + tunID + `","localIp":"10.0.0.2"}`,
		`{"id":"` + tunID + `","provider":"natfrp","proxyId":"10"}`,
	} {
		if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.Args(badPatch)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin tunnel.update %s 应回 403，实际：%v", badPatch, err)
		}
	}

	// 本机提前加了一条指向 3306 的隧道，RemoteAdmin tunnel.start 必须在拉起 frpc 前回 403
	badLocal, err := reg.Do(ctx, localUI, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"host-db","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30002,"localPort":3306}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.start", ops.ArgsOf(map[string]string{"id": badLocal.(*tunnel.Tunnel).ID})); ops.CodeOf(err) != 403 {
		t.Fatalf("RemoteAdmin 启动指向未登记端口 3306 的隧道应回 403，实际：%v", err)
	}

	// instance.props.set 不得把端口改到 22 / 27333 / 17333
	for _, badPort := range []string{"22", "27333", "17333"} {
		if _, err := reg.Do(ctx, remoteAdmin, "instance.props.set", ops.ArgsOf(map[string]any{
			"inst": "生存服", "pairs": []map[string]string{{"key": "server-port", "value": badPort}},
		})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin 改 server-port=%s 应回 403，实际：%v", badPort, err)
		}
	}

	// worldOwner 优先使用 SessionID
	c1 := ops.Caller{Source: ops.SrcLAN, Actor: "1.2.3.4", SessionID: "sess-xyz", RemoteAdmin: true}
	c2 := ops.Caller{Source: ops.SrcLAN, Actor: "5.6.7.8", SessionID: "sess-xyz", RemoteAdmin: true}
	if worldOwner(c1) != "sess|sess-xyz" || worldOwner(c1) != worldOwner(c2) {
		t.Fatalf("worldOwner 应按 SessionID 绑定：%q vs %q", worldOwner(c1), worldOwner(c2))
	}

	// 验证 stripJSONFields 清除 root / localSource / uploadId / dest
	stripped := stripJSONFields(json.RawMessage(`{"uploadId":"u1","name":"s","root":"/tmp/x","localSource":"/etc","port":25565}`), "uploadId", "root", "localSource")
	var decoded map[string]any
	if err := json.Unmarshal(stripped, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, has := decoded["root"]; has {
		t.Fatalf("重试参数仍保留 root：%s", stripped)
	}
	if _, has := decoded["localSource"]; has {
		t.Fatalf("重试参数仍保留 localSource：%s", stripped)
	}
	if _, has := decoded["uploadId"]; has {
		t.Fatalf("重试参数仍保留 uploadId：%s", stripped)
	}
}

func TestRemoteAdminTwoStepImportAndTunnelMoveGuards(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-rem2", RemoteAdmin: true}

	impDir := filepath.Join(app.CacheDir, "import")
	paperJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF":   []byte("Manifest-Version: 1.0\nMain-Class: io.papermc.paperclip.Main\n"),
		"META-INF/versions.list": []byte("0000\t1.21.4\tpaper-1.21.4.jar\n"),
	})
	srvZip := makeStage3Zip(t, impDir, map[string][]byte{
		"paper-1.21.4-230.jar": paperJar,
		"server.properties":    []byte("server-port=25588\nmotd=Remote Server\nonline-mode=false\n"),
		"eula.txt":             []byte("eula=true\n"),
	})

	scanAny, err := reg.Do(ctx, remoteAdmin, "instance.import.scan", ops.ArgsOf(map[string]any{
		"file": srvZip, "fileName": "remote-srv.zip",
	}))
	if err != nil {
		t.Fatalf("RemoteAdmin instance.import.scan 失败：%v", err)
	}
	uploadID, _ := scanAny.(map[string]any)["uploadId"].(string)
	if uploadID == "" {
		t.Fatal("缺少 uploadId")
	}

	// instance.import.create 不允许非本机带 root / localSource / 非法端口
	for _, bad := range []map[string]any{
		{"uploadId": uploadID, "name": "rem1", "root": t.TempDir(), "eula": true},
		{"uploadId": uploadID, "name": "rem1", "localSource": t.TempDir(), "eula": true},
		{"uploadId": uploadID, "name": "rem1", "port": 22, "eula": true},
		{"uploadId": uploadID, "name": "rem1", "port": 27333, "eula": true},
	} {
		if _, err := reg.Do(ctx, remoteAdmin, "instance.import.create", ops.ArgsOf(bad)); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin instance.import.create %v 应回 403，实际：%v", bad, err)
		}
	}

	// instance.import / instance.create 非法端口拦截
	if _, err := reg.Do(ctx, remoteAdmin, "instance.create", ops.ArgsOf(map[string]any{
		"name": "badport", "core": "paper", "mc": "1.21.4", "port": 22, "eula": true,
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin instance.create port=22 应回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.import", ops.ArgsOf(map[string]any{
		"file": srvZip, "name": "badimp", "port": 27333, "eula": true,
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin instance.import port=27333 应回 403，实际：%v", err)
	}

	// 验证 tunnel.move 端口守卫对非本机生效（即使未匹配实例，22/3306 必须 403）
	env := newFakeMoveEnv()
	env.connected["openfrp"] = true
	env.tunnels["t1"] = tunnel.Status{
		Tunnel: tunnel.Tunnel{ID: "t1", Provider: "openfrp", Name: "t1", ProxyID: "100", LocalPort: 25565, Purpose: tunnel.PurposeGame},
	}
	for _, badPort := range []int{22, 3306, 27333} {
		if _, err := (&cat{Env: Env{Mgr: newTestMgrOnly(t), Port: 27333}}).startTunnelMoveWithCaller(
			remoteAdmin,
			tunnelMoveArgs{ID: "t1", Provider: "openfrp", Mode: "create", Node: 1, LocalPort: badPort},
			env, env, defaultMoveTiming,
		); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin tunnel.move localPort=%d 应回 403，实际：%v", badPort, err)
		}
	}

	// 清理暂存包
	if _, err := reg.Do(ctx, remoteAdmin, "instance.import.discard", ops.ArgsOf(map[string]any{"uploadId": uploadID})); err != nil {
		t.Fatalf("RemoteAdmin instance.import.discard 失败：%v", err)
	}
}

func newTestMgrOnly(t *testing.T) *inst.Manager {
	t.Helper()
	m, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

type fakeSecNatFrp struct {
	mu      sync.Mutex
	tunnels []map[string]any
	nextID  int
}

func (f *fakeSecNatFrp) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(code int, v any) (*http.Response, error) {
		b, _ := json.Marshal(v)
		return &http.Response{
			StatusCode: code,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(b))),
			Request:    r,
		}, nil
	}
	if r.URL.Host != "api.natfrp.com" {
		return nil, errors.New("测试外呼被拦截：" + r.URL.Host)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch strings.TrimPrefix(r.URL.Path, "/v4") {
	case "/user/info":
		return reply(200, map[string]any{"name": "steve", "tunnels": 5, "group": map[string]any{"name": "普通用户", "level": 0}, "traffic": []any{0, 1}})
	case "/nodes":
		return reply(200, map[string]any{
			"5": map[string]any{"name": "node5", "host": "sk-5.natfrp.cloud", "vip": 0, "flag": 4 | 8 | 32},
		})
	case "/tunnels":
		if r.Method == http.MethodGet {
			return reply(200, f.tunnels)
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.nextID++
		id := 710000 + f.nextID
		f.tunnels = append(f.tunnels, map[string]any{
			"id": id, "name": in["name"], "type": in["type"], "node": in["node"],
			"local_ip": in["local_ip"], "local_port": in["local_port"], "remote": "41001", "status": 0,
		})
		return reply(201, map[string]any{"id": id, "name": in["name"], "remote": "41001"})
	default:
		return nil, errors.New("未预期的路径：" + r.URL.Path)
	}
}

func TestRemoteAdminAccountTunnelPortGuard(t *testing.T) {
	newCatalog(t)
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	// newCatalog(t) 默认建了名为「生存服」、端口 25565 的实例
	if _, err := mgr.Get("生存服"); err != nil {
		t.Fatalf("缺少测试实例生存服：%v", err)
	}
	tun := tunnel.NewManager()
	plat := &fakeSecNatFrp{
		tunnels: []map[string]any{
			{"id": 700001, "name": "bad-ip", "type": "tcp", "node": 5, "local_ip": "192.168.1.50", "local_port": 25565, "remote": "41001"},
			{"id": 700002, "name": "bad-db", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 3306, "remote": "41002"},
			{"id": 700003, "name": "bad-ssh", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 22, "remote": "41003"},
			{"id": 700004, "name": "ok-mc", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 25565, "remote": "41004"},
		},
	}
	acc := frpacct.New(frpacct.Options{
		Keys: &acctKeys{m: map[string]string{}}, Tun: tun, WebPort: 27333,
		HTTP: &http.Client{Transport: plat},
	})
	t.Cleanup(acc.Close)
	reg := New(Env{Mgr: mgr, Tun: tun, Port: 27333, Accounts: acc})
	ctx := context.Background()
	localUI := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-acct", RemoteAdmin: true}

	if _, err := reg.Do(ctx, localUI, "account.natfrp.connect", ops.Args(`{"accessKey":"`+acctFakeKey+`"}`)); err != nil {
		t.Fatalf("连接账户失败：%v", err)
	}

	// account.tunnel.create 拦截非本机非法端口
	for _, badPort := range []int{22, 3306, 27333} {
		if _, err := reg.Do(ctx, remoteAdmin, "account.tunnel.create", ops.ArgsOf(map[string]any{
			"provider": "natfrp", "node": 5, "localPort": badPort,
		})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin account.tunnel.create localPort=%d 应回 403，实际：%v", badPort, err)
		}
	}
	if _, err := reg.Do(ctx, remoteAdmin, "account.tunnel.create", ops.ArgsOf(map[string]any{
		"provider": "natfrp", "node": 5, "localPort": 25565, "bound": "生存服",
	})); err != nil {
		t.Fatalf("RemoteAdmin account.tunnel.create 匹配实例端口 25565 应放行：%v", err)
	}

	// account.tunnel.import 核验平台侧 local_ip 与 local_port
	for _, badID := range []string{"700001", "700002", "700003"} {
		if _, err := reg.Do(ctx, remoteAdmin, "account.tunnel.import", ops.ArgsOf(map[string]any{
			"provider": "natfrp", "proxyId": badID,
		})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin account.tunnel.import proxyId=%s 应回 403，实际：%v", badID, err)
		}
	}
	if _, err := reg.Do(ctx, remoteAdmin, "account.tunnel.import", ops.ArgsOf(map[string]any{
		"provider": "natfrp", "proxyId": "700004", "bound": "生存服",
	})); err != nil {
		t.Fatalf("RemoteAdmin account.tunnel.import 合规隧道 700004 应放行：%v", err)
	}
}
