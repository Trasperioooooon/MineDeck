package mcdr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleConfig = `
# The configuration file for MCDReforged
language: en_us
working_directory: server
start_command: 'java -Xms1G -Xmx2G -jar minecraft_server.jar nogui'
handler: vanilla_handler # 原版
encoding: utf8
rcon:
  enable: false
  password: super-secret-rcon
plugin_directories:
  - plugins
  - "extra/plugins" # 第二个
`

func TestParseOfficialShape(t *testing.T) {
	top := parseTop(sampleConfig)
	if top["handler"].scalar != "vanilla_handler" {
		t.Fatalf("handler: %+v", top["handler"])
	}
	if top["working_directory"].scalar != "server" {
		t.Fatalf("working: %+v", top["working_directory"])
	}
	if top["start_command"].kind != ykScalar || !strings.Contains(top["start_command"].scalar, "minecraft_server.jar") {
		t.Fatalf("start: %+v", top["start_command"])
	}
	if _, ok := top["password"]; ok {
		t.Fatal("不该把 rcon 里的 password 当成顶层键")
	}
	pl := top["plugin_directories"]
	if pl.kind != ykList || len(pl.list) != 2 || pl.list[0] != "plugins" || pl.list[1] != "extra/plugins" {
		t.Fatalf("plugins: %+v", pl)
	}
}

func TestParseStartCommandList(t *testing.T) {
	block := parseTop("start_command:\n  - java\n  - -Xmx2G\n  - -jar\n  - server.jar\n")
	if !commandPresent(block["start_command"]) || len(block["start_command"].list) != 4 {
		t.Fatalf("块列表: %+v", block["start_command"])
	}
	flow := parseTop("start_command: ['java', \"-jar\", server.jar]\nhandler: bukkit_handler\n")
	if !commandPresent(flow["start_command"]) || flow["handler"].scalar != "bukkit_handler" {
		t.Fatalf("行内列表: %+v handler %+v", flow["start_command"], flow["handler"])
	}
	if parseTop("plugin_directories: []\n")["plugin_directories"].kind != ykList {
		t.Fatal("空列表应认成列表")
	}
}

func TestInspectParentAndSelf(t *testing.T) {
	root := t.TempDir()
	server := filepath.Join(root, "server")
	if err := os.MkdirAll(filepath.Join(root, "plugins", "solo"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "config.yml"), sampleConfig)
	write(filepath.Join(root, "permission.yml"), "default_level: admin\nowner:\n- SecretOwner\nadmin: []\n")
	write(filepath.Join(root, "plugins", "backup.mcdr"), "not-a-real-plugin")
	write(filepath.Join(root, "plugins", "helper.py"), "print(1)\n")
	write(filepath.Join(root, "plugins", "skip.jar"), "bukkit")
	write(filepath.Join(root, "plugins", "old.mcdr.disabled"), "off")
	write(filepath.Join(root, "plugins", "solo", "mcdreforged.plugin.json"), `{"id":"solo"}`)
	write(filepath.Join(server, "server.properties"), "server-port=25565\n")

	info := Inspect(server)
	if info == nil || info.Where != WhereParent || info.WorkingDirectory != "server" || info.Handler != "vanilla_handler" {
		t.Fatalf("父目录: %+v", info)
	}
	if info.Plugins != 3 || !info.HasPermission {
		t.Fatalf("插件数或权限档: %+v", info)
	}
	raw, _ := json.Marshal(info)
	for _, leak := range []string{"super-secret-rcon", "SecretOwner", "solo"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("结果里不该出现 %s：%s", leak, raw)
		}
	}
	if !strings.Contains(info.Note, "不会启动 MCDR") || !strings.Contains(info.Note, "permission.yml") {
		t.Fatalf("说明: %s", info.Note)
	}

	// 游戏目录自己就是工作目录。plugins 里的 jar 是 Bukkit 插件，不算 MCDR 插件。
	self := t.TempDir()
	write(filepath.Join(self, "config.yml"), "working_directory: .\nstart_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n")
	write(filepath.Join(self, "plugins", "worldedit.jar"), "jar")
	write(filepath.Join(self, "plugins", "hello.pyz"), "pyz")
	got := Inspect(self)
	if got == nil || got.Where != WhereSelf || got.WorkingDirectory != "." || got.Plugins != 1 || got.HasPermission {
		t.Fatalf("自身: %+v", got)
	}
}

