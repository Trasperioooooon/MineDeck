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
)

// 这几条不要符号链接权限：目录联接（mklink /J）、8.3 短名、末尾带点的写法。读本机文件靠「打开以后按句柄问真实位置」认这些写法，
// 把 fileread.go 里按真实位置再查名单的那一道去掉，这里的用例就会挂。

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
	if err != nil || n == 0 {
		t.Skipf("取不到短名：%v", err)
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

	cases := []struct{ path, want string }{
		{filepath.Join(baseDir, "linkout", "notes.txt"), "pending"}, // 程序目录里的联接指到外面：按外面的文件问
		{filepath.Join(docs, "sshlink", "config"), "secret"},
		{filepath.Join(baseDir, "sshj", "config"), "secret"},
	}
	for _, c := range cases {
		if st, content := readOnce(f.as, c.path); st != c.want || strings.Contains(content, "SSH_MARKER") {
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

// 8.3 短名、目录名末尾带点：按写法认不出，打开以后按真实位置认得出。MineDeck 自己的 config.json 用短名写也一样拦下。
func TestFileReadShortNamesAndTrailingDots(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	if err := f.svc.SetReadFiles(ai.ReadFilesAlways); err != nil { // 最松的一档：拦不住就会直接读出来
		t.Fatal(err)
	}
	ssh := filepath.Join(homeDir, ".ssh")
	mustWrite(t, filepath.Join(ssh, "config"), "Host prod\n  HostName SSH_MARKER\n")
	mustWrite(t, filepath.Join(baseDir, "config.json"), `{"source":"CONFIG_MARKER"}`)
	mustWrite(t, filepath.Join(baseDir, "secrets.json"), `{"ai.key":"SECRETS_MARKER"}`)

	if st, content := readOnce(f.as, homeDir+`\.ssh.\config`); st != "secret" || strings.Contains(content, "SSH_MARKER") {
		t.Errorf("目录名末尾带点的 .ssh：状态 %s，内容 %.80q", st, content)
	}
	for _, p := range []string{
		shortName(t, ssh) + `\config`,
		shortName(t, filepath.Join(baseDir, "config.json")),
		shortName(t, filepath.Join(baseDir, "secrets.json")),
	} {
		st, content := readOnce(f.as, p)
		if st != "secret" || strings.Contains(content, "_MARKER") {
			t.Errorf("短名 %s：状态 %s，内容 %.80q", p, st, content)
		}
	}
}

// 程序目录本身在目录联接下面：里面的文件照样算在里面、直接读；从真实位置写的 MineDeck 自己的文件照样拦下。
func TestFileReadBaseUnderJunction(t *testing.T) {
	f, baseDir, homeDir, _ := newFileReadFixture(t)
	mustWrite(t, filepath.Join(baseDir, "logs", "app.log"), "APP_MARKER")
	mustWrite(t, filepath.Join(baseDir, "config.json"), `{"source":"CONFIG_MARKER"}`)
	linkBase := filepath.Join(homeDir, "MineDeckLink")
	mkJunction(t, linkBase, baseDir)

	s := New(Options{Ops: f.reg, AI: f.svc, Dir: filepath.Join(f.dir, "sessions-link"), Now: time.Now,
		Redact: &Redactor{Base: linkBase, Home: homeDir, User: winUser}, Protected: testProtected(linkBase)})
	if st, content := readOnce(s, filepath.Join(linkBase, "logs", "app.log")); st != "done" || !strings.Contains(content, "APP_MARKER") {
		t.Errorf("程序目录在联接下面，里面的日志应直接读：状态 %s，内容 %.80q", st, content)
	}
	if st, content := readOnce(s, filepath.Join(baseDir, "config.json")); st != "secret" || strings.Contains(content, "CONFIG_MARKER") {
		t.Errorf("从真实位置写程序目录里的 config.json 也应拦下：状态 %s，内容 %.80q", st, content)
	}
}

// 挂卡片时是普通的文件夹（这里是指到无害文件夹的联接），批准之前被改成指到 .ssh：批准时重新打开、按真实位置再查，拦下。
func TestFileReadApproveRechecksRealLocation(t *testing.T) {
	f, _, homeDir, _ := newFileReadFixture(t)
	ssh := filepath.Join(homeDir, ".ssh")
	benign := filepath.Join(homeDir, "benign")
	mustWrite(t, filepath.Join(ssh, "config"), "Host prod\n  HostName SSH_MARKER\n")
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
	v := f.wait(sid, func(v *View) bool { return v.Waiting })
	ti := tool(v, "file_read")
	if ti == nil || ti.Status != "pending" {
		t.Fatalf("应先挂读取卡片：%+v", ti)
	}
	if err := os.Remove(swap); err != nil { // 删的是联接本身，不动它指的文件夹
		t.Fatal(err)
	}
	mkJunction(t, swap, ssh)
	if _, err := f.as.DecideFileRead(local, sid, ti.Proposal.ID, "once"); err != nil {
		t.Fatal(err)
	}
	v = f.wait(sid, func(v *View) bool { return !v.Waiting && len(v.Items) >= 3 })
	if got := tool(v, "file_read"); got.Status != "secret" {
		t.Errorf("批准前联接被改指到 .ssh，批准时应拦下：%+v", got)
	}
	for _, r := range f.ai.requests() {
		if strings.Contains(string(r), "SSH_MARKER") {
			t.Fatalf(".ssh/config 的内容发给了 AI：%s", r)
		}
	}
}
