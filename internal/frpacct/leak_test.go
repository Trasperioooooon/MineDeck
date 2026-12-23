package frpacct

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/url"
	"strings"
	"testing"
	"time"
)

// 凭据不出现在返回值、状态、日志和报错原文里；平台在报错里把凭据回显回来时也遮掉。
func TestSecretsNeverLeak(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	e := newEnv(t).connected()
	ctx := context.Background()
	var seen []string
	note := func(v any, err error) {
		if err != nil {
			seen = append(seen, err.Error())
			if h, ok := err.(interface{ Hint() string }); ok {
				seen = append(seen, h.Hint())
			}
		}
		b, _ := json.Marshal(v)
		seen = append(seen, string(b))
	}
	note(e.svc.Overview(ctx, OpenFrp, false))
	note(e.svc.Nodes(ctx, NatFrp, false))
	note(e.svc.PlatformTunnels(ctx, OpenFrp, false))

	// 平台拒绝时把凭据原样、转义过的回显在 msg 里
	echo := "参数不对：token=" + fakeToken + " auth=" + fakeAuth + " key=" + url.QueryEscape(fakeKey) + " 见 https://console.openfrp.net/x?" + fakeToken
	e.ofRejectNew = []string{echo}
	note(e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565}))
	e.nfReject = map[string]any{"code": 400, "msg": "访问密钥 " + fakeKey + " 没有权限"}
	e.now.Add(time.Minute) // 缓存过期，真的去问平台
	note(e.svc.Overview(ctx, NatFrp, true))
	e.nfReject = nil
	// 换密钥时填错的那把、核对时平台说不认的
	note(e.svc.ConnectNatFrp(ctx, fakeKey2, true))
	// 平台明确说凭据失效：状态里的那一句
	e.ofAuth = "别的"
	e.now.Add(time.Minute) // 缓存过期，真的去问平台
	note(e.svc.Overview(ctx, OpenFrp, true))
	if e.svc.PlatformStatus(OpenFrp).State != "none" {
		t.Fatal("平台说凭据失效以后应回到未连接")
	}
	note(e.svc.Status(), nil)
	// 授权失败时平台的话里带着授权地址
	e.pollStatus, e.pollMsg = 400, "授权失败 "+consoleURL+" "+fakeUUID
	if _, err := e.svc.AuthorizeOpenFrp(ctx); err != nil {
		t.Fatal(err)
	}
	note(e.waitState(t, OpenFrp, "none"), nil)

	all := strings.Join(append(seen, logs.String()), "\n")
	for _, v := range []string{fakeAuth, fakeAuth2, fakeToken, fakeKey, fakeKey2, url.QueryEscape(fakeKey), fakeUUID} {
		if strings.Contains(all, v) {
			t.Errorf("凭据 %q 出现在返回、状态、报错或日志里：\n%s", v, all)
		}
	}
	if !strings.Contains(all, "参数不对") || !strings.Contains(all, "没有权限") {
		t.Errorf("平台的话除了凭据都该留着：\n%s", all)
	}
}
