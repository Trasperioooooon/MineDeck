package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 2026-11-10 最后一轮复审查出来的：MineDeck 读 server.properties 的办法和 Minecraft 服务端（java.util.Properties）
// 不一样，拿 MineDeck 读到的值做「世界目录不能指到外面」的检查，换个写法就骗过去了。
// 这里的用例守的是：安全判断用的是服务端实际会读到的值。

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

// TestCheckLevelNameJavaView 这些写法 MineDeck 自己读出来都是「没问题」（world、或者没写），
// 服务端读到的却是指到外面的路径：都要拦下来。
func TestCheckLevelNameJavaView(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{
		"同一项写两行":       "level-name=world\nlevel-name=../other-server/world\n",
		"先越界后正常也有歧义":   "level-name=../other-server\nlevel-name=world\n",
		"冒号分隔":         "level-name:../x\n",
		"空白分隔":         "level-name ../x\n",
		"键里带转义":        "level\\-name=../x\n",
		"值里带转义":        "level-name=.\\.\\/x\n",
		"续行":           "level-name=w\\\n/../../x\n",
		"CR 换行藏着第二行":   "level-name=world\rlevel-name=../x\n",
		"全是点的名字":       "level-name=...\n",
		"点和空格":         "level-name=. .\n",
		"直接写越界的（原来就拦）": "level-name=../other-server\n",
	} {
		write(text)
		if got, ok := CheckLevelName(dir); ok {
			t.Errorf("%s：应该拦下来，却当成没问题（读到 %q）", name, got)
		}
		if got := LevelName(dir); got != "world" && !SafeLevelName(got) {
			t.Errorf("%s：备份和还原用的世界目录名不该是 %q", name, got)
		}
	}
	// 正常的写法照常：普通名字、带子目录、中文（转义写法和直接写）、带感叹号（服务端存盘时会加反斜杠）、没写
	for name, c := range map[string][2]string{
		"普通":      {"server-port=25565\nlevel-name=world\n", "world"},
		"子目录":     {"level-name=worlds/main\n", "worlds/main"},
		"中文直接写":   {"level-name=我的世界\n", "我的世界"},
		"中文转义":    {"level-name=\\u6211\\u7684\\u4e16\\u754c\n", "我的世界"},
		"带感叹号":    {"level-name=world\\!\n", "world!"},
		"同一项两行相同": {"level-name=world\nlevel-name=world\n", "world"},
		// MineDeck 和老版本服务端存盘时，超出 BMP 的字写成代理对；MineDeck 改写以后备份、换地图按世界名找文件夹也得找对
		"Emoji 转义":  {"level-name=\\ud83c\\udf0d\\u4e16\\u754c\n", "🌍世界"},
		"Emoji 直接写": {"level-name=🌍世界\n", "🌍世界"},
	} {
		write(c[0])
		if got, ok := CheckLevelName(dir); !ok || got != c[1] {
			t.Errorf("%s：正常的写法不该被拦（%q %v）", name, got, ok)
		}
		if got := LevelName(dir); got != c[1] {
			t.Errorf("%s：世界目录名应是 %q，实际 %q", name, c[1], got)
		}
	}
	write("server-port=25565\n")
	if _, ok := CheckLevelName(dir); !ok || LevelName(dir) != "world" {
		t.Error("没写 level-name 不算问题，世界目录是 world")
	}
}

