package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/java"
	"minedeck/internal/mcp"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
	"minedeck/internal/transfer"
	"minedeck/internal/tunnel"
)

func TestRemoteAdminAllowlistMatrix(t *testing.T) {
	reg, _ := newCatalog(t)
	NewMCP(reg, "test-token", nil, mcp.Links{})
	ctx := context.Background()

	wantAllowed := []string{
		"account.overview", "account.nodes", "account.tunnels",
		"account.openfrp.authorize", "account.openfrp.cancel", "account.natfrp.connect",
		"account.disconnect", "account.tunnel.create", "account.tunnel.import", "account.tunnel.delete", "account.tunnel.remote.delete",
		"tunnel.move",
		"instance.import", "instance.import.scan", "instance.import.convert", "instance.import.discard", "instance.import.create",
		"instance.import.pending", "instance.import.pending.resolve",
		"toolbox.serverpack.import", "toolbox.serverpack.trust",
		"app.trustedhost.remove",
		"ai.profile.save", "ai.profile.use", "ai.profile.remove", "ai.models.list", "ai.test", "ai.quota.set",
		"ai.assistant.set", "ai.prices.set", "ai.prices.refresh",
		"gameai.set", "gameai.whitelist",
		"java.check", "java.redownload", "java.download", "java.remove",
		"app.cache.clean", "instance.creating.list", "instance.creating.discard",
		"instance.adopt.scan", "instance.adopt",
		"instance.voice.setup",
		"files.lan.set",
	}
	wantStrictLocal := []string{
		"mcp.set", "mcp.token.reset", "mcp.config", "mcp.open",
		"world.import.scanpath", "world.launchers.list", "world.launchers.add", "world.launchers.remove",
		"java.add", "ai.readfiles.set", "toolbox.serverpack.save", "toolbox.serverpack.supplement",
		"app.relocate.execute", "host.pickdir", "host.openpath",
		"instance.opendir", "instance.backup.saveas", "instance.files.saveas",
		"music.sources", "music.start", "music.system.confirm", "music.settings.open",
		// 云服务器列表（2026-12-15 草图）：仅本机、不设 AllowRemoteAdmin
		"cloud.servers.list", "cloud.servers.add", "cloud.servers.update", "cloud.servers.delete",
		"cloud.conn.status", "cloud.conn.connect", "cloud.conn.cert", "cloud.conn.hostkey", "cloud.conn.token", "cloud.conn.entry", "cloud.conn.leave", "cloud.conn.disconnect",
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

func forceLinuxPlatform(t *testing.T) {
	t.Helper()
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
}

func TestLinuxHeadlessDisabledOpsAndAppInfo(t *testing.T) {
	forceLinuxPlatform(t)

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
		// instance.backup.saveas 不在这里：Linux 本机调时回 fallback，前端改走浏览器下载（见 TestStage4BackupSaveAsOp）
		{"music.sources", `{}`},
		{"music.start", `{"inst":"生存服","mode":"system"}`},
		{"music.system.confirm", `{}`},
		{"music.settings.open", `{}`},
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
	forceLinuxPlatform(t)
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
		"测试Test1!",
		"abcdef-Xy12!",
		"1q2w3e4r-AbCd",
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

	// frps* / tosAccepted / onboarded 放行给 RemoteAdmin（无 DPAPI 环境下仅跳过写 frpsToken，其余项照常实跑）
	frpsReq := map[string]any{
		"frpsAddr": "frp.example.com", "frpsPort": 7000,
		"tosAccepted": true, "onboarded": true,
	}
	if _, serr := secret.Seal("probe"); serr == nil {
		frpsReq["frpsToken"] = "tok-remote-1"
	}
	if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(frpsReq)); err != nil {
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
	forceLinuxPlatform(t)
	reg, mgr := newCatalogMgr(t)
	seedPortableJavaStub(t, 21)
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
	adoptRes, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": srvSub, "name": "ok-adopt", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar", "port": 25566,
	}))
	if err != nil {
		t.Fatalf("RemoteAdmin 接管 imports/ 一级子目录应放行（默认复制进 servers）：%v", err)
	}
	waitSecTaskDone(t, mgr, adoptRes.(map[string]string)["taskId"])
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
	forceLinuxPlatform(t)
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
	afterCreate              func()
	failDelete, deleteCalled bool
	mu                       sync.Mutex
	tunnels                  []map[string]any
	nextID                   int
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
	case "/tunnel/delete":
		f.deleteCalled = true
		var in struct {
			IDs string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		if !f.failDelete {
			for i, t := range f.tunnels {
				if fmt.Sprint(t["id"]) == in.IDs {
					f.tunnels = slices.Delete(f.tunnels, i, i+1)
					return reply(200, map[string]any{"deleted": []any{t["id"]}})
				}
			}
		}
		return reply(200, map[string]any{"deleted": []int{}})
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
		if f.afterCreate != nil {
			f.afterCreate()
		}
		return reply(201, map[string]any{"id": id, "name": in["name"], "remote": "41001"})
	default:
		return nil, errors.New("未预期的路径：" + r.URL.Path)
	}
}

