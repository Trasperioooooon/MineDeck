package mcdr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMCDRParseOfficialShape(t *testing.T) {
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

func TestMCDRParseStartCommandList(t *testing.T) {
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

func TestMCDRParseStartCommandBlockScalar(t *testing.T) {
	// 官方文档推荐的 Windows 带空格 java 路径多行写法（|-）与折叠块标量（>）、缩进指示、行尾注释。
	validCases := []struct {
		name string
		cfg  string
	}{
		{
			name: "literal strip windows java path",
			cfg:  "working_directory: server\nstart_command: |-\n  \"..\\Java Runtime\\jdk-21\\bin\\java.exe\" -Xms1G -Xmx2G\n  -jar minecraft_server.jar nogui\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n",
		},
		{
			name: "folded block scalar",
			cfg:  "working_directory: server\nstart_command: >\n  java\n  -Xmx2G\n  -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "keep chomp and indent indicator with comment",
			cfg:  "working_directory: server\nstart_command: |2- # windows java\n  secret-start-cmd-token -jar paper.jar\nhandler: bukkit14_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "chomp before indent indicator",
			cfg:  "working_directory: server\nstart_command: >+2 # folded\n\n  java -jar fabric.jar\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n",
		},
		{
			// Windows 上用记事本存的 config.yml：开头带 BOM，换行是 CRLF。
			name: "crlf and bom",
			cfg:  "\uFEFFworking_directory: server\r\nstart_command: |-\r\n  java -Xmx2G\r\n  -jar server.jar nogui\r\nhandler: vanilla_handler\r\nplugin_directories:\r\n- plugins\r\n",
		},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "config.yml"), tc.cfg)
			info := Inspect(root)
			if info == nil || info.Where != WhereRoot || info.WorkingDirectory != "server" {
				t.Fatalf("块标量配置应认出 MCDR 根: %+v", info)
			}
			raw, _ := json.Marshal(info)
			if strings.Contains(string(raw), "secret-start-cmd-token") || strings.Contains(string(raw), "Java Runtime") {
				t.Fatalf("start_command 原文绝不能进入结果: %s", raw)
			}
			err := AdoptBlock(root)
			if !errors.Is(err, ErrAdoptBlock) || !strings.Contains(err.Error(), "「server」") {
				t.Fatalf("块标量写法下选中 MCDR 根必须拦下接管: %v", err)
			}
			child := Inspect(filepath.Join(root, "server"))
			if child == nil || child.Where != WhereParent {
				t.Fatalf("子目录应认出 parent: %+v", child)
			}
		})
	}

	// 空块标量与非法块标量头都不能误认。
	emptyCases := []struct {
		name string
		cfg  string
	}{
		{
			name: "eof right after header",
			cfg:  "working_directory: server\nhandler: vanilla_handler\nplugin_directories: [plugins]\nstart_command: |-\n",
		},
		{
			name: "only blank lines",
			cfg:  "working_directory: server\nhandler: vanilla_handler\nplugin_directories: [plugins]\nstart_command: >\n   \n\t \n\n",
		},
		{
			name: "next line same indent key",
			cfg:  "working_directory: server\nstart_command: |-\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "next line col 0 list item",
			cfg:  "working_directory: server\nstart_command: |-\n- not-indented\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "col 0 comment ends empty block scalar",
			cfg:  "working_directory: server\nstart_command: |-\n# comment at col 0\n  indented_after_comment\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "invalid block header extra text",
			cfg:  "working_directory: server\nstart_command: |foo\n  java -jar server.jar\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "invalid block header zero indent",
			cfg:  "working_directory: server\nstart_command: |0\n  java -jar server.jar\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "invalid block header comment without space",
			cfg:  "working_directory: server\nstart_command: |-#nospace\n  java -jar server.jar\nhandler: vanilla_handler\nplugin_directories: [plugins]\n",
		},
		{
			name: "crlf blank lines then key",
			cfg:  "working_directory: server\r\nstart_command: |-\r\n\r\n   \r\nhandler: vanilla_handler\r\nplugin_directories: [plugins]\r\n",
		},
	}
	for _, tc := range emptyCases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "config.yml"), tc.cfg)
			if info := Inspect(root); info != nil {
				t.Fatalf("空或非法块标量不应认成 MCDR: %+v", info)
			}
			if err := AdoptBlock(root); err != nil {
				t.Fatalf("空或非法块标量不应拦截接管: %v", err)
			}
		})
	}
}