// TestSafeLevelNameDots 全是点和空格的名字，Windows 会解成所在的目录。
func TestSafeLevelNameDots(t *testing.T) {
	for _, bad := range []string{"...", "....", ". .", "... ", "..  .", "world/...", ".../world"} {
		if SafeLevelName(bad) {
			t.Errorf("%q 不该被当成世界目录的名字", bad)
		}
	}
	for _, ok := range []string{"world.", "world.backup", ".hidden", "a.b/c.d"} {
		if !SafeLevelName(ok) {
			t.Errorf("%q 是正常的名字", ok)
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
		if got := javaPropsOf(path)["enable-rcon"]; got != "false" {
			b, _ := os.ReadFile(path)
			t.Errorf("%s：服务端读到的还是 %q\n%s", name, got, b)
		}
	}
	// 文件不存在时新建
	fresh := filepath.Join(t.TempDir(), "server.properties")
	if err := ForceProp(fresh, "server-port", "25570"); err != nil {
		t.Fatal(err)
	}
	if got := javaPropsOf(fresh)["server-port"]; got != "25570" {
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
	if got := javaPropsOf(path)["server-ip"]; got != "127.0.0.1" {
		b, _ := os.ReadFile(path)
		t.Fatalf("一项一项改完，被接走的 server-ip:0.0.0.0 露出来了：%q\n%s", got, b)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ForceProps(path, kvs); err != nil {
		t.Fatal(err)
	}
	got := javaPropsOf(path)
	if got["server-ip"] != "127.0.0.1" || got["enable-query"] != "false" {
		b, _ := os.ReadFile(path)
		t.Errorf("一起改：%v\n%s", got, b)
	}
}

// 2026-12-06 Carbon 复核 R4-1：两边都读不到的一行，MineDeck 改写文件以后露了出来。行尾的反斜杠把下一行接成续行，
// 服务端读成上一项的值、MineDeck 读成一行没有等号的字，检查放过；改写时被改的那一行行尾的反斜杠没了，下一行就成了
// 生效的 level-name。反过来也一样：值以「反斜杠加空白」结尾、或者以 \u005c 结尾，原来不续行，MineDeck 去掉空白、
// 解开转义再写回去，行尾多出一个反斜杠，把下一行吞了。
var hiddenLevelSamples = map[string]string{
	"续行藏了一行":              "server-port=25565\\\nlevel-name:../../evil\n",
	"写了世界名、续行又藏了一行":       "level-name=foo\nserver-port=25565\\\nlevel-name:../../evil\n",
	"值以反斜杠加空格结尾":          "level-name=w\\ \n/../../evil\n",
	"值以反斜杠加制表符结尾":         "level-name=w\\\t\n/../../evil\n",
	"值以反斜杠加换页符结尾":         "level-name=w\\\f\n/../../evil\n",
	"值以 \\u005c 结尾":       "level-name:../../evil\nmotd=hi\\u005c\nlevel-name=world\n",
	"单独的 CR 后面是以反斜杠结尾的注释": "level-name:../../evil\na=1\r# c\\\nlevel-name=world\n",
	// N4-1：键两头 Java 不认的空白（\v、不换行空格、全角空格、U+0085）。服务端读成另一个键，MineDeck 原来去掉它们读成
	// 第二个 level-name；检查只看第一个，写回时去掉了，服务端认最后一行
	"键前面是 \\v":    "level-name=world\n\vlevel-name=../../evil\n",
	"键前面是不换行空格":   "level-name=world\n level-name=../../evil\n",
	"键前面是全角空格":    "level-name=world\n　level-name=../../evil\n",
	"键前面是 U+0085": "level-name=world\n\u0085level-name=../../evil\n",
	"键后面是 \\v":    "level-name=world\nlevel-name\v=../../evil\n",
	"只有一行，键里还带转义": "\vlevel\\-name=../../evil\n",
}

// levelRewrites MineDeck 改写 server.properties 的几种办法：原样写回、改不相干的项、改每一项、ForcePropData。
var levelRewrites = map[string]func([]byte) []byte{
	"原样读进来再写回": func(b []byte) []byte { return ParseProps(b).bytes() },
	"改一项不相干的": func(b []byte) []byte {
		p := ParseProps(b)
		p.Set("server-port", "25570")
		return p.bytes()
	},
	"level-name 以外的每一项都改一遍": func(b []byte) []byte {
		p := ParseProps(b)
		for _, kv := range p.Pairs() {
			if kv.Key != "level-name" {
				p.Set(kv.Key, "1")
			}
		}
		return p.bytes()
	},
	"ForcePropData 改端口":    func(b []byte) []byte { return ForcePropData(b, "server-port", "25570") },
	"ForcePropData 加一项没有的": func(b []byte) []byte { return ForcePropData(b, "white-list", "false") },
}

// TestPropsRewriteKeepsLevelName MineDeck 怎么改写 server.properties，服务端读到的 level-name 都不变；
// 改写前能通过导入检查的，改写后照样通过。ForcePropData 改 level-name 的，服务端读到的就是新值。
func TestPropsRewriteKeepsLevelName(t *testing.T) {
	for name, text := range hiddenLevelSamples {
		before := strings.TrimSpace(JavaProps([]byte(text))["level-name"])
		_, okBefore := CheckLevelNameData([]byte(text))
		for how, rw := range levelRewrites {
			out := rw([]byte(text))
			if after := strings.TrimSpace(JavaProps(out)["level-name"]); after != before {
				t.Errorf("%s / %s：服务端读到的 level-name 从 %q 变成了 %q\n%q", name, how, before, after, out)
			}
			if got, ok := CheckLevelNameData(out); okBefore && !ok {
				t.Errorf("%s / %s：改写前通过检查，改写后不通过（%s）：%q", name, how, got, out)
			}
		}
		out := ForcePropData([]byte(text), "level-name", "world")
		if got, ok := CheckLevelNameData(out); JavaProps(out)["level-name"] != "world" || !ok {
			t.Errorf("%s：ForcePropData 改成 world 以后服务端读到 %q，检查 %q %v：%q", name, JavaProps(out)["level-name"], got, ok, out)
		}
	}
}

// TestCheckedLevelNameSurvivesRewrite 导入那道关本身守的规矩：检查放过的，MineDeck 怎么改写以后服务端读到的都还是检查过的那个。
// 上面那条守的是读法（改写不改 level-name），这条守的是关：读法哪天又和服务端对不上，CheckLevelNameData 里按服务端的读法
// 读改写结果的那一步也要拦住（2026-12-06 主会话把 trimJavaKey 换回 strings.TrimSpace 核过：上面那条挂、这条照样过）。
func TestCheckedLevelNameSurvivesRewrite(t *testing.T) {
	samples := map[string]string{
		"普通":    "server-port=25565\nlevel-name=world\n",
		"没写":    "server-port=25565\n",
		"Emoji": "level-name=\\ud83c\\udf0d\n",
	}
	for name, text := range hiddenLevelSamples {
		samples[name] = text
	}
	for name, text := range samples {
		checked, ok := CheckLevelNameData([]byte(text))
		if !ok {
			continue
		}
		for how, rw := range levelRewrites {
			out := rw([]byte(text))
			if after := strings.TrimSpace(JavaProps(out)["level-name"]); after != checked {
				t.Errorf("%s / %s：检查放过的是 %q，改写以后服务端读到 %q\n%q", name, how, checked, after, out)
			}
		}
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

// TestCheckLevelNameContinuation 有一行以没成对的反斜杠结尾（续行）就算写法有歧义：正常的文件不会这样写
// （服务端存盘时值里的反斜杠是成对的），而这正是藏行的办法。注释行结尾的反斜杠不续行，不算。
func TestCheckLevelNameContinuation(t *testing.T) {
	for _, text := range []string{
		hiddenLevelSamples["续行藏了一行"],
		hiddenLevelSamples["写了世界名、续行又藏了一行"],
		"level-name=world\nmotd=hi\\\n",         // 最后一行续到文件末尾的空行
		"level-name=world\n  \\\nmotd=x\n",      // 只有一个反斜杠的行
		"level-name=world\nmotd=a\\\\\\\nb=c\n", // 三个反斜杠：两个成对，剩一个续行
	} {
		if name, ok := CheckLevelNameData([]byte(text)); ok {
			t.Errorf("%q：有续行，应算写法有歧义（%q）", text, name)
		}
	}
	for text, want := range map[string]string{
		"# 说明\\\nlevel-name=world\n":     "world",
		"level-name=world\nmotd=a\\\\\n": "world",
		"level-name=w\\!\n":              "w!",
	} {
		if name, ok := CheckLevelNameData([]byte(text)); !ok || name != want {
			t.Errorf("%q：不该算有歧义（%q %v）", text, name, ok)
		}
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

// ForcePropData 和 ForceProp 改出来的一样，只是不落盘；CheckLevelNameData 和 CheckLevelName 的结论一样。
func TestForcePropDataAndCheckLevelNameData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	for _, text := range []string{"level-name=../x\n", "level-name=a\nlevel\\-name=../evil\n", "level-\\\nname=../evil\n", "motd=hi\\\n", ""} {
		os.WriteFile(path, []byte(text), 0o644)
		wantName, wantOK := CheckLevelName(dir)
		if name, ok := CheckLevelNameData([]byte(text)); name != wantName || ok != wantOK {
			t.Errorf("%q：CheckLevelNameData %q %v，CheckLevelName %q %v", text, name, ok, wantName, wantOK)
		}
		if err := ForceProp(path, "level-name", "world"); err != nil {
			t.Fatal(err)
		}
		onDisk, _ := os.ReadFile(path)
		data := ForcePropData([]byte(text), "level-name", "world")
		if string(data) != string(onDisk) || JavaProps(data)["level-name"] != "world" {
			t.Errorf("%q：ForcePropData %q，ForceProp 落盘 %q", text, data, onDisk)
		}
		if _, ok := CheckLevelNameData(data); !ok {
			t.Errorf("%q：改完应能通过导入的检查：%q", text, data)
		}
	}
}
