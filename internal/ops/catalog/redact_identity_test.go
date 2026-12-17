package catalog

import (
	"errors"
	"testing"

	"minedeck/internal/assistant"
)

// 脱敏要认的用户名、计算机名按系统取：Windows 上照旧 USERNAME、COMPUTERNAME；Linux 上 USER（没有再看 LOGNAME）和主机名，
// 主机名太普通的（换了会把正文换坏）、localhost 不收。
func TestRedactIdentityByOS(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	host := func(h string) func() (string, error) { return func() (string, error) { return h, nil } }
	winEnv := env(map[string]string{"USERNAME": "Alice", "COMPUTERNAME": "DESKTOP-7QK2", "USER": "x", "LOGNAME": "y"})
	if u, c := redactIdentity("windows", winEnv, host("ignored-01")); u != "Alice" || c != "DESKTOP-7QK2" {
		t.Errorf("Windows：%q %q", u, c)
	}
	cases := []struct {
		env        map[string]string
		host       string
		user, comp string
	}{
		{map[string]string{"USER": "minedeck", "LOGNAME": "other"}, "vps-tokyo-01", "minedeck", "vps-tokyo-01"},
		{map[string]string{"LOGNAME": "alice"}, "VM-0-5-ubuntu", "alice", "VM-0-5-ubuntu"},
		{map[string]string{"USER": "minedeck"}, "minecraft", "minedeck", ""}, // 普通词：会把 net.minecraft.server 换坏，不收
		{map[string]string{"USER": "minedeck"}, "ubuntu", "minedeck", ""},    // 同上（Ubuntu 22.04）
		{map[string]string{"USER": "minedeck"}, "localhost", "minedeck", ""}, // localhost 不收
		{map[string]string{"USER": "minedeck"}, "localhost.localdomain", "minedeck", ""},
		{map[string]string{"USER": "minedeck"}, "mc1", "minedeck", ""},      // 太短
		{map[string]string{"USER": "minedeck"}, "2026", "minedeck", ""},     // 纯数字：会把日志里的年份换掉，不收
		{map[string]string{"USER": "minedeck"}, "10-0-0-5", "minedeck", ""}, // 只有数字和连字符，同上
		{map[string]string{"USER": "minedeck"}, "node7", "minedeck", "node7"},
	}
	for _, c := range cases {
		u, comp := redactIdentity("linux", env(c.env), host(c.host))
		if u != c.user || comp != c.comp {
			t.Errorf("Linux %v %q：得到 %q %q，应为 %q %q", c.env, c.host, u, comp, c.user, c.comp)
		}
	}
	if _, comp := redactIdentity("linux", env(nil), func() (string, error) { return "", errors.New("no") }); comp != "" {
		t.Errorf("取不到主机名时应为空：%q", comp)
	}

	// 收下的主机名进脱敏以后真的被换掉；没收的普通词不动正文。
	// 路径里的用户名靠主目录整段换（/home/alice）和 /home/<用户>/ 的正则换（/home/bob），不靠取到的 USER：
	// User 不参与正文替换，主目录以外的路径里出现的用户名（/srv/alice）照现在的做法不换（按路径分段换还没做，记在待办）
	u, comp := redactIdentity("linux", env(map[string]string{"USER": "alice"}), host("vps-tokyo-01"))
	r := &assistant.Redactor{Base: "/var/lib/minedeck", Home: "/home/alice", User: u, Computer: comp}
	in := "/home/alice/mods /home/bob/x 在 vps-tokyo-01 上 HOSTNAME=vps-tokyo-01 /var/lib/minedeck/servers/s1 net.minecraft.server.Main /srv/alice/server"
	want := "<用户目录>/mods /home/<用户名>/x 在 <计算机名> 上 HOSTNAME=<计算机名> <程序目录>/servers/s1 net.minecraft.server.Main /srv/alice/server"
	if got := r.Text(in); got != want {
		t.Errorf("Linux 的脱敏：\n得到 %q\n应为 %q", got, want)
	}
}

// Linux 上压根做不了的「仅本机」操作（选文件夹、打开文件夹这类）：从别的设备调时也说不支持，同本机调时；别的系统照旧。
func TestUnsupportedOnLinuxMsg(t *testing.T) {
	if got := unsupportedOnLinuxMsgFor("windows", "打开文件夹仅支持在本机操作", "打开文件夹"); got != "打开文件夹仅支持在本机操作" {
		t.Errorf("Windows 上应原样：%q", got)
	}
	want := "Linux 无界面服务端模式不支持「打开文件夹」"
	if got := unsupportedOnLinuxMsgFor("linux", "打开文件夹仅支持在本机操作", "打开文件夹"); got != want {
		t.Errorf("Linux：%q", got)
	}
	if err := headlessUnsupportedErr("打开文件夹"); err == nil || err.Error() != want {
		t.Errorf("本机调时的说法应一致：%v", err)
	}
}
