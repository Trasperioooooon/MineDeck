package mcp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestConfigStdioDataDir(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "bin", "MineDeck.exe")
	snippets := func(goos, base string) map[string]Snippet {
		t.Helper()
		svc := &Service{enabled: true, exe: exe, dir: DataDir(base), keys: &memKeys{m: map[string]string{KeyName: "test-token"}}}
		cfg, err := svc.config(goos)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]Snippet)
		for _, s := range cfg.Snippets {
			byID[s.ID] = s
		}
		return byID
	}

	// 数据和程序在同一目录时，连原来的缩进、换行和文字提示也不变。
	same := snippets("linux", filepath.Dir(exe))
	wantJSON := fmt.Sprintf(`{
  "mcpServers": {
    "minedeck": {
      "command": %q,
      "args": [
        "-mcp"
      ]
    }
  }
}`, exe)
	if got := same["claude"].Text; got != wantJSON {
		t.Errorf("默认 stdio 配置有变化：%s", got)
	}
	if s := same["stdio"]; s.Text != "命令："+exe+"\n参数：-mcp" || s.Where != "其他支持 stdio 的客户端：命令填 MineDeck.exe 的完整路径，参数填 -mcp。" {
		t.Errorf("默认文字版有变化：%+v", s)
	}

	base := filepath.Join(root, "我的 数据")
	// Windows 的开发程序可能放在临时目录里，但入口仍然不支持 -datadir。
	for _, other := range []map[string]Snippet{
		snippets("windows", filepath.Dir(exe)), snippets("darwin", filepath.Dir(exe)), snippets("windows", base),
	} {
		if other["claude"] != same["claude"] || other["stdio"] != same["stdio"] {
			t.Error("同目录或 Windows 上应保留原来的 stdio 配置")
		}
	}
	custom := snippets("linux", base)
	if mac := snippets("darwin", base); mac["claude"] != custom["claude"] || mac["stdio"] != custom["stdio"] {
		t.Error("macOS 和 Linux 自定义目录的 stdio 参数应一致")
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal([]byte(custom["claude"].Text), &cfg); err != nil {
		t.Fatal(err)
	}
	entry := cfg.MCPServers["minedeck"]
	if entry.Command != exe || !slices.Equal(entry.Args, []string{"-mcp", "-datadir", base}) {
		t.Errorf("自定义目录的 stdio 命令和参数不对：%+v", entry)
	}
	wantArgs := fmt.Sprintf("-mcp -datadir %q", base)
	if s := custom["stdio"]; s.Text != "命令："+exe+"\n参数："+wantArgs || !strings.Contains(s.Where, wantArgs) {
		t.Errorf("文字版未给出完整参数：%+v", s)
	}
}