func TestMCDRRequireAllThreeKeys(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
	}{
		{
			name: "only missing start_command",
			cfg:  "working_directory: server\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n",
		},
		{
			name: "empty start_command scalar",
			cfg:  "working_directory: server\nstart_command: ''\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n",
		},
		{
			name: "empty start_command list",
			cfg:  "working_directory: server\nstart_command: []\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n",
		},
		{
			name: "only missing plugin_directories",
			cfg:  "working_directory: server\nstart_command: java -jar server.jar nogui\nhandler: vanilla_handler\n",
		},
		{
			name: "empty plugin_directories scalar",
			cfg:  "working_directory: server\nstart_command: java -jar server.jar nogui\nhandler: vanilla_handler\nplugin_directories: ''\n",
		},
		{
			name: "plugin_directories mapping not list or scalar",
			cfg:  "working_directory: server\nstart_command: java -jar server.jar nogui\nhandler: vanilla_handler\nplugin_directories:\n  main: plugins\n",
		},
		{
			name: "only missing handler",
			cfg:  "working_directory: server\nstart_command: java -jar server.jar nogui\nplugin_directories:\n- plugins\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "config.yml"), tc.cfg)
			if info := Inspect(root); info != nil {
				t.Fatalf("%s：缺必需项时不应认出 MCDR: %+v", tc.name, info)
			}
			if err := AdoptBlock(root); err != nil {
				t.Fatalf("%s：缺必需项时不应拦截接管: %v", tc.name, err)
			}
		})
	}
}

func TestMCDRInspectParentAndSelf(t *testing.T) {
	root := t.TempDir()
	server := filepath.Join(root, "server")
	if err := os.MkdirAll(filepath.Join(root, "plugins", "solo"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "config.yml"), sampleConfig)
	writeFile(t, filepath.Join(root, "permission.yml"), "default_level: admin\nowner:\n- SecretOwner\nadmin: []\n")
	writeFile(t, filepath.Join(root, "plugins", "backup.mcdr"), "not-a-real-plugin")
	writeFile(t, filepath.Join(root, "plugins", "helper.py"), "print(1)\n")
	writeFile(t, filepath.Join(root, "plugins", "skip.jar"), "bukkit")
	writeFile(t, filepath.Join(root, "plugins", "old.mcdr.disabled"), "off")
	writeFile(t, filepath.Join(root, "plugins", "solo", "mcdreforged.plugin.json"), `{"id":"solo"}`)
	writeFile(t, filepath.Join(server, "server.properties"), "server-port=25565\n")

	info := Inspect(server)
	if info == nil || info.Where != WhereParent || info.WorkingDirectory != "server" || info.Handler != "vanilla_handler" {
		t.Fatalf("父目录: %+v", info)
	}
	if info.Plugins != 3 || !info.HasPermission {
		t.Fatalf("插件数或权限档: %+v", info)
	}
	raw, _ := json.Marshal(info)
	for _, leak := range []string{"super-secret-rcon", "SecretOwner", "solo", "minecraft_server.jar"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("结果里不该出现 %s：%s", leak, raw)
		}
	}
	if !strings.Contains(info.Note, "不会启动 MCDR") || !strings.Contains(info.Note, "只看 permission.yml 的默认权限档") || strings.Contains(info.Note, "不读取") {
		t.Fatalf("说明应准确说明只看默认权限档且不含不读取: %s", info.Note)
	}

	// 游戏目录自己就是工作目录。plugins 里的 jar 是 Bukkit 插件，不算 MCDR 插件。
	self := t.TempDir()
	writeFile(t, filepath.Join(self, "config.yml"), "working_directory: .\nstart_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n")
	writeFile(t, filepath.Join(self, "plugins", "worldedit.jar"), "jar")
	writeFile(t, filepath.Join(self, "plugins", "hello.pyz"), "pyz")
	got := Inspect(self)
	if got == nil || got.Where != WhereSelf || got.WorkingDirectory != "." || got.Plugins != 1 || got.HasPermission {
		t.Fatalf("自身: %+v", got)
	}
	if !strings.Contains(got.Note, "只看 permission.yml 的默认权限档") || strings.Contains(got.Note, "不读取") {
		t.Fatalf("selfNote 说明不准确: %s", got.Note)
	}
}

