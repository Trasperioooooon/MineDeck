package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

const (
	bridgeTokenForTest = "b1dbe0000000000000000000000000aa"
	cpnTokenForTest    = "c0fbe0000000000000000000000000bb"
)

// modTokenCatalog 「整合包」这台服务器里放好两个配套模组的配置，和一份用户另存的副本。返回服务器文件夹。
func modTokenCatalog(t *testing.T) (*ops.Registry, string) {
	t.Helper()
	reg, _, dir := newModCatalog(t)
	for rel, body := range map[string]string{
		"config/minedeck/voicebridge.properties":      "enabled=true\nport=24470\ntoken=" + bridgeTokenForTest + "\nexclude=\n",
		"config/minedeck/companion.properties":        "enabled=true\nport=24480\ntoken=" + cpnTokenForTest + "\n",
		"config/minedeck/voicebridge - 副本.properties": "token=" + bridgeTokenForTest + "\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return reg, dir
}

func hasModToken(s string) bool {
	return strings.Contains(s, bridgeTokenForTest) || strings.Contains(s, cpnTokenForTest)
}

// modTokenCallers 坐在本机以外的人，和所有能调配置读写的 AI 来源（AI 也在本机上跑，Local 为真）。
func modTokenCallers() map[string]ops.Caller {
	return map[string]ops.Caller{
		"应用内助手": bot,
		"MCP":   {Source: ops.SrcMCP, Actor: "某个客户端", Local: true},
		"局域网":   {Source: ops.SrcLAN, Actor: "192.168.1.20"},
		"远程管理员": {Source: ops.SrcUI, Actor: "远程", RemoteAdmin: true},
	}
}

// 配套模组的配置里有 MineDeck 连模组用的令牌：AI 和不在本机的人读不到、也改不了，换哪种写法指过去都一样；
// 报错每次都是同一句，不随文件在不在、find 对没对上变化。
func TestModTokenConfigRefused(t *testing.T) {
	reg, dir := modTokenCatalog(t)
	paths := []string{
		"config/minedeck/voicebridge.properties",
		"config/minedeck/companion.properties",
		"config/MineDeck/VoiceBridge.properties",
		`config\minedeck\voicebridge.properties`,
		"config/./minedeck//companion.properties",
		"plugins/../config/minedeck/companion.properties",
		"config/minedeck/voicebridge - 副本.properties",
		"config/minedeck/还没有的.properties",
	}
	// 别处的硬链接、目录联接（Linux 上是目录符号链接）指过去的
	hard := filepath.Join(dir, "config", "discord", "notes.properties")
	if err := os.Link(filepath.Join(dir, "config", "minedeck", "voicebridge.properties"), hard); err != nil {
		t.Fatalf("建硬链接失败（请在允许建硬链接的环境运行）：%v", err)
	}
	junction(t, filepath.Join(dir, "config", "alias"), filepath.Join(dir, "config", "minedeck"))
	paths = append(paths, "config/discord/notes.properties", "config/alias/companion.properties", "config/alias/还没有的.properties")

	ctx := context.Background()
	write := reg.Op("instance.config.write")
	for who, c := range modTokenCallers() {
		first := ""
		same := func(what string, err error) {
			t.Helper()
			if err == nil || ops.CodeOf(err) != 403 || hasModToken(err.Error()) {
				t.Errorf("%s %s：应拒绝、不带令牌：%v", who, what, err)
				return
			}
			if first == "" {
				first = err.Error()
			}
			if err.Error() != first {
				t.Errorf("%s %s：报错应是同一句：%q / %q", who, what, err, first)
			}
		}
		for _, p := range append([]string{"config/minedeck", "config/alias"}, paths...) {
			_, err := reg.Do(ctx, c, "instance.config.read", ops.ArgsOf(map[string]any{"inst": "整合包", "path": p}))
			same("读 "+p, err)
		}
		for _, p := range paths {
			for _, a := range []map[string]any{
				{"mode": "edit", "edits": []any{map[string]any{"find": "token=b", "replace": "token=x"}}},
				{"mode": "edit", "edits": []any{map[string]any{"find": "对不上的", "replace": "x"}}},
				{"mode": "replace", "content": "token=0123456789abcdef0123\n", "ack": true},
				{"mode": "reset"},
				{"mode": "undo"},
			} {
				a["inst"], a["path"] = "整合包", p
				_, err := reg.Do(ctx, c, "instance.config.write", ops.ArgsOf(a))
				same("写 "+p, err)
				_, err = write.Preview(ctx, c, ops.ArgsOf(a))
				same("预览 "+p, err)
			}
		}
		if c.Source.AI() != strings.HasPrefix(first, "AI 不能") {
			t.Errorf("%s 的报错应说清是谁不能：%s", who, first)
		}
	}
	for rel, want := range map[string]string{
		"voicebridge.properties": bridgeTokenForTest, "companion.properties": cpnTokenForTest,
	} {
		if b, err := os.ReadFile(filepath.Join(dir, "config", "minedeck", rel)); err != nil || !strings.Contains(string(b), "token="+want) {
			t.Errorf("%s 不应被改动：%q %v", rel, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "minedeck", "还没有的.properties")); err == nil {
		t.Error("不应新建文件")
	}
}

// 挡的只是那个文件夹：别的配置 AI 和局域网照常读，名字像的文件夹也不受影响；没装配套模组（文件夹不存在）时同样。
func TestModTokenDirDoesNotBlockOthers(t *testing.T) {
	reg, _, dir := newModCatalog(t)
	near := filepath.Join(dir, "config", "minedeck-extra", "a.properties")
	if err := os.MkdirAll(filepath.Dir(near), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(near, []byte("a=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for who, c := range modTokenCallers() {
		for _, p := range []string{"config/create-common.toml", "config/minedeck-extra/a.properties", "config"} {
			if _, err := reg.Do(context.Background(), c, "instance.config.read", ops.ArgsOf(map[string]any{"inst": "整合包", "path": p})); err != nil {
				t.Errorf("%s 应读得到 %s：%v", who, p, err)
			}
		}
	}
}

// 坐在本机的人照常读和改；操作记录里不留正文。
func TestModTokenConfigLocalHuman(t *testing.T) {
	reg, dir := modTokenCatalog(t)
	const rel = "config/minedeck/voicebridge.properties"
	var got struct {
		Content string `json:"content"`
	}
	if err := do(t, reg, human, "instance.config.read", `{"inst":"整合包","path":"`+rel+`"}`, &got); err != nil || !strings.Contains(got.Content, bridgeTokenForTest) {
		t.Fatalf("本机应读得到：%v %q", err, got.Content)
	}
	if _, err := reg.Do(context.Background(), human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "整合包", "path": rel, "mode": "edit", "edits": []any{map[string]any{"find": "token=" + bridgeTokenForTest, "replace": "token=" + cpnTokenForTest}},
	})); err != nil {
		t.Fatalf("本机应改得了：%v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); !strings.Contains(string(b), cpnTokenForTest) {
		t.Fatalf("没改成：%q", b)
	}
	var log []map[string]any
	if err := do(t, reg, human, "ops.log", `{"inst":"整合包","op":"instance.config.write","limit":20}`, &log); err != nil || len(log) == 0 {
		t.Fatalf("应有操作记录：%v %v", err, log)
	}
	if blob, _ := json.Marshal(log); hasModToken(string(blob)) {
		t.Errorf("操作记录里不应有令牌：%s", blob)
	}
}

// 列上级文件夹：读不了的人看不到这个文件夹里有什么，别的配置照列；本机的人照旧全看得到。
func TestModTokenDirHiddenFromListing(t *testing.T) {
	reg, _ := modTokenCatalog(t)
	list := func(c ops.Caller) string {
		t.Helper()
		var got struct {
			Files []struct {
				Path string `json:"path"`
			} `json:"files"`
		}
		if err := do(t, reg, c, "instance.config.read", `{"inst":"整合包","path":"config"}`, &got); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range got.Files {
			names = append(names, f.Path)
		}
		return strings.Join(names, " ")
	}
	for who, c := range modTokenCallers() {
		if s := list(c); strings.Contains(strings.ToLower(s), "minedeck") || !strings.Contains(s, "config/create-common.toml") || !strings.Contains(s, "config/discord/bot.toml") {
			t.Errorf("%s 列出来的：%s", who, s)
		}
	}
	if s := list(human); !strings.Contains(s, "config/minedeck/voicebridge.properties") {
		t.Errorf("本机应照旧列出：%s", s)
	}
}

// 两个模组的配置都在挡住的文件夹里（以后换了位置，这里会挂）。
func TestModTokenFilesInsideDir(t *testing.T) {
	for _, f := range modTokenFiles {
		if !ops.InModTokenDir(f) || !ops.ProxyMainLogPath(f) {
			t.Errorf("%s 不在 %s 里", f, ops.ModTokenDir)
		}
	}
}