func TestRemoteAdminAccountTunnelPortGuard(t *testing.T) {
	forceLinuxPlatform(t)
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
	if _, serr := secret.Seal("probe"); serr != nil {
		tun.SetSealer(func(s string) (string, error) {
			if s == "" {
				return "", nil
			}
			return "test-sealed:" + s, nil
		})
	}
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

func TestProtectedFilesIncludesDataSubdirAndRoot(t *testing.T) {
	newCatalog(t)
	got := protectedFiles()
	for _, name := range []string{"local.token", "sessions.json", "auth-audit.jsonl", "local.sock", "tls-selfsigned.key"} {
		wantData := filepath.Join(app.Base, "data", name)
		wantRoot := filepath.Join(app.Base, name)
		if !slices.Contains(got, wantData) {
			t.Errorf("protectedFiles 缺少 data 子目录敏感文件 %q：%v", wantData, got)
		}
		if !slices.Contains(got, wantRoot) {
			t.Errorf("protectedFiles 缺少根目录敏感文件 %q：%v", wantRoot, got)
		}
	}
	if !slices.Contains(got, app.SecretKeyFile()) {
		t.Errorf("protectedFiles 缺少加密密钥文件 %q：%v", app.SecretKeyFile(), got)
	}
}

func writeNamedZip(t *testing.T, zipPath string, entries map[string][]byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(zipPath)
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
	return zipPath
}

func makeTestTransferPack(t *testing.T, name string, core mcsrc.Core, kind string, extraFiles map[string][]byte) string {
	t.Helper()
	mf := transfer.Manifest{
		FormatVersion: transfer.FormatVersion,
		Mode:          transfer.ModeHandover,
		ExportedAt:    time.Now(),
		Instance:      inst.Settings{Name: name, Core: core, MC: "1.21.4", XmxMB: 2048, LaunchTarget: "jar:server.jar"},
		Core:          transfer.CoreRef{Core: core, MC: "1.21.4", Kind: kind},
		Full:          true,
	}
	mfBytes, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{
		"manifest.json":       mfBytes,
		"instance/server.jar": []byte("stub"),
		"instance/eula.txt":   []byte("eula=true\n"),
	}
	for k, v := range extraFiles {
		entries["instance/"+k] = v
	}
	outPath := filepath.Join(app.CacheDir, "transfer", "import", name+".mdpack")
	return writeNamedZip(t, outPath, entries)
}

func TestRemoteAdminPortZeroAndProxyBindSmugglingGuards(t *testing.T) {
	forceLinuxPlatform(t)
	reg, mgr := newCatalogMgr(t)
	seedPortableJavaStub(t, 21)
	ctx := context.Background()
	app.SetLocalAdminPort(17333)
	t.Cleanup(func() { app.SetLocalAdminPort(0) })

	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-port0", RemoteAdmin: true}
	importsDir := filepath.Join(app.Base, "imports")

	// 1. adopt / adopt.scan：port: 0 + server-port=22 / 27333 / 17333 必须全部回 403
	for _, tc := range []struct {
		dirName string
		port    string
	}{
		{"ssh-22-srv", "22"},
		{"web-27333-srv", "27333"},
		{"admin-17333-srv", "17333"},
	} {
		d := filepath.Join(importsDir, tc.dirName)
		writeTestJar(t, filepath.Join(d, "server.jar"), map[string]string{
			"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
			"version.json":         `{"id":"1.21.1","java_version":21}`,
		})
		_ = os.WriteFile(filepath.Join(d, "eula.txt"), []byte("eula=true\n"), 0o644)
		_ = os.WriteFile(filepath.Join(d, "server.properties"), []byte("server-port="+tc.port+"\n"), 0o644)

		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": d})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin adopt.scan(%s, server-port=%s) 应回 403，实际：%v", tc.dirName, tc.port, err)
		}
		if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
			"dir": d, "name": "bad-" + tc.dirName, "core": "vanilla", "mc": "1.21.1",
			"launchTarget": "jar:server.jar", "port": 0, "place": "copy",
		})); ops.CodeOf(err) != 403 {
			t.Errorf("RemoteAdmin adopt(%s, port=0, server-port=%s) 应回 403，实际：%v", tc.dirName, tc.port, err)
		}
	}

	// 1b. 正向验证：合规 server-port=25588 在 adopt.scan 与 adopt(port=0) 中仍正常放行
	okSrvDir := filepath.Join(importsDir, "ok-25588-srv")
	writeTestJar(t, filepath.Join(okSrvDir, "server.jar"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
		"version.json":         `{"id":"1.21.1","java_version":21}`,
	})
	_ = os.WriteFile(filepath.Join(okSrvDir, "eula.txt"), []byte("eula=true\n"), 0o644)
	_ = os.WriteFile(filepath.Join(okSrvDir, "server.properties"), []byte("server-port=25588\n"), 0o644)
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": okSrvDir})); err != nil {
		t.Errorf("RemoteAdmin adopt.scan(server-port=25588) 应放行：%v", err)
	}
	if okAdoptRes, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": okSrvDir, "name": "ok-port0-adopt", "core": "vanilla", "mc": "1.21.1",
		"launchTarget": "jar:server.jar", "port": 0, "place": "copy",
	})); err != nil {
		t.Errorf("RemoteAdmin adopt(port=0, server-port=25588) 应放行：%v", err)
	} else {
		waitSecTaskDone(t, mgr, okAdoptRes.(map[string]string)["taskId"])
	}

	// 2. adopt / adopt.scan：Velocity (bind=":22") 与 Waterfall (host=":22") 即使传 port=25565 也必须回 403
	velDir := filepath.Join(importsDir, "vel-ssh-22")
	writeTestJar(t, filepath.Join(velDir, "velocity.jar"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: com.velocitypowered.proxy.Velocity\r\nImplementation-Version: 3.4.0\r\n\r\n",
	})
	_ = os.WriteFile(filepath.Join(velDir, "velocity.toml"), []byte("config-version = \"2.7\"\nbind = \":22\"\n"), 0o644)
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": velDir})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt.scan(velocity bind=:22) 应回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": velDir, "name": "vel-bad", "core": "velocity", "mc": "3.4.0",
		"launchTarget": "jar:velocity.jar", "port": 25565, "place": "copy",
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt(velocity bind=:22, port=25565) 应回 403，实际：%v", err)
	}

	wfDir := filepath.Join(importsDir, "wf-admin-17333")
	writeTestJar(t, filepath.Join(wfDir, "waterfall.jar"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: io.github.waterfallmc.waterfall.WaterfallBootstrap\r\n\r\n",
	})
	_ = os.WriteFile(filepath.Join(wfDir, "config.yml"), []byte("listeners:\n- host: 0.0.0.0:17333\n  query_port: 25577\n"), 0o644)
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": wfDir})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt.scan(waterfall host=17333) 应回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": wfDir, "name": "wf-bad", "core": "waterfall", "mc": "1.21",
		"launchTarget": "jar:waterfall.jar", "port": 25565, "place": "copy",
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin adopt(waterfall host=17333) 应回 403，实际：%v", err)
	}

	// 3. instance.transfer.import：port: 0 偷渡包内 server-port=22 / 重复行末条 22 / 代理 bind=":22" 必须全部回 403
	tpSSH := makeTestTransferPack(t, "tp-ssh-22", mcsrc.CorePaper, "game", map[string][]byte{
		"server.properties": []byte("server-port=22\n"),
	})
	if _, err := reg.Do(ctx, remoteAdmin, "instance.transfer.import", ops.ArgsOf(map[string]any{
		"file": tpSSH, "name": "imp-ssh", "port": 0, "eula": true,
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin transfer.import(port=0, sum.Port=22) 应回 403，实际：%v", err)
	}
	tpDup := makeTestTransferPack(t, "tp-dup-22", mcsrc.CorePaper, "game", map[string][]byte{
		"server.properties": []byte("server-port=25565\nserver-port=22\n"),
	})
	if _, err := reg.Do(ctx, remoteAdmin, "instance.transfer.import", ops.ArgsOf(map[string]any{
		"file": tpDup, "name": "imp-dup", "port": 0, "eula": true,
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin transfer.import(port=0, 末条 server-port=22) 应回 403，实际：%v", err)
	}
	tpVel := makeTestTransferPack(t, "tp-vel-22", mcsrc.CoreVelocity, "proxy", map[string][]byte{
		"velocity.toml": []byte("bind = \"0.0.0.0:22\"\n"),
	})
	if _, err := reg.Do(ctx, remoteAdmin, "instance.transfer.import", ops.ArgsOf(map[string]any{
		"file": tpVel, "name": "imp-vel", "port": 25565,
	})); ops.CodeOf(err) != 403 {
		t.Errorf("RemoteAdmin transfer.import(velocity bind=22) 应回 403，实际：%v", err)
	}

	// 4. 两步整合包导入（instance.import.scan -> instance.import.create）与 instance.import：
	//    覆盖 server-port=22 (port:0)、重复 server-port、Velocity bind=":22"、Waterfall host=":22" 与 mrpack overrides/server.properties
	impDir := filepath.Join(app.CacheDir, "import")
	paperJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF":   []byte("Manifest-Version: 1.0\nMain-Class: io.papermc.paperclip.Main\n"),
		"META-INF/versions.list": []byte("0000\t1.21.4\tpaper-1.21.4.jar\n"),
	})
	velJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\nMain-Class: com.velocitypowered.proxy.Velocity\nImplementation-Version: 3.4.0\n"),
	})
	wfJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\nMain-Class: io.github.waterfallmc.waterfall.WaterfallBootstrap\n"),
	})
	badZips := []struct {
		label   string
		zipPath string
		port    int
		eula    bool
	}{
		{
			"server-port=22 with port=0",
			writeNamedZip(t, filepath.Join(impDir, "srv-ssh22.zip"), map[string][]byte{
				"paper.jar": paperJar, "server.properties": []byte("server-port=22\n"), "eula.txt": []byte("eula=true\n"),
			}), 0, true,
		},
		{
			"duplicate server-port=22 even with port=25566",
			writeNamedZip(t, filepath.Join(impDir, "srv-dup22.zip"), map[string][]byte{
				"paper.jar": paperJar, "server.properties": []byte("server-port=25565\nserver-port=22\n"), "eula.txt": []byte("eula=true\n"),
			}), 25566, true,
		},
		{
			"velocity bind=:22",
			writeNamedZip(t, filepath.Join(impDir, "vel-bind22.zip"), map[string][]byte{
				"velocity.jar": velJar, "velocity.toml": []byte("bind = \":22\"\n"),
			}), 25565, false,
		},
		{
			"waterfall host=:22",
			writeNamedZip(t, filepath.Join(impDir, "wf-host22.zip"), map[string][]byte{
				"waterfall.jar": wfJar, "config.yml": []byte("listeners:\n- host: ':22'\n"),
			}), 25565, false,
		},
		{
			"mrpack overrides server-port=22",
			writeNamedZip(t, filepath.Join(impDir, "ov-ssh22.mrpack"), map[string][]byte{
				"modrinth.index.json":         []byte(`{"formatVersion":1,"game":"minecraft","name":"ov22","dependencies":{"minecraft":"1.21.4","fabric-loader":"0.16.9"},"files":[]}`),
				"overrides/server.properties": []byte("server-port=22\n"),
			}), 25565, true,
		},
	}
	for _, tc := range badZips {
		scanAny, err := reg.Do(ctx, remoteAdmin, "instance.import.scan", ops.ArgsOf(map[string]any{
			"file": tc.zipPath, "fileName": filepath.Base(tc.zipPath),
		}))
		if err != nil {
			t.Fatalf("%s: instance.import.scan 失败：%v", tc.label, err)
		}
		uid := scanAny.(map[string]any)["uploadId"].(string)
		if _, err := reg.Do(ctx, remoteAdmin, "instance.import.create", ops.ArgsOf(map[string]any{
			"uploadId": uid, "name": "bad-2step", "port": tc.port, "eula": tc.eula,
		})); ops.CodeOf(err) != 403 {
			t.Errorf("%s: RemoteAdmin instance.import.create 应回 403，实际：%v", tc.label, err)
		}
		if _, err := reg.Do(ctx, remoteAdmin, "instance.import", ops.ArgsOf(map[string]any{
			"file": tc.zipPath, "name": "bad-1step", "port": tc.port, "eula": tc.eula,
		})); ops.CodeOf(err) != 403 {
			t.Errorf("%s: RemoteAdmin instance.import 应回 403，实际：%v", tc.label, err)
		}
		_, _ = reg.Do(ctx, remoteAdmin, "instance.import.discard", ops.ArgsOf(map[string]any{"uploadId": uid}))
	}

	// 5. CreateTunnelReq.NonLocal 防 JSON 伪造 + wireStage3TunnelCreator (createInstanceTunnel) 双向正确性
	var forged inst.CreateTunnelReq
	forged.NonLocal = true
	if err := json.Unmarshal([]byte(`{"provider":"custom","remotePort":30001,"nonLocal":false}`), &forged); err != nil {
		t.Fatal(err)
	}
	if !forged.NonLocal {
		t.Fatal("CreateTunnelReq.NonLocal 必须带 json:\"-\" 防止客户端 JSON 覆盖")
	}

	if _, err := app.UpdateConfig(func(cfg *app.Config) error {
		cfg.FrpsAddr = "frp.example.com"
		cfg.FrpsPort = 7000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	if _, serr := secret.Seal("probe"); serr != nil {
		tun.SetSealer(func(s string) (string, error) {
			if s == "" {
				return "", nil
			}
			return "test-sealed:" + s, nil
		})
	}
	plat := &fakeSecNatFrp{
		tunnels: []map[string]any{
			{"id": 700011, "name": "lan-ip-mc", "type": "tcp", "node": 5, "local_ip": "192.168.1.50", "local_port": 25565, "remote": "41011"},
			{"id": 700012, "name": "ssh-22", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 22, "remote": "41012"},
			{"id": 700013, "name": "ok-mc", "type": "tcp", "node": 5, "local_ip": "127.0.0.1", "local_port": 25565, "remote": "41013"},
		},
	}
	acc := frpacct.New(frpacct.Options{
		Keys: &acctKeys{m: map[string]string{}}, Tun: tun, WebPort: 27333,
		HTTP: &http.Client{Transport: plat},
	})
	t.Cleanup(acc.Close)
	if _, err := acc.ConnectNatFrp(ctx, acctFakeKey, true); err != nil {
		t.Fatal(err)
	}
	cObj := &cat{Env: Env{Mgr: mgr, Tun: tun, Port: 27333, Accounts: acc}}

	// 构造一个带 bind="0.0.0.0:22" 的 Velocity 实例，确认 NonLocal=true 时 custom/natfrp/openfrp 全拦 403
	vel22Dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(vel22Dir, "velocity.toml"), []byte("bind = \"0.0.0.0:22\"\n"), 0o644)
	vel22Inst := &inst.Instance{Settings: inst.Settings{Name: "vel-22", Core: mcsrc.CoreVelocity}, Dir: vel22Dir}
	for _, req := range []inst.CreateTunnelReq{
		{Provider: "custom", RemotePort: 30001, NonLocal: true},
		{Provider: frpacct.NatFrp, Node: 5, NonLocal: true},
		{Provider: frpacct.NatFrp, ProxyID: "700012", NonLocal: true},
		{Provider: frpacct.OpenFrp, Node: 5, NonLocal: true},
		{Provider: frpacct.OpenFrp, ProxyID: "700012", NonLocal: true},
	} {
		if err := cObj.createInstanceTunnel(ctx, vel22Inst, req); ops.CodeOf(err) != 403 {
			t.Errorf("NonLocal=true 且实例端口为 22 时 %+v 应回 403，实际：%v", req, err)
		}
	}

	// 合法 25565 实例：NonLocal=true 必须拦平台侧 local_ip=192.168.1.50（proxyId=700011），放行 127.0.0.1:25565（700013）与 custom
	mcInst, err := mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	if err := cObj.createInstanceTunnel(ctx, mcInst, inst.CreateTunnelReq{
		Provider: frpacct.NatFrp, ProxyID: "700011", NonLocal: true,
	}); frpacct.StatusCode(err) != 403 {
		t.Errorf("NonLocal=true 导入平台 local_ip=192.168.1.50 的隧道应回 403，实际：%v", err)
	}
	if err := cObj.createInstanceTunnel(ctx, mcInst, inst.CreateTunnelReq{
		Provider: "custom", RemotePort: 30011, NonLocal: true,
	}); err != nil {
		t.Errorf("NonLocal=true 为合规 25565 实例建 custom 隧道应放行：%v", err)
	}
	if err := cObj.createInstanceTunnel(ctx, mcInst, inst.CreateTunnelReq{
		Provider: frpacct.NatFrp, ProxyID: "700013", NonLocal: true,
	}); err != nil {
		t.Errorf("NonLocal=true 导入 127.0.0.1:25565 隧道应放行：%v", err)
	}
	// 反向验证：本机（NonLocal=false）为 25565 实例导入局域网 IP 隧道不应再被误判为非本机而拦截！
	if err := cObj.createInstanceTunnel(ctx, mcInst, inst.CreateTunnelReq{
		Provider: frpacct.NatFrp, ProxyID: "700011", NonLocal: false,
	}); err != nil {
		t.Errorf("本机 NonLocal=false 导入局域网 IP 平台隧道不应被误拦：%v", err)
	}
}

