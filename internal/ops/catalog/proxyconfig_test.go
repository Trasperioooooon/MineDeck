package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// newProxyCatalog 一台 Velocity、一台 Waterfall、一台 Paper。代理端主配置按白名单读写，游戏服碰不到这些根目录文件。
func newProxyCatalog(t *testing.T) (*ops.Registry, map[string]string) {
	t.Helper()
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	writeInst := func(folder, name string, core mcsrc.Core, files map[string]string) string {
		t.Helper()
		dir := filepath.Join(app.ServersDir, folder)
		s, err := json.Marshal(inst.Settings{Name: name, Core: core, MC: "3.4.0", XmxMB: 1024})
		if err != nil {
			t.Fatal(err)
		}
		files["instance.json"] = string(s)
		for rel, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	dirs["大厅"] = writeInst("vel", "大厅", mcsrc.CoreVelocity, map[string]string{
		"velocity.toml":                 "bind = \"0.0.0.0:25577\"\r\nforwarding-secret = \"old-inline-secret\"\r\nmotd = \"大厅\"\r\n",
		"forwarding.secret":             "old-forwarding-secret\n",
		"plugins/Skins/config.yml":      "key: value\n",
		"plugins/Skins/config/deep.yml": "nested: true\n",
	})
	dirs["瀑布"] = writeInst("wf", "瀑布", mcsrc.CoreWaterfall, map[string]string{
		"config.yml": "listeners:\n- host: 0.0.0.0:25577\n",
	})
	dirs["生存服"] = writeInst("paper", "生存服", mcsrc.CorePaper, map[string]string{
		"server.properties":         "motd=hi\n",
		"velocity.toml":             "bind = \"should-not-open\"\n",
		"config/create-common.toml": "a = 1\n",
	})
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333}), dirs
}

