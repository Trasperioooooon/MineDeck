package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// 键值对和字段名两条规则各管各的：{"key","value"} 的 value 按 key 判断，同一层别的字段照常按自己的名字判断。
// 以前一认出是键值对就不再看同层的字段名，{"key":"motd","value":"x","token":"…"} 里的 token 原样进了操作记录。
func TestRedactPairAndSiblingFields(t *testing.T) {
	in := `{
		"a":{"key":"motd","value":"hello","token":"tok-1"},
		"b":{"key":"rcon.password","value":"pw-2","credential":"cred-3","note":"留着"},
		"c":{"key":"server-name","value":{"apiKey":"k-4","port":25565}},
		"d":{"authorization":"Bearer auth-5","Authorization":"Bearer auth-6","headers":{"X-Authorization-Token":"auth-7"}},
		"e":{"key":"solo-key-8"},
		"f":[{"key":"motd","value":"x","password":"pw-9"}],
		"g":{"key":"motd","value":{"key":"rcon.password","value":"pw-10","token":"tok-11"}}
	}`
	var v any
	dec := json.NewDecoder(strings.NewReader(in))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	out := encode(Redact(v))
	for i, s := range []string{"tok-1", "pw-2", "cred-3", "k-4", "auth-5", "auth-6", "auth-7", "solo-key-8", "pw-9", "pw-10", "tok-11"} {
		if bytes.Contains(out, []byte(s)) {
			t.Errorf("第 %d 个密钥 %s 没遮住：%s", i+1, s, out)
		}
	}
	want := `{"a":{"key":"motd","token":"***","value":"hello"},` +
		`"b":{"credential":"***","key":"rcon.password","note":"留着","value":"***"},` +
		`"c":{"key":"server-name","value":{"apiKey":"***","port":25565}},` +
		`"d":{"Authorization":"***","authorization":"***","headers":{"X-Authorization-Token":"***"}},` +
		`"e":{"key":"***"},` +
		`"f":[{"key":"motd","password":"***","value":"x"}],` +
		`"g":{"key":"motd","value":{"key":"rcon.password","token":"***","value":"***"}}}`
	if string(out) != want {
		t.Errorf("脱敏结果：\n%s\n应为：\n%s", out, want)
	}
	if !SecretName("Authorization") || !SecretName("proxyAuthorization") {
		t.Error("Authorization 请求头应算密钥")
	}
}

// 代理端转发密钥不进操作记录：forwarding.secret 整份遮住；velocity.toml 只遮 forwarding-secret 那一项，监听地址还在。
func TestRedactProxyForwardingSecret(t *testing.T) {
	for _, path := range []string{
		"velocity.toml", "./velocity.toml", "forwarding.secret", "./forwarding.secret", "FORWARDING.SECRET",
		`plugins\..\forwarding.secret`, "forwarding.secret/", "plugins/../forwarding.secret", "config.yml",
		// 名字像整份密钥、不在根目录的：写不进去，但提案、写失败也会记一条，正文同样不留
		"plugins/Skins/forwarding.secret", "plugins/Skins/forwarding-secret", "config/FORWARDING_SECRET", "config/proxy.secret",
	} {
		got := redactArgs(map[string]any{
			"path": path, "mode": "replace", "lines": "+1 −1 行",
			"content": "bind = \"0.0.0.0:25580\"\nforwarding-secret = \"new-inline-secret\"\n",
			"edits":   []any{map[string]any{"find": "old-forwarding-secret", "replace": "brand-new-forwarding-secret"}},
		})
		raw, _ := json.Marshal(got)
		for _, secret := range []string{"new-inline-secret", "old-forwarding-secret", "brand-new-forwarding-secret", "25580", "content", "edits"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s 的记录不该留下 %s：%s", path, secret, raw)
			}
		}
		if !strings.Contains(string(raw), "行") {
			t.Errorf("%s 应留下行数变化：%s", path, raw)
		}
	}
	for _, ordinary := range []string{"config/motd.toml", "plugins/Skins/config.yml"} {
		plain := redactArgs(map[string]any{"path": ordinary, "content": "motd = hello"})
		raw, _ := json.Marshal(plain)
		if !strings.Contains(string(raw), "motd = hello") {
			t.Fatalf("普通配置 %s 的正文应留着：%s", ordinary, raw)
		}
	}
}

