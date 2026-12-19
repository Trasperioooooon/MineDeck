package catalog

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// 云服务器操作的风险等级：全部仅人工（AI 助手、MCP、游戏内 AI、定时任务都调不了）、仅本机且不设 AllowRemoteAdmin
// （见 cloud.go）。TestLevelsFollowDesign 会把这里的并进它的总表；TestRemoteAdminAllowlistMatrix 的
// wantStrictLocal 清单在 remote_sec_test.go 里。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {"cloud.servers.list", "cloud.servers.add", "cloud.servers.update", "cloud.servers.delete"},
	})
	stageLocalOnly = append(stageLocalOnly, "cloud.servers.list", "cloud.servers.add", "cloud.servers.update", "cloud.servers.delete")
	stageLevels = append(stageLevels, map[ops.Level][]string{ops.HumanOnly: cloudConnNames})
	stageLocalOnly = append(stageLocalOnly, cloudConnNames...)
}

var cloudConnNames = []string{
	"cloud.conn.status", "cloud.conn.connect", "cloud.conn.cert", "cloud.conn.hostkey", "cloud.conn.token", "cloud.conn.entry", "cloud.conn.leave", "cloud.conn.disconnect",
}

func TestCloudConnectionPermissions(t *testing.T) {
	reg, _ := newCatalog(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	for _, name := range cloudConnNames {
		if !reg.Op(name).NoLog {
			t.Errorf("%s 不应写操作记录", name)
		}
		args := map[string]any{"id": "00000000", "fingerprint": "x", "hostKey": "x", "line": "x", "sshPassword": "x", "keyPassphrase": "x"}
		for _, caller := range []ops.Caller{cloudLAN, {Source: ops.SrcLAN, RemoteAdmin: true}} {
			_, err := fmDo(t, reg, caller, name, args)
			fmWant(t, name, err, 403, "云服务器仅支持在开服电脑的 MineDeck 窗口中管理")
		}
		for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP, ops.SrcSchedule, ops.SrcGameChat} {
			_, err := fmDo(t, reg, ops.Caller{Source: src, Local: true}, name, args)
			if ops.CodeOf(err) != 403 {
				t.Errorf("%s 没有拒绝 %s", name, src)
			}
		}
		_, err := fmDo(t, reg, cloudHuman, name, args)
		fmWant(t, name, err, 400, "Linux 无界面版不支持云服务器管理")
	}
}

var (
	cloudHuman = ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	cloudLAN   = ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}
)

var cloudOpNames = []string{"cloud.servers.list", "cloud.servers.add", "cloud.servers.update", "cloud.servers.delete"}