func TestProxyMainConfigWhitelist(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

	var got struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Content, "25577") || strings.Contains(got.Content, "\r") || strings.Contains(got.Content, "old-inline-secret") {
		t.Fatalf("远程读 velocity.toml 应留下端口、遮住行内密钥：%q", got.Content)
	}
	var secRead struct {
		Content string `json:"content"`
		Secret  bool   `json:"secret"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &secRead); err != nil || secRead.Content != "" || !secRead.Secret {
		t.Fatalf("远程不该读到转发密钥原文：%v %+v", err, secRead)
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &secRead); err != nil || !strings.Contains(secRead.Content, "old-forwarding-secret") {
		t.Fatalf("本机应能读到转发密钥：%v %+v", err, secRead)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"velocity.toml"}`)); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("AI 不该读到代理端主配置：%v", err)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"forwarding.secret"}`)); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("AI 不该读到转发密钥：%v", err)
	}
	var plug struct {
		Content string `json:"content"`
	}
	if err := do(t, reg, bot, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/config.yml"}`, &plug); err != nil || !strings.Contains(plug.Content, "key: value") {
		t.Fatalf("插件自己的配置仍按原来的规则给 AI 读：%v %q", err, plug.Content)
	}

	// 局域网可以改，保存前留备份，Windows 换行写回去还在。
	res, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace",
		"content": "bind = \"0.0.0.0:25580\"\nforwarding-secret = \"new-inline-secret\"\nmotd = \"大厅\"\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	wrote, _ := res.(map[string]any)
	if wrote["backup"] == nil || wrote["backup"] == "" {
		t.Fatalf("保存前应留下备份：%v", res)
	}
	raw, err := os.ReadFile(filepath.Join(dirs["大厅"], "velocity.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "25580") || !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("应写上新端口并保持 \\r\\n：%q", raw)
	}
	bks, _ := filepath.Glob(filepath.Join(dirs["大厅"], ".minedeck", "config-backups", "velocity.toml~*"))
	if len(bks) != 1 {
		t.Fatalf("应有一份 velocity.toml 备份：%v", bks)
	}
	if bk, _ := os.ReadFile(bks[0]); !strings.Contains(string(bk), "old-inline-secret") {
		t.Fatalf("备份应是改之前的原文：%q", bk)
	}

	if _, err := reg.Do(ctx, bot, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "content": "bind = \"nope\"\n",
	})); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("AI 不该改代理端主配置：%v", err)
	}
	if again, _ := os.ReadFile(filepath.Join(dirs["大厅"], "velocity.toml")); string(again) != string(raw) {
		t.Fatalf("AI 被拒绝以后文件不该变：%q", again)
	}
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.Args(`{"inst":"大厅","path":"velocity.toml","mode":"reset"}`)); err == nil || !strings.Contains(err.Error(), "不能在这里删除") {
		t.Fatalf("主配置不能删：%v", err)
	}
	if _, err := os.Stat(filepath.Join(dirs["大厅"], "velocity.toml")); err != nil {
		t.Fatal(err)
	}

	// 转发密钥：人能改，操作记录里不留原文；velocity.toml 里那一项同样遮住，别的行还在。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "content": "brand-new-forwarding-secret\n",
	})); err != nil {
		t.Fatal(err)
	}
	sec, _ := os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret"))
	if string(sec) != "brand-new-forwarding-secret\n" {
		t.Fatalf("密钥应写上：%q", sec)
	}
	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":20}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(log)
	for _, secret := range []string{"old-inline-secret", "new-inline-secret", "old-forwarding-secret", "brand-new-forwarding-secret"} {
		if strings.Contains(string(blob), secret) {
			t.Errorf("操作记录里不该有转发密钥 %s：%s", secret, blob)
		}
	}
	if strings.Contains(string(blob), "25580") || strings.Contains(string(blob), "bind") {
		t.Errorf("主配置正文不该进操作记录：%s", blob)
	}
	if !strings.Contains(string(blob), "行") {
		t.Errorf("操作记录应有行数变化：%s", blob)
	}

	// 撤销回到备份。密钥文件用掉的是最近一份。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.Args(`{"inst":"大厅","path":"forwarding.secret","mode":"undo"}`)); err != nil {
		t.Fatal(err)
	}
	sec, _ = os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret"))
	if string(sec) != "old-forwarding-secret\n" {
		t.Fatalf("撤销后应回到旧密钥：%q", sec)
	}

	// 白名单以外：游戏服的同名文件、另一种代理端的主配置、跳出目录，都不放行。
	for _, args := range []string{
		`{"inst":"生存服","path":"velocity.toml"}`,
		`{"inst":"大厅","path":"config.yml"}`,
		`{"inst":"瀑布","path":"velocity.toml"}`,
		`{"inst":"大厅","path":"../velocity.toml"}`,
		`{"inst":"大厅","path":"server.properties"}`,
	} {
		if _, err := reg.Do(ctx, human, "instance.config.read", ops.Args(args)); err == nil || ops.CodeOf(err) != 400 {
			t.Errorf("%s 应拒绝：%v", args, err)
		}
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"瀑布","path":"config.yml"}`, &got); err != nil || !strings.Contains(got.Content, "25577") {
		t.Fatalf("Waterfall 的 config.yml 应能读：%v %q", err, got.Content)
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"生存服","path":"config/create-common.toml"}`, &got); err != nil || !strings.Contains(got.Content, "a = 1") {
		t.Fatalf("游戏服原来的配置目录不受影响：%v %q", err, got.Content)
	}

	// 远程改密钥必须确认。路径写成 ./ 、plugins/..、末尾斜杠，收成同一份文件，没确认就不写，确认了也不把原文记进操作记录。
	before, _ := os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret"))
	for _, path := range []string{"./forwarding.secret", "plugins/../forwarding.secret", "forwarding.secret/"} {
		if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": path, "mode": "replace", "content": "lan-secret-skipped\n",
		})); err == nil || !strings.Contains(err.Error(), "确认") {
			t.Fatalf("%s 远程没确认应拒绝：%v", path, err)
		}
	}
	if now, _ := os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret")); string(now) != string(before) {
		t.Fatalf("没确认不应改密钥：%q", now)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "./forwarding.secret", "mode": "replace", "content": "lan-secret-acked\n", "ack": true,
	})); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret")); string(now) != "lan-secret-acked\n" {
		t.Fatalf("确认后应写上：%q", now)
	}
	// 本机改普通配置、以及本机改密钥，都不强制 ack（界面上仍会先问）。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "content": "local-secret-no-ack\n",
	})); err != nil {
		t.Fatal(err)
	}
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":20}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ = json.Marshal(log)
	for _, secret := range []string{"lan-secret-acked", "local-secret-no-ack", "lan-secret-skipped"} {
		if strings.Contains(string(blob), secret) {
			t.Errorf("操作记录里不该有 %s：%s", secret, blob)
		}
	}

	// AI 用不同的 find 试，报错必须一字不差，不能从「找不到 / 出现了几次」里猜密钥。
	var aiErr string
	for _, find := range []string{"zzz", "e", "old-f", "old-forwarding-secret", "local-secret-no-ack"} {
		_, err := reg.Do(ctx, bot, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "forwarding.secret", "mode": "edit",
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		}))
		if err == nil {
			t.Fatal("AI 不该改成")
		}
		if aiErr == "" {
			aiErr = err.Error()
		} else if err.Error() != aiErr {
			t.Fatalf("AI 的报错应相同：%q vs %q", aiErr, err.Error())
		}
	}
	if !strings.Contains(aiErr, "界面") {
		t.Fatalf("应在读文件前拒绝：%s", aiErr)
	}

	// 指纹对不上就拒绝，不盖掉别人刚写的。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "content": "bind = \"0.0.0.0:1\"\n", "base": "不是这份",
	})); err == nil || ops.CodeOf(err) != 409 {
		t.Fatalf("指纹不对应 409：%v", err)
	}

	// 恢复之前把当前内容另留一份，不进撤销队列。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "undo",
	})); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(filepath.Join(dirs["大厅"], ".minedeck", "config-backups", "forwarding.secret.kept~*"))
	sort.Strings(kept)
	if len(kept) == 0 {
		t.Fatal("恢复前应另留当前内容")
	}
	if b, _ := os.ReadFile(kept[len(kept)-1]); !strings.Contains(string(b), "local-secret-no-ack") {
		t.Fatalf("另留的应是恢复前的内容：%q", b)
	}
}
