package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// 业务接口响应头带回新的 Authorization：写回密钥存储，之后的请求用新的。
func TestOpenFrpRenewAuthorization(t *testing.T) {
	e := newEnv(t).connected()
	e.ofRenew = fakeAuth2
	if _, err := e.svc.Overview(context.Background(), OpenFrp, false); err != nil {
		t.Fatal(err)
	}
	if got := e.keys.get(keyOpenFrp); got != fakeAuth2 {
		t.Fatalf("续期的新值没写回：%q", got)
	}
	if _, err := e.svc.Nodes(context.Background(), OpenFrp, false); err != nil { // 平台现在只认新的
		t.Fatalf("续期以后的请求：%v", err)
	}
}

// 续期的新值晚到：请求在途时用户断开了账户，响应头带回的新 Authorization 不能存回去，这次的结果也作废。
func TestOpenFrpLateRenewAfterDisconnect(t *testing.T) {
	e := newEnv(t).connected()
	e.ofRenew = fakeAuth2
	release := e.hold("/frp/api/getUserInfo")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.Overview(context.Background(), OpenFrp, false)
		errc <- err
	}()
	e.waitArrived("/frp/api/getUserInfo")
	if err := e.svc.Disconnect(OpenFrp); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-errc; codeOf(err) != 409 {
		t.Fatalf("断开以后在途的结果应作废（409）：%v", err)
	}
	if got := e.keys.get(keyOpenFrp); got != "" {
		t.Fatalf("断开以后续期的新值被存回去了：%q", got)
	}
}

// 只有平台明确说凭据无效才删掉存着的：连不上、5xx、看不懂的返回一律不动。
func TestExpireOnlyOnExplicitSignal(t *testing.T) {
	ctx := context.Background()
	t.Run("OpenFrp 不明确", func(t *testing.T) {
		e := newEnv(t).connected()
		e.status["/frp/api/getUserInfo"] = 502
		if _, err := e.svc.Overview(ctx, OpenFrp, false); codeOf(err) != 502 {
			t.Fatalf("5xx：%v", err)
		}
		delete(e.status, "/frp/api/getUserInfo")
		e.reply["/frp/api/getUserInfo"] = "<html>看不懂</html>"
		if _, err := e.svc.Overview(ctx, OpenFrp, false); codeOf(err) != 502 {
			t.Fatalf("看不懂的返回：%v", err)
		}
		delete(e.reply, "/frp/api/getUserInfo")
		e.drop["/frp/api/getUserInfo"] = true
		e.reply["/frp/api/getUserInfo"] = ""
		if _, err := e.svc.Overview(ctx, OpenFrp, false); err == nil {
			t.Fatal("连接被掐断应当报错")
		}
		if e.keys.get(keyOpenFrp) != fakeAuth || e.svc.PlatformStatus(OpenFrp).State != "connected" {
			t.Fatal("不明确的失败不该删掉凭据")
		}
	})
	t.Run("OpenFrp 明确", func(t *testing.T) {
		e := newEnv(t).connected()
		e.ofAuth = "别的"
		_, err := e.svc.Overview(ctx, OpenFrp, false)
		var fe *Error
		if codeOf(err) != 409 || !errors.As(err, &fe) || fe.Reason() != ReasonExpired {
			t.Fatalf("凭证无效应回 409、reason expired：%v", err)
		}
		st := e.svc.PlatformStatus(OpenFrp)
		if e.keys.get(keyOpenFrp) != "" || st.State != "none" || st.Reason != ReasonExpired || st.LastError == "" {
			t.Fatalf("明确失效以后：%+v", st)
		}
	})
	t.Run("樱花 不明确", func(t *testing.T) {
		e := newEnv(t).connected()
		e.status["/v4/user/info"] = 503
		if _, err := e.svc.Overview(ctx, NatFrp, false); codeOf(err) != 502 {
			t.Fatalf("5xx：%v", err)
		}
		delete(e.status, "/v4/user/info")
		e.nfReject = map[string]any{"code": 403, "msg": "无权访问"}
		if _, err := e.svc.Overview(ctx, NatFrp, false); codeOf(err) != 502 || !strings.Contains(err.Error(), "无权访问") {
			t.Fatalf("别的 code：%v", err)
		}
		if e.keys.get(keyNatFrp) != fakeKey {
			t.Fatal("不明确的失败不该删掉访问密钥")
		}
	})
	t.Run("樱花 明确", func(t *testing.T) {
		e := newEnv(t).connected()
		e.nfKey = fakeKey2
		if _, err := e.svc.Overview(ctx, NatFrp, false); codeOf(err) != 409 {
			t.Fatalf("code 401 应回 409：%v", err)
		}
		if e.keys.get(keyNatFrp) != "" || e.svc.PlatformStatus(NatFrp).Reason != ReasonExpired {
			t.Fatal("明确失效以后应删掉访问密钥")
		}
	})
}