type secRoundTripFunc func(*http.Request) (*http.Response, error)

func (f secRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeStoredJarBytes(t *testing.T, manifest string, padSize int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("META-INF/MANIFEST.MF")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	pw, err := zw.CreateHeader(&zip.FileHeader{Name: "pad.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pw.Write(make([]byte, padSize)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func seedPortableJavaStub(t *testing.T, major int) {
	t.Helper()
	exe := java.Exe(major)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("stub-java"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func waitSecTaskDone(t *testing.T, mgr *inst.Manager, taskID string) {
	t.Helper()
	tk := mgr.Tasks.Get(taskID)
	if tk == nil {
		t.Fatalf("找不到后台任务 %s", taskID)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sn := tk.Snapshot()
		if sn.Ended {
			if sn.Err != "" {
				t.Fatalf("任务 %s 失败：%s\n日志：\n%s", taskID, sn.Err, strings.Join(sn.Log, "\n"))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	sn := tk.Snapshot()
	t.Fatalf("等待任务 %s 完成超时，当前状态：ended=%v err=%q\n日志：\n%s", taskID, sn.Ended, sn.Err, strings.Join(sn.Log, "\n"))
}

func TestRemoteAdminCreateAndImportTunnelNonLocalInjection(t *testing.T) {
	oldDirs := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	oldClient := dl.Client
	t.Cleanup(func() {
		dl.Client = oldClient
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir =
			oldDirs[0], oldDirs[1], oldDirs[2], oldDirs[3], oldDirs[4]
	})

	tmp := t.TempDir()
	app.Base = tmp
	app.ServersDir = filepath.Join(tmp, "servers")
	app.BackupsDir = filepath.Join(tmp, "backups")
	app.CacheDir = filepath.Join(tmp, "cache")
	app.RuntimesDir = filepath.Join(tmp, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}

	// 放置便携 Java 21 占位文件，使 Velocity 建服与服务端压缩包导入全程离线解析 Java 21。
	java21 := java.Exe(21)
	if err := os.MkdirAll(filepath.Dir(java21), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(java21, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 为 instance.create(velocity 3.4.0) 构造离线模拟下载客户端（满足 Fill v3 元数据与 MinSize 256KB 校验）。
	velManifest := "Manifest-Version: 1.0\nMain-Class: com.velocitypowered.proxy.Velocity\nImplementation-Version: 3.4.0\n"
	velDownloadJar := makeStoredJarBytes(t, velManifest, 260*1024)
	velSHA256Sum := sha256.Sum256(velDownloadJar)
	velSHA256Hex := hex.EncodeToString(velSHA256Sum[:])
	fillLatestBody := fmt.Sprintf(
		`{"id":480,"channel":"DEFAULT","downloads":{"server:default":{"name":"velocity-3.4.0.jar","url":"https://mock.test/velocity-3.4.0.jar","size":%d,"checksums":{"sha256":"%s"}}}}`,
		len(velDownloadJar), velSHA256Hex,
	)
	dl.Client = &http.Client{
		Transport: secRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body []byte
			var ct string
			switch r.URL.String() {
			case "https://fill.papermc.io/v3/projects/velocity/versions/3.4.0/builds/latest":
				body = []byte(fillLatestBody)
				ct = "application/json"
			case "https://mock.test/velocity-3.4.0.jar":
				body = velDownloadJar
				ct = "application/java-archive"
			default:
				return nil, fmt.Errorf("未预期的离线测试外联请求：%s", r.URL.String())
			}
			h := make(http.Header)
			h.Set("Content-Type", ct)
			return &http.Response{
				StatusCode:    http.StatusOK,
				Status:        "200 OK",
				Header:        h,
				ContentLength: int64(len(body)),
				Body:          io.NopCloser(bytes.NewReader(body)),
				Request:       r,
			}, nil
		}),
	}

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333})

	var mu sync.Mutex
	recorded := map[string]inst.CreateTunnelReq{}
	mgr.SetTunnelCreator(func(_ context.Context, i *inst.Instance, req inst.CreateTunnelReq) error {
		mu.Lock()
		recorded[i.Name] = req
		mu.Unlock()
		return nil
	})
	popRecorded := func(instName string) inst.CreateTunnelReq {
		t.Helper()
		mu.Lock()
		got, ok := recorded[instName]
		mu.Unlock()
		if !ok {
			t.Fatalf("实例 %s 的隧道创建回调未被调用", instName)
		}
		return got
	}

	velZipJar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF": []byte(velManifest),
	})
	impDir := filepath.Join(app.CacheDir, "import")
	makeVelImportZip := func(fileName string) string {
		t.Helper()
		return writeNamedZip(t, filepath.Join(impDir, fileName), map[string][]byte{
			"velocity.jar":  velZipJar,
			"velocity.toml": []byte("bind = \"0.0.0.0:25565\"\n"),
		})
	}

	ctx := context.Background()
	cases := []struct {
		tag          string
		caller       ops.Caller
		wantNonLocal bool
		forgeJSON    bool // 在 JSON 里故意写相反的 nonLocal，验证 json:"-" + 入口注入同时生效
		portBase     int
	}{
		{
			tag:          "remote-admin",
			caller:       ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-rem-tun", RemoteAdmin: true, Local: false},
			wantNonLocal: true,
			forgeJSON:    false,
			portBase:     25610,
		},
		{
			tag:          "local",
			caller:       ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true},
			wantNonLocal: false,
			forgeJSON:    true,
			portBase:     25620,
		},
	}

	for _, tc := range cases {
		restoreLinux := app.SetLinuxHeadlessForTest(tc.wantNonLocal)
		// 1. instance.create
		createName := "vel-create-" + tc.tag
		resAny, err := reg.Do(ctx, tc.caller, "instance.create", ops.ArgsOf(map[string]any{
			"name": createName, "core": "velocity", "mc": "3.4.0", "port": tc.portBase + 1,
			"tunnel": map[string]any{"provider": frpacct.NatFrp, "proxyId": "700011", "nonLocal": tc.forgeJSON},
		}))
		if err != nil {
			t.Fatalf("[%s] instance.create 失败：%v", tc.tag, err)
		}
		waitSecTaskDone(t, mgr, resAny.(map[string]string)["taskId"])
		got := popRecorded(createName)
		if got.NonLocal != tc.wantNonLocal {
			t.Errorf("[%s] instance.create 传给隧道回调的 req.NonLocal = %v, want %v (req=%+v)", tc.tag, got.NonLocal, tc.wantNonLocal, got)
		}
		if got.Provider != frpacct.NatFrp || got.ProxyIDString() != "700011" {
			t.Errorf("[%s] instance.create 隧道参数透传异常：%+v", tc.tag, got)
		}

		// 2. instance.import
		impName := "vel-import-" + tc.tag
		impZip := makeVelImportZip("imp-" + tc.tag + ".zip")
		impAny, err := reg.Do(ctx, tc.caller, "instance.import", ops.ArgsOf(map[string]any{
			"file": impZip, "fileName": filepath.Base(impZip),
			"name": impName, "port": tc.portBase + 2,
			"tunnel": map[string]any{"provider": frpacct.NatFrp, "proxyId": "700012", "nonLocal": tc.forgeJSON},
		}))
		if err != nil {
			t.Fatalf("[%s] instance.import 失败：%v", tc.tag, err)
		}
		waitSecTaskDone(t, mgr, impAny.(map[string]any)["taskId"].(string))
		got = popRecorded(impName)
		if got.NonLocal != tc.wantNonLocal {
			t.Errorf("[%s] instance.import 传给隧道回调的 req.NonLocal = %v, want %v (req=%+v)", tc.tag, got.NonLocal, tc.wantNonLocal, got)
		}
		if got.Provider != frpacct.NatFrp || got.ProxyIDString() != "700012" {
			t.Errorf("[%s] instance.import 隧道参数透传异常：%+v", tc.tag, got)
		}

		// 3. instance.import.create（先 scan 再 create）
		imp2Name := "vel-2step-" + tc.tag
		imp2Zip := makeVelImportZip("imp2-" + tc.tag + ".zip")
		scanAny, err := reg.Do(ctx, tc.caller, "instance.import.scan", ops.ArgsOf(map[string]any{
			"file": imp2Zip, "fileName": filepath.Base(imp2Zip),
		}))
		if err != nil {
			t.Fatalf("[%s] instance.import.scan 失败：%v", tc.tag, err)
		}
		uid := scanAny.(map[string]any)["uploadId"].(string)
		imp2Any, err := reg.Do(ctx, tc.caller, "instance.import.create", ops.ArgsOf(map[string]any{
			"uploadId": uid, "name": imp2Name, "port": tc.portBase + 3,
			"tunnel": map[string]any{"provider": frpacct.NatFrp, "proxyId": "700013", "nonLocal": tc.forgeJSON},
		}))
		if err != nil {
			t.Fatalf("[%s] instance.import.create 失败：%v", tc.tag, err)
		}
		waitSecTaskDone(t, mgr, imp2Any.(map[string]any)["taskId"].(string))
		got = popRecorded(imp2Name)
		if got.NonLocal != tc.wantNonLocal {
			t.Errorf("[%s] instance.import.create 传给隧道回调的 req.NonLocal = %v, want %v (req=%+v)", tc.tag, got.NonLocal, tc.wantNonLocal, got)
		}
		if got.Provider != frpacct.NatFrp || got.ProxyIDString() != "700013" {
			restoreLinux()
			t.Errorf("[%s] instance.import.create 隧道参数透传异常：%+v", tc.tag, got)
			continue
		}
		restoreLinux()
	}
}

// 验证非 Linux 平台（如 Windows/macOS）下：
// 1. RemoteAdmin 为 false 的局域网密码会话无法调用 AllowRemoteAdmin 标记的仅本机操作；
// 2. 但原有非本机可做的操作（手动添加/修改/启动 OpenFrp、樱花与自定义端口隧道，修改 updateRepo，
// 修改 server-port、不带 currentPassword 修改 listenLan/lanPassword/app.shutdown、设短密码 123456）均保持与 origin/main 一致；
// 3. Linux 无界面远程管理员可正常设置单台服务器 autoStart（随 MineDeck 启动），全局 autoStart 仍严格禁止。
func TestNonLinuxLANRestoresMainPermissionsAndLinuxAutoStartSplit(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Run("linux instance autoStart allowed, global autoStart blocked", func(t *testing.T) {
			reg, _ := newCatalog(t)
			ctx := context.Background()
			remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-auto", RemoteAdmin: true}
			if _, err := reg.Do(ctx, remoteAdmin, "instance.policies.set", ops.Args(`{"inst":"生存服","autoStart":true}`)); err != nil {
				t.Fatalf("Linux RemoteAdmin 设置单台服务器 autoStart 应放行：%v", err)
			}
			if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.Args(`{"autoStart":true}`)); ops.CodeOf(err) != 403 {
				t.Fatalf("Linux RemoteAdmin 修改全局开机自启应回 403，实际：%v", err)
			}
		})
		return
	}

	// 1. 先验证显式开启 Linux 无界面模式时，单台 autoStart 放行而全局 autoStart 拦截
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	regLinux, _ := newCatalog(t)
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-auto", RemoteAdmin: true}
	if _, err := regLinux.Do(ctx, remoteAdmin, "instance.policies.set", ops.Args(`{"inst":"生存服","autoStart":true}`)); err != nil {
		restoreLinux()
		t.Fatalf("Linux RemoteAdmin 设置单台服务器 autoStart 应放行：%v", err)
	}
	if _, err := regLinux.Do(ctx, remoteAdmin, "app.config.set", ops.Args(`{"autoStart":true}`)); ops.CodeOf(err) != 403 {
		restoreLinux()
		t.Fatalf("Linux RemoteAdmin 修改全局开机自启应回 403，实际：%v", err)
	}
	restoreLinux()

	// 2. 非 Linux 平台（Windows/macOS）：非本机密码会话 Local=false, RemoteAdmin=false
	restoreNonLinux := app.SetLinuxHeadlessForTest(false)
	defer restoreNonLinux()
	reg, _ := newCatalog(t)
	winLAN := ops.Caller{
		Source: ops.SrcLAN, Actor: "192.168.1.33", SessionID: "s-win", RemoteAdmin: false,
		VerifyCurrentPassword: func(pw string) error {
			if pw != "MineDeck!Strong99" {
				return ops.Errorf(401, "密码不对")
			}
			return nil
		},
	}

	// 40+ AllowRemoteAdmin 操作在非 Linux LAN 下必须维持 403
	for _, opName := range []string{"ai.profile.save", "ai.profile.use", "ai.profile.remove", "java.remove", "instance.creating.list", "instance.adopt.scan", "instance.voice.setup"} {
		if _, err := reg.Do(ctx, winLAN, opName, ops.Args(`{}`)); ops.CodeOf(err) != 403 {
			t.Errorf("非 Linux 普通局域网会话调 %s 应维持 403，实际：%v", opName, err)
		}
	}

	// 恢复 Windows/macOS LAN 原有权限：手动添加/修改 OpenFrp、樱花及本机 127.0.0.1 任意端口自建 frps 隧道，
	// 但全平台非本机请求严禁将 localIp 指向局域网/元数据的非本机地址（防止新增横向内网代理跳板）。
	if _, err := reg.Do(ctx, winLAN, "tunnel.add", ops.Args(
		`{"provider":"natfrp","name":"樱花","credential":"cred-sakura-123","proxyId":"9","localPort":25565}`,
	)); err != nil {
		// macOS 钥匙串（D01）尚未实现，越过 403 权限门禁后在底层 secret.Seal 报平台不支持加密存储
		if runtime.GOOS == "windows" || ops.CodeOf(err) == 403 || !strings.Contains(err.Error(), "当前平台暂不支持密钥加密存储") {
			t.Fatalf("非 Linux LAN 手动添加樱花隧道应放行：%v", err)
		}
	}
	if _, err := reg.Do(ctx, winLAN, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"横向跳板","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localIp":"192.168.1.50","localPort":3306}`,
	)); ops.CodeOf(err) != 403 {
		t.Fatalf("非 Linux LAN 传非本机 localIp 新增隧道必须返回 403，实际：%v", err)
	}
	addedCustom, err := reg.Do(ctx, winLAN, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"自建","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localIp":"127.0.0.1","localPort":3306}`,
	))
	if err != nil {
		t.Fatalf("非 Linux LAN 手动添加本机 127.0.0.1 自定义端口 frps 隧道应放行：%v", err)
	}
	if _, err := reg.Do(ctx, winLAN, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": addedCustom.(*tunnel.Tunnel).ID, "localPort": 3307, "localIp": "10.0.0.8",
	})); ops.CodeOf(err) != 403 {
		t.Fatalf("非 Linux LAN 修改自建隧道为非本机 localIp 必须返回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, winLAN, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": addedCustom.(*tunnel.Tunnel).ID, "localPort": 3307, "localIp": "127.0.0.1",
	})); err != nil {
		t.Fatalf("非 Linux LAN 修改本机 127.0.0.1 自建隧道端口应放行：%v", err)
	}

	// 本机新建的非本机 localIp 隧道，非 Linux LAN 既不可启动也不可在不改回 127.0.0.1 时改端口
	localCaller := ops.Caller{Local: true, Source: ops.SrcUI, Actor: "本机"}
	localLANTarget, err := reg.Do(ctx, localCaller, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"本机跨机转发","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30002,"localIp":"192.168.1.50","localPort":25565}`,
	))
	if err != nil {
		t.Fatalf("本机添加指定内网 localIp 的自建隧道应放行：%v", err)
	}
	localLANTargetID := localLANTarget.(*tunnel.Tunnel).ID
	if _, err := reg.Do(ctx, winLAN, "tunnel.start", ops.ArgsOf(map[string]any{"id": localLANTargetID})); ops.CodeOf(err) != 403 {
		t.Fatalf("非 Linux LAN 启动非本机 localIp 隧道必须返回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, winLAN, "tunnel.update", ops.ArgsOf(map[string]any{"id": localLANTargetID, "localPort": 445})); ops.CodeOf(err) != 403 {
		t.Fatalf("非 Linux LAN 修改非本机 localIp 隧道端口必须返回 403，实际：%v", err)
	}

	// 非 Linux 报错文案绝不提及「远程管理员」
	if _, err := reg.Do(ctx, winLAN, "app.config.set", ops.Args(`{"frpsAddr":"frp.example.com"}`)); ops.CodeOf(err) != 403 || strings.Contains(err.Error(), "远程管理员") || !strings.Contains(err.Error(), "仅支持在本机修改") {
		t.Fatalf("非 Linux AllowRemoteAdmin 拒绝文案应仅说本机修改、不提远程管理员，实际：%v", err)
	}

	// 收回非 Linux 上的三处收紧：修改 updateRepo、不带 currentPassword 修改 listenLan/lanPassword（含短密码 123456）、不带 currentPassword 退出，全部恢复与 main 一致
	if _, err := reg.Do(ctx, winLAN, "app.config.set", ops.Args(`{"updateRepo":"owner/repo"}`)); err != nil {
		t.Fatalf("非 Linux LAN 修改 updateRepo 应放行：%v", err)
	}
	if _, err := reg.Do(ctx, localUI, "app.config.set", ops.Args(`{"lanPassword":"123456"}`)); err != nil {
		t.Fatalf("非 Linux 本机设短密码 123456 应放行：%v", err)
	}
	if _, err := reg.Do(ctx, winLAN, "app.config.set", ops.Args(`{"listenLan":true,"lanPassword":"123456"}`)); err != nil {
		t.Fatalf("非 Linux LAN 不带 currentPassword 改 listenLan/短密码 123456 应放行：%v", err)
	}
	if _, err := reg.Do(ctx, winLAN, "app.shutdown", nil); err != nil {
		t.Fatalf("非 Linux LAN 不带 currentPassword 退出服务应放行：%v", err)
	}

	// 恢复非 Linux LAN 改 server.properties 端口（如清空或自定义端口）
	if _, err := reg.Do(ctx, winLAN, "instance.props.set", ops.Args(`{"inst":"生存服","pairs":[{"key":"server-port","value":"25566"}]}`)); err != nil {
		t.Fatalf("非 Linux LAN 修改 server-port 应放行：%v", err)
	}
}