func TestRejectLookalikes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("config.yml", "listeners:\n- host: 0.0.0.0:25577\nservers:\n  lobby:\n    address: localhost:25566\n")
	if Inspect(dir) != nil {
		t.Fatal("Waterfall 的 config.yml 不该认成 MCDR")
	}
	write("config.yml", "start_command: java -jar server.jar\nplugin_directories:\n- plugins\nhandler: bukkit\n")
	if Inspect(dir) != nil {
		t.Fatal("handler 不是 *_handler 时不认")
	}
	if err := os.Remove(filepath.Join(dir, "config.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugins", "a.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Inspect(dir) != nil {
		t.Fatal("只有 plugins 目录时不认")
	}
}

func TestDoesNotFollowOutsideOrSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.mcdr")
	if err := os.WriteFile(secret, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "working_directory: ../" + filepath.Base(outside) + "\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories:\n- ../" + filepath.Base(outside) + "\n- plugins\n"
	if err := os.MkdirAll(filepath.Join(root, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plugins", "ok.mcdr"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	info := Inspect(root)
	if info == nil || info.Where != WhereRoot || info.WorkingDirectory != "" || info.Plugins != 1 {
		t.Fatalf("不该跟着 .. 走出去: %+v", info)
	}
	raw, _ := json.Marshal(info)
	if strings.Contains(string(raw), filepath.Base(outside)) || strings.Contains(info.Note, filepath.Base(outside)) {
		t.Fatalf("说明和结果都不该带上外面的目录名: %s", raw)
	}
	err := AdoptBlock(root)
	if err == nil || strings.Contains(err.Error(), filepath.Base(outside)) || !strings.Contains(err.Error(), "文件夹外面") {
		t.Fatalf("接管拦截: %v", err)
	}

	t.Run("插件目录是符号链接", func(t *testing.T) {
		linked := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(linked, "plugins")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		body := "working_directory: .\nstart_command: echo hi\nhandler: forge_handler\nplugin_directories:\n- plugins\n"
		if err := os.WriteFile(filepath.Join(linked, "config.yml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got := Inspect(linked)
		if got == nil || got.Plugins != 0 {
			t.Fatalf("插件目录是符号链接时不该去数外面的文件: %+v", got)
		}
	})
}

func TestAdoptBlockPointsAtChild(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "working_directory: server\nstart_command: echo Hello world from MCDReforged\nhandler: \"bukkit_handler\"\nplugin_directories: [plugins]\n"
	if err := os.WriteFile(filepath.Join(root, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	// 根上再放一个 jar 也不该把根目录当成服务器。
	if err := os.WriteFile(filepath.Join(root, "paper.jar"), []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := AdoptBlock(root)
	if err == nil || !strings.Contains(err.Error(), "「server」") || !strings.Contains(err.Error(), "不会安装或启动 MCDR") {
		t.Fatalf("应改选下一级: %v", err)
	}
	if AdoptBlock(filepath.Join(root, "server")) != nil {
		t.Fatal("游戏目录本身不是 MCDR 根（还没放 config），不拦截")
	}
	info := Inspect(filepath.Join(root, "server"))
	if info == nil || info.Where != WhereParent {
		t.Fatalf("下一级应认成 parent: %+v", info)
	}
}

func TestPluginCap(t *testing.T) {
	old := pluginCap
	pluginCap = 2
	t.Cleanup(func() { pluginCap = old })
	dir := t.TempDir()
	plug := filepath.Join(dir, "plugins")
	if err := os.MkdirAll(plug, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.mcdr", "b.py", "c.pyz"} {
		if err := os.WriteFile(filepath.Join(plug, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "working_directory: .\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	info := Inspect(dir)
	if info == nil || info.Plugins != 2 || !info.PluginsAtLeast {
		t.Fatalf("到上限应截断: %+v", info)
	}
}

func TestUnsetWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	cfg := "start_command: echo hi\nhandler: velocity_handler\nplugin_directories:\n- plugins\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	info := Inspect(dir)
	if info == nil || info.Where != WhereUnset || AdoptBlock(dir) != nil {
		t.Fatalf("没写 working_directory 时只标记、不拦截接管: %+v err=%v", info, AdoptBlock(dir))
	}
}
