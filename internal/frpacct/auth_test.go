package frpacct

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// OpenFrp 远程授权：拿到官方的授权地址，状态是授权中；轮询带的是查询参数 request_uuid（不放请求体）；
// 用户点了同意以后解开 Authorization、存进密钥存储，状态变成已连接，之后的业务请求就用它。已连接时再发起回 409。
func TestOpenFrpAuthorize(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	start, err := e.svc.AuthorizeOpenFrp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if start.AuthorizationURL != consoleURL || start.ExpiresAt == "" {
		t.Fatalf("授权地址：%+v", start)
	}
	st := e.svc.PlatformStatus(OpenFrp)
	if st.State != "pending" || st.PendingUntil == "" {
		t.Fatalf("发起以后应是授权中：%+v", st)
	}
	waitUntil(t, "空轮询两次（204）", func() bool { return e.pollCount() >= 2 })
	e.mu.Lock()
	e.approved = fakeAuth
	e.mu.Unlock()
	e.waitState(t, OpenFrp, "connected")
	if got := e.keys.get(keyOpenFrp); got != fakeAuth {
		t.Fatalf("存下的 Authorization：%q", got)
	}
	e.mu.Lock()
	polls, bodies := e.polls, e.pollBodies
	e.mu.Unlock()
	if len(polls) < 2 || bodies != 0 {
		t.Fatalf("轮询了 %d 次、带请求体的 %d 次", len(polls), bodies)
	}
	for _, q := range polls {
		if q != "request_uuid="+fakeUUID {
			t.Fatalf("轮询的查询串：%q", q)
		}
	}
	if _, err := e.svc.Overview(ctx, OpenFrp, false); err != nil {
		t.Fatalf("连上以后取概览：%v", err)
	}
	if _, err := e.svc.AuthorizeOpenFrp(ctx); codeOf(err) != 409 {
		t.Fatalf("已连接时再发起授权应回 409：%v", err)
	}
}

// 平台给的授权地址不是官方的 https 地址：不交出去，也不进入授权中。
func TestOpenFrpAuthorizeRejectsUnofficialURL(t *testing.T) {
	for _, u := range []string{"https://console.openfrp.net.evil.example/usercenter?argoaccess=" + fakeUUID, "http://console.openfrp.net/usercenter",
		"https://console.openfrp.net@evil.example/"} {
		e := newEnv(t)
		e.authURL = u
		start, err := e.svc.AuthorizeOpenFrp(context.Background())
		if err == nil || codeOf(err) != 502 || start != nil {
			t.Fatalf("%s：%v %+v", u, err, start)
		}
		if strings.Contains(err.Error(), "evil") || strings.Contains(err.Error(), fakeUUID) {
			t.Fatalf("报错里带出了地址：%v", err)
		}
		if st := e.svc.PlatformStatus(OpenFrp); st.State != "none" {
			t.Fatalf("不该进入授权中：%+v", st)
		}
	}
}

// 授权结果晚到：用户已经取消、断开或者重新发起，拿到的 Authorization 不能存下来。
// hooks.beforeAuthSave 在轮询拿到结果、写回之前调，这里在那一刻取消 / 断开 / 重新发起。
func TestOpenFrpLateAuthDiscarded(t *testing.T) {
	cases := map[string]func(e *env){
		"取消":   func(e *env) { e.svc.CancelOpenFrpAuth() },
		"断开":   func(e *env) { _ = e.svc.Disconnect(OpenFrp) },
		"重新发起": func(e *env) { _, _ = e.svc.AuthorizeOpenFrp(context.Background()) },
	}
	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			var once sync.Once
			hooked := make(chan struct{})
			e.svc.hooks.beforeAuthSave = func() {
				once.Do(func() {
					e.mu.Lock()
					e.approved = "" // 重新发起的那一次不会马上拿到结果
					e.mu.Unlock()
					act(e)
					close(hooked)
				})
			}
			if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
				t.Fatal(err)
			}
			e.mu.Lock()
			e.approved = fakeAuth
			e.mu.Unlock()
			select {
			case <-hooked:
			case <-time.After(5 * time.Second):
				t.Fatal("一直没拿到授权结果")
			}
			time.Sleep(30 * time.Millisecond)
			if got := e.keys.get(keyOpenFrp); got != "" {
				t.Fatalf("%s以后晚到的授权结果被存下了：%q", name, got)
			}
			if st := e.svc.PlatformStatus(OpenFrp); st.State == "connected" {
				t.Fatalf("%s以后不该是已连接：%+v", name, st)
			}
		})
	}
}

// 程序退出：在等的授权停下，之后用户在浏览器里点了同意也不会存。
func TestCloseStopsAuthPoll(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { e.svc.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close 等轮询退出等了太久")
	}
	e.mu.Lock()
	e.approved = fakeAuth
	n := len(e.polls)
	e.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.polls) != n {
		t.Fatal("退出以后还在轮询")
	}
	if e.keys.get(keyOpenFrp) != "" {
		t.Fatal("退出以后存下了授权")
	}
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err == nil {
		t.Fatal("退出以后不该再发起授权")
	}
}