// 路径清不干净的（跳出上级、绝对路径、盘符），认不出是哪份文件，content、edits 一律不留。
// 走到 redactArgs 的不只有执行（PrepareLog 之后），还有提案、拒绝、作废和直接 Record，这里要自己兜住。
func TestRedactArgsUncleanPathDropsContent(t *testing.T) {
	for _, path := range []string{"../forwarding.secret", `C:\servers\forwarding.secret`, "/plugins/Demo/forwarding-secret", `..\config\proxy.secret`} {
		got := redactArgs(map[string]any{
			"path": path, "mode": "replace",
			"content": "unclean-path-secret",
			"edits":   []any{map[string]any{"find": "unclean-path-find", "replace": "unclean-path-replace"}},
		})
		raw, _ := json.Marshal(got)
		for _, s := range []string{"unclean-path-secret", "unclean-path-find", "unclean-path-replace"} {
			if strings.Contains(string(raw), s) {
				t.Errorf("%s 的记录不该留下 %s：%s", path, s, raw)
			}
		}
		if !strings.Contains(string(raw), `"mode":"replace"`) {
			t.Errorf("%s 的路径和模式应留着：%s", path, raw)
		}
	}
}

// 转义引号不能把密钥后半段留在遮罩外面。没改过的 "***" 行要换回磁盘上的原文，改过的值照提交的留。
func TestForwardingSecretEscapesAndRestore(t *testing.T) {
	cases := []struct{ in, want string }{
		{`forwarding-secret = "a\"b"`, `forwarding-secret = "***"`},
		{`forwarding-secret = "a\"b\"c"`, `forwarding-secret = "***"`},
		{`forwarding-secret = "a\"b" # 注释` + "\n" + `bind = "1"`, `forwarding-secret = "***" # 注释` + "\n" + `bind = "1"`},
		{`forwarding-secret = "simple"`, `forwarding-secret = "***"`},
		{`forwarding_secret: 'simple'`, `forwarding_secret: "***"`},
		{`forwarding-secret=bare-token`, `forwarding-secret="***"`},
		{`forwarding-secret = """a\"b"""`, `forwarding-secret = "***"`},
		{"motd = \"say \\\"hi\\\"\"\n", "motd = \"say \\\"hi\\\"\"\n"},
	}
	for _, c := range cases {
		got := RedactForwardingSecretText(c.in)
		if got != c.want {
			t.Errorf("遮罩\n入：%q\n得：%q\n要：%q", c.in, got, c.want)
		}
		if strings.Contains(c.in, `a\"b`) && (strings.Contains(got, `a\"`) || strings.Contains(got, `b"`)) {
			t.Errorf("转义引号后面的原文还在：%q", got)
		}
	}

	old := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"a\\\"b\"\nmotd = \"大厅\"\n"
	masked := RedactForwardingSecretText(old)
	if strings.Contains(masked, "a\\\"") || strings.Contains(masked, "b\"") {
		t.Fatalf("整份遮完还看得见密钥：%q", masked)
	}
	next := strings.Replace(masked, "25577", "25580", 1)
	got := RestoreUnchangedForwardingSecrets(old, next)
	want := "bind = \"0.0.0.0:25580\"\nforwarding-secret = \"a\\\"b\"\nmotd = \"大厅\"\n"
	if got != want {
		t.Fatalf("没改过的密钥行应留原文：\n%s", got)
	}
	changed := strings.Replace(masked, "\"***\"", "\"new-secret\"", 1)
	got = RestoreUnchangedForwardingSecrets(old, changed)
	if !strings.Contains(got, "new-secret") || strings.Contains(got, "a\\\"") {
		t.Fatalf("改过的密钥应按提交的值留：%q", got)
	}
	two := "forwarding-secret = \"one\"\nforwarding-secret = \"two\"\n"
	got = RestoreUnchangedForwardingSecrets(two, "forwarding-secret = \"NEW\"\nforwarding-secret = \"***\"\n")
	if got != "forwarding-secret = \"NEW\"\nforwarding-secret = \"two\"\n" {
		t.Fatalf("多行应按顺序对上：%q", got)
	}
	got = RestoreUnchangedForwardingSecrets("forwarding-secret = \"one\"\n", "forwarding-secret = \"***\"\nforwarding-secret = \"***\"\n")
	if got != "forwarding-secret = \"one\"\nforwarding-secret = \"***\"\n" {
		t.Fatalf("多出来的 *** 不应写成一份新密钥：%q", got)
	}
}

