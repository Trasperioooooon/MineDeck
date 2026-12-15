package catalog

import (
	"context"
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
	if m, _ := res.(map[string]any); m["stripLog"] != nil {
		t.Fatalf("结果里不该带内部标记：%v", m)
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

	var sec struct {
		Content string `json:"content"`
		Secret  bool   `json:"secret"`
	}
	if err := do(t, reg, lan, "instance.config.read", `{"inst":"大厅","path":"plugins/Skins/notes.txt"}`, &sec); err != nil || sec.Content != "" || !sec.Secret {
		t.Fatalf("远程不该从硬链接读到密钥：%v %+v", err, sec)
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
}