// 认定失效也要过代际号那道闸：用旧密钥发出的请求晚到的「无效」，不能删掉这期间刚换上的新密钥。
func TestLateExpireKeepsNewCredential(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	release := e.hold("/v4/user/info")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.Overview(ctx, NatFrp, false)
		errc <- err
	}()
	e.waitArrived("/v4/user/info")
	e.mu.Lock()
	e.nfKey = fakeKey2 // 用户在官网重置了访问密钥，又在 MineDeck 里换上新的
	e.mu.Unlock()
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey2, true); err != nil {
		t.Fatal(err)
	}
	release() // 旧密钥那个请求现在才回来：401
	if err := <-errc; codeOf(err) != 409 {
		t.Fatalf("旧密钥的请求：%v", err)
	}
	if got := e.keys.get(keyNatFrp); got != fakeKey2 {
		t.Fatalf("新换上的访问密钥被删了：%q", got)
	}
	if st := e.svc.PlatformStatus(NatFrp); st.State != "connected" || st.Reason != "" {
		t.Fatalf("状态：%+v", st)
	}
}

// 樱花连接：不认的密钥回 400、原来的连接不动；记住时进密钥存储；不记住时只在内存里，状态里标 session，
// 不出现在状态的 JSON 里，断开、退出时清掉。
func TestNatFrpConnect(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.ConnectNatFrp(ctx, "  ", true); codeOf(err) != 400 {
		t.Fatalf("空密钥：%v", err)
	}
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey, true); err != nil {
		t.Fatal(err)
	}
	if e.keys.get(keyNatFrp) != fakeKey {
		t.Fatal("记住的密钥没存")
	}
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey2, true); codeOf(err) != 400 || strings.Contains(err.Error(), fakeKey2) {
		t.Fatalf("不认的密钥应回 400、不带密钥：%v", err)
	}
	if e.keys.get(keyNatFrp) != fakeKey {
		t.Fatal("换的新密钥不对，原来的连接不该动")
	}
	// 换成只记这一次的
	st, err := e.svc.ConnectNatFrp(ctx, fakeKey, false)
	if err != nil || st.State != "connected" || !st.Session {
		t.Fatalf("不记住：%+v %v", st, err)
	}
	if e.keys.get(keyNatFrp) != "" {
		t.Fatal("不记住时密钥存储里不该有")
	}
	b, _ := json.Marshal(e.svc.Status())
	if strings.Contains(string(b), fakeKey) {
		t.Fatalf("状态里带出了密钥：%s", b)
	}
	if _, err := e.svc.Overview(ctx, NatFrp, false); err != nil {
		t.Fatalf("只记这一次的密钥照样能用：%v", err)
	}
	if err := e.svc.Disconnect(NatFrp); err != nil {
		t.Fatal(err)
	}
	if e.svc.acct[NatFrp].session != "" || e.svc.PlatformStatus(NatFrp).State != "none" {
		t.Fatal("断开以后内存里的密钥应清掉")
	}
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey, false); err != nil {
		t.Fatal(err)
	}
	e.svc.Close()
	if e.svc.acct[NatFrp].session != "" {
		t.Fatal("退出时内存里的密钥应清掉")
	}
}

// 核对密钥期间账户被断开：这次的连接不采用。
func TestNatFrpConnectDiscardedAfterDisconnect(t *testing.T) {
	e := newEnv(t)
	release := e.hold("/v4/user/info")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.ConnectNatFrp(context.Background(), fakeKey, true)
		errc <- err
	}()
	e.waitArrived("/v4/user/info")
	_ = e.svc.Disconnect(NatFrp)
	release()
	if err := <-errc; codeOf(err) != 409 {
		t.Fatalf("应回 409：%v", err)
	}
	if e.keys.get(keyNatFrp) != "" {
		t.Fatal("断开以后核对完的密钥被存下了")
	}
}