// 跨多行三引号 forwarding-secret = """\n...\n""" 遮蔽与写回还原：
// 没改过时须保留整段跨行密钥与闭合 """；真改了该行或跨行边界异常时也不能截断、串位或写入原文。
func TestForwardingSecretMultilineTripleQuotedRestore(t *testing.T) {
	// 1. 标准三引号跨行密钥：遮蔽不漏原文，改其他配置项写回时完整还原。
	old := "bind = \"0.0.0.0:25577\"\n" +
		"forwarding-secret = \"\"\"\n" +
		"multiline-secret-alpha\n" +
		"multiline-secret-beta\n" +
		"\"\"\"\n" +
		"motd = \"大厅\"\n"
	masked := RedactForwardingSecretText(old)
	if strings.Contains(masked, "multiline-secret-alpha") || strings.Contains(masked, "multiline-secret-beta") {
		t.Fatalf("跨行三引号密钥遮蔽后仍漏原文：%q", masked)
	}
	wantMasked := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"***\"\nmotd = \"大厅\"\n"
	if masked != wantMasked {
		t.Fatalf("跨行三引号密钥遮蔽结果不对：\n得：%q\n要：%q", masked, wantMasked)
	}
	nextPort := strings.Replace(masked, "25577", "25580", 1)
	got := RestoreUnchangedForwardingSecrets(old, nextPort)
	wantRestored := strings.Replace(old, "25577", "25580", 1)
	if got != wantRestored {
		t.Fatalf("没改过的跨行三引号密钥写回被破坏：\n得：%q\n要：%q", got, wantRestored)
	}

	// 2. CRLF + 内部转义三引号 + 内部伪造 forwarding-secret 行 + 闭合行行尾注释：还原时去掉 \r 且整段保留。
	oldCRLF := "bind = \"0.0.0.0:25577\"\r\n" +
		"forwarding-secret = \"\"\"\r\n" +
		"alpha\\\"\\\"\\\"mid\r\n" +
		"forwarding-secret = \"decoy\"\r\n" +
		"beta\r\n" +
		"\"\"\" # keep-comment\r\n" +
		"motd = \"大厅\"\r\n"
	maskedCRLF := RedactForwardingSecretText(oldCRLF)
	for _, leak := range []string{"alpha", "mid", "decoy", "beta"} {
		if strings.Contains(maskedCRLF, leak) {
			t.Fatalf("CRLF 跨行三引号密钥遮蔽后漏出 %s：%q", leak, maskedCRLF)
		}
	}
	if !strings.Contains(maskedCRLF, "# keep-comment") {
		t.Fatalf("闭合行尾注释应保留：%q", maskedCRLF)
	}
	nextLF := strings.ReplaceAll(strings.Replace(maskedCRLF, "25577", "25581", 1), "\r\n", "\n")
	got = RestoreUnchangedForwardingSecrets(oldCRLF, nextLF)
	wantLF := strings.ReplaceAll(strings.Replace(oldCRLF, "25577", "25581", 1), "\r\n", "\n")
	if got != wantLF || strings.Contains(got, "\r") {
		t.Fatalf("CRLF 跨行三引号密钥还原应规范为 \\n 且保留整段：\n得：%q\n要：%q", got, wantLF)
	}

	// 3. 用户真的改了该行：改为单行新值或新的跨行三引号值，都应按提交值保留，不留旧密钥碎片。
	changedSingle := strings.Replace(masked, `"***"`, `"brand-new-secret"`, 1)
	got = RestoreUnchangedForwardingSecrets(old, changedSingle)
	wantChangedSingle := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"brand-new-secret\"\nmotd = \"大厅\"\n"
	if got != wantChangedSingle {
		t.Fatalf("改掉密钥后应保留新值：\n得：%q\n要：%q", got, wantChangedSingle)
	}
	changedMulti := strings.Replace(masked, `"***"`, "\"\"\"\nnew-line-1\nnew-line-2\n\"\"\"", 1)
	got = RestoreUnchangedForwardingSecrets(old, changedMulti)
	if got != changedMulti || strings.Contains(got, "multiline-secret-alpha") {
		t.Fatalf("改为新的跨行三引号密钥应按提交值保留：%q", got)
	}

	// 4. 多处密钥：第一处改写成含 forwarding-secret = "***" 正文的跨行三引号新值，第二处保持 "***"；
	// 第一处内部正文不得顶替第二处，第二处仍须正确还原。
	twoOld := "forwarding-secret = \"\"\"\nfirst-a\nfirst-b\n\"\"\"\nforwarding-secret = \"second-real\"\n"
	twoNext := "forwarding-secret = \"\"\"\nforwarding-secret = \"***\"\n\"\"\"\nforwarding-secret = \"***\"\n"
	got = RestoreUnchangedForwardingSecrets(twoOld, twoNext)
	wantTwo := "forwarding-secret = \"\"\"\nforwarding-secret = \"***\"\n\"\"\"\nforwarding-secret = \"second-real\"\n"
	if got != wantTwo {
		t.Fatalf("用户新跨行密钥内部含占位符文本时不得错位还原：\n得：%q\n要：%q", got, wantTwo)
	}
	twoKeepFirst := "forwarding-secret = \"***\"\nforwarding-secret = \"second-new\"\n"
	got = RestoreUnchangedForwardingSecrets(twoOld, twoKeepFirst)
	wantKeepFirst := "forwarding-secret = \"\"\"\nfirst-a\nfirst-b\n\"\"\"\nforwarding-secret = \"second-new\"\n"
	if got != wantKeepFirst {
		t.Fatalf("仅改第二处时第一处跨行三引号密钥应完整保留：\n得：%q\n要：%q", got, wantKeepFirst)
	}

	// 5. 跨行边界异常（一）：磁盘上三引号未闭合，遮蔽不漏原文；改其他行时原样保尾，改密钥行时干净替换。
	unclosedOld := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"\"\"\nunclosed-alpha\nmotd = \"大厅\"\n"
	unclosedMasked := RedactForwardingSecretText(unclosedOld)
	if strings.Contains(unclosedMasked, "unclosed-alpha") || strings.Contains(unclosedMasked, "大厅") {
		t.Fatalf("未闭合三引号遮蔽不应漏出后续内容：%q", unclosedMasked)
	}
	if unclosedMasked != "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"***\"" {
		t.Fatalf("未闭合三引号遮蔽结果不对：%q", unclosedMasked)
	}
	got = RestoreUnchangedForwardingSecrets(unclosedOld, strings.Replace(unclosedMasked, "25577", "25582", 1))
	wantUnclosed := strings.Replace(unclosedOld, "25577", "25582", 1)
	if got != wantUnclosed {
		t.Fatalf("未闭合三引号改其他行时应保住原文：\n得：%q\n要：%q", got, wantUnclosed)
	}
	got = RestoreUnchangedForwardingSecrets(unclosedOld, strings.Replace(unclosedMasked, `"***"`, `"fixed-secret"`, 1))
	wantFixed := "bind = \"0.0.0.0:25577\"\nforwarding-secret = \"fixed-secret\""
	if got != wantFixed {
		t.Fatalf("未闭合三引号显式替换密钥后应干净写入新值：\n得：%q\n要：%q", got, wantFixed)
	}

	// 6. 跨行边界异常（二）：提交多出一条 *** 或提交未闭合三引号后又跟一条 ***，多余的 *** 必须留在结果里交由占位符检查拦截。
	got = RestoreUnchangedForwardingSecrets(old, masked+"forwarding-secret = \"***\"\n")
	if got != old+"forwarding-secret = \"***\"\n" {
		t.Fatalf("跨行密钥后多出来的 *** 应留在结果里待拦截：%q", got)
	}
	nextUnclosedWithTrailing := "forwarding-secret = \"\"\"\nunclosed-user-val\nforwarding-secret = \"***\"\n"
	got = RestoreUnchangedForwardingSecrets(twoOld, nextUnclosedWithTrailing)
	if got != nextUnclosedWithTrailing || strings.Contains(got, "second-real") {
		t.Fatalf("用户提交未闭合三引号时不得把旧密钥塞进去：%q", got)
	}
}