func TestMCDRBuiltinHandlerNames(t *testing.T) {
	// MCDR 官方文档「handler」一项列出的全部内置 handler。cat_server_handler 名字中间带下划线，以前的写法认不出。
	for _, name := range []string{
		"vanilla_handler", "beta18_handler", "bukkit_handler", "bukkit14_handler", "forge_handler",
		"cat_server_handler", "arclight_handler", "bungeecord_handler", "waterfall_handler",
		"velocity_handler", "basic_handler",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "config.yml"), "working_directory: server\nstart_command: java -jar server.jar nogui\nhandler: "+name+"\nplugin_directories:\n- plugins\n")
			if info := Inspect(root); info == nil || info.Handler != name {
				t.Fatalf("内置 handler %s 应认出: %+v", name, info)
			}
			if err := AdoptBlock(root); !errors.Is(err, ErrAdoptBlock) {
				t.Fatalf("内置 handler %s 的 MCDR 根应拦下接管: %v", name, err)
			}
		})
	}
	// 只单独认 cat_server_handler：别的名字中间带下划线的、不以 _handler 结尾的、以下划线或数字开头的照旧不认。
	for _, bad := range []string{"my_custom", "_handler", "__handler", "1_handler", "bukkit", "my_server_handler", "a__handler", "cat_server_handler2"} {
		if isHandlerName(bad) {
			t.Fatalf("%q 不该被当成 handler 名", bad)
		}
	}
}

