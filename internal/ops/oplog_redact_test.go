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
		"velocity.toml", "./velocity.toml", "forwarding.secret", "./forwarding.secret",
		`plugins\..\forwarding.secret`, "forwarding.secret/", "plugins/../forwarding.secret", "config.yml",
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
	plain := redactArgs(map[string]any{"path": "config/motd.toml", "content": "motd = hello"})
	raw, _ := json.Marshal(plain)
	if !strings.Contains(string(raw), "motd = hello") {
		t.Fatalf("普通配置的正文应留着：%s", raw)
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
