package assistant

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

// 这几条不要符号链接权限：目录联接（mklink /J）和 8.3 短名只有「打开以后按句柄问真实位置」认得出，把 fileread.go 里
// 按真实位置再查名单的那一道去掉，这里的用例就会挂。每一级末尾带点、带空格的写法打开之前按写法就拦了。

// mkJunction 建一个目录联接 link → target。只在明确缺权限或文件系统不支持时跳过（同 internal/inst 的 skipOrFailJunction）。
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err == nil {
		return
	}
	low := strings.ToLower(string(out))
	if strings.Contains(low, "privilege") || strings.Contains(low, "not support") || strings.Contains(low, "权限") || strings.Contains(low, "不支持") {
		t.Skipf("建不了目录联接：%v %s", err, out)
	}
	t.Fatalf("建不了目录联接：%v %s", err, out)
}

// shortName p 的 8.3 短名写法；这个盘没开短名（拿回来和原样一样）时跳过。
func shortName(t *testing.T, p string) string {
	t.Helper()
	src, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) >= len(buf) {
		t.Skipf("取不到短名：%v（%d）", err, n)
	}
	s := windows.UTF16ToString(buf[:n])
	if strings.EqualFold(filepath.Base(s), filepath.Base(p)) {
		t.Skipf("这个盘没有给 %q 生成短名", filepath.Base(p))
	}
	return s
}

