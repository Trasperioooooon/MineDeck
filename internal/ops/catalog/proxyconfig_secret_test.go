package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// 远程不能靠 edit 的不同报错或提案对比试出密钥。整份密钥只能整份替换；主配置里没改过的密钥行留着磁盘上的原文。
func TestRemoteCannotProbeOrClobberProxySecrets(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}
	dir := dirs["大厅"]
	secretPath := filepath.Join(dir, "forwarding.secret")
	tomlPath := filepath.Join(dir, "velocity.toml")
	beforeSecret, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeToml, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	op := reg.Op("instance.config.write")
	if op == nil || op.Preview == nil {
		t.Fatal("没有配置写入的预览")
	}

	// 本机提案仍看得到原文。预览不落盘。
	localPlan, err := op.Preview(ctx, human, ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "edit",
		"edits": []any{map[string]any{"find": "old-forwarding-secret", "replace": "x"}},
	}))
	if err != nil || localPlan == nil || !strings.Contains(localPlan.Diff, "old-forwarding-secret") {
		t.Fatalf("本机预览应看得到密钥原文：%v %v", err, localPlan)
	}
	if now, _ := os.ReadFile(secretPath); string(now) != string(beforeSecret) {
		t.Fatalf("预览不应改文件：%q", now)
	}

	// 整份密钥：不同 find 同一句报错，文件不动，对比里没有原文。
	var editErr string
	for _, find := range []string{"zzz", "o", "old-f", "old-forwarding-secret"} {
		args := ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "forwarding.secret", "mode": "edit", "ack": true,
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		})
		_, err := reg.Do(ctx, lan, "instance.config.write", args)
		if err == nil {
			t.Fatalf("find=%s 不应改成", find)
		}
		if editErr == "" {
			editErr = err.Error()
		} else if err.Error() != editErr {
			t.Fatalf("远程 edit 报错应相同：%q vs %q", editErr, err.Error())
		}
		plan, perr := op.Preview(ctx, lan, args)
		if perr == nil || perr.Error() != editErr || plan != nil && strings.Contains(plan.Diff, "old-forwarding") {
			t.Fatalf("预览不应带出密钥：%v %v", perr, plan)
		}
	}
	if !strings.Contains(editErr, "整份替换") || strings.Contains(editErr, "old-forwarding") || strings.Contains(editErr, "找不到") {
		t.Fatalf("报错不应随 find 变化，也不应带原文：%s", editErr)
	}
	if now, _ := os.ReadFile(secretPath); string(now) != string(beforeSecret) {
		t.Fatalf("试探不应改掉密钥：%q", now)
	}
	repl, err := op.Preview(ctx, lan, ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "ack": true,
		"content": "brand-new-from-preview\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(repl.Diff, "old-forwarding-secret") || strings.Contains(repl.Diff, "brand-new-from-preview") {
		t.Fatalf("整份替换的提案不应带正文：%q", repl.Diff)
	}

	// 行内密钥走同一段 edit：只存在于原文里的 find 都是「找不到」，文件不动。
	var inlineErr string
	for _, find := range []string{"zzz", "old-inline-secret", "old-in", "forwarding-secret = \"old-inline-secret\""} {
		_, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "velocity.toml", "mode": "edit",
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		}))
		if err == nil {
			t.Fatalf("find=%s 不应改到行内密钥", find)
		}
		if strings.Contains(err.Error(), "old-inline-secret") {
			t.Fatalf("报错带了密钥：%v", err)
		}
		if inlineErr == "" {
			inlineErr = err.Error()
		} else if err.Error() != inlineErr {
			t.Fatalf("行内密钥的试探报错应相同：%q vs %q", inlineErr, err.Error())
		}
	}
	if now, _ := os.ReadFile(tomlPath); string(now) != string(beforeToml) {
		t.Fatalf("试探不应改主配置：%q", now)
	}

	// 改看得见的端口：提案对比没有密钥原文，保存后密钥还在。
	portArgs := ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit",
		"edits": []any{map[string]any{"find": "25577", "replace": "25580"}},
	})
	portPlan, err := op.Preview(ctx, lan, portArgs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(portPlan.Diff, "25580") || strings.Contains(portPlan.Diff, "old-inline-secret") {
		t.Fatalf("端口对比不应带出密钥：%q", portPlan.Diff)
	}

	// 界面把编辑框全文写回，里面的密钥行仍是 ***。应改掉端口，留着磁盘上的原文，不把 *** 写进文件。
	var read struct {
		Content string `json:"content"`
		Hash    string `json:"hash"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &read); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read.Content, "old-inline-secret") || !strings.Contains(read.Content, "***") {
		t.Fatalf("远程读到的不是遮过的主配置：%q", read.Content)
	}
	next := strings.Replace(read.Content, "25577", "25580", 1)
	res, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "content": next, "base": read.Hash,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := res.(map[string]any); m["hash"] == nil || m["hash"] == "" || m["stripLog"] != nil {
		t.Fatalf("写结果应带新 hash 且无内部标记：%v", m)
	}
	got, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "25580") || !strings.Contains(string(got), "old-inline-secret") || strings.Contains(string(got), "***") {
		t.Fatalf("应改端口并留着密钥原文：%q", got)
	}
	if !strings.Contains(string(got), "\r\n") {
		t.Fatalf("应保持 \\r\\n：%q", got)
	}
	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":20}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(log)
	for _, s := range []string{"old-inline-secret", "old-forwarding-secret", "25580", "***"} {
		if strings.Contains(string(blob), s) {
			t.Errorf("操作记录不该有 %s：%s", s, blob)
		}
	}

	// 多写一行 *** 仍拒绝，文件保持刚才的结果。
	bad := strings.Replace(string(got), "\r\n", "\n", -1) + "password = \"***\"\n"
	kept := string(got)
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "content": bad,
	})); err == nil || !strings.Contains(err.Error(), "不能原样写回") {
		t.Fatalf("新的 *** 仍应拒绝：%v", err)
	}
	if now, _ := os.ReadFile(tomlPath); string(now) != kept {
		t.Fatalf("拒绝后文件应不动：%q", now)
	}

	// 本机仍可按原文逐处改整份密钥。普通插件配置的 edit 报错仍随 find 变化。
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "edit",
		"edits": []any{map[string]any{"find": "old-forwarding-secret", "replace": "local-edited-secret"}},
	})); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(secretPath); string(now) != "local-edited-secret\n" {
		t.Fatalf("本机 edit 应改掉密钥：%q", now)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "edit",
		"edits": []any{map[string]any{"find": "zzz", "replace": "x"}},
	})); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("普通配置找不到仍应是原来的报错：%v", err)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "edit",
		"edits": []any{map[string]any{"find": "value", "replace": "other"}},
	})); err != nil {
		t.Fatal(err)
	}
	plug, _ := os.ReadFile(filepath.Join(dir, "plugins", "Skins", "config.yml"))
	if !strings.Contains(string(plug), "other") {
		t.Fatalf("普通配置应照常改：%q", plug)
	}

	// 转义引号：远程读不到后半段，保存其它行时磁盘上的原文还在。
	escaped := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"a\\\"b\"\nmotd = \"大厅\"\n"
	if err := os.WriteFile(tomlPath, []byte(escaped), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &read); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read.Content, "a\\\"") || strings.Contains(read.Content, "b\"") || !strings.Contains(read.Content, "***") {
		t.Fatalf("转义引号后的原文不该给远程：%q", read.Content)
	}
	next = strings.Replace(read.Content, "25577", "25581", 1)
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "content": next, "base": read.Hash,
	})); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(tomlPath)
	if !strings.Contains(string(got), "a\\\"b") || !strings.Contains(string(got), "25581") || strings.Contains(string(got), "***\"b") {
		t.Fatalf("应留着转义后的整段密钥：%q", got)
	}
}

// 符号链接和指回服务器文件夹的目录链接：远程和 AI 都按实际文件认，不能只看请求路径的名字。
func TestProxySymlinkAliasIsTheRealFile(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}
	dir := dirs["大厅"]
	link := filepath.Join(dir, "plugins", "Skins", "token.txt")
	symlinkOrSkip(t, filepath.Join(dir, "forwarding.secret"), link)

	var sec struct {
		Content string `json:"content"`
		Secret  bool   `json:"secret"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/token.txt"}`, &sec); err != nil || sec.Content != "" || !sec.Secret {
		t.Fatalf("远程不该从符号链接读到密钥：%v %+v", err, sec)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"plugins/Skins/token.txt"}`)); err == nil || !strings.Contains(err.Error(), "界面") || strings.Contains(err.Error(), "old-forwarding") {
		t.Fatalf("AI 不该读到链接过去的密钥：%v", err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "forwarding.secret"))
	var editErr string
	for _, find := range []string{"zzz", "o", "old-f"} {
		_, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "plugins/Skins/token.txt", "mode": "edit", "ack": true,
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		}))
		if err == nil || strings.Contains(err.Error(), "old-forwarding") {
			t.Fatalf("经符号链接 edit 不应露出或改掉密钥：%v", err)
		}
		if editErr == "" {
			editErr = err.Error()
		} else if err.Error() != editErr {
			t.Fatalf("报错应相同：%q vs %q", editErr, err.Error())
		}
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "forwarding.secret")); string(now) != string(before) {
		t.Fatalf("密钥被改了：%q", now)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/token.txt", "mode": "replace", "ack": true, "content": "via-link\n",
	})); err == nil || !strings.Contains(err.Error(), "另一个链接") {
		t.Fatalf("文件符号链接不能整份换掉原来的密钥：%v", err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("符号链接应还在：%v", err)
	}

	evil := filepath.Join(dir, "plugins", "Evil")
	symlinkOrSkip(t, dir, evil)
	var toml struct {
		Content string `json:"content"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Evil/velocity.toml"}`, &toml); err != nil || strings.Contains(toml.Content, "old-inline-secret") || !strings.Contains(toml.Content, "***") {
		t.Fatalf("经目录链接读主配置应遮住行内密钥：%v %q", err, toml.Content)
	}
	res, err := reg.Do(ctx, lan, "instance.config.read", ops.Args(`{"inst":"大厅","path":"plugins/Evil/forwarding.secret"}`))
	if err == nil {
		b, _ := json.Marshal(res)
		if strings.Contains(string(b), "old-forwarding-secret") {
			t.Fatalf("经目录链接读到了整份密钥：%s", b)
		}
	} else if strings.Contains(err.Error(), "old-forwarding-secret") {
		t.Fatalf("拒绝信息带了密钥：%v", err)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"plugins/Evil/velocity.toml"}`)); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("AI 不该顺着目录链接读主配置：%v", err)
	}
	next := strings.Replace(toml.Content, "25577", "25582", 1)
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Evil/velocity.toml", "mode": "replace", "content": next,
	})); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "velocity.toml"))
	if !strings.Contains(string(got), "25582") || !strings.Contains(string(got), "old-inline-secret") || strings.Contains(string(got), "***") {
		t.Fatalf("经目录链接保存应改到原文件并留着密钥：%q", got)
	}
}

// 硬链接是另一个路径、同一个文件。远程和 AI 都要按文件身份认；别名路径的提案和操作记录不能留正文。
func TestProxyHardlinkAliasIsTheRealFile(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}
	dir := dirs["大厅"]
	secretPath := filepath.Join(dir, "forwarding.secret")
	notes := filepath.Join(dir, "plugins", "Skins", "notes.txt")
	if err := os.Link(secretPath, notes); err != nil {
		t.Fatalf("建硬链接失败（请在允许建硬链接的环境运行）：%v", err)
	}
	view := filepath.Join(dir, "plugins", "Skins", "view.toml")
	if err := os.Link(filepath.Join(dir, "velocity.toml"), view); err != nil {
		t.Fatalf("建硬链接失败：%v", err)
	}

	var sec map[string]any
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/notes.txt"}`, &sec); err != nil || sec["content"] != nil || sec["size"] != nil || sec["secret"] != true {
		t.Fatalf("远程不该从硬链接读到密钥或大小：%v %+v", err, sec)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"plugins/Skins/notes.txt"}`)); err == nil || !strings.Contains(err.Error(), "界面") || strings.Contains(err.Error(), "old-forwarding") {
		t.Fatalf("AI 不该读到硬链接上的密钥：%v", err)
	}
	var aiErr string
	for _, find := range []string{"zzz", "o", "old-f", "old-forwarding-secret"} {
		res, err := reg.Do(ctx, bot, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "plugins/Skins/notes.txt", "mode": "edit",
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		}))
		if err == nil {
			if p, ok := res.(*ops.Proposal); ok && strings.Contains(p.Plan.Diff, "old-forwarding") {
				t.Fatalf("提案对比带了密钥：%s", p.Plan.Diff)
			}
			t.Fatal("AI 不该改成")
		}
		if strings.Contains(err.Error(), "old-forwarding") {
			t.Fatalf("报错带了密钥：%v", err)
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
	before, _ := os.ReadFile(secretPath)
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/notes.txt", "mode": "replace", "ack": true,
		"content": "alias-wrote-secret\n",
	})); err == nil || !strings.Contains(err.Error(), "另一个链接") {
		t.Fatalf("硬链接不应整份换成一份不再受管的新文件：%v", err)
	}
	if now, _ := os.ReadFile(secretPath); string(now) != string(before) {
		t.Fatalf("原密钥不应被别名写掉：%q", now)
	}
	if a, err1 := os.Stat(secretPath); err1 != nil {
		t.Fatal(err1)
	} else if b, err2 := os.Stat(notes); err2 != nil || !os.SameFile(a, b) {
		t.Fatalf("硬链接应还在：%v", err2)
	}

	var toml struct {
		Content string `json:"content"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/view.toml"}`, &toml); err != nil || strings.Contains(toml.Content, "old-inline-secret") || !strings.Contains(toml.Content, "***") {
		t.Fatalf("硬链接上的主配置应遮住行内密钥：%v %q", err, toml.Content)
	}
	op := reg.Op("instance.config.write")
	plan, err := op.Preview(ctx, lan, ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/view.toml", "mode": "edit",
		"edits": []any{map[string]any{"find": "old-inline-secret", "replace": "x"}},
	}))
	if err == nil && plan != nil && strings.Contains(plan.Diff, "old-inline-secret") {
		t.Fatalf("别名路径的提案带了密钥：%s", plan.Diff)
	}
	if err != nil && strings.Contains(err.Error(), "old-inline-secret") {
		t.Fatalf("报错带了密钥：%v", err)
	}
	// 人直接改别名：参数里带着原文，操作记录也得去掉。写会被拒绝，原文件还在。
	for _, args := range []map[string]any{
		{"inst": "大厅", "path": "plugins/Skins/notes.txt", "mode": "edit", "edits": []any{map[string]any{"find": "old-forwarding-secret", "replace": "x"}}},
		{"inst": "大厅", "path": "plugins/Skins/view.toml", "mode": "edit", "edits": []any{map[string]any{"find": "old-inline-secret", "replace": "x"}}},
	} {
		if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(args)); err == nil || strings.Contains(err.Error(), "old-") {
			t.Fatalf("别名写入应拒绝且不带原文：%v", err)
		}
	}

	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":20}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(log)
	for _, s := range []string{"old-forwarding-secret", "alias-wrote-secret", "old-inline-secret"} {
		if strings.Contains(string(blob), s) {
			t.Errorf("别名路径的操作记录不该有 %s：%s", s, blob)
		}
	}
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/notes.txt", "mode": "reset",
	})); err == nil || strings.Contains(err.Error(), "old-forwarding") {
		t.Fatalf("硬链接上的主配置不能删：%v", err)
	}
	if _, err := os.Stat(secretPath); err != nil {
		t.Fatal(err)
	}
}