// 操作参数最外层的 key 是 AI 设置的 API Key 这类真密钥：多传一个 value，也不能被当成键值对的键名原样记下
// （Codex 复审 8de04b2 时指出，main 原有）。清除用的空串照旧留着；pairs 里的键名照旧留着。
func TestOpLogTopLevelKeyAlwaysMasked(t *testing.T) {
	f := newFixture(t)
	for _, args := range []string{
		`{"preset":"deepseek","key":"sk-real-12","value":null}`,
		`{"key":"sk-real-13","value":"x"}`,
		`{"key":"","value":"x","pairs":[{"key":"max-players","value":"10"},{"key":"rcon.password","value":"pw-14"}]}`,
	} {
		if _, err := f.reg.Do(context.Background(), ui, "t.cfg", Args(args)); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, r := range f.records(t) {
		got = append(got, string(r.Args))
	}
	all := strings.Join(got, "\n")
	for _, s := range []string{"sk-real-12", "sk-real-13", "pw-14"} {
		if strings.Contains(all, s) {
			t.Errorf("操作记录里有 %s：\n%s", s, all)
		}
	}
	want := []string{ // 新的在前
		`{"key":"","pairs":[{"key":"max-players","value":"10"},{"key":"rcon.password","value":"***"}],"value":"x"}`,
		`{"key":"***","value":"x"}`,
		`{"key":"***","preset":"deepseek","value":null}`,
	}
	if strings.Join(want, "\n") != all {
		t.Errorf("脱敏结果：\n%s\n应为：\n%s", all, strings.Join(want, "\n"))
	}
}

// 键名带引号的写法（TOML 的 "forwarding-secret" = …、YAML 的 'forwarding-secret': …）也遮，没改的那一行保存时照原文写回。
func TestRedactQuotedForwardingSecretKey(t *testing.T) {
	for _, in := range []string{
		"\"forwarding-secret\" = \"abc123\"\nbind = \"0.0.0.0:25577\"\n",
		"'forwarding-secret': abc123\nbind: x\n",
	} {
		out := RedactForwardingSecretText(in)
		if strings.Contains(out, "abc123") {
			t.Errorf("带引号的键没有遮：%q", out)
		}
		if back := RestoreUnchangedForwardingSecrets(in, out); back != in {
			t.Errorf("没改的那一行应照原文写回：%q", back)
		}
	}
}

// 单引号的几种写法：TOML 的 '''…'''、YAML 里两个单引号转义、空串。正文都要遮住，没改那一行保存时照原文写回。
func TestRedactSingleQuotedForwardingSecretForms(t *testing.T) {
	for _, in := range []string{
		"forwarding-secret = '''abc123'''\nbind = \"0.0.0.0:25577\"\n",
		"forwarding-secret = '''abc\n123'''\nbind = 1\n",
		"forwarding-secret: 'abc''123'\nbind: x\n",
		"'forwarding-secret': 'abc123'\nbind: x\n",
	} {
		out := RedactForwardingSecretText(in)
		if strings.Contains(out, "abc") || strings.Contains(out, "123") {
			t.Errorf("没遮完：%q → %q", in, out)
		}
		if !strings.Contains(out, "bind") {
			t.Errorf("后面的行不该被吃掉：%q", out)
		}
		if back := RestoreUnchangedForwardingSecrets(in, out); back != in {
			t.Errorf("没改的那一行应照原文写回：%q → %q", in, back)
		}
	}
	if out := RedactForwardingSecretText("forwarding-secret = ''\nbind = 1\n"); !strings.Contains(out, "bind = 1") {
		t.Errorf("空串不该吃掉后面的行：%q", out)
	}
}