func TestMCDRRejectLookalikes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.yml"), "listeners:\n- host: 0.0.0.0:25577\nservers:\n  lobby:\n    address: localhost:25566\n")
	if Inspect(dir) != nil {
		t.Fatal("Waterfall 的 config.yml 不该认成 MCDR")
	}
	writeFile(t, filepath.Join(dir, "config.yml"), "start_command: java -jar server.jar\nplugin_directories:\n- plugins\nhandler: bukkit\n")
	if Inspect(dir) != nil {
		t.Fatal("handler 不是 *_handler 时不认")
	}
	if err := os.Remove(filepath.Join(dir, "config.yml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "plugins", "a.jar"), "x")
	if Inspect(dir) != nil {
		t.Fatal("只有 plugins 目录时不认")
	}
}

func TestMCDRSafeReadAndNoFollow(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.mcdr"), "nope")
	cfg := "working_directory: ../" + filepath.Base(outside) + "\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories:\n- ../" + filepath.Base(outside) + "\n- plugins\n"
	writeFile(t, filepath.Join(root, "plugins", "ok.mcdr"), "ok")
	writeFile(t, filepath.Join(root, "config.yml"), cfg)

	info := Inspect(root)
	if info == nil || info.Where != WhereRoot || info.WorkingDirectory != "" || info.Plugins != 1 {
		t.Fatalf("不该跟着 .. 走出去: %+v", info)
	}
	raw, _ := json.Marshal(info)
	if strings.Contains(string(raw), filepath.Base(outside)) || strings.Contains(info.Note, filepath.Base(outside)) {
		t.Fatalf("说明和结果都不该带上外面的目录名: %s", raw)
	}
	err := AdoptBlock(root)
	if !errors.Is(err, ErrAdoptBlock) || strings.Contains(err.Error(), filepath.Base(outside)) || !strings.Contains(err.Error(), "文件夹外面") {
		t.Fatalf("接管拦截: %v", err)
	}

	t.Run("目录伪装普通文件全部拒绝", func(t *testing.T) {
		dirCfg := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dirCfg, "config.yml"), 0o755); err != nil {
			t.Fatal(err)
		}
		if Inspect(dirCfg) != nil {
			t.Fatal("config.yml 是目录时不应认出")
		}

		dirPerm := t.TempDir()
		writeFile(t, filepath.Join(dirPerm, "config.yml"), "working_directory: .\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories: [plugins]\n")
		if err := os.MkdirAll(filepath.Join(dirPerm, "permission.yml"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dirPerm, "plugins", "fake", "mcdreforged.plugin.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		got := Inspect(dirPerm)
		if got == nil || got.HasPermission || got.Plugins != 0 {
			t.Fatalf("permission.yml 与 mcdreforged.plugin.json 为目录时不应算有效: %+v", got)
		}
	})

	t.Run("符号链接配置与权限和插件目录都不跟随", func(t *testing.T) {
		outCfg := filepath.Join(outside, "real-config.yml")
		outPerm := filepath.Join(outside, "real-perm.yml")
		outMeta := filepath.Join(outside, "real-meta.json")
		writeFile(t, outCfg, "working_directory: .\nstart_command: echo hi\nhandler: forge_handler\nplugin_directories: [plugins]\n")
		writeFile(t, outPerm, "default_level: owner\n")
		writeFile(t, outMeta, `{"id":"ext"}`)

		linkCfgDir := t.TempDir()
		if err := os.Symlink(outCfg, filepath.Join(linkCfgDir, "config.yml")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		if Inspect(linkCfgDir) != nil {
			t.Fatal("config.yml 是符号链接时不该读取")
		}

		linked := t.TempDir()
		writeFile(t, filepath.Join(linked, "config.yml"), "working_directory: .\nstart_command: echo hi\nhandler: forge_handler\nplugin_directories:\n- plugins\n- nested/sub\n")
		if err := os.Symlink(outPerm, filepath.Join(linked, "permission.yml")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		if err := os.Symlink(outside, filepath.Join(linked, "plugins")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(outside, "sub", "escape.mcdr"), "x")
		if err := os.Symlink(outside, filepath.Join(linked, "nested")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		got := Inspect(linked)
		if got == nil || got.Plugins != 0 || got.HasPermission {
			t.Fatalf("符号链接 permission.yml / plugins / 中间路径都不应跟随: %+v", got)
		}

		metaLinkDir := t.TempDir()
		writeFile(t, filepath.Join(metaLinkDir, "config.yml"), "working_directory: .\nstart_command: echo hi\nhandler: forge_handler\nplugin_directories: [plugins]\n")
		if err := os.MkdirAll(filepath.Join(metaLinkDir, "plugins", "p1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outMeta, filepath.Join(metaLinkDir, "plugins", "p1", "mcdreforged.plugin.json")); err != nil {
			t.Skip("建不了符号链接：" + err.Error())
		}
		if got2 := Inspect(metaLinkDir); got2 == nil || got2.Plugins != 0 {
			t.Fatalf("mcdreforged.plugin.json 是符号链接时不应计入插件数: %+v", got2)
		}
	})
}

func TestMCDRAdoptBlockPointsAtChild(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "working_directory: server\nstart_command: echo Hello world from MCDReforged\nhandler: \"bukkit_handler\"\nplugin_directories: [plugins]\n"
	writeFile(t, filepath.Join(root, "config.yml"), cfg)
	// 根上再放一个 jar 也不该把根目录当成服务器。
	writeFile(t, filepath.Join(root, "paper.jar"), "jar")
	err := AdoptBlock(root)
	if !errors.Is(err, ErrAdoptBlock) || !strings.Contains(err.Error(), "「server」") || !strings.Contains(err.Error(), "不会安装或启动 MCDR") {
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

func TestMCDRPluginCap(t *testing.T) {
	old := pluginCap
	pluginCap = 2
	t.Cleanup(func() { pluginCap = old })
	dir := t.TempDir()
	for _, name := range []string{"a.mcdr", "b.py", "c.pyz"} {
		writeFile(t, filepath.Join(dir, "plugins", name), "x")
	}
	writeFile(t, filepath.Join(dir, "config.yml"), "working_directory: .\nstart_command: echo hi\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n")
	info := Inspect(dir)
	if info == nil || info.Plugins != 2 || !info.PluginsAtLeast {
		t.Fatalf("到上限应截断: %+v", info)
	}
}

func TestMCDRDefaultWorkingDirectoryServer(t *testing.T) {
	// 没写 working_directory 时，MCDR 的真实默认值是 server（不是当前文件夹）。
	cfg := "start_command: echo hi\nhandler: velocity_handler\nplugin_directories:\n- plugins\n"

	rootWithServer := t.TempDir()
	serverDir := filepath.Join(rootWithServer, "server")
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(rootWithServer, "config.yml"), cfg)

	info := Inspect(rootWithServer)
	if info == nil || info.Where != WhereRoot || info.WorkingDirectory != "server" {
		t.Fatalf("未写 working_directory 时 MCDR 根应按默认指向 server 处理: %+v", info)
	}
	if err := AdoptBlock(rootWithServer); !errors.Is(err, ErrAdoptBlock) || !strings.Contains(err.Error(), "「server」") {
		t.Fatalf("未写 working_directory 且存在 server 子目录时应拦下接管并指明 server: %v", err)
	}
	child := Inspect(serverDir)
	if child == nil || child.Where != WhereParent || child.WorkingDirectory != "server" {
		t.Fatalf("父目录未写 working_directory 时，子目录 server 应认出 parent: %+v", child)
	}

	// 即使 server 子目录还不存在，未写 working_directory 的 MCDR 根也不应被当成当前文件夹接管。
	rootNoServer := t.TempDir()
	writeFile(t, filepath.Join(rootNoServer, "config.yml"), cfg)
	if err := AdoptBlock(rootNoServer); !errors.Is(err, ErrAdoptBlock) || !strings.Contains(err.Error(), "server") {
		t.Fatalf("未写 working_directory 且无 server 子目录时也应拦下接管: %v", err)
	}
}

func TestMCDRCacheHitAndInvalidate(t *testing.T) {
	var opens atomic.Int32
	oldHook := readHook
	readHook = func() { opens.Add(1) }
	t.Cleanup(func() { readHook = oldHook })

	cache := NewCache()
	root := t.TempDir()
	server := filepath.Join(root, "server")
	if err := os.MkdirAll(server, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 负缓存（文件不存在）：轮询 10 次不打开任何文件。
	for range 10 {
		if got := cache.Inspect(server); got != nil {
			t.Fatalf("无配置时应返回 nil: %+v", got)
		}
	}
	if got := opens.Load(); got != 0 {
		t.Fatalf("无配置负缓存不应打开文件，实际 %d", got)
	}

	// 2. 放入非 MCDR 的 config.yml：首次读一次，后续命中负缓存 0 次打开。
	writeFile(t, filepath.Join(server, "config.yml"), "listeners:\n- host: 0.0.0.0:25577\n")
	if got := cache.Inspect(server); got != nil {
		t.Fatalf("非 MCDR 配置应返回 nil: %+v", got)
	}
	if got := opens.Load(); got != 1 {
		t.Fatalf("首次非 MCDR 应打开 config.yml 1 次，实际 %d", got)
	}
	opens.Store(0)
	for range 10 {
		if got := cache.Inspect(server); got != nil {
			t.Fatalf("非 MCDR 缓存应仍返回 nil: %+v", got)
		}
	}
	if got := opens.Load(); got != 0 {
		t.Fatalf("非 MCDR 负缓存命中不应重复读盘，实际 %d", got)
	}

	// 3. 父目录新增 MCDR config.yml（并移掉 server 里的非 MCDR config.yml）：负缓存失效并识别 parent。
	if err := os.Remove(filepath.Join(server, "config.yml")); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "config.yml")
	writeFile(t, cfgPath, "working_directory: server\nstart_command: java -jar paper.jar\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n")
	got := cache.Inspect(server)
	if got == nil || got.Where != WhereParent || got.Handler != "vanilla_handler" || got.Plugins != 0 || got.HasPermission {
		t.Fatalf("新增父目录配置后应识别 parent: %+v", got)
	}
	// 修改返回对象不得污染缓存。
	got.Handler = "mutated"
	opens.Store(0)
	for range 10 {
		again := cache.Inspect(server)
		if again == nil || again.Handler != "vanilla_handler" {
			t.Fatalf("缓存返回应是独立副本且未被污染: %+v", again)
		}
	}
	if n := opens.Load(); n != 0 {
		t.Fatalf("正缓存命中不应打开文件或列目录，实际 %d", n)
	}

	// 4. 新增 / 修改 / 删除 permission.yml 应令缓存失效。
	permPath := filepath.Join(root, "permission.yml")
	writeFile(t, permPath, "default_level: user\n")
	if info := cache.Inspect(server); info == nil || !info.HasPermission {
		t.Fatalf("新增 permission.yml 后应失效并识别 HasPermission: %+v", info)
	}
	opens.Store(0)
	if info := cache.Inspect(server); info == nil || !info.HasPermission || opens.Load() != 0 {
		t.Fatalf("permission.yml 未变时应命中缓存: %+v opens=%d", info, opens.Load())
	}
	writeFile(t, permPath, "default_level: invalid_level_name\n")
	if info := cache.Inspect(server); info == nil || info.HasPermission {
		t.Fatalf("修改 permission.yml 后应失效: %+v", info)
	}
	if err := os.Remove(permPath); err != nil {
		t.Fatal(err)
	}
	if info := cache.Inspect(server); info == nil || info.HasPermission {
		t.Fatalf("删除 permission.yml 后应仍为 false: %+v", info)
	}

	// 5. 插件目录新增、插件增减、一级子目录内 mcdreforged.plugin.json 增删均应失效。
	plugDir := filepath.Join(root, "plugins")
	writeFile(t, filepath.Join(plugDir, "a.mcdr"), "x")
	if info := cache.Inspect(server); info == nil || info.Plugins != 1 {
		t.Fatalf("新建 plugins 与 a.mcdr 后应为 1: %+v", info)
	}
	opens.Store(0)
	if info := cache.Inspect(server); info == nil || info.Plugins != 1 || opens.Load() != 0 {
		t.Fatalf("plugins 未变时应命中缓存: %+v opens=%d", info, opens.Load())
	}
	writeFile(t, filepath.Join(plugDir, "b.py"), "print(1)\n")
	bump := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(plugDir, bump, bump)
	if info := cache.Inspect(server); info == nil || info.Plugins != 2 {
		t.Fatalf("新增 b.py 后应失效并为 2: %+v", info)
	}

	// 先建空子目录 solo（无 json），再在其中新增 / 删除 mcdreforged.plugin.json（plugins 自身 mtime 不变也能失效）。
	soloDir := filepath.Join(plugDir, "solo")
	if err := os.MkdirAll(soloDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bump2 := bump.Add(2 * time.Second)
	_ = os.Chtimes(plugDir, bump2, bump2)
	if info := cache.Inspect(server); info == nil || info.Plugins != 2 {
		t.Fatalf("空子目录不应计入插件数: %+v", info)
	}
	metaPath := filepath.Join(soloDir, "mcdreforged.plugin.json")
	writeFile(t, metaPath, `{"id":"solo"}`)
	if info := cache.Inspect(server); info == nil || info.Plugins != 3 {
		t.Fatalf("子目录新增 mcdreforged.plugin.json 后应失效并为 3: %+v", info)
	}
	opens.Store(0)
	if info := cache.Inspect(server); info == nil || info.Plugins != 3 || opens.Load() != 0 {
		t.Fatalf("子目录插件未变时应命中缓存: %+v opens=%d", info, opens.Load())
	}
	if err := os.Remove(metaPath); err != nil {
		t.Fatal(err)
	}
	if info := cache.Inspect(server); info == nil || info.Plugins != 2 {
		t.Fatalf("删除 mcdreforged.plugin.json 后应失效并回到 2: %+v", info)
	}

	// 6. 修改与删除 config.yml 应失效。
	writeFile(t, cfgPath, "working_directory: server\nstart_command: java -jar paper.jar\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n")
	bump3 := bump2.Add(2 * time.Second)
	_ = os.Chtimes(cfgPath, bump3, bump3)
	if info := cache.Inspect(server); info == nil || info.Handler != "bukkit_handler" {
		t.Fatalf("修改 config.yml 后应失效并反映新 handler: %+v", info)
	}

	// 7. 并发读与修改安全。
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = cache.Inspect(server)
			}
		}()
	}
	wg.Wait()

	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if info := cache.Inspect(server); info != nil {
		t.Fatalf("删除 config.yml 后应失效并返回 nil: %+v", info)
	}
}

func TestMCDRTOCTOUCachePollution(t *testing.T) {
	var opens atomic.Int32
	oldHook := readHook
	t.Cleanup(func() { readHook = oldHook })

	cache := NewCache()
	root := t.TempDir()
	server := filepath.Join(root, "server")
	if err := os.MkdirAll(server, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "config.yml")
	writeFile(t, cfgPath, "working_directory: server\nstart_command: a\nplugin_directories: plugins\nhandler: old_handler\n")

	// 在 os.Lstat 与 os.Open 之间把 config.yml 原子替换（旧文件改名移走、同名写入新文件）。
	replaced := false
	readHook = func() {
		opens.Add(1)
		if !replaced {
			replaced = true
			if err := os.Rename(cfgPath, cfgPath+".old"); err != nil {
				t.Fatal(err)
			}
			writeFile(t, cfgPath, "working_directory: server\nstart_command: b\nplugin_directories: plugins\nhandler: new_handler\n")
		}
	}

	// 当次：SameFile 不符，不读、不进缓存。
	if info := cache.Inspect(server); info != nil {
		t.Fatalf("打开瞬间被替换时当次应返回 nil，实际 %+v", info)
	}

	// 紧接着下一次：新文件未再改动，也必须重新读盘并认出替换后的内容（不能命中上一次的失败结果）。
	opens.Store(0)
	info := cache.Inspect(server)
	if info == nil || info.Where != WhereParent || info.Handler != "new_handler" {
		t.Fatalf("替换后下一次应读出新文件，实际 %+v", info)
	}
	if opens.Load() == 0 {
		t.Fatal("替换后下一次应重新打开文件，而不是命中缓存")
	}

	// 再下一次：这回的正常结果已进缓存。
	opens.Store(0)
	if info := cache.Inspect(server); info == nil || info.Handler != "new_handler" || opens.Load() != 0 {
		t.Fatalf("新文件未变时应命中缓存: %+v opens=%d", info, opens.Load())
	}
}
