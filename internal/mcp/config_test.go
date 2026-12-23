package mcp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/secret"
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

// 程序和数据同目录时，stdio 说明里的程序名：Windows 上照旧写 MineDeck.exe；别的系统照实写（Linux 上是 minedeck）。
func TestConfigStdioExeNameByOS(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "minedeck")
	svc := &Service{enabled: true, exe: exe, dir: DataDir(dir), keys: &memKeys{m: map[string]string{KeyName: "test-token"}}}
	where := func(goos string) string {
		t.Helper()
		cfg, err := svc.config(goos)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range cfg.Snippets {
			if s.ID == "stdio" {
				return s.Where
			}
		}
		t.Fatal("没有 stdio 那一份")
		return ""
	}
	if w := where("linux"); w != "其他支持 stdio 的客户端：命令填 minedeck 的完整路径，参数填 -mcp。" {
		t.Errorf("Linux：%q", w)
	}
	if w := where("windows"); w != "其他支持 stdio 的客户端：命令填 MineDeck.exe 的完整路径，参数填 -mcp。" {
		t.Errorf("Windows 的说法变了：%q", w)
	}
}

// 令牌解不开时的原因照 secret.UnreadableReason（Windows 上仍是「可能换了电脑或 Windows 用户」）。
func TestConfigBrokenTokenReason(t *testing.T) {
	svc := &Service{enabled: true, keys: &memKeys{broken: true}}
	_, err := svc.config(runtime.GOOS)
	want := "MCP 令牌解不开（" + secret.UnreadableReason() + "），请先重置令牌"
	if err == nil || err.Error() != want {
		t.Fatalf("得到 %v，应为 %q", err, want)
	}
	if runtime.GOOS == "windows" && want != "MCP 令牌解不开（可能换了电脑或 Windows 用户），请先重置令牌" {
		t.Errorf("Windows 的说法变了：%q", want)
	}
	if !strings.Contains(msgBroken, secret.UnreadableReason()) {
		t.Errorf("HTTP 方式的提示也要用同一个原因：%q", msgBroken)
	}
}

// 桥的两句提示按平台：Windows 上一字不变；Linux 上不提 MineDeck.exe 和 Windows 用户。
func TestBridgeMessagesByOS(t *testing.T) {
	if bridgeNotRunningMsg("windows") != "没有找到运行着的 MineDeck：先打开 MineDeck（就是这个 MineDeck.exe），在「设置 → AI（可选）→ 外部 AI 工具」里打开「允许外部 AI 工具连接」，再让 AI 重试。" ||
		bridgeNoSecretMsg("windows") != "读不出 MineDeck 的 MCP 令牌：MineDeck 和这个 AI 工具要是同一个 Windows 用户在用；也可以在 MineDeck 的「设置 → AI（可选）→ 外部 AI 工具」里重置令牌。" {
		t.Error("Windows 的说法变了")
	}
	for _, m := range []string{bridgeNotRunningMsg("linux"), bridgeNoSecretMsg("linux")} {
		if strings.Contains(m, "MineDeck.exe") || strings.Contains(m, "Windows") || !strings.Contains(m, "外部 AI 工具") {
			t.Errorf("Linux：%q", m)
		}
	}
}

// 给外部 AI 的使用说明开头按系统：Windows 上一字不变；Linux 上不说 Windows。
func TestInstructionsIntroByOS(t *testing.T) {
	if instructionsFor("windows") != instructions {
		t.Error("Windows 的使用说明变了")
	}
	lx := instructionsFor("linux")
	if strings.Contains(lx, "Windows") || !strings.HasPrefix(lx, "MineDeck 是运行在 Linux 服务器上的 Minecraft 开服管理工具（后台服务）") || !strings.Contains(lx, "proposal_status") {
		t.Errorf("Linux 的使用说明：%.120s", lx)
	}
}
