package serverprops

import (
	"os"
	"path/filepath"
	"testing"
)

// TestJavaProps 照 java.util.Properties.load 的规矩读。
func TestJavaProps(t *testing.T) {
	for _, c := range []struct {
		name, text, key, want string
	}{
		{"普通的一行", "level-name=world\n", "level-name", "world"},
		{"同一个键写两行：后面的盖掉前面的", "level-name=world\nlevel-name=../other\n", "level-name", "../other"},
		{"冒号当分隔", "level-name:../x\n", "level-name", "../x"},
		{"空白当分隔", "level-name ../x\n", "level-name", "../x"},
		{"空白后面再跟等号", "level-name = ../x\n", "level-name", "../x"},
		{"值前面的空白不算，后面的算", "level-name=   w  \n", "level-name", "w  "},
		{"键里的转义", "level\\-name=../x\n", "level-name", "../x"},
		{"值里的转义", "level-name=.\\.\\/x\n", "level-name", "../x"},
		{"Unicode 转义", "level-name=\\u002e\\u002e/x\n", "level-name", "../x"},
		{"行尾反斜杠接下一行，下一行开头的空白不算", "level-name=w\\\n   /../../x\n", "level-name", "w/../../x"},
		{"两个反斜杠是一个真的反斜杠，不续行", "level-name=w\\\\\nother=1\n", "level-name", "w\\"},
		{"注释和空行跳过", "# level-name=../x\n! level-name=../y\n\nlevel-name=ok\n", "level-name", "ok"},
		{"行首的空白不算", "   \tlevel-name=ok\n", "level-name", "ok"},
		{"CRLF 和单独的 CR 都算换行", "a=1\r\nlevel-name=one\rlevel-name=two\r\n", "level-name", "two"},
		{"转义的等号属于键", "a\\=b=c\n", "a=b", "c"},
		{"\\t \\n 这些是控制字符", "k=a\\tb\\nc\n", "k", "a\tb\nc"},
		{"文件开头的 BOM 会粘在第一个键上（服务端也读不到这一项）", string(rune(0xFEFF)) + "level-name=x\nserver-port=1\n", "level-name", ""},
		{"服务端存盘时给感叹号加的反斜杠", "level-name=world\\!\n", "level-name", "world!"},
		{"超出 BMP 的字存成两个 \\u（代理对），读出来是一个字", "level-name=\\ud83c\\udf0d\\u4e16\n", "level-name", "🌍世"},
		{"代理对的十六进制大写也认", "k=\\uD83C\\uDF0D\n", "k", "🌍"},
		{"落单的代理照旧是替换字符", "k=\\ud83dx\\ude00\n", "k", "�x�"},
		{"\\v、不换行空格不是空白，是键里的字", "\vlevel-name=a\n level-name=b\nlevel-name　=c\n", "level-name", ""},
		{"没写", "server-port=25565\n", "level-name", ""},
	} {
		if got := JavaProps([]byte(c.text))[c.key]; got != c.want {
			t.Errorf("%s：%q 读成了 %q，应为 %q", c.name, c.key, got, c.want)
		}
	}
}

// TestForceProp 改完以后服务端读到的必须是新值：同一项有好几行、用了别的写法时，只改第一行等于没改。
func TestForceProp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.properties")
	for name, text := range map[string]string{
		"普通":         "enable-rcon=true\nserver-port=1\n",
		"同一项两行":      "enable-rcon=false\nserver-port=1\nenable-rcon=true\n",
		"冒号写法":       "enable-rcon:true\n",
		"末尾没有换行":     "a=1\nenable-rcon=true",
		"最后一行以反斜杠结尾": "enable-rcon=true\nmotd=hi\\\n",
		"原来没有这一项":    "server-port=1\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := ForceProp(path, "enable-rcon", "false"); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if got := JavaPropsOf(path)["enable-rcon"]; got != "false" {
			b, _ := os.ReadFile(path)
			t.Errorf("%s：服务端读到的还是 %q\n%s", name, got, b)
		}
	}
	// 文件不存在时新建
	fresh := filepath.Join(t.TempDir(), "server.properties")
	if err := ForceProp(fresh, "server-port", "25570"); err != nil {
		t.Fatal(err)
	}
	if got := JavaPropsOf(fresh)["server-port"]; got != "25570" {
		t.Errorf("新建的文件里应有这一项：%q", got)
	}
}