func TestLinuxTunnelAutoStartPortGuard(t *testing.T) {
	forceLinuxPlatform(t)
	reg, _ := newCatalog(t)
	ctx := context.Background()

	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-autostart", RemoteAdmin: true}

	// 本机预设三条隧道：指向 3306 非 MC 端口、指向非回环 IP、以及合法游戏端口 25565
	badPortRes, err := reg.Do(ctx, localUI, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"db-3306","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30101,"localPort":3306}`))
	if err != nil {
		t.Fatal(err)
	}
	badPortID := badPortRes.(*tunnel.Tunnel).ID

	badIPRes, err := reg.Do(ctx, localUI, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"lan-ip","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30102,"localIp":"192.168.1.50","localPort":25565}`))
	if err != nil {
		t.Fatal(err)
	}
	badIPID := badIPRes.(*tunnel.Tunnel).ID

	okRes, err := reg.Do(ctx, localUI, "tunnel.add", ops.Args(
		`{"provider":"custom","name":"mc-ok","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30103,"localIp":"127.0.0.1","localPort":25565}`))
	if err != nil {
		t.Fatal(err)
	}
	okID := okRes.(*tunnel.Tunnel).ID

	// Linux 远程管理员开启跟随（autoStart=true）指向 3306 / 192.168.1.50 均必须回 403 拦截
	for _, badID := range []string{badPortID, badIPID} {
		if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": badID, "autoStart": true})); ops.CodeOf(err) != 403 {
			t.Fatalf("RemoteAdmin tunnel.autostart.set(true) for %s expected 403, got %v", badID, err)
		}
	}
	// 关闭跟随（autoStart=false）始终允许
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": badPortID, "autoStart": false})); err != nil {
		t.Fatalf("RemoteAdmin tunnel.autostart.set(false) expected nil, got %v", err)
	}
	// 合规游戏端口隧道开启跟随放行
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": okID, "autoStart": true})); err != nil {
		t.Fatalf("RemoteAdmin tunnel.autostart.set(true) for valid MC tunnel failed: %v", err)
	}
}