// 四个操作都是仅本机、仅人工：局域网登录的设备、远程管理员、AI 助手、MCP、定时任务都调不到。
func TestCloudOpsRefuseNonLocalAndAI(t *testing.T) {
	reg, _ := newCatalog(t)
	for _, name := range cloudOpNames {
		_, err := fmDo(t, reg, cloudLAN, name, map[string]any{"id": "x"})
		fmWant(t, name+" 局域网调用", err, 403, "云服务器仅支持在开服电脑的 MineDeck 窗口中管理")
	}
	// 不设 AllowRemoteAdmin：远程管理员也不行
	_, err := fmDo(t, reg, ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", RemoteAdmin: true}, "cloud.servers.list", map[string]any{})
	fmWant(t, "远程管理员调 list", err, 403, "云服务器仅支持在开服电脑的 MineDeck 窗口中管理")
	// 仅人工：AI 助手、MCP、定时任务、游戏内 AI 都 403（即使是本机发起也一样）
	for _, c := range []ops.Caller{
		{Source: ops.SrcAssistant, Actor: "本机", Local: true},
		{Source: ops.SrcMCP, Actor: "某客户端", Local: true},
		{Source: ops.SrcSchedule, Actor: "定时任务", Local: true},
		{Source: ops.SrcGameChat, Actor: "玩家", Local: true},
	} {
		if _, err := fmDo(t, reg, c, "cloud.servers.list", map[string]any{}); ops.CodeOf(err) != 403 {
			t.Errorf("来源 %s 调 cloud.servers.list 应当 403，实际 %v", c.Source, err)
		}
	}
	// 一个都没调成，列表还是空的
	if n := len(app.ListCloudServers()); n != 0 {
		t.Fatalf("被拒的调用不应当改到列表，实际有 %d 台", n)
	}
}

// Linux 无界面版上四个操作都回 400：它是 Windows 版窗口里用来管理 VPS 的，自己没有这个功能。
func TestCloudOpsLinuxHeadless(t *testing.T) {
	reg, _ := newCatalog(t)
	restore := app.SetLinuxHeadlessForTest(true)
	defer restore()
	for _, name := range cloudOpNames {
		_, err := fmDo(t, reg, cloudHuman, name, map[string]any{
			"id": "x", "name": "x", "method": "url", "url": "https://example.com",
		})
		fmWant(t, name+" Linux 无界面版", err, 400, "Linux 无界面版不支持云服务器管理：该功能用于 Windows 桌面端管理远程 VPS")
	}
}

// publicConfig 里不管调用方是谁都把 CloudServers 抹成 nil：app.info 下发的 config 里没有 cloudServers 这个键，
// 界面读列表只走 cloud.servers.list。
func TestCloudOpsPublicConfigHidesList(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	reg, _ := newCatalog(t)
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "VPS 东京", "method": "url", "url": "https://example.com",
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []ops.Caller{cloudHuman, cloudLAN} {
		res, err := fmDo(t, reg, c, "app.info", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		cfg, ok := res["config"].(map[string]any)
		if !ok {
			t.Fatalf("app.info 的 config 不是对象：%v", res["config"])
		}
		if _, has := cfg["cloudServers"]; has {
			t.Errorf("来源 %s 的 app.info 里不应当有 cloudServers：%v", c.Source, cfg["cloudServers"])
		}
	}
	if got := publicConfig(cloudHuman); got.CloudServers != nil {
		t.Errorf("本机调用方的 publicConfig 也应当抹掉 CloudServers：%+v", got.CloudServers)
	}
	if got := publicConfig(cloudLAN); got.CloudServers != nil {
		t.Errorf("局域网调用方的 publicConfig 也应当抹掉 CloudServers：%+v", got.CloudServers)
	}
}

// PUT /api/config（app.config.set）不收 cloudServers 这个键：照 lanFilesRead 被挡掉的办法做——
// configPatch 里根本没有这个键，传了也被忽略，改不到列表。
func TestCloudOpsConfigSetIgnoresCloudServers(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	reg, _ := newCatalog(t)
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "原名字", "method": "url", "url": "https://example.com",
	}); err != nil {
		t.Fatal(err)
	}
	_, err := fmDo(t, reg, cloudHuman, "app.config.set", map[string]any{
		"cloudServers": []any{map[string]any{
			"id": "hacked01", "name": "被改掉", "method": "url", "url": "https://evil.example",
		}},
	})
	if err != nil {
		t.Fatalf("app.config.set 传 cloudServers 应当被忽略而不是报错：%v", err)
	}
	list := app.ListCloudServers()
	if len(list) != 1 || list[0].Name != "原名字" || list[0].URL != "https://example.com" {
		t.Fatalf("app.config.set 不应当改到云服务器列表：%+v", list)
	}
}