// ForceProps：几项一起改，行尾反斜杠把下一行接成续行的，改掉那一行以后被接走的那行不能露出来。
// 这个样本原来一项一项改一遍以后，服务端读到的 server-ip 是露出来的那行 0.0.0.0；现在 ForceProp 按服务端的读法
// 把续行整条换掉，一项一项改也对（2026-12-06 Carbon 复核 R4-1）。
func TestForceProps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.properties")
	text := "server-ip=1.2.3.4\nenable-query=x\\\nserver-ip:0.0.0.0\n"
	kvs := [][2]string{{"server-ip", "127.0.0.1"}, {"enable-query", "false"}}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, kv := range kvs {
		if err := ForceProp(path, kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	if got := JavaPropsOf(path)["server-ip"]; got != "127.0.0.1" {
		b, _ := os.ReadFile(path)
		t.Fatalf("一项一项改完，被接走的 server-ip:0.0.0.0 露出来了：%q\n%s", got, b)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ForceProps(path, kvs); err != nil {
		t.Fatal(err)
	}
	got := JavaPropsOf(path)
	if got["server-ip"] != "127.0.0.1" || got["enable-query"] != "false" {
		b, _ := os.ReadFile(path)
		t.Errorf("一起改：%v\n%s", got, b)
	}
}

// 键里转义的空白（反斜杠加空格）是键的一部分，写回时不能去掉：去掉以后反斜杠转义的就成了后面的等号。
func TestPropsKeepsEscapedKeySpace(t *testing.T) {
	for _, text := range []string{"my\\ key\\ =hello\n", "a\\\t=1\n", "b\\\\ =2\n"} {
		want := JavaProps([]byte(text))
		if got := JavaProps(ParseProps([]byte(text)).bytes()); len(got) != len(want) {
			t.Errorf("%q：写回以后服务端读到 %q，原来是 %q", text, got, want)
		} else {
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%q：写回以后 %q 读成 %q，原来是 %q", text, k, got[k], v)
				}
			}
		}
	}
	if v, ok := ParseProps([]byte("level-name =world\n")).Get("level-name"); !ok || v != "world" {
		t.Errorf("等号前面没转义的空格不算键里的字：%q %v", v, ok)
	}
}

// Props 按服务端的读法把续行并成一条：读到的值和服务端一样，改这一项时被接上来的行一起换掉。
func TestPropsFoldsContinuation(t *testing.T) {
	p := ParseProps([]byte("motd=a\\\n   b\nlevel-name=w\n"))
	if v, _ := p.Get("motd"); v != "ab" {
		t.Errorf("motd 应读成 %q：%q", "ab", v)
	}
	p.Set("motd", "x")
	if got := string(p.bytes()); got != "motd=x\nlevel-name=w\n" {
		t.Errorf("改 motd 时接上来的那行应一起换掉：%q", got)
	}
	// 写的值以反斜杠结尾时不能把下一行接上
	p.Set("motd", `C:\`)
	if got := JavaProps(p.bytes())["level-name"]; got != "w" {
		t.Errorf("值以反斜杠结尾，下一行被接走了：%q", p.bytes())
	}
}

// Delete 撤销一次 Set：原来没有的项，Set 添的那一行去掉以后文件和原来一样；有重复键时和 Get、Set 一样只动第一项。
func TestPropsDelete(t *testing.T) {
	const text = "# 注释\nmotd=hello\nmax-players=10\n"
	p := ParseProps([]byte(text))
	p.Set("white-list", "true")
	if !p.Delete("white-list") {
		t.Fatal("刚添的一项应去得掉")
	}
	if got := string(p.bytes()); got != text {
		t.Errorf("去掉以后应和原来一样：%q", got)
	}
	if p.Delete("white-list") {
		t.Error("没有这一项时应返回 false")
	}
	p = ParseProps([]byte("white-list=true\nmotd=hello\nwhite-list=false\n"))
	if !p.Delete("white-list") {
		t.Fatal("有这一项时应去得掉")
	}
	if got := string(p.bytes()); got != "motd=hello\nwhite-list=false\n" {
		t.Errorf("重复键只去第一项：%q", got)
	}
}