func TestLinuxPublicOrProxyLocksRemoteSwitch(t *testing.T) {
	forceLinuxPlatform(t)
	reg, _ := newCatalog(t)
	ctx := context.Background()

	hash, err := bcrypt.GenerateFromPassword([]byte("MineDeck!Strong99"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.ListenLAN = true
		c.TrustedProxies = []string{"127.0.0.1/32"}
		c.AllowedHosts = []string{"mc.example.com"}
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	remoteAdmin := ops.Caller{
		Source:      ops.SrcLAN,
		Actor:       "198.51.100.10",
		SessionID:   "s-pub-lock",
		RemoteAdmin: true,
		VerifyCurrentPassword: func(pw string) error {
			if pw != "MineDeck!Strong99" {
				return ops.Errorf(401, "密码不对")
			}
			return nil
		},
	}

	infoAny, err := reg.Do(ctx, remoteAdmin, "app.info", nil)
	if err != nil {
		t.Fatal(err)
	}
	info := infoAny.(map[string]any)
	for _, k := range []string{"remoteAdmin", "canManage", "remoteSwitchLocked"} {
		if got, _ := info[k].(bool); !got {
			t.Fatalf("app.info %s = %v, want true (info=%+v)", k, info[k], info)
		}
	}
	if got, _ := info["local"].(bool); got {
		t.Fatalf("app.info local should be false for remoteAdmin")
	}

	for _, body := range []string{
		`{"listenLan":false,"currentPassword":"MineDeck!Strong99"}`,
		`{"listenLan":true,"currentPassword":"MineDeck!Strong99"}`,
	} {
		if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.Args(body)); ops.CodeOf(err) != 403 {
			t.Fatalf("public/proxy mode should reject %s with 403, got %v", body, err)
		}
	}
	if _, err := reg.Do(ctx, localUI, "app.config.set", ops.Args(`{"listenLan":false}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("public/proxy mode should also reject local UI listenLan switch with 403, got %v", err)
	}
	cfg := app.GetConfig()
	if cfg.ListenMode != app.ListenModePublic || !cfg.ListenLAN || len(cfg.TrustedProxies) != 1 {
		t.Fatalf("rejected switch must preserve public + trustedProxies config: %+v", cfg)
	}
}

type mockRoundTripper func(*http.Request) (*http.Response, error)

func (f mockRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestLinuxRemotePlatformTunnelReverifiesTargetOnStartAndAutoStart 覆盖 N1：
// 平台隧道（openfrp/natfrp）导入本机后 LocalIP/LocalPort 会被清空，若导入后在平台后台将目标篡改为云元数据或宿主机敏感端口，
// Linux 远程管理员在 tunnel.start 与 tunnel.autostart.set(true) 时必须实时复验平台目标并返回 403。
func TestLinuxRemotePlatformTunnelReverifiesTargetOnStartAndAutoStart(t *testing.T) {
	forceLinuxPlatform(t)
	newCatalog(t)
	mgr := newTestMgrOnly(t)
	tun := tunnel.NewManager()
	if _, serr := secret.Seal("probe"); serr != nil {
		tun.SetSealer(func(s string) (string, error) {
			if s == "" {
				return "", nil
			}
			return "test-sealed:" + s, nil
		})
	}

	var mu sync.Mutex
	curLocalIP := "127.0.0.1"
	curLocalPort := 25565
	setTarget := func(ip string, port int) {
		mu.Lock()
		curLocalIP, curLocalPort = ip, port
		mu.Unlock()
	}

	httpCli := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			var payload string
			switch {
			case strings.HasSuffix(r.URL.Path, "/user/info"):
				payload = `{"id":1,"name":"tester","group":{"id":1,"name":"普通","tunnels":5},"tunnels":1}`
			case strings.HasSuffix(r.URL.Path, "/nodes"):
				payload = `{"1":{"id":1,"name":"测试节点","host":"node1.example.test","flag":0,"vip":0}}`
			case strings.HasSuffix(r.URL.Path, "/tunnels"):
				mu.Lock()
				ip, port := curLocalIP, curLocalPort
				mu.Unlock()
				payload = fmt.Sprintf(`[{"id":9001,"name":"mc-plat","type":"tcp","node":1,"local_ip":%q,"local_port":%d,"remote":"30001"}]`, ip, port)
			default:
				return &http.Response{
					StatusCode: 404,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"code":404,"msg":"not found"}`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(payload)),
				Request:    r,
			}, nil
		}),
	}
	acct := frpacct.New(frpacct.Options{
		Keys:    &acctKeys{m: map[string]string{}},
		Tun:     tun,
		HTTP:    httpCli,
		WebPort: 27333,
	})
	t.Cleanup(acct.Close)

	reg := New(Env{Mgr: mgr, Tun: tun, Accounts: acct, Port: 27333})
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.77", SessionID: "s-plat-n1", RemoteAdmin: true}
	asstAdmin := ops.Caller{Source: ops.SrcAssistant, Actor: "AI", Session: "s-plat-ai", SessionID: "s-plat-n1", RemoteAdmin: true}

	if _, err := acct.ConnectNatFrp(ctx, "test-natfrp-access-key", false); err != nil {
		t.Fatalf("ConnectNatFrp: %v", err)
	}
	imported, err := acct.ImportTunnel(ctx, frpacct.ImportRequest{
		Provider: frpacct.NatFrp,
		ProxyID:  "9001",
		Purpose:  tunnel.PurposeGame,
		Bound:    "生存服",
		NonLocal: true,
	})
	if err != nil {
		t.Fatalf("ImportTunnel: %v", err)
	}
	// 确认落盘后平台隧道本地目标已清零（正是 N1 触发条件）
	if imported.LocalPort != 0 || imported.LocalIP != "" {
		t.Fatalf("expected cleared local target for platform tunnel, got ip=%q port=%d", imported.LocalIP, imported.LocalPort)
	}

	// 1. 平台后台篡改为云元数据 169.254.169.254:80 或 Docker API 127.0.0.1:2375 -> start 与 autostart.set(true) 全回 403
	for _, bad := range []struct {
		name string
		ip   string
		port int
	}{
		{"cloud-metadata", "169.254.169.254", 80},
		{"docker-api", "127.0.0.1", 2375},
	} {
		setTarget(bad.ip, bad.port)
		if _, err := reg.Do(ctx, remoteAdmin, "tunnel.start", ops.ArgsOf(map[string]any{"id": imported.ID})); ops.CodeOf(err) != 403 {
			t.Errorf("%s: RemoteAdmin tunnel.start expected 403, got %v", bad.name, err)
		}
		if res, err := reg.Do(ctx, asstAdmin, "tunnel.start", ops.ArgsOf(map[string]any{"id": imported.ID})); ops.CodeOf(err) != 403 || res != nil || len(reg.Pending("")) != 0 {
			t.Errorf("%s: AI tunnel.start expected 403 & 0 proposal, got res=%v err=%v", bad.name, res, err)
		}
		if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": imported.ID, "autoStart": true})); ops.CodeOf(err) != 403 {
			t.Errorf("%s: RemoteAdmin tunnel.autostart.set(true) expected 403, got %v", bad.name, err)
		}
	}

	// 2. 平台目标恢复为合规 MC 端口 127.0.0.1:25565 -> autostart.set(true) 放行
	setTarget("127.0.0.1", 25565)
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": imported.ID, "autoStart": true})); err != nil {
		t.Fatalf("valid platform target autostart.set(true) failed: %v", err)
	}

	// 3. 断开平台账户后无法实时核验 -> fail-closed 回 403
	if err := acct.Disconnect(frpacct.NatFrp); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.start", ops.ArgsOf(map[string]any{"id": imported.ID})); ops.CodeOf(err) != 403 {
		t.Errorf("disconnected platform account tunnel.start expected 403, got %v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{"id": imported.ID, "autoStart": true})); ops.CodeOf(err) != 403 {
		t.Errorf("disconnected platform account tunnel.autostart.set(true) expected 403, got %v", err)
	}
}