// 四个操作走通一遍：加、列、改、删，响应的形状和状态码；校验失败回 400，找不到回 404。
func TestCloudOpsCRUD(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	reg, _ := newCatalog(t)
	// 一开始列表是空数组（不是 null）
	res, err := fmDo(t, reg, cloudHuman, "cloud.servers.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := res["servers"].([]any); !ok || len(s) != 0 {
		t.Fatalf("空列表应当回 {servers: []}，实际 %v", res)
	}
	// 校验失败回 400，带中文说明
	_, err = fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "x", "method": "url", "url": "ftp://example.com",
	})
	fmWant(t, "网址只收 http/https", err, 400, "http")
	_, err = fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": strings.Repeat("服", 41), "method": "url", "url": "https://example.com",
	})
	fmWant(t, "名称超长", err, 400, "名称")
	// 加一台：地址规范化、记住密码默认 true
	res, err = fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "VPS 东京", "method": "url", "url": "https://Example.COM:443/",
	})
	if err != nil {
		t.Fatal(err)
	}
	server, ok := res["server"].(map[string]any)
	if !ok {
		t.Fatalf("添加应当回 {server: {...}}，实际 %v", res)
	}
	id, _ := server["id"].(string)
	if id == "" || server["url"] != "https://example.com" || server["rememberPassword"] != true || server["method"] != "url" {
		t.Fatalf("添加返回的那条不对：%v", server)
	}
	// 列表里有这一台
	res, err = fmDo(t, reg, cloudHuman, "cloud.servers.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if s := res["servers"].([]any); len(s) != 1 {
		t.Fatalf("列表应当有 1 台，实际 %v", res)
	}
	// 改它：路径/参数里的 id 生效，id 不变
	res, err = fmDo(t, reg, cloudHuman, "cloud.servers.update", map[string]any{
		"id": id, "name": "VPS 大阪", "method": "url", "url": "https://example.com:27333",
	})
	if err != nil {
		t.Fatal(err)
	}
	server = res["server"].(map[string]any)
	if server["id"] != id || server["name"] != "VPS 大阪" || server["url"] != "https://example.com:27333" {
		t.Fatalf("修改返回的那条不对：%v", server)
	}
	// 改、删不存在的 id 回 404
	_, err = fmDo(t, reg, cloudHuman, "cloud.servers.update", map[string]any{
		"id": "00000000", "name": "x", "method": "url", "url": "https://example.com",
	})
	fmWant(t, "改不存在的", err, 404, "未找到该云服务器")
	_, err = fmDo(t, reg, cloudHuman, "cloud.servers.delete", map[string]any{"id": "00000000"})
	fmWant(t, "删不存在的", err, 404, "未找到该云服务器")
	// 删掉：回 {ok: true}，列表又空了
	res, err = fmDo(t, reg, cloudHuman, "cloud.servers.delete", map[string]any{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true {
		t.Fatalf("删除应当回 {ok: true}，实际 %v", res)
	}
	res, err = fmDo(t, reg, cloudHuman, "cloud.servers.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if s := res["servers"].([]any); len(s) != 0 {
		t.Fatalf("删完列表应当是空的，实际 %v", res)
	}
}

// 增删改不写操作记录：局域网会话查 ops.log 看不到云服务器名称、管理地址或本机私钥路径（含失败调用）。
func TestCloudOpsNoLogLeakToLAN(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	reg, _ := newCatalog(t)
	absKey, err := filepath.Abs(filepath.Join("somewhere", "id_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "东京", "method": "url", "url": "https://vps.example.com:27333",
	})
	if err != nil {
		t.Fatal(err)
	}
	id := res["server"].(map[string]any)["id"].(string)
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "大阪SSH", "method": "ssh", "sshHost": "203.0.113.10", "sshUser": "ops", "sshAuth": "key", "sshKeyPath": absKey,
	}); err != nil {
		t.Fatal(err)
	}
	// 校验失败的调用也不能把原始输入留进操作记录
	_, _ = fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "坏地址", "method": "url", "url": "https://user:secret@vps.example.com:27333",
	})
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.update", map[string]any{
		"id": id, "name": "东京新名", "method": "url", "url": "https://vps2.example.com:27333",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.delete", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	raw, err := reg.Do(context.Background(), cloudLAN, "ops.log", ops.ArgsOf(map[string]any{"op": "cloud.servers."}))
	if err != nil {
		t.Fatal(err)
	}
	recs, ok := raw.([]ops.Record)
	if !ok {
		t.Fatalf("ops.log 应当返回 []ops.Record，实际 %T", raw)
	}
	if len(recs) != 0 {
		t.Fatalf("云服务器操作不应当写进操作记录，局域网读到了 %d 条：%+v", len(recs), recs)
	}
}

// 网址连法传空的 SSH 认证字段（如直接序列化 CloudServerInput）：增和改都应当能保存，SSH 连法仍严格校验 sshAuth。
func TestCloudOpsURLAcceptsEmptySSHAuth(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	reg, _ := newCatalog(t)
	res, err := fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "甲", "method": "url", "url": "https://example.com",
		"sshHost": "", "sshPort": 0, "sshUser": "", "sshAuth": "", "sshKeyPath": "",
	})
	if err != nil {
		t.Fatalf("网址连法带空 sshAuth 应当能添加：%v", err)
	}
	id := res["server"].(map[string]any)["id"].(string)
	if _, err := fmDo(t, reg, cloudHuman, "cloud.servers.update", map[string]any{
		"id": id, "name": "甲", "method": "url", "url": "https://example.org",
		"sshHost": "", "sshPort": 0, "sshUser": "", "sshAuth": "", "sshKeyPath": "",
	}); err != nil {
		t.Fatalf("网址连法带空 sshAuth 应当能修改：%v", err)
	}
	// SSH 连法下空 sshAuth 或非法值仍回 400
	_, err = fmDo(t, reg, cloudHuman, "cloud.servers.add", map[string]any{
		"name": "乙", "method": "ssh", "sshHost": "192.0.2.10", "sshUser": "root", "sshAuth": "",
	})
	fmWant(t, "SSH 连法空 sshAuth", err, 400, "认证方式")
}

func TestCloudSSHParameters(t *testing.T) {
	reg, _ := newCatalog(t)
	for name, params := range map[string][]string{
		"connect": {"password", "sshPassword", "keyPassphrase"},
		"hostkey": {"hostKey"},
		"token":   {"line"},
	} {
		op := reg.Op("cloud.conn." + name)
		if op.Level != ops.HumanOnly || !op.LocalOnly || op.AllowRemoteAdmin || !op.NoLog {
			t.Fatal("云连接操作权限错误")
		}
		for _, key := range params {
			if p := op.Params.Properties[key]; p == nil || p.Type != "string" {
				t.Errorf("%s 缺少 %s", name, key)
			}
		}
	}
}
