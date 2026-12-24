package catalog

// beta.3 第一层：可用性走查整改 P0（R01、R02、R03、U30）在服务器列表和新建参数上的样子。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

// 服务器列表：代理端的连接端口读它自己的配置（port 仍是旧的 25565）；接管来的服务器带上移出后会留下的文件；没失败过时没有 lastStartError。
func TestSummaryConnectPortAndLeftovers(t *testing.T) {
	dir := t.TempDir()
	scriptName, scriptBak := testRunScript(), testRunScriptBackup()
	for name, body := range map[string]string{"velocity.toml": "bind = \"0.0.0.0:25590\"\n", scriptName: "x", scriptBak: "old"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	px := &inst.Instance{Settings: inst.Settings{Name: "代理", Core: mcsrc.CoreVelocity, Adopted: true, LaunchTarget: "jar:server.jar"}, Dir: dir}
	s := summarize(px)
	if s.ConnectPort != 25590 || s.Port != 25565 {
		t.Fatalf("代理端：connectPort=%d port=%d", s.ConnectPort, s.Port)
	}
	if strings.Join(s.MineDeckFiles, ",") != scriptName+","+scriptBak {
		t.Fatalf("接管来的服务器留下的文件：%q", s.MineDeckFiles)
	}
	b, _ := json.Marshal(s)
	wantMDFiles := `"mdFiles":["` + scriptName + `","` + scriptBak + `"]`
	if !strings.Contains(string(b), `"connectPort":25590`) || !strings.Contains(string(b), wantMDFiles) || strings.Contains(string(b), "lastStartError") {
		t.Fatalf("JSON：%s", b)
	}
	// 游戏服务器：connectPort 就是 server-port；不是接管来的没有 mdFiles
	gdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(gdir, "server.properties"), []byte("server-port=25571\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := summarize(&inst.Instance{Settings: inst.Settings{Name: "游戏服", Core: mcsrc.CorePaper}, Dir: gdir})
	if g.ConnectPort != 25571 || g.Port != 25571 || g.MineDeckFiles != nil {
		t.Fatalf("游戏服务器：%+v", g)
	}
}

// 服务器列表：代理端的人数上限读它自己的主配置，不拿游戏服务器的默认值 20 充数；还没有配置、没写、写得不像数字时是 0（界面只显示在线人数）。
func TestSummaryProxyMaxPlayers(t *testing.T) {
	const velocity = "# show-max-players = 7\nbind = \"0.0.0.0:25565\"\n\nshow-max-players = 88\n\n[servers]\nlobby = \"127.0.0.1:30066\"\n"
	const waterfall = "player_limit: -1\nlisteners:\n- query_port: 25577\n  host: 0.0.0.0:25577\n  max_players: 33\n  tab_size: 60\n"
	cases := []struct {
		name  string
		core  mcsrc.Core
		files map[string]string
		want  int
	}{
		{"Velocity", mcsrc.CoreVelocity, map[string]string{"velocity.toml": velocity}, 88},
		{"Velocity，Windows 换行", mcsrc.CoreVelocity, map[string]string{"velocity.toml": strings.ReplaceAll(velocity, "\n", "\r\n")}, 88},
		{"Velocity 还没启动过", mcsrc.CoreVelocity, nil, 0},
		{"Velocity 没写这一项", mcsrc.CoreVelocity, map[string]string{"velocity.toml": "bind = \"0.0.0.0:25565\"\n"}, 0},
		{"Velocity 写得不像数字", mcsrc.CoreVelocity, map[string]string{"velocity.toml": "show-max-players = \"很多\"\n"}, 0},
		{"Velocity 只是以数字开头", mcsrc.CoreVelocity, map[string]string{"velocity.toml": "show-max-players = 20-50\n"}, 0},
		{"Velocity 带下划线和行尾注释", mcsrc.CoreVelocity, map[string]string{"velocity.toml": "show-max-players = 1_000 # 上限\r\n"}, 1000},
		{"Waterfall 只看 listeners 下面的", mcsrc.CoreWaterfall, map[string]string{"config.yml": "max_players: 100\n" + waterfall}, 33},
		{"Waterfall", mcsrc.CoreWaterfall, map[string]string{"config.yml": waterfall}, 33},
		{"Waterfall 不看 velocity.toml", mcsrc.CoreWaterfall, map[string]string{"velocity.toml": velocity}, 0},
		{"文件夹里有留下的 server.properties", mcsrc.CoreVelocity, map[string]string{"velocity.toml": velocity, "server.properties": "max-players=5\n"}, 88},
		{"游戏服务器照旧", mcsrc.CorePaper, map[string]string{"server.properties": "max-players=5\n", "velocity.toml": velocity}, 5},
		{"游戏服务器没写时按默认", mcsrc.CorePaper, nil, 20},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		for name, body := range tc.files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := summarize(&inst.Instance{Settings: inst.Settings{Name: "服", Core: tc.core}, Dir: dir}).MaxPlayers; got != tc.want {
			t.Errorf("%s：人数上限 %d，应为 %d", tc.name, got, tc.want)
		}
	}
}

// 新建、导入整合包的参数里都有白名单开关（导入整合包的参数表是从新建那份里挑的，漏挑了就没有说明）。
func TestCreateAndImportParamsHaveWhitelist(t *testing.T) {
	if createParams["whitelist"] == nil {
		t.Fatal("新建的参数里应有 whitelist")
	}
	reg, _ := newCatalog(t)
	for _, op := range []string{"instance.create", "instance.import"} {
		if o := reg.Op(op); o == nil || o.Params == nil || o.Params.Properties["whitelist"] == nil {
			t.Fatalf("%s 的参数里应有 whitelist", op)
		}
	}
}

// 服务器列表的 forwardingSecret：文件夹根下有转发密钥文件时为 true，不分核心（导出交接包时不分核心都会带上它），
// 本机、局域网、远程管理员看到的一样，只有一个是与否，不带文件名和内容；没有这个文件、同名的是文件夹的，这一项不出现。
func TestListForwardingSecret(t *testing.T) {
	reg, _, dirs := newFilesCatalog(t)
	list := func(c ops.Caller) (map[string]map[string]any, string) {
		t.Helper()
		res, err := reg.Do(context.Background(), c, "instance.list", nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		var all []map[string]any
		if err := json.Unmarshal(b, &all); err != nil {
			t.Fatal(err)
		}
		out := map[string]map[string]any{}
		for _, s := range all {
			out[s["name"].(string)] = s
		}
		return out, string(b)
	}
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if got, _ := list(local); got["生存服"]["forwardingSecret"] != nil {
		t.Errorf("Paper 没有这个文件时不该有这一项：%v", got["生存服"]["forwardingSecret"])
	}
	// 接管、换过核心的服务器里留着这份文件的
	if err := os.WriteFile(filepath.Join(dirs["生存服"], "forwarding.secret"), []byte("paper-side-value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]ops.Caller{"本机": local, "局域网": fmLAN, "远程管理员": {Source: ops.SrcLAN, Actor: "198.51.100.10", SessionID: "s-rem", RemoteAdmin: true}} {
		got, raw := list(c)
		for _, name := range []string{"大厅", "生存服"} { // Velocity、Paper
			if got[name]["forwardingSecret"] != true {
				t.Errorf("%s：「%s」有转发密钥文件时应为 true：%v", who, name, got[name]["forwardingSecret"])
			}
		}
		for _, leak := range []string{"root-secret-value", "paper-side-value", "forwarding.secret"} {
			if strings.Contains(raw, leak) {
				t.Errorf("%s：列表里不该出现 %q", who, leak)
			}
		}
	}
	secret := filepath.Join(dirs["大厅"], "forwarding.secret")
	if err := os.Remove(secret); err != nil {
		t.Fatal(err)
	}
	if got, _ := list(local); got["大厅"]["forwardingSecret"] != nil {
		t.Errorf("没有这个文件时不该有这一项：%v", got["大厅"]["forwardingSecret"])
	}
	if err := os.Mkdir(secret, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := list(local); got["大厅"]["forwardingSecret"] != nil {
		t.Errorf("同名的是文件夹时不该有这一项：%v", got["大厅"]["forwardingSecret"])
	}
}
