package instfiles

import (
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// 路径关的第一步：请求里的路径只认斜杠分隔的相对路径，每一段都要干净（方案第四节第 1 步）。
// 不化简、不替调用方猜：带 . 和 .. 的、带反斜杠和冒号的、结尾是点或空格的、有控制字符的一律 400。
func TestFileMgrCleanRelRejectsBadPaths(t *testing.T) {
	good := []string{"", "server.properties", "config/a.toml", "plugins/Cfg/中文 配置.yml", "a..b/c", ".hidden/x", "a b/c d"}
	for _, p := range good {
		got, err := CleanRel(p)
		if err != nil || got != p {
			t.Errorf("%q 应当原样通过：%q %v", p, got, err)
		}
	}
	bad := map[string]string{
		"../x":                            "往上走",
		"a/../b":                          "中间往上走",
		"..":                              "只有 ..",
		"./a":                             "当前目录",
		"a/./b":                           "中间的 .",
		"a//b":                            "空段",
		"a/":                              "结尾的空段",
		"/abs":                            "斜杠开头的绝对路径",
		"C:/Windows":                      "盘符",
		"C:":                              "只有盘符",
		"c:x":                             "盘符相对路径",
		`a\b`:                             "反斜杠",
		`\\server\share`:                  "UNC 路径",
		"a:stream":                        "备用数据流",
		"a.":                              "结尾的点",
		"a ":                              "结尾的空格",
		"dir./x":                          "中间段结尾的点",
		"dir /x":                          "中间段结尾的空格",
		"a\x01b":                          "控制字符",
		"a\nb":                            "换行",
		"a\x7f":                           "DEL",
		"\xff\xfe":                        "不是 UTF-8",
		strings.Repeat("a", 256):          "一段超过 255 字节",
		strings.Repeat("a/", 2048) + "aa": "整条超过 4096 字节",
	}
	for p, why := range bad {
		if got, err := CleanRel(p); err == nil || ops.CodeOf(err) != 400 {
			t.Errorf("%s（%q）应当 400，实际 %q %v", why, p, got, err)
		}
	}
}

// Resolve 先过 CleanRel：坏路径一样拒，不存在的路径照常解析（新建要用），空串是服务器文件夹本身。
func TestFileMgrResolveBasics(t *testing.T) {
	dir := newServerDir(t, map[string]string{"config/a.toml": "a = 1\n"})
	s := openSpace(t, dir, false, false)
	root := resolve(t, s, "")
	if root.Rel != "" || root.RealRel != "" || !root.IsDir() {
		t.Fatalf("空串应当是服务器文件夹本身：%+v", root)
	}
	f := resolve(t, s, "config/a.toml")
	if !f.Exists() || f.IsDir() || f.RealRel != "config/a.toml" || f.Link != "" {
		t.Fatalf("已有的文件解析不对：%+v", f)
	}
	n := resolve(t, s, "config/new/deeper.toml")
	if n.Exists() || n.RealRel != "config/new/deeper.toml" {
		t.Fatalf("不存在的路径应当按上层解析、原样接上：%+v", n)
	}
	for _, p := range []string{"../srv/config/a.toml", "config/../config/a.toml", `config\a.toml`, "config/a.toml:x"} {
		if _, err := s.Resolve(p); err == nil || ops.CodeOf(err) != 400 {
			t.Errorf("%q 应当 400：%v", p, err)
		}
	}
}

// 新起的名字过 winname（不看现在是不是 Windows），短原因放得进行内那一格。
func TestFileMgrNameWhy(t *testing.T) {
	for _, ok := range []string{"a.txt", "插件 配置.yml", "x (2).zip", ".env", "a..b"} {
		if why := NameWhy(ok); why != "" {
			t.Errorf("%q 应当能用：%s", ok, why)
		}
	}
	bad := map[string]string{
		"":                       "请输入名称",
		strings.Repeat("长", 100): "名称太长",
		"a.":                     "点或空格",
		"a ":                     "点或空格",
		"CON":                    "设备名",
		"con.txt":                "设备名",
		"LPT1.log":               "设备名",
		"a<b":                    "不能含",
		"a?b":                    "不能含",
		`a"b`:                    "不能含",
		"a|b":                    "不能含",
		"a*b":                    "不能含",
	}
	for name, want := range bad {
		if why := NameWhy(name); !strings.Contains(why, want) {
			t.Errorf("%q 应当因为「%s」不能用，实际「%s」", name, want, why)
		}
	}
}

// 同名加编号：只差大小写也算占着，文件拆扩展名、文件夹不拆，同一批里刚起好的名字也算占着。
func TestFileMgrNumbered(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "", "A (2).txt": "", "pack.v1/": "", "noext": ""})
	if got := Numbered(dir, "a.txt", false, nil); got != "a (3).txt" {
		t.Errorf("a.txt 和只差大小写的 a (2).txt 都占着，应当是 a (3).txt：%q", got)
	}
	if got := Numbered(dir, "pack.v1", true, nil); got != "pack.v1 (2)" {
		t.Errorf("文件夹不拆扩展名：%q", got)
	}
	if got := Numbered(dir, "noext", false, nil); got != "noext (2)" {
		t.Errorf("没有扩展名的文件：%q", got)
	}
	if got := Numbered(dir, "new.txt", false, nil); got != "new.txt" {
		t.Errorf("没被占的名字原样用：%q", got)
	}
	taken := map[string]bool{}
	first := Numbered(dir, "b.txt", false, taken)
	second := Numbered(dir, "B.TXT", false, taken)
	if first != "b.txt" || second != "B (2).TXT" {
		t.Errorf("同一批里刚起好的名字（不分大小写）也算占着：%q %q", first, second)
	}
	if hit, ok := Sibling(dir, "A.TXT"); !ok || hit != "a.txt" {
		t.Errorf("Sibling 应当不分大小写、返回盘上的名字：%q %v", hit, ok)
	}
}
