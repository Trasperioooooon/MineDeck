package mcp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

const linkExe = `D:\My Games\开服 工具\MineDeck.exe`

func linkService(t *testing.T, ready ...string) (*Service, *[]string) {
	t.Helper()
	var opened []string
	s := &Service{enabled: true, exe: linkExe, dir: DataDir(t.TempDir()), keys: &memKeys{m: map[string]string{KeyName: "secret-token"}}}
	s.links = Links{
		Ready: func(scheme string) bool {
			for _, r := range ready {
				if r == scheme {
					return true
				}
			}
			return false
		},
		Open: func(link string) error { opened = append(opened, link); return nil },
	}
	return s, &opened
}

func TestInstallLinkStdioDataDir(t *testing.T) {
	s, opened := linkService(t, "vscode")
	base := filepath.Join(t.TempDir(), "我的 数据")
	s.exe = filepath.Join(t.TempDir(), "MineDeck.app", "Contents", "MacOS", "MineDeck")
	s.dir = DataDir(base)
	if err := s.OpenLink("vscode"); err != nil || len(*opened) != 1 {
		t.Fatalf("打开链接：%v %v", *opened, err)
	}
	_, query, _ := strings.Cut((*opened)[0], "?")
	raw, err := url.PathUnescape(query)
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Command string
		Args    []string
	}
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		t.Fatal(err)
	}
	want := []string{"-mcp"}
	if runtime.GOOS != "windows" {
		want = append(want, "-datadir", base)
	}
	if entry.Command != s.exe || !slices.Equal(entry.Args, want) {
		t.Errorf("安装链接未使用当前数据目录：%+v", entry)
	}
}

// 每家的链接都按对方的规则解得回来：命令是 MineDeck.exe 的完整路径（带空格和中文），参数是 -mcp，里面没有令牌。
func TestInstallLinks(t *testing.T) {
	entry := map[string]any{"command": linkExe, "args": []any{"-mcp"}}
	query := func(link, key string) string {
		_, q, _ := strings.Cut(link, "?")
		if strings.Contains(q, "+") {
			t.Errorf("空格和 base64 的加号要写成 %%XX：%s", q)
		}
		if key == "" {
			raw, err := url.PathUnescape(q)
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		v, err := url.ParseQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(v.Get(key))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, c := range []struct {
		id, prefix, key string
		want            map[string]any
	}{
		{"cursor", "cursor://anysphere.cursor-deeplink/mcp/install?name=minedeck&config=", "config", entry},
		{"trae", "trae-cn://trae.ai-ide/mcp-import?type=stdio&name=minedeck&config=", "config", entry},
		{"vscode", "vscode:mcp/install?", "", map[string]any{"name": "minedeck", "command": linkExe, "args": []any{"-mcp"}}},
		{"cherry", "cherrystudio://mcp/install?servers=", "servers", map[string]any{"mcpServers": map[string]any{
			"minedeck": map[string]any{"type": "stdio", "command": linkExe, "args": []any{"-mcp"}}}}},
	} {
		s, opened := linkService(t, linkSchemes[c.id])
		s.dir = DataDir(filepath.Dir(s.exe))
		if err := s.OpenLink(c.id); err != nil || len(*opened) != 1 {
			t.Fatalf("%s：%v %v", c.id, err, *opened)
		}
		link := (*opened)[0]
		if !strings.HasPrefix(link, c.prefix) || !strings.HasPrefix(link, linkSchemes[c.id]+":") {
			t.Errorf("%s 的链接开头不对：%s", c.id, link)
		}
		raw := query(link, c.key)
		var got map[string]any
		if err := json.Unmarshal([]byte(raw), &got); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s 解回来是 %s（%v）", c.id, raw, err)
		}
		if strings.ContainsFunc(raw, func(r rune) bool { return r > 0x7E }) {
			t.Errorf("%s 的链接里有未转义的中文：%s", c.id, raw)
		}
		if strings.Contains(link+raw, "secret-token") {
			t.Errorf("%s 的链接里有令牌", c.id)
		}
	}
}

// 没装的、清单外的、接口关着的都不打开；没装的那几家给「复制配置」，不给点了没反应的键。
func TestLinkOnlyWhenInstalled(t *testing.T) {
	s, opened := linkService(t, "vscode")
	kinds := map[string]string{}
	cfg, err := s.config("windows")
	if err != nil {
		t.Fatal(err)
	}
	for _, sn := range cfg.Snippets {
		kinds[sn.ID] = sn.Kind
		if sn.Kind != KindLink && sn.Text == "" {
			t.Errorf("%s 没有可以复制的内容", sn.ID)
		}
	}
	want := map[string]string{"claude": KindConfig, "cherry": KindConfig, "cursor": KindConfig, "vscode": KindLink, "trae": KindConfig,
		"claude-code": KindCommand, "codex": KindCommand, "http": KindConfig, "stdio": KindConfig}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("各家的键不对：%v", kinds)
	}
	for _, id := range []string{"cursor", "claude", "", "http", "vscode:mcp"} {
		if err := s.OpenLink(id); ops.CodeOf(err) != 400 {
			t.Errorf("%q 不该能打开：%v", id, err)
		}
	}
	s.links.Open = func(string) error { return errors.New("失败") }
	if err := s.OpenLink("vscode"); ops.CodeOf(err) != 500 {
		t.Errorf("打开失败要报出来：%v", err)
	}
	s.enabled = false
	if err := s.OpenLink("vscode"); ops.CodeOf(err) != 400 {
		t.Errorf("接口关着时不该打开：%v", err)
	}
	s.enabled, s.links = true, Links{} // 没有宿主支持时一律复制
	if cfg, err = s.config("linux"); err != nil {
		t.Fatal(err)
	}
	for _, sn := range cfg.Snippets {
		if sn.Kind == KindLink {
			t.Errorf("没有宿主时 %s 不该给「添加」", sn.ID)
		}
	}
	if len(*opened) != 0 {
		t.Errorf("一个都不该打开过：%v", *opened)
	}
}