// 目录联接是 Windows 上指回文件夹的做法，和目录符号链接一样要按实际文件认。
func TestProxyJunctionAliasIsTheRealFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("目录联接只在 Windows 上测")
	}
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}
	dir := dirs["大厅"]
	junction(t, filepath.Join(dir, "plugins", "Junc"), dir)
	var toml struct {
		Content string `json:"content"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Junc/velocity.toml"}`, &toml); err != nil || strings.Contains(toml.Content, "old-inline-secret") || !strings.Contains(toml.Content, "***") {
		t.Fatalf("经目录联接读主配置应遮住行内密钥：%v %q", err, toml.Content)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"大厅","path":"plugins/Junc/velocity.toml"}`)); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("AI 不该顺着目录联接读主配置：%v", err)
	}
	// 经目录联接保存主配置能落到原文件，操作记录同样不留正文和行内密钥（去掉 stripLogKey 后仍按文件身份识别）。
	next := strings.Replace(toml.Content, "25577", "25583", 1)
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Junc/velocity.toml", "mode": "replace", "content": next,
	})); err != nil {
		t.Fatal(err)
	}
	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":10}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(log)
	for _, s := range []string{"old-inline-secret", "25583", "content"} {
		if strings.Contains(string(blob), s) {
			t.Errorf("经目录联接写主配置的操作记录不该有 %s：%s", s, blob)
		}
	}
}

// 远程配置指纹采用启动随机键 HMAC-SHA256（与明文 SHA-256、本机指纹不同），整份密钥远程读不回 size，本机读带 secret: true。
func TestRemoteHashKeyedAndSecretMetadata(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

	shaHex := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	plainSecretHash := shaHex("old-forwarding-secret\n")
	plainTomlHash := shaHex("bind = \"0.0.0.0:25577\"\nforwarding-secret = \"old-inline-secret\"\nmotd = \"大厅\"\n")

	// 1. 本机读 forwarding.secret：带原文、带 secret: true、hash 为明文 SHA-256。
	var localSec map[string]any
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &localSec); err != nil {
		t.Fatal(err)
	}
	if localSec["secret"] != true {
		t.Fatalf("本机读 forwarding.secret 也应带 secret: true：%v", localSec)
	}
	if c, _ := localSec["content"].(string); !strings.Contains(c, "old-forwarding-secret") {
		t.Fatalf("本机应读到密钥原文：%v", localSec)
	}
	if localSec["hash"] != plainSecretHash {
		t.Fatalf("本机 hash 应为明文 SHA-256：got=%v want=%s", localSec["hash"], plainSecretHash)
	}

	// 2. 远程读 forwarding.secret：不回 content、不回 size、带 secret: true 与 exists: true，hash 不同于明文 SHA-256。
	var lanSec map[string]any
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &lanSec); err != nil {
		t.Fatal(err)
	}
	if lanSec["secret"] != true || lanSec["exists"] != true || lanSec["path"] != "forwarding.secret" {
		t.Fatalf("远程读 forwarding.secret 元数据不对：%v", lanSec)
	}
	if _, hasSize := lanSec["size"]; hasSize {
		t.Fatalf("远程读整份密钥不应返回 size：%v", lanSec)
	}
	if _, hasContent := lanSec["content"]; hasContent {
		t.Fatalf("远程读整份密钥不应返回 content：%v", lanSec)
	}
	lanSecHash, _ := lanSec["hash"].(string)
	if len(lanSecHash) != 64 || lanSecHash == plainSecretHash || lanSecHash == localSec["hash"] {
		t.Fatalf("远程密钥 hash 应为不同于明文 SHA-256 的 64 位带密钥哈希：remote=%q plain=%q", lanSecHash, plainSecretHash)
	}
	// 同一次进程内再次读保持一致；拿明文 SHA-256 当 base 保存应回 409，拿远程 hash 当 base 应成功。
	var lanSecAgain map[string]any
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"forwarding.secret"}`, &lanSecAgain); err != nil {
		t.Fatal(err)
	}
	if lanSecAgain["hash"] != lanSecHash {
		t.Fatalf("同一次运行内远程 hash 应稳定：%v vs %q", lanSecAgain["hash"], lanSecHash)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "forwarding.secret", "mode": "replace", "ack": true,
		"base": plainSecretHash, "content": "should-fail\n",
	})); err == nil || ops.CodeOf(err) != 409 {
		t.Fatalf("远程拿明文 SHA-256 当 base 应回 409：%v", err)
	}

	// 3. 远程读 velocity.toml（带行内密钥）：hash 也必须走带密钥哈希，不同于明文 SHA-256 和本机 hash；不标 secret。
	var localToml, lanToml map[string]any
	if err := do(t, reg, human, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &localToml); err != nil {
		t.Fatal(err)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &lanToml); err != nil {
		t.Fatal(err)
	}
	if localToml["hash"] != plainTomlHash {
		t.Fatalf("本机 velocity.toml hash 应为明文 SHA-256：%v vs %s", localToml["hash"], plainTomlHash)
	}
	lanTomlHash, _ := lanToml["hash"].(string)
	if len(lanTomlHash) != 64 || lanTomlHash == plainTomlHash || lanTomlHash == localToml["hash"] {
		t.Fatalf("远程 velocity.toml hash 应不同于明文 SHA-256：remote=%q plain=%q", lanTomlHash, plainTomlHash)
	}
	if _, hasSecret := lanToml["secret"]; hasSecret {
		t.Fatalf("velocity.toml 不是整份密钥，不应带 secret 标记：%v", lanToml)
	}
	// 提案 Pre 同样按 caller.Local 区分本机/远程指纹。
	op := reg.Op("instance.config.write")
	lp, err := op.Preview(ctx, human, ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit",
		"edits": []any{map[string]any{"find": "25577", "replace": "25580"}},
	}))
	if err != nil || lp.Pre["velocity.toml"] != plainTomlHash {
		t.Fatalf("本机提案 Pre 应为本机指纹：%v %+v", err, lp)
	}
	rp, err := op.Preview(ctx, lan, ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit",
		"edits": []any{map[string]any{"find": "25577", "replace": "25580"}},
	}))
	if err != nil || rp.Pre["velocity.toml"] != lanTomlHash {
		t.Fatalf("远程提案 Pre 应为远程带密钥指纹：%v %+v", err, rp)
	}

	// 4. 游戏服根目录里碰巧有 velocity.toml、又被硬链接到插件目录时：按文件身份认，不看核心（和这个 PR 之前一样），
	//    AI 照旧拦下，远程读到的密钥照旧遮住。按请求路径认主配置才只认代理端自己的核心（见上面白名单以外那几条）。
	paperDir := dirs["生存服"]
	if err := os.WriteFile(filepath.Join(paperDir, "velocity.toml"), []byte("bind = \"should-not-open\"\nforwarding-secret = \"paper-alias-secret\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paperAlias := filepath.Join(paperDir, "plugins", "Demo", "alias.toml")
	if err := os.MkdirAll(filepath.Dir(paperAlias), 0o755); err != nil {
		t.Fatal(err)
	}
	// 建不了硬链接时直接判失败（同 TestProxyHardlinkAliasIsTheRealFile），免得这一步没跑也显示通过
	if err := os.Link(filepath.Join(paperDir, "velocity.toml"), paperAlias); err != nil {
		t.Fatalf("建硬链接失败（请在允许建硬链接的环境运行），第 4 步没法跑：%v", err)
	}
	if _, err := reg.Do(ctx, bot, "instance.config.read", ops.Args(`{"inst":"生存服","path":"plugins/Demo/alias.toml"}`)); err == nil || !strings.Contains(err.Error(), "界面") {
		t.Fatalf("游戏服里指回根目录 velocity.toml 的硬链接，AI 应照旧拦下：%v", err)
	}
	var paperRead struct{ Content string }
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"生存服","path":"plugins/Demo/alias.toml"}`, &paperRead); err != nil {
		t.Fatal(err)
	}
	// 不只看密钥原文不在：普通的那一行还在，密钥那一行换成了 ***（不是读成空、也不是整份当密钥藏起来）
	if strings.Contains(paperRead.Content, "paper-alias-secret") || !strings.Contains(paperRead.Content, `bind = "should-not-open"`) ||
		!strings.Contains(paperRead.Content, `forwarding-secret = "***"`) {
		t.Fatalf("游戏服里指回根目录 velocity.toml 的硬链接，远程应读到普通配置、密钥那一行遮成 ***：%q", paperRead.Content)
	}
}

// 远程分页读带跨多行三引号 forwarding-secret 的主配置时，先对全文遮蔽再按行切片，
// 从密钥中间行开始分页读也不能漏出任何原文；且远程经 replace / edit 保存其他配置项后，
// 磁盘上必须完整保留跨行三引号密钥与闭合 """，改密钥行与未闭合三引号边界异常也安全可控。
func TestRemotePaginatedReadRedactsMultilineTripleQuotedSecret(t *testing.T) {
	reg, dirs := newProxyCatalog(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

	tomlPath := filepath.Join(dirs["大厅"], "velocity.toml")
	body := "bind = \"0.0.0.0:25577\"\n" +
		"forwarding-secret = \"\"\"\n" +
		"multiline-secret-alpha\n" +
		"multiline-secret-beta\n" +
		"\"\"\"\n" +
		"motd = \"大厅\"\n"
	if err := os.WriteFile(tomlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	// 逐页从第 1 行到第 6 行检查，每一页都不得出现跨行密钥的任何片段。
	for start := 1; start <= 6; start++ {
		var page struct {
			Content string `json:"content"`
			Hash    string `json:"hash"`
		}
		args := string(ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "velocity.toml", "start": start, "lines": 2,
		}))
		if err := do(t, reg, lan, "instance.config.read", args, &page); err != nil {
			t.Fatalf("start=%d 分页读失败：%v", start, err)
		}
		for _, leak := range []string{"multiline-secret-alpha", "multiline-secret-beta"} {
			if strings.Contains(page.Content, leak) {
				t.Fatalf("start=%d 远程分页读漏出了跨行三引号密钥 %s：%q", start, leak, page.Content)
			}
		}
		if start == 1 && !strings.Contains(page.Content, `forwarding-secret = "***"`) {
			t.Fatalf("第 1 页应把三引号密钥遮成 ***：%q", page.Content)
		}
		if page.Hash != configHash(body, true, false) {
			t.Fatalf("start=%d 的 hash 应按未遮蔽全文计算：got=%q want=%q", start, page.Hash, configHash(body, true, false))
		}
	}

	// 1. 远程 replace：读出遮蔽后的全文，仅改端口后整份写回，磁盘必须完整保留跨行三引号密钥与闭合 """。
	var fullRead struct {
		Content string `json:"content"`
		Hash    string `json:"hash"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &fullRead); err != nil {
		t.Fatal(err)
	}
	replacedContent := strings.Replace(fullRead.Content, "25577", "25580", 1)
	replaceArgs := ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace",
		"content": replacedContent, "base": fullRead.Hash,
	})
	op := reg.Op("instance.config.write")
	if plan, err := op.Preview(ctx, lan, replaceArgs); err != nil {
		t.Fatalf("远程 replace 预览失败：%v", err)
	} else if strings.Contains(plan.Diff, "multiline-secret-alpha") || strings.Contains(plan.Diff, "multiline-secret-beta") {
		t.Fatalf("远程 replace 预览 diff 漏出了跨行密钥：%q", plan.Diff)
	}
	res, err := reg.Do(ctx, lan, "instance.config.write", replaceArgs)
	if err != nil {
		t.Fatalf("远程 replace 保存失败：%v", err)
	}
	afterReplaceWant := strings.Replace(body, "25577", "25580", 1)
	got, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != afterReplaceWant {
		t.Fatalf("远程 replace 保存后跨行三引号密钥被截断或破坏：\n得：%q\n要：%q", string(got), afterReplaceWant)
	}
	m, _ := res.(map[string]any)
	hashAfterReplace, _ := m["hash"].(string)
	if hashAfterReplace != configHash(afterReplaceWant, true, false) {
		t.Fatalf("远程 replace 返回的 hash 应与落盘完整跨行内容一致：got=%q want=%q", hashAfterReplace, configHash(afterReplaceWant, true, false))
	}

	// 2. 远程 edit：改其他配置项（motd），预览不漏原文，落盘完整保留跨行三引号密钥与闭合 """；
	// 且拿跨行密钥原文做 find 试探报错与不存在的串一致。
	editArgs := ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit", "base": hashAfterReplace,
		"edits": []any{map[string]any{"find": `motd = "大厅"`, "replace": `motd = "新大厅"`}},
	})
	if plan, err := op.Preview(ctx, lan, editArgs); err != nil {
		t.Fatalf("远程 edit 预览失败：%v", err)
	} else if !strings.Contains(plan.Diff, "新大厅") || strings.Contains(plan.Diff, "multiline-secret-alpha") || strings.Contains(plan.Diff, "multiline-secret-beta") {
		t.Fatalf("远程 edit 预览不应带出跨行密钥：%q", plan.Diff)
	}
	res, err = reg.Do(ctx, lan, "instance.config.write", editArgs)
	if err != nil {
		t.Fatalf("远程 edit 保存失败：%v", err)
	}
	afterEditWant := strings.Replace(afterReplaceWant, `motd = "大厅"`, `motd = "新大厅"`, 1)
	if got, _ = os.ReadFile(tomlPath); string(got) != afterEditWant {
		t.Fatalf("远程 edit 保存后跨行三引号密钥被截断或破坏：\n得：%q\n要：%q", string(got), afterEditWant)
	}
	var probeErr string
	for _, find := range []string{"zzz", "multiline-secret-alpha", "multiline-secret-beta"} {
		_, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": "velocity.toml", "mode": "edit",
			"edits": []any{map[string]any{"find": find, "replace": "x"}},
		}))
		if err == nil || strings.Contains(err.Error(), "multiline-secret") {
			t.Fatalf("远程 edit 试探跨行密钥 find=%q 不应成功或泄漏：%v", find, err)
		}
		if probeErr == "" {
			probeErr = err.Error()
		} else if err.Error() != probeErr {
			t.Fatalf("跨行密钥试探报错应一致：%q vs %q", probeErr, err.Error())
		}
	}

	// 3. 远程 replace 多附带一条 *** 仍拒绝，文件不被改坏。
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace",
		"content": replacedContent + "forwarding-secret = \"***\"\n",
	})); err == nil || !strings.Contains(err.Error(), "不能原样写回") {
		t.Fatalf("跨行密钥外多写一条 *** 应拒绝：%v", err)
	}
	if got, _ = os.ReadFile(tomlPath); string(got) != afterEditWant {
		t.Fatalf("拒绝多余 *** 后文件不应变动：%q", string(got))
	}

	// 4. 远程用户真的修改该行（把 *** 换成新密钥）：通过 edit 替换后，旧跨行密钥与闭合 """ 不再残留在磁盘上。
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit",
		"edits": []any{map[string]any{
			"find":    `forwarding-secret = "***"`,
			"replace": `forwarding-secret = "rotated-secret"`,
		}},
	})); err != nil {
		t.Fatalf("远程 edit 显式更换跨行密钥失败：%v", err)
	}
	wantRotated := "bind = \"0.0.0.0:25580\"\nforwarding-secret = \"rotated-secret\"\nmotd = \"新大厅\"\n"
	if got, _ = os.ReadFile(tomlPath); string(got) != wantRotated {
		t.Fatalf("显式更换跨行密钥后内容不对：\n得：%q\n要：%q", string(got), wantRotated)
	}

	// 5. CRLF 文件含跨行三引号密钥：远程 replace 改端口后仍保持 \r\n 与完整跨行密钥。
	bodyCRLF := strings.ReplaceAll(body, "\n", "\r\n")
	if err := os.WriteFile(tomlPath, []byte(bodyCRLF), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &fullRead); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace",
		"content": strings.Replace(fullRead.Content, "25577", "25584", 1), "base": fullRead.Hash,
	})); err != nil {
		t.Fatalf("CRLF 跨行三引号密钥远程 replace 失败：%v", err)
	}
	wantCRLF := strings.Replace(bodyCRLF, "25577", "25584", 1)
	if got, _ = os.ReadFile(tomlPath); string(got) != wantCRLF {
		t.Fatalf("CRLF 跨行三引号密钥写回后应保持 \\r\\n 且不截断：\n得：%q\n要：%q", string(got), wantCRLF)
	}

	// 6. 跨行边界异常：磁盘上存在未闭合 """，远程读不漏原文；
	// 远程 edit / replace 改端口时保住未闭合段不写坏成 ***；用户显式改掉密钥行则可安全恢复为合法值。
	unclosed := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"\"\"\nunclosed-secret-line\nmotd = \"大厅\"\n"
	if err := os.WriteFile(tomlPath, []byte(unclosed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &fullRead); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fullRead.Content, "unclosed-secret-line") || strings.Contains(fullRead.Content, "大厅") {
		t.Fatalf("未闭合三引号远程读不应漏出后续原文：%q", fullRead.Content)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "edit", "base": fullRead.Hash,
		"edits": []any{map[string]any{"find": "25577", "replace": "25585"}},
	})); err != nil {
		t.Fatalf("未闭合三引号远程 edit 改其他行失败：%v", err)
	}
	wantUnclosedEdit := strings.Replace(unclosed, "25577", "25585", 1)
	if got, _ = os.ReadFile(tomlPath); string(got) != wantUnclosedEdit {
		t.Fatalf("未闭合三引号远程 edit 后应保住原尾部：\n得：%q\n要：%q", string(got), wantUnclosedEdit)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &fullRead); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "base": fullRead.Hash,
		"content": strings.Replace(fullRead.Content, "25585", "25586", 1),
	})); err != nil {
		t.Fatalf("未闭合三引号远程 replace 改其他行失败：%v", err)
	}
	wantUnclosedReplace := strings.Replace(unclosed, "25577", "25586", 1)
	if got, _ = os.ReadFile(tomlPath); string(got) != wantUnclosedReplace {
		t.Fatalf("未闭合三引号远程 replace 后应保住原尾部：\n得：%q\n要：%q", string(got), wantUnclosedReplace)
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"velocity.toml"}`, &fullRead); err != nil {
		t.Fatal(err)
	}
	recovered := strings.Replace(fullRead.Content, `"***"`, `"recovered-secret"`, 1) + "\nmotd = \"恢复大厅\"\n"
	if _, err := reg.Do(ctx, lan, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "velocity.toml", "mode": "replace", "base": fullRead.Hash,
		"content": recovered,
	})); err != nil {
		t.Fatalf("未闭合三引号远程 replace 显式改密钥失败：%v", err)
	}
	wantRecovered := "bind = \"0.0.0.0:25586\"\nforwarding-secret = \"recovered-secret\"\nmotd = \"恢复大厅\"\n"
	if got, _ = os.ReadFile(tomlPath); string(got) != wantRecovered {
		t.Fatalf("未闭合三引号显式修复后内容不对：\n得：%q\n要：%q", string(got), wantRecovered)
	}

	// 操作记录不得残留任何跨行密钥或替换后的新密钥原文。
	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"大厅","op":"instance.config.write","limit":20}`, &log); err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(log)
	for _, secret := range []string{"multiline-secret-alpha", "multiline-secret-beta", "rotated-secret", "unclosed-secret-line", "recovered-secret"} {
		if strings.Contains(string(blob), secret) {
			t.Errorf("操作记录不该残留密钥 %s：%s", secret, blob)
		}
	}
}
