package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 云服务器列表的校验（方案 docs/计划/2026-12-15-云服务器连接-草图说明.md）：名称、连法、网址规范化、
// SSH 各键、公网地址，每条规矩合格和不合格各至少一例。用例都经 AddCloudServer 走，临时程序目录见 tempBase。
func TestCloudServerAddValidate(t *testing.T) {
	absKey, err := filepath.Abs(filepath.Join("somewhere", "id_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	urlOK := CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com:27333"}
	sshOK := CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "password"}
	tests := []struct {
		name    string // 用例说明
		in      CloudServerInput
		wantErr string // 期望错误里包含的文字；空表示应当成功
		check   func(t *testing.T, s CloudServer)
	}{
		{"名称为空", CloudServerInput{Method: "url", URL: "https://example.com"}, "名称", nil},
		{"名称全是空白", CloudServerInput{Name: "   ", Method: "url", URL: "https://example.com"}, "名称", nil},
		{"名称 41 个字符", CloudServerInput{Name: strings.Repeat("服", 41), Method: "url", URL: "https://example.com"}, "名称", nil},
		{"名称 40 个多字节字符可过", CloudServerInput{Name: strings.Repeat("服", 40), Method: "url", URL: "https://example.com"}, "", nil},
		{"名称首尾空白去掉再存", CloudServerInput{Name: "  东京  ", Method: "url", URL: "https://example.com"}, "", func(t *testing.T, s CloudServer) {
			if s.Name != "东京" {
				t.Fatalf("名称应当去掉首尾空白存成「东京」，实际 %q", s.Name)
			}
		}},
		{"连法为空", CloudServerInput{Name: "x", URL: "https://example.com"}, "连接方式", nil},
		{"连法只收 url 和 ssh", CloudServerInput{Name: "x", Method: "ftp", URL: "https://example.com"}, "连接方式", nil},
		{"连法大写不认", CloudServerInput{Name: "x", Method: "URL", URL: "https://example.com"}, "连接方式", nil},
		{"网址连法不填地址", CloudServerInput{Name: "x", Method: "url"}, "地址", nil},
		{"网址只收 http 和 https", CloudServerInput{Name: "x", Method: "url", URL: "ftp://example.com"}, "http", nil},
		{"网址要有主机名", CloudServerInput{Name: "x", Method: "url", URL: "https:///x"}, "主机名", nil},
		{"网址光 scheme 不行", CloudServerInput{Name: "x", Method: "url", URL: "https://"}, "主机名", nil},
		{"网址不带 scheme 不行", CloudServerInput{Name: "x", Method: "url", URL: "example.com"}, "http", nil},
		{"网址不能带用户名密码", CloudServerInput{Name: "x", Method: "url", URL: "https://user:pass@example.com"}, "用户名", nil},
		{"网址不能光带用户名", CloudServerInput{Name: "x", Method: "url", URL: "https://user@example.com"}, "用户名", nil},
		{"网址不能带查询", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com/?a=1"}, "查询", nil},
		{"网址不能光带问号", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com?"}, "查询", nil},
		{"网址不能带片段", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com/#f"}, "片段", nil},
		{"网址不能光带井号", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com/#"}, "片段", nil},
		{"网址不能带空标签主机名", CloudServerInput{Name: "x", Method: "url", URL: "https://mc..example.com"}, "主机名", nil},
		{"网址不能带非法连字符主机名", CloudServerInput{Name: "x", Method: "url", URL: "https://-bad.example.com"}, "主机名", nil},
		{"网址不能带无效 IPv4 主机名", CloudServerInput{Name: "x", Method: "url", URL: "https://999.999.999.999"}, "主机名", nil},
		{"网址不能带空端口冒号", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com:/"}, "端口", nil},
		{"网址不能带无效 IPv6 主机名", CloudServerInput{Name: "x", Method: "url", URL: "https://[not-ipv6]:27333"}, "地址", nil},
		{"网址不能带路径", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com/path"}, "路径", nil},
		{"网址路径只允许斜杠", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com//"}, "路径", nil},
		{"网址端口要 1 到 65535", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com:0/"}, "端口", nil},
		{"网址端口不能超 65535", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com:99999/"}, "端口", nil},
		{"网址规范化：大写主机和默认端口去掉", CloudServerInput{Name: "x", Method: "url", URL: "https://Example.COM:443/"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "https://example.com" {
				t.Fatalf("应当存成 https://example.com，实际 %q", s.URL)
			}
		}},
		{"网址规范化：http 默认端口去掉", CloudServerInput{Name: "x", Method: "url", URL: "http://example.com:80/"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "http://example.com" {
				t.Fatalf("应当存成 http://example.com，实际 %q", s.URL)
			}
		}},
		{"网址规范化：非默认端口原样", CloudServerInput{Name: "x", Method: "url", URL: "http://1.2.3.4:27333"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "http://1.2.3.4:27333" {
				t.Fatalf("应当原样存 http://1.2.3.4:27333，实际 %q", s.URL)
			}
		}},
		{"网址规范化：scheme 大写也规范化", CloudServerInput{Name: "x", Method: "url", URL: "HTTPS://EXAMPLE.COM/"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "https://example.com" {
				t.Fatalf("应当存成 https://example.com，实际 %q", s.URL)
			}
		}},
		{"网址 IPv6 能用", CloudServerInput{Name: "x", Method: "url", URL: "https://[::1]:27333"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "https://[::1]:27333" {
				t.Fatalf("应当存成 https://[::1]:27333，实际 %q", s.URL)
			}
		}},
		{"网址 IPv6 默认端口去掉", CloudServerInput{Name: "x", Method: "url", URL: "https://[::1]:443/"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "https://[::1]" {
				t.Fatalf("应当存成 https://[::1]，实际 %q", s.URL)
			}
		}},
		{"网址连法存的时候 SSH 那几个键清空", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", SSHHost: "192.0.2.10", SSHPort: 22, SSHUser: "root", SSHAuth: "key", SSHKeyPath: absKey}, "", func(t *testing.T, s CloudServer) {
			if s.SSHHost != "" || s.SSHPort != 0 || s.SSHUser != "" || s.SSHAuth != "" || s.SSHKeyPath != "" || s.SSHHostKey != "" {
				t.Fatalf("网址连法不应当存 SSH 的键：%+v", s)
			}
		}},
		{"SSH 连法不填主机", CloudServerInput{Name: "x", Method: "ssh", SSHUser: "root", SSHAuth: "password"}, "主机", nil},
		{"SSH 主机不能含空白", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "bad host", SSHUser: "root", SSHAuth: "password"}, "主机", nil},
		{"SSH 主机不能含 @", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "root@192.0.2.10", SSHUser: "root", SSHAuth: "password"}, "主机", nil},
		{"SSH 主机不能含 /", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10/x", SSHUser: "root", SSHAuth: "password"}, "主机", nil},
		{"SSH 主机不能带端口", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "example.com:22", SSHUser: "root", SSHAuth: "password"}, "端口", nil},
		{"SSH 主机 IPv6 不带方括号", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "[::1]", SSHUser: "root", SSHAuth: "password"}, "方括号", nil},
		{"SSH 主机 IPv6 字面量可过", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "::1", SSHUser: "root", SSHAuth: "password"}, "", func(t *testing.T, s CloudServer) {
			if s.SSHHost != "::1" {
				t.Fatalf("IPv6 主机应当不带方括号存成 ::1，实际 %q", s.SSHHost)
			}
		}},
		{"SSH 端口不填按 22 存", sshOK, "", func(t *testing.T, s CloudServer) {
			if s.SSHPort != 22 {
				t.Fatalf("端口没填应当存 22，实际 %d", s.SSHPort)
			}
		}},
		{"SSH 端口可过", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHPort: 2222, SSHUser: "root", SSHAuth: "password"}, "", func(t *testing.T, s CloudServer) {
			if s.SSHPort != 2222 {
				t.Fatalf("端口应当存 2222，实际 %d", s.SSHPort)
			}
		}},
		{"SSH 端口不能超 65535", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHPort: 65536, SSHUser: "root", SSHAuth: "password"}, "端口", nil},
		{"SSH 端口不能是负数", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHPort: -1, SSHUser: "root", SSHAuth: "password"}, "端口", nil},
		{"SSH 连法不填用户名", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHAuth: "password"}, "用户名", nil},
		{"SSH 用户名不能含空白", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root x", SSHAuth: "password"}, "用户名", nil},
		{"SSH 用户名不能含 @", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root@x", SSHAuth: "password"}, "用户名", nil},
		{"SSH 用户名不能含 :", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root:x", SSHAuth: "password"}, "用户名", nil},
		{"SSH 认证方式只收 key 和 password", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "token"}, "认证方式", nil},
		{"SSH 认证方式不填不行", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root"}, "认证方式", nil},
		{"密钥登录要填私钥路径", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "key"}, "私钥", nil},
		{"私钥路径要绝对路径", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "key", SSHKeyPath: "keys/id_ed25519"}, "绝对路径", nil},
		{"密钥登录绝对路径可过", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "key", SSHKeyPath: absKey}, "", func(t *testing.T, s CloudServer) {
			if s.SSHKeyPath != absKey {
				t.Fatalf("私钥路径应当原样存，实际 %q", s.SSHKeyPath)
			}
		}},
		{"SSH 连法存的时候网址清空", CloudServerInput{Name: "x", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "password", URL: "https://example.com"}, "", func(t *testing.T, s CloudServer) {
			if s.URL != "" || s.CertFingerprint != "" {
				t.Fatalf("SSH 连法不应当存网址和证书指纹：%+v", s)
			}
		}},
		{"公网地址可空", urlOK, "", nil},
		{"公网地址主机名可过", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com"}, "", func(t *testing.T, s CloudServer) {
			if s.PublicAddr != "mc.example.com" {
				t.Fatalf("公网地址应当原样存，实际 %q", s.PublicAddr)
			}
		}},
		{"公网地址带端口可过", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "203.0.113.10:27333"}, "", nil},
		{"公网地址 IPv6 可过", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "2001:db8::1"}, "", nil},
		{"公网地址带端口的 IPv6 可过", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "[2001:db8::1]:25565"}, "", func(t *testing.T, s CloudServer) {
			if s.PublicAddr != "[2001:db8::1]:25565" {
				t.Fatalf("带端口的 IPv6 公网地址应当原样存，实际 %q", s.PublicAddr)
			}
		}},
		{"公网地址不能带查询参数", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com?join=1"}, "公网地址", nil},
		{"公网地址不能带片段", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com#frag"}, "公网地址", nil},
		{"公网地址不能带空标签主机名", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc..example.com"}, "公网地址", nil},
		{"公网地址不能带无效 IPv4", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "999.999.999.999"}, "公网地址", nil},
		{"公网地址端口不能带加号", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com:+25565"}, "端口", nil},
		{"公网地址方括号里只能写 IPv6", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "[example.com]:25565"}, "公网地址", nil},
		{"公网地址带方括号的 IPv6 不带端口不行", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "[2001:db8::1]"}, "公网地址", nil},
		{"公网地址带端口的 IPv6 端口越界不行", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "[2001:db8::1]:99999"}, "端口", nil},
		{"公网地址不能带 scheme", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "https://mc.example.com"}, "公网地址", nil},
		{"公网地址不能带路径", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com/x"}, "公网地址", nil},
		{"公网地址不能含空白", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc .example.com"}, "公网地址", nil},
		{"公网地址端口要数字", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com:abc"}, "端口", nil},
		{"公网地址端口要 1 到 65535", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", PublicAddr: "mc.example.com:99999"}, "端口", nil},
		{"记住密码不传新加按 true", urlOK, "", func(t *testing.T, s CloudServer) {
			if !s.RememberPassword {
				t.Fatal("记住密码没传时新加的应当按 true 存")
			}
		}},
		{"记住密码传 false 照存", CloudServerInput{Name: "x", Method: "url", URL: "https://example.com", RememberPassword: boolPtr(false)}, "", func(t *testing.T, s CloudServer) {
			if s.RememberPassword {
				t.Fatal("记住密码传了 false 应当照存")
			}
		}},
		{"id 是 8 位小写十六进制", urlOK, "", func(t *testing.T, s CloudServer) {
			if len(s.ID) != 8 {
				t.Fatalf("id 应当是 8 位，实际 %q", s.ID)
			}
			for _, c := range s.ID {
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
					t.Fatalf("id 应当是小写十六进制，实际 %q", s.ID)
				}
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tempBase(t)
			s, err := AddCloudServer(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("应当报错含「%s」，实际 %v", tc.wantErr, err)
				}
				if n := len(ListCloudServers()); n != 0 {
					t.Fatalf("校验没通过不应当存进列表，实际有 %d 台", n)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.check != nil {
				tc.check(t, s)
			}
		})
	}
}

func boolPtr(b bool) *bool { return &b }

// 重名不区分大小写；修改时不和自己比。
func TestCloudServerDupName(t *testing.T) {
	tempBase(t)
	a, err := AddCloudServer(CloudServerInput{Name: "VPS 东京", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddCloudServer(CloudServerInput{Name: "vps 东京", Method: "url", URL: "https://example.org"}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("只差大小写的重名应当拦下，实际 %v", err)
	}
	b, err := AddCloudServer(CloudServerInput{Name: "VPS 大阪", Method: "url", URL: "https://example.org"})
	if err != nil {
		t.Fatal(err)
	}
	// 改自己的名字（只差大小写）不算重名
	if _, err := UpdateCloudServer(b.ID, CloudServerInput{Name: "vps 大阪", Method: "url", URL: "https://example.org"}); err != nil {
		t.Fatalf("修改时不应当和自己比重名：%v", err)
	}
	// 改成别人的名字不行
	if _, err := UpdateCloudServer(b.ID, CloudServerInput{Name: "VPS 东京", Method: "url", URL: "https://example.org"}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("改成别人的名字应当拦下，实际 %v", err)
	}
	// 改完名字原来那台还在，id 不变
	list := ListCloudServers()
	if len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID {
		t.Fatalf("列表应当还是原来两台、id 不变：%+v", list)
	}
}

// 最多 32 台，第 33 台报错。
func TestCloudServerMax32(t *testing.T) {
	tempBase(t)
	for i := 0; i < MaxCloudServers; i++ {
		if _, err := AddCloudServer(CloudServerInput{Name: fmt.Sprintf("云服%02d", i), Method: "url", URL: "https://example.com"}); err != nil {
			t.Fatalf("第 %d 台应当加得进：%v", i+1, err)
		}
	}
	if _, err := AddCloudServer(CloudServerInput{Name: "第 33 台", Method: "url", URL: "https://example.com"}); err == nil || !strings.Contains(err.Error(), "32") {
		t.Fatalf("第 33 台应当报错说最多 32 台，实际 %v", err)
	}
	if n := len(ListCloudServers()); n != MaxCloudServers {
		t.Fatalf("应当还是 %d 台，实际 %d", MaxCloudServers, n)
	}
}

// 改的时候顺带清掉记下的指纹：改主机名或端口清、改别的不清、换连法两种都清。
func TestCloudServerUpdateClearsFingerprint(t *testing.T) {
	tempBase(t)
	// 先造一台网址连法的，再把证书指纹写上（模拟以后连接流程记下的）
	s, err := AddCloudServer(CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com:27333"})
	if err != nil {
		t.Fatal(err)
	}
	setFP := func(id, cert, hostKey string) {
		t.Helper()
		if _, err := UpdateConfig(func(c *Config) error {
			for i := range c.CloudServers {
				if c.CloudServers[i].ID == id {
					c.CloudServers[i].CertFingerprint = cert
					c.CloudServers[i].SSHHostKey = hostKey
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	getFP := func(id string) (cert, hostKey string) {
		t.Helper()
		for _, x := range ListCloudServers() {
			if x.ID == id {
				return x.CertFingerprint, x.SSHHostKey
			}
		}
		t.Fatalf("找不到 %s", id)
		return "", ""
	}
	setFP(s.ID, "AA:BB", "")
	// 改名称：指纹留着
	up, err := UpdateCloudServer(s.ID, CloudServerInput{Name: "改名了", Method: "url", URL: "https://example.com:27333"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "AA:BB" {
		t.Fatalf("改名称不应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	// 改主机名：清掉
	up, err = UpdateCloudServer(s.ID, CloudServerInput{Name: "改名了", Method: "url", URL: "https://example.org:27333"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" {
		t.Fatalf("改了主机名应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	// 重新记上，改端口：清掉
	setFP(s.ID, "AA:BB", "")
	up, err = UpdateCloudServer(s.ID, CloudServerInput{Name: "改名了", Method: "url", URL: "https://example.org:27444"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" {
		t.Fatalf("改了端口应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	// 只改成同主机同端口的另一种写法（默认端口、末尾斜杠）：规范化后一样，不清
	setFP(s.ID, "AA:BB", "")
	up, err = UpdateCloudServer(s.ID, CloudServerInput{Name: "改名了", Method: "url", URL: "https://example.org:27444/"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "AA:BB" {
		t.Fatalf("规范化后主机端口没变不应当清指纹，实际 %q", up.CertFingerprint)
	}
	// 默认端口（https 省略 443）：显式写 443 不清，换协议（实际端口从 443 变 80）要清
	defSrv, err := AddCloudServer(CloudServerInput{Name: "默认端口服", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	setFP(defSrv.ID, "CC:DD", "")
	up, err = UpdateCloudServer(defSrv.ID, CloudServerInput{Name: "默认端口服", Method: "url", URL: "https://Example.COM:443/"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "CC:DD" {
		t.Fatalf("同主机同默认端口 443 不应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	up, err = UpdateCloudServer(defSrv.ID, CloudServerInput{Name: "默认端口服", Method: "url", URL: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" {
		t.Fatalf("https://example.com 改成 http://example.com 端口从 443 变 80，应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	// 同主机同端口只把 https 换成 http：指纹对 http 没有意义，也要清
	schemeSrv, err := AddCloudServer(CloudServerInput{Name: "换协议服", Method: "url", URL: "https://example.net:27333"})
	if err != nil {
		t.Fatal(err)
	}
	setFP(schemeSrv.ID, "11:22", "")
	up, err = UpdateCloudServer(schemeSrv.ID, CloudServerInput{Name: "换协议服", Method: "url", URL: "http://example.net:27333"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" {
		t.Fatalf("同主机同端口从 https 换成 http 应当清证书指纹，实际 %q", up.CertFingerprint)
	}
	// IPv6 主机和端口都变了但字符串拼出来一样（[2001:db8::1]:8443 → [2001:db8::1:8443]）：必须清指纹
	v6Srv, err := AddCloudServer(CloudServerInput{Name: "IPv6服", Method: "url", URL: "https://[2001:db8::1]:8443"})
	if err != nil {
		t.Fatal(err)
	}
	setFP(v6Srv.ID, "EE:FF", "")
	up, err = UpdateCloudServer(v6Srv.ID, CloudServerInput{Name: "IPv6服", Method: "url", URL: "https://[2001:db8::1:8443]"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" {
		t.Fatalf("IPv6 主机和端口都变了应当清证书指纹，实际 %q", up.CertFingerprint)
	}

	// SSH 连法：改用户名不清，改主机或端口清
	g, err := AddCloudServer(CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	setFP(g.ID, "", "SHA256:xxxx")
	up, err = UpdateCloudServer(g.ID, CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "admin", SSHAuth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if up.SSHHostKey != "SHA256:xxxx" {
		t.Fatalf("改用户名不应当清主机密钥，实际 %q", up.SSHHostKey)
	}
	up, err = UpdateCloudServer(g.ID, CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.11", SSHUser: "admin", SSHAuth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if up.SSHHostKey != "" {
		t.Fatalf("改了 SSH 主机应当清主机密钥，实际 %q", up.SSHHostKey)
	}
	setFP(g.ID, "", "SHA256:xxxx")
	up, err = UpdateCloudServer(g.ID, CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.11", SSHPort: 2222, SSHUser: "admin", SSHAuth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if up.SSHHostKey != "" {
		t.Fatalf("改了 SSH 端口应当清主机密钥，实际 %q", up.SSHHostKey)
	}

	// 换连法：两种指纹都清
	setFP(s.ID, "AA:BB", "")
	setFP(g.ID, "", "SHA256:xxxx")
	up, err = UpdateCloudServer(s.ID, CloudServerInput{Name: "改名了", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" || up.SSHHostKey != "" {
		t.Fatalf("网址换成 SSH 两种指纹都应当清：%+v", up)
	}
	up, err = UpdateCloudServer(g.ID, CloudServerInput{Name: "SSH服", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if up.CertFingerprint != "" || up.SSHHostKey != "" {
		t.Fatalf("SSH 换成网址两种指纹都应当清：%+v", up)
	}
	if cert, hostKey := getFP(s.ID); cert != "" || hostKey != "" {
		t.Fatalf("存着的也应当是清掉的：%q %q", cert, hostKey)
	}
}

// 修改时 RememberPassword 不传保持原值；id 不变。
func TestCloudServerUpdateKeepsIDAndRemember(t *testing.T) {
	tempBase(t)
	s, err := AddCloudServer(CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com", RememberPassword: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	up, err := UpdateCloudServer(s.ID, CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if up.ID != s.ID {
		t.Fatalf("id 应当不变：%q → %q", s.ID, up.ID)
	}
	if up.RememberPassword {
		t.Fatal("记住密码不传时应当保持原值 false")
	}
	up, err = UpdateCloudServer(s.ID, CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com", RememberPassword: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if !up.RememberPassword {
		t.Fatal("记住密码传 true 应当改成 true")
	}
	if _, err := UpdateCloudServer("00000000", CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com"}); !errors.Is(err, ErrCloudServerNotFound) {
		t.Fatalf("改不存在的应当回找不到，实际 %v", err)
	}
}

// 删除：按 id 删，找不到回 ErrCloudServerNotFound。
func TestCloudServerDelete(t *testing.T) {
	tempBase(t)
	a, err := AddCloudServer(CloudServerInput{Name: "甲", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := AddCloudServer(CloudServerInput{Name: "乙", Method: "url", URL: "https://example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteCloudServer(a.ID); err != nil {
		t.Fatal(err)
	}
	list := ListCloudServers()
	if len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("删除后应当只剩乙：%+v", list)
	}
	if err := DeleteCloudServer(a.ID); !errors.Is(err, ErrCloudServerNotFound) {
		t.Fatalf("删已经删掉的应当回找不到，实际 %v", err)
	}
	if err := DeleteCloudServer("ff ff ff ff"); !errors.Is(err, ErrCloudServerNotFound) {
		t.Fatalf("删不存在的应当回找不到，实际 %v", err)
	}
}

// 存盘以后重新读配置还在（模拟重启）。
func TestCloudServerPersist(t *testing.T) {
	tempBase(t)
	u, err := AddCloudServer(CloudServerInput{Name: "网址服", Method: "url", URL: "https://Example.COM:443/", PublicAddr: "mc.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := AddCloudServer(CloudServerInput{Name: "SSH服", Method: "ssh", SSHHost: "192.0.2.10", SSHUser: "root", SSHAuth: "key", SSHKeyPath: filepath.Join(Base, "id_ed25519")})
	if err != nil {
		t.Fatal(err)
	}
	restart()
	list := ListCloudServers()
	if len(list) != 2 {
		t.Fatalf("重启后应当还在 2 台，实际 %d", len(list))
	}
	if list[0].ID != u.ID || list[0].URL != "https://example.com" || list[0].PublicAddr != "mc.example.com" || !list[0].RememberPassword {
		t.Fatalf("网址那台重启后字段不对：%+v", list[0])
	}
	if list[1].ID != g.ID || list[1].SSHHost != "192.0.2.10" || list[1].SSHPort != 22 || list[1].SSHAuth != "key" || list[1].SSHKeyPath == "" {
		t.Fatalf("SSH 那台重启后字段不对：%+v", list[1])
	}
	// config.json 里就是 cloudServers 这个键
	b, err := os.ReadFile(ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"cloudServers"`) {
		t.Fatal("config.json 里应当有 cloudServers 这个键")
	}
}

// 读返回的是副本：调用方改返回值改不到内存里的配置。
func TestCloudServerListReturnsCopy(t *testing.T) {
	tempBase(t)
	s, err := AddCloudServer(CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	l1 := ListCloudServers()
	l1[0].Name = "被调用方改掉"
	l1[0].URL = "https://evil.example"
	if l2 := ListCloudServers(); l2[0].Name != "网址服" || l2[0].URL != "https://example.com" {
		t.Fatalf("改返回值不应当影响内存里的配置：%+v", l2[0])
	}
	// Add/Update 返回的那一条改了也不能影响存着的
	s.Name = "又被改掉"
	up, err := UpdateCloudServer(s.ID, CloudServerInput{Name: "网址服", Method: "url", URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	up.Name = "再被改掉"
	if l := ListCloudServers(); l[0].Name != "网址服" {
		t.Fatalf("改返回的结构体不应当影响内存里的配置：%+v", l[0])
	}
}