// 等满时限没人点同意：回到未连接，reason 为 authTimeout，lastError 不带授权地址和授权编号。
func TestOpenFrpAuthTimeout(t *testing.T) {
	e := newEnv(t)
	e.svc.authTimeout = 60 * time.Millisecond
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := e.waitState(t, OpenFrp, "none")
	if st.Reason != ReasonAuthTimeout || st.LastError == "" || strings.Contains(st.LastError, fakeUUID) || strings.Contains(st.LastError, "http") {
		t.Fatalf("超时以后的状态：%+v", st)
	}
}

// 平台说授权不行（4xx）：回到未连接，reason 为 authFailed；平台的话里带的地址、授权编号去掉，限长。
func TestOpenFrpAuthRejected(t *testing.T) {
	e := newEnv(t)
	e.pollStatus, e.pollMsg = 404, "授权不存在 "+consoleURL+" "+strings.Repeat("很长的话", 60)
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := e.waitState(t, OpenFrp, "none")
	if st.Reason != ReasonAuthFailed || !strings.Contains(st.LastError, "授权不存在") {
		t.Fatalf("状态：%+v", st)
	}
	if strings.Contains(st.LastError, fakeUUID) || strings.Contains(st.LastError, "console.openfrp.net") || len([]rune(st.LastError)) > maxLastErr+1 {
		t.Fatalf("lastError 带出了地址或太长：%q", st.LastError)
	}
}

// 存着的凭据在这台电脑上解不开：状态是 unreadable，可以直接重新授权、重新填访问密钥，覆盖旧的，不用先断开。
func TestUnreadableCanReconnect(t *testing.T) {
	e := newEnv(t)
	e.keys.bad[keyOpenFrp], e.keys.bad[keyNatFrp] = true, true
	st := e.svc.Status()
	if st.OpenFrp.State != "unreadable" || st.NatFrp.State != "unreadable" {
		t.Fatalf("状态：%+v", st)
	}
	if _, err := e.svc.Overview(context.Background(), OpenFrp, false); codeOf(err) != 409 {
		t.Fatalf("解不开时取概览应回 409：%v", err)
	}
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatalf("解不开时应能直接重新授权：%v", err)
	}
	e.mu.Lock()
	e.approved = fakeAuth
	e.mu.Unlock()
	e.waitState(t, OpenFrp, "connected")
	if e.keys.get(keyOpenFrp) != fakeAuth {
		t.Fatal("新的授权没覆盖旧的")
	}
	if _, err := e.svc.ConnectNatFrp(context.Background(), fakeKey, true); err != nil {
		t.Fatalf("解不开时应能直接重新填访问密钥：%v", err)
	}
	if st := e.svc.PlatformStatus(NatFrp); st.State != "connected" || e.keys.get(keyNatFrp) != fakeKey {
		t.Fatalf("樱花：%+v", st)
	}
}

// 轮询回 HTTP 200、体里的 code 却是 4xx：照 HTTP 4xx 处理。404 马上结束、报平台的话；429 只是放慢，接着等。
func TestOpenFrpPollBodyCode4xx(t *testing.T) {
	e := newEnv(t)
	e.reply["/argoAccess/pollLogin"] = `{"code":404,"msg":"授权不存在","data":null}`
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := e.waitState(t, OpenFrp, "none")
	if st.Reason != ReasonAuthFailed || !strings.Contains(st.LastError, "授权不存在") {
		t.Fatalf("体里 code 404：%+v", st)
	}

	e2 := newEnv(t)
	e2.reply["/argoAccess/pollLogin"] = `{"code":429,"msg":"请求过多","data":null}`
	if _, err := e2.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "轮询两次", func() bool { return e2.hit("/argoAccess/pollLogin") >= 2 })
	if st := e2.svc.PlatformStatus(OpenFrp); st.State != "pending" || e2.hit("/argoAccess/pollLogin") == 0 {
		t.Fatalf("体里 code 429 应接着等：%+v（轮询 %d 次）", st, e2.hit("/argoAccess/pollLogin"))
	}
}

// 发起授权没交给轮询就返回的路（请求失败、授权地址不是官方的），临时私钥返回前清零。
func TestAuthKeyZeroedWhenNotHanded(t *testing.T) {
	var last *[32]byte
	capture := func(e *env) {
		e.svc.hooks.newAuthKey = func() (*[32]byte, *[32]byte, error) {
			pub, priv, err := newAuthKey()
			last = priv
			return pub, priv, err
		}
	}
	zero := func(k *[32]byte) bool { return *k == [32]byte{} }
	for name, set := range map[string]func(e *env){
		"授权地址不是官方的": func(e *env) { e.authURL = "https://console.openfrp.net.evil.example/" },
		"请求失败":      func(e *env) { e.status["/argoAccess/requestLogin"] = 502 },
		"返回看不懂":     func(e *env) { e.reply["/argoAccess/requestLogin"] = "not json" },
	} {
		e := newEnv(t)
		capture(e)
		set(e)
		last = nil
		if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err == nil {
			t.Fatalf("%s：应当报错", name)
		}
		if last == nil || !zero(last) {
			t.Errorf("%s：私钥没有清零", name)
		}
	}
	// 交给了轮询的：返回时还在用，不清
	e := newEnv(t)
	capture(e)
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if zero(last) {
		t.Error("交给轮询的私钥不该在返回时清零")
	}
}
