package mcp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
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
	s.enabled, s.links = true, Links{} // 不是 Windows：一律复制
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

func TestAddCommands(t *testing.T) {
	if got := addCommand("claude-code", linkExe, "-mcp"); got != `claude mcp add --scope user minedeck -- "`+linkExe+`" -mcp` {
		t.Error(got)
	}
	if got := addCommand("codex", linkExe, "-mcp"); got != `codex mcp add minedeck -- "`+linkExe+`" -mcp` {
		t.Error(got)
	}
}
