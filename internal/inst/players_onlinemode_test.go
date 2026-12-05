package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 服务器停着时手动加白名单、管理员、封禁，UUID 按服务端实际用的正版验证设置算：同一项写了几行认最后一行，没写算正版
// （serverOnlineMode，和导入时写初始白名单同一个读法）；server.properties 还没有时照原来按离线算。
// 以前这里认第一行、没写当离线：正版服的名单里写进离线 UUID，玩家进不去，管理员、封禁也对不上人。
func TestPlayerActionUUIDFollowsServerOnlineMode(t *testing.T) {
	hits := stubMojang(t, map[string]string{"Alice": aliceOnline})
	offline := offlineUUID("Alice")
	cases := []struct {
		name   string
		props  string // 写进 server.properties 的内容；noProps 表示没有这个文件
		online bool
	}{
		{"没写 online-mode：服务端默认正版", "motd=hello\nserver-port=25565\n", true},
		{"先 true 后 false：服务端认最后一行", "online-mode=true\nmotd=hello\nonline-mode=false\n", false},
		{"先 false 后 true：服务端认最后一行", "online-mode=false\nmotd=hello\nonline-mode=true\n", true},
		{"大写、等号两边有空格", "online-mode =  TRUE\n", true},
		{"写明离线", "online-mode=false\n", false},
		{"空文件：服务端全按默认", "", true},
		{"还没有 server.properties：照原来按离线算", noProps, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.props != noProps {
				if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(c.props), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			m := newTestManagerWithInstance(t, "s1", dir)
			want, wantHits := offline, int32(0)
			if c.online {
				want, wantHits = aliceOnline, 3
			}
			before := hits.Load()
			for _, a := range []struct{ action, file string }{
				{"whitelist-add", "whitelist.json"}, {"op", "ops.json"}, {"ban", "banned-players.json"},
			} {
				if err := m.PlayerAction("s1", a.action, "Alice"); err != nil {
					t.Fatalf("%s：%v", a.action, err)
				}
				if got := uuidIn(t, filepath.Join(dir, a.file), "Alice"); got != want {
					t.Errorf("%s 写进 %s 的 UUID 是 %q，应为 %q", a.action, a.file, got, want)
				}
			}
			if n := hits.Load() - before; n != wantHits {
				t.Errorf("问了 Mojang %d 次，应为 %d 次", n, wantHits)
			}
		})
	}
}

// noProps 用例里表示「没有 server.properties」（空串是空文件）。
const noProps = "\x00没有这个文件"

// uuidIn 名单文件里这个玩家的 UUID；没有这个人时用例失败。
func uuidIn(t *testing.T, path, name string) string {
	t.Helper()
	for _, e := range readPlayerFile(path) {
		if strings.EqualFold(e.Name, name) {
			return e.UUID
		}
	}
	t.Fatalf("%s 里没有 %s", filepath.Base(path), name)
	return ""
}
