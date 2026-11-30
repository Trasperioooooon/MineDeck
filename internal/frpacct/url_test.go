package frpacct

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/errhint/hintcheck"
)

// 官方域名的判断：主机名要么就是那个域名，要么以「.域名」结尾；绕的写法一律不认。
func TestOfficialURL(t *testing.T) {
	of, nf := pageDomains[OpenFrp], pageDomains[NatFrp]
	for _, ok := range []string{
		"https://api.openfrp.net/frp/api/getUserInfo", "https://access.openfrp.net/argoAccess/requestLogin",
		"https://console.openfrp.net/usercenter?argoaccess=" + fakeUUID, "https://openfrp.net/", "https://Console.OpenFrp.NET/",
		"https://account.naids.com/dashboard", "https://console.openfrp.net:443/",
	} {
		if _, err := officialURL(ok, of); err != nil {
			t.Errorf("%s 应当认：%v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://console.openfrp.net/", "https://openfrp.net.evil.example/", "https://evilopenfrp.net/", "https://evil-openfrp.net/",
		"https://console.openfrp.net@evil.example/", "https://evil.example@console.openfrp.net/", "https://user:pass@console.openfrp.net/",
		"https://console.openfrp.net:8443/", "https://1.2.3.4/", "https://[::1]/", "https://console.openfrp.net./",
		"javascript:alert(1)", "//console.openfrp.net/", "console.openfrp.net", "https:console.openfrp.net", "https://", "",
		"https://www.natfrp.com/user/", "https://naids.com.evil.example/",
		// 转小写以后才像（U+0130 带点的大写 I）、带 zone 的 IPv6、主机名里有 %、有空段、写了冒号没端口号
		"https://account.naİds.com/", "https://console.openfrp.nİet/", "https://[::1%25.openfrp.net]/", "https://[2001:db8::1%25.openfrp.net]/x",
		"https://evil.example%25.openfrp.net/", "https://.openfrp.net/", "https://a..openfrp.net/", "https://api.openfrp.net:/x",
		"https://-a.openfrp.net/", "https://a-.openfrp.net/", "https://a_b.openfrp.net/", "https://é.openfrp.net/",
		"https://" + strings.Repeat("a", 64) + ".openfrp.net/", "https://api.openfrp.net:443:443/", "https://api.openfrp.net:0443/",
		// 查询串、片段里的空格、引号、反斜杠、尖括号、控制字符
		"https://console.openfrp.net/?a=b c", `https://console.openfrp.net/?a="x"`, "https://console.openfrp.net/?a='x'",
		`https://console.openfrp.net/x\y`, "https://console.openfrp.net/?q=<script>", "https://console.openfrp.net/#a>b",
		"https://console.openfrp.net/?a=\x01", "https://console.openfrp.net/\t", "https://console.openfrp.net/?a=\x7f",
	} {
		if _, err := officialURL(bad, of); err == nil {
			t.Errorf("%q 不该当作 OpenFrp 的官方网址", bad)
		}
	}
	// 认下来的，往后用的是重新拼出来的那个：主机名小写、写明的 443 去掉
	for raw, want := range map[string]string{
		"https://Console.OpenFrp.NET:443/usercenter?argoaccess=" + fakeUUID: "https://console.openfrp.net/usercenter?argoaccess=" + fakeUUID,
		"https://a.b-c.Console.openfrp.net/x/y?z=1#f":                       "https://a.b-c.console.openfrp.net/x/y?z=1#f",
		"https://ACCOUNT.naids.com/dashboard":                               "https://account.naids.com/dashboard",
	} {
		u, err := officialURL(raw, of)
		if err != nil || u.String() != want {
			t.Errorf("%s → %v %v（应为 %s）", raw, u, err, want)
		}
	}
	if _, err := officialURL("https://account.naids.com/", nf); err == nil {
		t.Error("naids.com 不是樱花的域名")
	}
	if _, err := officialURL("https://api.openfrp.net/", apiDomains[NatFrp]); err == nil {
		t.Error("樱花的接口不该发往 openfrp.net")
	}
}

// 给浏览器的官方页面都过得了自己那一家的域名检查。
func TestOfficialLinks(t *testing.T) {
	l := officialLinks
	check := func(p, u string) {
		t.Helper()
		if _, err := officialURL(u, pageDomains[p]); err != nil {
			t.Errorf("%s 的链接 %s 不是官方网址：%v", p, u, err)
		}
	}
	check(OpenFrp, l.OpenFrp.Console)
	check(OpenFrp, l.OpenFrp.Sign)
	for _, b := range l.OpenFrp.Buy {
		check(OpenFrp, b.URL)
	}
	check(NatFrp, l.NatFrp.Console)
	check(NatFrp, l.NatFrp.Sign)
	check(NatFrp, l.NatFrp.GetKey)
	for _, b := range l.NatFrp.Buy {
		check(NatFrp, b.URL)
	}
	if len(l.OpenFrp.Buy) == 0 || len(l.NatFrp.Buy) == 0 {
		t.Fatal("购买入口是空的")
	}
	// 「去官网复制」访问密钥打开用户信息页（作者 11-30 定，同草图）
	if l.NatFrp.GetKey != "https://www.natfrp.com/user/profile" {
		t.Fatalf("getKey：%s", l.NatFrp.GetKey)
	}
	found := false
	for _, b := range l.NatFrp.Buy {
		if b.Title != "获取访问密钥" {
			continue
		}
		found = true
		if b.URL != l.NatFrp.GetKey {
			t.Fatalf("购买入口里的「获取访问密钥」和 getKey 不一致：%s", b.URL)
		}
	}
	if !found {
		t.Fatal("樱花的购买入口里没有「获取访问密钥」")
	}
}

// send 不往官方域名以外的地址发：连拨号都不拨。
func TestSendRefusesUnofficialURL(t *testing.T) {
	e := newEnv(t)
	for _, raw := range []string{"https://api.openfrp.net.evil.example/x", "http://api.openfrp.net/frp/api/getUserInfo", "https://api.natfrp.com/v4/nodes"} {
		if _, err := e.svc.send(context.Background(), OpenFrp, "GET", raw, nil, nil); err == nil || !strings.Contains(err.Error(), "不往这个地址发请求") {
			t.Errorf("%s 应当拒绝：%v", raw, err)
		}
	}
	if len(e.hits) != 0 {
		t.Fatalf("不该有请求到达：%v", e.hits)
	}
}

// 给界面的提示合 errhint 的规矩（60 字以内，不带路径、网址、英文句子）。
func TestHintsValidForUI(t *testing.T) {
	for _, h := range []string{hintReconnect, hintUnreadable, hintPlatformBad, hintOnPlatform, hintMaybeOnPlatform, hintMaybeDeleted} {
		if err := hintcheck.CheckUIHint(h); err != nil {
			t.Error(err)
		}
	}
}