// 确认卡片和操作记录里写用户认得的名字，认不出的照客户端报的写。
func TestActorName(t *testing.T) {
	for name, want := range map[string]string{"claude-ai": "Claude Desktop", "cursor-vscode": "Cursor", "Zed": "Zed", "": "MCP 客户端"} {
		if got := (identity{Name: name}).actor(); got != want {
			t.Errorf("%q：得到 %q，应为 %q", name, got, want)
		}
	}
}

// 命令贴进终端后，程序路径必须原样到达对方。Windows 上做不到的路径改给配置，不给会被终端改写的命令。
func TestAddCommands(t *testing.T) {
	for _, c := range []struct {
		goos, id, exe string
		args          []string
		want          string
	}{
		{"windows", "claude-code", linkExe, []string{"-mcp"}, `claude mcp add --scope user minedeck -- "` + linkExe + `" -mcp`},
		{"windows", "codex", `D:\it's (1)\MineDeck.exe`, []string{"-mcp"}, `codex mcp add minedeck -- "D:\it's (1)\MineDeck.exe" -mcp`},
		{"linux", "codex", "/srv/it's $HOME/minedeck", []string{"-mcp", "-datadir", "/srv/我的 `数据`"},
			"codex mcp add minedeck -- '/srv/it'\\''s $HOME/minedeck' -mcp -datadir '/srv/我的 `数据`'"},
	} {
		if got, ok := addCommand(c.goos, c.id, c.exe, c.args); !ok || got != c.want {
			t.Errorf("得到 %s（%v）\n应为 %s", got, ok, c.want)
		}
	}
	for _, dir := range []string{"$Games", "$(calc)", "`t", "50%OS%", "R&D", "a^b", "“我的”服务器"} {
		exe := `D:\` + dir + `\MineDeck.exe`
		s := &Service{enabled: true, exe: exe, dir: DataDir(t.TempDir()), keys: &memKeys{m: map[string]string{KeyName: "secret-token"}}}
		cfg, err := s.config("windows")
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, sn := range cfg.Snippets {
			if cliCommands[sn.ID] == "" {
				continue
			}
			seen++
			if sn.Kind != KindConfig || strings.Contains(sn.Text, " mcp add ") || strings.Contains(sn.Text, "secret-token") {
				t.Errorf("%s 的 %s 应改给配置：%+v", dir, sn.ID, sn)
			}
			quoted, _ := json.Marshal(exe)
			if plain := pretty(exe); !strings.Contains(sn.Text, plain) && !strings.Contains(sn.Text, string(quoted)) {
				t.Errorf("%s 的 %s 配置里没有完整路径：%s", dir, sn.ID, sn.Text)
			}
		}
		if seen != 2 {
			t.Errorf("%s：命令行工具应有两个，得到 %d", dir, seen)
		}
	}
}