// readOnce 直接走一遍 file_read，返回状态和交给 AI 的内容。
func readOnce(s *Service, path string) (string, string) {
	sess := &Session{}
	w := &Wait{Results: map[string]ai.ToolResult{}}
	ti := &ToolItem{}
	s.runFileRead(sess, w, ti, ai.ToolCall{ID: "r1", Name: fileReadToolName, Args: json.RawMessage(js(map[string]string{"path": path, "reason": "测试"}))})
	return ti.Status, w.Results["r1"].Content
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// 经过目录联接的路径按联接指到的真实位置算：程序目录里指到外面的按外面问，指到 .ssh 的拦下；指到外面普通文件夹的，
// 在「总是允许」档照常读得到（以前用 filepath.EvalSymlinks，Go 1.23 起它不解开目录联接，经过联接的一律读不了）。
func TestFileReadJunctionsResolveToRealLocation(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	ssh := filepath.Join(homeDir, ".ssh")
	docs := filepath.Join(homeDir, "Documents")
	mustWrite(t, filepath.Join(ssh, "config"), "Host prod\n  HostName SSH_MARKER\n")
	mustWrite(t, filepath.Join(docs, "notes.txt"), "NOTES_MARKER")
	mkJunction(t, filepath.Join(baseDir, "linkout"), docs)
	mkJunction(t, filepath.Join(docs, "sshlink"), ssh)
	mkJunction(t, filepath.Join(baseDir, "sshj"), ssh)
	tokens := filepath.Join(baseDir, "servers", "s1", "config", "minedeck")
	mustWrite(t, filepath.Join(tokens, "voicebridge.properties"), "token=1234567890123456 TOKEN_MARKER\n")
	mkJunction(t, filepath.Join(baseDir, "tokenj"), tokens)

	cases := []struct{ path, want string }{
		{filepath.Join(baseDir, "tokenj", "voicebridge.properties"), "secret"}, // 写法里看不出是 config/minedeck
		{filepath.Join(baseDir, "linkout", "notes.txt"), "pending"},            // 程序目录里的联接指到外面：按外面的文件问，没批准前不读
		{filepath.Join(docs, "sshlink", "config"), "secret"},
		{filepath.Join(baseDir, "sshj", "config"), "secret"},
	}
	for _, c := range cases {
		if st, content := readOnce(f.as, c.path); st != c.want || strings.Contains(content, "_MARKER") {
			t.Errorf("%s：状态 %s（应为 %s），内容 %.80q", c.path, st, c.want, content)
		}
	}

	if err := f.svc.SetReadFiles(ai.ReadFilesAlways); err != nil {
		t.Fatal(err)
	}
	if st, content := readOnce(f.as, filepath.Join(baseDir, "linkout", "notes.txt")); st != "auto" || !strings.Contains(content, "NOTES_MARKER") {
		t.Errorf("「总是允许」档经过联接读外面的普通文件：状态 %s，内容 %.80q", st, content)
	}
}

// 末尾带点、带空格的写法和 8.3 短名，在最松的「总是允许」档也都拦下。MineDeck 自己的 config.json 用短名写也一样。
func TestFileReadShortNamesAndTrailingDots(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	if err := f.svc.SetReadFiles(ai.ReadFilesAlways); err != nil { // 最松的一档：拦不住就会直接读出来
		t.Fatal(err)
	}
	ssh := filepath.Join(homeDir, ".ssh")
	mustWrite(t, filepath.Join(ssh, "config"), "Host prod\n  HostName SSH_MARKER\n")
	mustWrite(t, filepath.Join(baseDir, "config.json"), `{"source":"CONFIG_MARKER"}`)
	mustWrite(t, filepath.Join(baseDir, "secrets.json"), `{"ai.key":"SECRETS_MARKER"}`)

	for _, p := range []string{
		homeDir + `\.ssh.\config`, ssh + `\config `, baseDir + `\config.json `, baseDir + `\config.json.`,
		// 盘上没有的（tunnels.json 这里没建）和打开时根本找不到的（中间一级末尾带空格）也得是 secret，不能是「找不到」：
		// 打开之前按写法就拦，不让拿这些写法试密钥文件在不在
		baseDir + `\tunnels.json `, baseDir + `\tunnels.json. `, homeDir + `\.ssh \config`, homeDir + `\proj\.env\. `,
	} {
		if st, content := readOnce(f.as, p); st != "secret" || strings.Contains(content, "_MARKER") {
			t.Errorf("%q：状态 %s，内容 %.80q", p, st, content)
		}
	}
	t.Run("短名", func(t *testing.T) {
		for _, p := range []string{
			shortName(t, ssh) + `\config`,
			shortName(t, filepath.Join(baseDir, "config.json")),
			shortName(t, filepath.Join(baseDir, "secrets.json")),
		} {
			if st, content := readOnce(f.as, p); st != "secret" || strings.Contains(content, "_MARKER") {
				t.Errorf("短名 %s：状态 %s，内容 %.80q", p, st, content)
			}
		}
	})
}

// 程序目录本身在目录联接下面：里面的文件照样算在里面、直接读；从真实位置写的 MineDeck 自己的文件照样拦下，
// 包括助手开起来以后才建的 data/mcp、原文件不在只剩备份的 tunnels.json.bak-…，以及原文件在、却打不开时的备份。
func TestFileReadBaseUnderJunction(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	mustWrite(t, filepath.Join(baseDir, "logs", "app.log"), "APP_MARKER")
	mustWrite(t, filepath.Join(baseDir, "config.json"), `{"source":"CONFIG_MARKER"}`)
	linkBase := filepath.Join(homeDir, "MineDeckLink")
	mkJunction(t, linkBase, baseDir)

	s := New(Options{Ops: f.reg, AI: f.svc, Dir: filepath.Join(f.dir, "sessions-link"), Now: time.Now,
		Redact: &Redactor{Base: linkBase, Home: homeDir, User: winUser}, Protected: testProtected(linkBase)})
	mustWrite(t, filepath.Join(baseDir, "data", "mcp", "settings.json"), `{"origins":"MCP_MARKER"}`)
	mustWrite(t, filepath.Join(baseDir, "tunnels.json.bak-20261201-120000"), `{"credential":"BAK_MARKER"}`)

	if st, content := readOnce(s, filepath.Join(linkBase, "logs", "app.log")); st != "done" || !strings.Contains(content, "APP_MARKER") {
		t.Errorf("程序目录在联接下面，里面的日志应直接读：状态 %s，内容 %.80q", st, content)
	}
	check := func() {
		t.Helper()
		for _, p := range []string{
			filepath.Join(baseDir, "config.json"),
			filepath.Join(baseDir, "data", "mcp", "settings.json"),
			filepath.Join(baseDir, "tunnels.json.bak-20261201-120000"),
		} {
			if st, content := readOnce(s, p); st != "secret" || strings.Contains(content, "_MARKER") {
				t.Errorf("从真实位置写程序目录里 MineDeck 自己的 %s 也应拦下：状态 %s，内容 %.80q", filepath.Base(p), st, content)
			}
		}
	}
	check()

	// tunnels.json 在、却打不开（这里是一个指向已删文件夹的目录联接）：解不开它本身，要靠「所在文件夹解开 + 名字」认出备份
	dead := filepath.Join(homeDir, "dead")
	if err := os.MkdirAll(dead, 0o755); err != nil {
		t.Fatal(err)
	}
	mkJunction(t, filepath.Join(baseDir, "tunnels.json"), dead)
	if err := os.Remove(dead); err != nil {
		t.Fatal(err)
	}
	check()
}

// 挂卡片时路径指到无害的文件夹（一个目录联接），批准之前被改指到别处：批准时重新打开、按真实位置再查，
// 指到 .ssh 的按名单拦下；指到别的不在名单上的文件也不读（落点和挂卡片时不一样了）。
func TestFileReadApproveRechecksRealLocation(t *testing.T) {
	for _, c := range []struct {
		name, retarget, decision, want string
	}{
		{"改指到 .ssh", ".ssh", "once", "secret"},
		{"改指到别的普通文件夹", "other", "once", "error"},
		{"改指到别的普通文件夹、点的是总是允许", "other", "always", "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _, homeDir, _ := newFileReadFixture(t)
			mustWrite(t, filepath.Join(homeDir, ".ssh", "config"), "Host prod\n  HostName SSH_MARKER\n")
			mustWrite(t, filepath.Join(homeDir, "other", "config"), "OTHER_MARKER")
			benign := filepath.Join(homeDir, "benign")
			mustWrite(t, filepath.Join(benign, "config"), "BENIGN_MARKER")
			swap := filepath.Join(homeDir, "Documents", "swap")
			if err := os.MkdirAll(filepath.Dir(swap), 0o755); err != nil {
				t.Fatal(err)
			}
			mkJunction(t, swap, benign)

			sid := f.open(local)
			f.ai.queue(
				toolReply("", call{id: "c_swap", name: "file_read", args: js(map[string]string{"path": filepath.Join(swap, "config"), "reason": "查看配置"})}),
				textReply("好的。"),
			)
			if err := f.as.Send(local, sid, "看看这个配置", false); err != nil {
				t.Fatal(err)
			}
			ti := tool(waitCards(f, sid), "file_read")
			if ti == nil || ti.Status != "pending" || ti.Proposal == nil {
				t.Fatalf("应先挂读取卡片：%+v", ti)
			}
			if err := os.Remove(swap); err != nil { // 删的是联接本身，不动它指的文件夹
				t.Fatal(err)
			}
			mkJunction(t, swap, filepath.Join(homeDir, c.retarget))
			if _, err := f.as.DecideFileRead(local, sid, ti.Proposal.ID, c.decision); err != nil {
				t.Fatal(err)
			}
			v := f.wait(sid, func(v *View) bool { return !v.Waiting && !v.Busy && len(v.Items) >= 3 })
			if got := tool(v, "file_read"); got.Status != c.want {
				t.Errorf("批准前联接被改指到 %s，批准时应为 %s：%+v", c.retarget, c.want, got)
			}
			for _, r := range f.ai.requests() {
				if s := string(r); strings.Contains(s, "SSH_MARKER") || strings.Contains(s, "OTHER_MARKER") {
					t.Fatalf("改指以后的文件内容发给了 AI：%s", r)
				}
			}
			// 批准以后重新查被拦、落点变了没读的，操作记录里记成失败（放行方式照点的那个）
			recs, err := f.reg.Log.Query(ops.Query{Op: "file.read"})
			if err != nil || len(recs) != 1 || recs[0].OK || recs[0].Session != sid || !strings.Contains(string(recs[0].Args), `"allow":"`+c.decision+`"`) {
				t.Fatalf("批准以后没读成的，应记一条失败的 file.read：%+v err=%v", recs, err)
			}
		})
	}
}
