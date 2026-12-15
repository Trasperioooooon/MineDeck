package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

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

// 写接口（edit / replace / undo）返回按实际落盘字节解码并统一换行算出的新 hash，
// 本机与远程拿这个 hash 当下一次保存的 base 都能连续保存成功（含 CRLF、LF 传入 CRLF、GBK 及 undo 返回 kept）。
func TestConfigWriteReturnsHashAndSupportsConsecutiveSaves(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

	type readResp struct {
		Content string `json:"content"`
		Hash    string `json:"hash"`
		Secret  bool   `json:"secret"`
	}
	type writeResp struct {
		Hash string `json:"hash"`
		Kept string `json:"kept"`
	}

	// 1. 本机对 CRLF 文件（velocity.toml）连续保存两次，且传入 \r\n；第二次用第一次返回的 hash 做 base。
	var r0 readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &r0); err != nil {
		t.Fatal(err)
	}
	var w1 writeResp
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "base": r0.Hash,
		"content": "bind = \"0.0.0.0:25580\"\r\nforwarding-secret = \"old-inline-secret\"\r\nmotd = \"大厅\"\r\n",
	})), &w1); err != nil {
		t.Fatal(err)
	}
	if w1.Hash == "" || w1.Hash == r0.Hash {
		t.Fatalf("第一次保存应返回新的 hash：old=%q new=%q", r0.Hash, w1.Hash)
	}
	var r1 readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &r1); err != nil {
		t.Fatal(err)
	}
	if w1.Hash != r1.Hash {
		t.Fatalf("写接口返回的 hash 必须与下次读接口一致：write=%q read=%q", w1.Hash, r1.Hash)
	}
	// 旧指纹应回 409
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit", "base": r0.Hash,
		"edits": []any{map[string]any{"find": "25580", "replace": "25581"}},
	})); err == nil || ops.CodeOf(err) != 409 {
		t.Fatalf("带旧 base 应返回 409：%v", err)
	}
	// 带第一次写回的新 hash 连续保存第二次（等长改动）
	var w2 writeResp
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit", "base": w1.Hash,
		"edits": []any{map[string]any{"find": "25580", "replace": "25581"}},
	})), &w2); err != nil {
		t.Fatalf("拿写接口返回的新 hash 连续保存第二次失败：%v", err)
	}
	var r2 readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &r2); err != nil {
		t.Fatal(err)
	}
	if w2.Hash == "" || w2.Hash == w1.Hash || w2.Hash != r2.Hash {
		t.Fatalf("第二次保存返回 hash 异常：w1=%q w2=%q r2=%q", w1.Hash, w2.Hash, r2.Hash)
	}

	// 2. LF 文件收到带 \r\n 的 replace content：必须按落盘字节解码并统一 \r\n->\n 后算 hash，不能直接拿 cp.next 算。
	var lfRead readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/config.yml"}`, &lfRead); err != nil {
		t.Fatal(err)
	}
	var lfW1 writeResp
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "replace", "base": lfRead.Hash,
		"content": "key: first\r\n",
	})), &lfW1); err != nil {
		t.Fatal(err)
	}
	var lfReadAfter readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/config.yml"}`, &lfReadAfter); err != nil {
		t.Fatal(err)
	}
	if lfW1.Hash != lfReadAfter.Hash {
		t.Fatalf("LF 文件写入含 \\r\\n 的内容后，返回 hash 与读接口不一致：write=%q read=%q", lfW1.Hash, lfReadAfter.Hash)
	}
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "replace", "base": lfW1.Hash,
		"content": "key: second\n",
	})), &w2); err != nil {
		t.Fatalf("LF 文件含 \\r\\n 保存后拿返回 hash 续存失败：%v", err)
	}

	// 3. GBK 编码文件连续保存 + undo 返回新 hash 与相对路径 kept。
	gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("名称: 第一版\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	gbkPath := filepath.Join(dirs["大厅"], "plugins", "Skins", "gbk.yml")
	if err := os.WriteFile(gbkPath, gbkBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	var gbkR0 readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/gbk.yml"}`, &gbkR0); err != nil {
		t.Fatal(err)
	}
	var gbkW1 writeResp
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/gbk.yml", "mode": "replace", "base": gbkR0.Hash,
		"content": "名称: 第二版\r\n",
	})), &gbkW1); err != nil {
		t.Fatal(err)
	}
	var gbkR1 readResp
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/gbk.yml"}`, &gbkR1); err != nil {
		t.Fatal(err)
	}
	if gbkW1.Hash != gbkR1.Hash {
		t.Fatalf("GBK 文件第一次保存 hash 与读接口不一致：write=%q read=%q", gbkW1.Hash, gbkR1.Hash)
	}
	var gbkW2 writeResp
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/gbk.yml", "mode": "replace", "base": gbkW1.Hash,
		"content": "名称: 第三版\n",
	})), &gbkW2); err != nil {
		t.Fatalf("GBK 文件连续保存第二次失败：%v", err)
	}
	var gbkUndo writeResp
	if err := do(t, reg, human, "instance.config.write", `{"inst":"大厅","path":"plugins/Skins/gbk.yml","mode":"undo"}`, &gbkUndo); err != nil {
		t.Fatal(err)
	}
	if gbkUndo.Hash != gbkW1.Hash {
		t.Fatalf("GBK 文件 undo 返回的 hash 应与上一版一致：undo=%q want=%q", gbkUndo.Hash, gbkW1.Hash)
	}
	if !strings.HasPrefix(gbkUndo.Kept, ".minedeck/config-backups/") || strings.Contains(gbkUndo.Kept, `\`) || filepath.IsAbs(gbkUndo.Kept) {
		t.Fatalf("undo 返回的 kept 必须是正斜杠相对实例目录路径：%q", gbkUndo.Kept)
	}
	keptRaw, err := os.ReadFile(filepath.Join(dirs["大厅"], filepath.FromSlash(gbkUndo.Kept)))
	if err != nil {
		t.Fatalf("读取 kept 文件失败：%v", err)
	}
	if gotKept := decodeText(keptRaw); !strings.Contains(gotKept, "第三版") {
		t.Fatalf("kept 文件内容应为撤销前的第三版：%q", gotKept)
	}
	// 用 undo 返回的 hash 接着保存也能过
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/gbk.yml", "mode": "replace", "base": gbkUndo.Hash,
		"content": "名称: 第四版\n",
	})), &w2); err != nil {
		t.Fatalf("用 undo 返回的 hash 继续保存失败：%v", err)
	}

	// 4. 远程对 velocity.toml（带行内密钥）连续保存两次，以及远程对 forwarding.secret 连续保存两次再 undo。
	var lanTomlR0 readResp
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &lanTomlR0); err != nil {
		t.Fatal(err)
	}
	var lanTomlW1, lanTomlW2 writeResp
	next1 := strings.Replace(lanTomlR0.Content, "25581", "25590", 1)
	if err := do(t, reg, lan, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "base": lanTomlR0.Hash, "content": next1,
	})), &lanTomlW1); err != nil {
		t.Fatalf("远程第一次保存 velocity.toml 失败：%v", err)
	}
	next2 := strings.Replace(next1, "25590", "25591", 1)
	if err := do(t, reg, lan, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "base": lanTomlW1.Hash, "content": next2,
	})), &lanTomlW2); err != nil {
		t.Fatalf("远程拿写接口返回的 hash 连续保存第二次 velocity.toml 失败：%v", err)
	}
	var lanTomlR2 readResp
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &lanTomlR2); err != nil {
		t.Fatal(err)
	}
	if lanTomlW2.Hash != lanTomlR2.Hash {
		t.Fatalf("远程保存 velocity.toml 返回的 hash 应与远程读一致：write=%q read=%q", lanTomlW2.Hash, lanTomlR2.Hash)
	}
	if disk, _ := os.ReadFile(filepath.Join(dirs["大厅"], "velocity.toml")); !strings.Contains(string(disk), "old-inline-secret") || !strings.Contains(string(disk), "25591") {
		t.Fatalf("远程连续保存后磁盘应保留行内密钥原文且端口为 25591：%q", disk)
	}

	var lanSecR0 readResp
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &lanSecR0); err != nil {
		t.Fatal(err)
	}
	var lanSecW1, lanSecW2, lanSecUndo writeResp
	if err := do(t, reg, lan, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "ack": true, "base": lanSecR0.Hash, "content": "remote-sec-1\n",
	})), &lanSecW1); err != nil {
		t.Fatalf("远程第一次替换 forwarding.secret 失败：%v", err)
	}
	if err := do(t, reg, lan, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "ack": true, "base": lanSecW1.Hash, "content": "remote-sec-2\n",
	})), &lanSecW2); err != nil {
		t.Fatalf("远程拿写接口返回的 hash 连续第二次替换 forwarding.secret 失败：%v", err)
	}
	if err := do(t, reg, lan, "instance.config.write", `{"inst":"大厅","path":"forwarding.secret","mode":"undo","ack":true}`, &lanSecUndo); err != nil {
		t.Fatalf("远程 undo forwarding.secret 失败：%v", err)
	}
	if lanSecUndo.Hash != lanSecW1.Hash {
		t.Fatalf("远程 undo 返回的 hash 应与恢复后的第一版一致：undo=%q want=%q", lanSecUndo.Hash, lanSecW1.Hash)
	}
	if !strings.HasPrefix(lanSecUndo.Kept, ".minedeck/config-backups/forwarding.secret.kept~") || filepath.IsAbs(lanSecUndo.Kept) {
		t.Fatalf("远程 undo 返回的 kept 应为相对实例目录路径：%q", lanSecUndo.Kept)
	}

	// 5. reset 普通插件配置不应返回 hash。
	resetRes, err := reg.Do(ctx, human, "instance.config.write", ops.Args(`{"inst":"大厅","path":"plugins/Skins/config.yml","mode":"reset"}`))
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := resetRes.(map[string]any); m["hash"] != nil || m["hasBackup"] != nil {
		t.Fatalf("mode=reset 不应返回 hash 或 hasBackup：%v", m)
	}
}

// 恢复前另存的 .kept~ 副本每份配置最多保留最近 20 份，且只删当前配置的合法时间戳普通文件，
// 绝不误删同配置普通 ~ 备份、其他配置的 .kept~、非时间戳后缀文件或伪造目录。
func TestKeepBeforeUndoPrunesOldKeptBackupsSafely(t *testing.T) {
	_, dirs := newProxyCatalog(t)
	velInst := &inst.Instance{Settings: inst.Settings{Name: "大厅", Core: mcsrc.CoreVelocity}, Dir: dirs["大厅"]}
	bkDir := backupDir(velInst)
	if err := os.MkdirAll(bkDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 同目录里放上绝不能被误删的各类文件与伪造目录
	protectedFiles := []string{
		"velocity.toml~20261201-000000.000",          // 同配置普通撤销备份
		"forwarding.secret.kept~20261201-000000.000", // 其他配置的 .kept~
		"velocity.toml.kept~manual",                  // 前缀相同但非时间戳后缀
		"velocity.toml.kept~20261201-000000.00",      // 少一位
		"velocity.toml.kept~20261201-000000.0001",    // 多一位
		"velocity.toml.kept~20261201-000000.abc",     // 非数字毫秒
	}
	for _, name := range protectedFiles {
		if err := os.WriteFile(filepath.Join(bkDir, name), []byte("keep-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fakeDir := filepath.Join(bkDir, "velocity.toml.kept~20261201-000000.000")
	if err := os.Mkdir(fakeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 固定时钟递增，连续写入 25 份 velocity.toml 的 .kept~ 副本
	oldNow := configBackupNow
	t.Cleanup(func() { configBackupNow = oldNow })
	baseTime := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for n := 1; n <= 25; n++ {
		ts := baseTime.Add(time.Duration(n) * time.Millisecond)
		configBackupNow = func() time.Time { return ts }
		keptRel, err := keepBeforeUndo(velInst, "velocity.toml", []byte(fmt.Sprintf("v%02d\n", n)))
		if err != nil {
			t.Fatalf("第 %d 次 keepBeforeUndo 失败：%v", n, err)
		}
		wantRel := fmt.Sprintf(".minedeck/config-backups/velocity.toml.kept~20261215-100000.%03d", n)
		if keptRel != wantRel {
			t.Fatalf("第 %d 次返回值不对：got=%q want=%q", n, keptRel, wantRel)
		}
	}

	// 校验只保留最近 20 份（.006–.025），最旧的 5 份（.001–.005）已删
	for n := 1; n <= 5; n++ {
		p := filepath.Join(bkDir, fmt.Sprintf("velocity.toml.kept~20261215-100000.%03d", n))
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("超出 20 份上限的最旧 .kept~ 应已删除：%s (err=%v)", p, err)
		}
	}
	for n := 6; n <= 25; n++ {
		p := filepath.Join(bkDir, fmt.Sprintf("velocity.toml.kept~20261215-100000.%03d", n))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("最近 20 份 .kept~ 不应被删：%s (%v)", p, err)
		}
	}

	// 校验受保护文件与伪造目录均完好无损
	for _, name := range protectedFiles {
		if b, err := os.ReadFile(filepath.Join(bkDir, name)); err != nil || string(b) != "keep-"+name {
			t.Fatalf("受保护文件 %s 不应被清理：err=%v body=%q", name, err, b)
		}
	}
	if st, err := os.Lstat(fakeDir); err != nil || !st.IsDir() {
		t.Fatalf("匹配时间戳命名格式的目录不应被删除：err=%v st=%v", err, st)
	}
}

// 读写接口返回的 hasBackup 准确反映是否存在可撤销的上一份备份：
// 初始无备份 (false) → 首次保存后 (true) → undo 消费唯一备份后 (false)；远程整份密钥读同样带 hasBackup 且仍无 size。
func TestConfigHasBackupLifecycle(t *testing.T) {
	reg, _ := newProxyCatalog(t)
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

	// 1. 初始读 velocity.toml（本机与远程）：hasBackup 为 false。
	var localRead, lanRead map[string]any
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &localRead); err != nil {
		t.Fatal(err)
	}
	if localRead["hasBackup"] != false {
		t.Fatalf("初始本机读 velocity.toml 的 hasBackup 应为 false：%v", localRead)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &lanRead); err != nil {
		t.Fatal(err)
	}
	if lanRead["hasBackup"] != false {
		t.Fatalf("初始远程读 velocity.toml 的 hasBackup 应为 false：%v", lanRead)
	}

	// 2. 首次保存 velocity.toml → 写接口与读接口均返回 hasBackup: true。
	var w1 map[string]any
	if err := do(t, reg, human, "instance.config.write", string(ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit",
		"edits": []any{map[string]any{"find": "25577", "replace": "25580"}},
	})), &w1); err != nil {
		t.Fatal(err)
	}
	if w1["hasBackup"] != true {
		t.Fatalf("首次保存后写接口 hasBackup 应为 true：%v", w1)
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &localRead); err != nil {
		t.Fatal(err)
	}
	if localRead["hasBackup"] != true {
		t.Fatalf("首次保存后读接口 hasBackup 应为 true：%v", localRead)
	}

	// 3. undo 消费唯一备份后 → 写接口与读接口均返回 hasBackup: false。
	var u1 map[string]any
	if err := do(t, reg, human, "instance.config.write", `{"inst":"大厅","path":"velocity.toml","mode":"undo"}`, &u1); err != nil {
		t.Fatal(err)
	}
	if u1["hasBackup"] != false {
		t.Fatalf("undo 消费唯一备份后写接口 hasBackup 应为 false：%v", u1)
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &localRead); err != nil {
		t.Fatal(err)
	}
	if localRead["hasBackup"] != false {
		t.Fatalf("undo 消费唯一备份后读接口 hasBackup 应为 false：%v", localRead)
	}

	// 4. 远程整份密钥 forwarding.secret：无备份 false（仍无 size）→ 连续保存两次后 true → 第 1 次 undo 仍 true → 第 2 次 undo 变 false。
	oldNow := configBackupNow
	t.Cleanup(func() { configBackupNow = oldNow })
	t0 := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	var secRead map[string]any
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &secRead); err != nil {
		t.Fatal(err)
	}
	if secRead["hasBackup"] != false {
		t.Fatalf("初始远程读 forwarding.secret 的 hasBackup 应为 false：%v", secRead)
	}
	if _, hasSize := secRead["size"]; hasSize {
		t.Fatalf("远程读 forwarding.secret 不应返回 size：%v", secRead)
	}

	configBackupNow = func() time.Time { return t0.Add(time.Second) }
	var secW1, secW2 map[string]any
	if err := do(t, reg, lan, "instance.config.write", `{"inst":"大厅","path":"forwarding.secret","mode":"replace","ack":true,"content":"s1\n"}`, &secW1); err != nil {
		t.Fatal(err)
	}
	if secW1["hasBackup"] != true {
		t.Fatalf("远程首次保存密钥后 hasBackup 应为 true：%v", secW1)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &secRead); err != nil {
		t.Fatal(err)
	}
	if secRead["hasBackup"] != true {
		t.Fatalf("保存后远程读 forwarding.secret 的 hasBackup 应为 true：%v", secRead)
	}

	configBackupNow = func() time.Time { return t0.Add(2 * time.Second) }
	if err := do(t, reg, lan, "instance.config.write", `{"inst":"大厅","path":"forwarding.secret","mode":"replace","ack":true,"content":"s2\n"}`, &secW2); err != nil {
		t.Fatal(err)
	}
	if secW2["hasBackup"] != true {
		t.Fatalf("远程第二次保存密钥后 hasBackup 应为 true：%v", secW2)
	}

	configBackupNow = func() time.Time { return t0.Add(3 * time.Second) }
	var secU1, secU2 map[string]any
	if err := do(t, reg, lan, "instance.config.write", `{"inst":"大厅","path":"forwarding.secret","mode":"undo","ack":true}`, &secU1); err != nil {
		t.Fatal(err)
	}
	if secU1["hasBackup"] != true {
		t.Fatalf("还有更早备份时第 1 次 undo 的 hasBackup 应为 true：%v", secU1)
	}
	configBackupNow = func() time.Time { return t0.Add(4 * time.Second) }
	if err := do(t, reg, lan, "instance.config.write", `{"inst":"大厅","path":"forwarding.secret","mode":"undo","ack":true}`, &secU2); err != nil {
		t.Fatal(err)
	}
	if secU2["hasBackup"] != false {
		t.Fatalf("消费完最后一份备份后第 2 次 undo 的 hasBackup 应为 false：%v", secU2)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &secRead); err != nil {
		t.Fatal(err)
	}
	if secRead["hasBackup"] != false {
		t.Fatalf("无剩余备份后远程读 forwarding.secret 的 hasBackup 应为 false：%v", secRead)
	}
}
