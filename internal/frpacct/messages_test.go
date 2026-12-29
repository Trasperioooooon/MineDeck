package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
	"minedeck/internal/secret"
)

func TestPlatformMessageVisibility(t *testing.T) {
	raw := "拒绝 " + fakeKey + " " + consoleURL + " " + strings.Repeat("长", maxPlatformMsg) + "末尾"
	e := platformRejected(NatFrp, raw, fakeKey)
	if !strings.Contains(e.Error(), "网址已略去") || !strings.Contains(e.Error(), "…") {
		t.Fatal("原文处理不符")
	}
	b, err := json.Marshal(msg.FromError(e))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{fakeKey, fakeUUID, consoleURL, "末尾"} {
		if strings.Contains(string(b), bad) {
			t.Fatal("消息包含已隐藏的内容")
		}
	}
	if !strings.Contains(string(b), "network.failure.hidden") || !strings.Contains(string(b), "network.credentials.sakura") {
		t.Fatal("缺少网址占位或平台名称")
	}
	cause := errors.New("仅底层可见")
	blocked := messageError(400, msg.New("test.outer", nil, "外层"), cause)
	if !errors.Is(blocked, cause) || StatusCode(blocked) != 400 || msg.FromError(blocked).Args != nil {
		t.Fatal("底层原因不能作为可见参数")
	}
}
func TestAuthorizationMessageVisibility(t *testing.T) {
	e := newEnv(t)
	e.pollStatus, e.pollMsg = 404, "失败 "+consoleURL
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := e.waitState(t, OpenFrp, "none")
	if st.LastErrorMsg == nil || st.LastErrorMsg.ID != "network.open.retry" || st.LastError != st.LastErrorMsg.Text {
		t.Fatal("缺少授权提示")
	}
	b, err := json.Marshal(st)
	if err != nil || strings.Contains(string(b), fakeUUID) || strings.Contains(string(b), consoleURL) {
		t.Fatal("错误消息保留了授权信息")
	}
	lan := e.svc.Status().ForLAN().OpenFrp
	if lan.LastErrorMsg != nil || lan.LastError != "" || lan.Reason != ReasonAuthFailed {
		t.Fatal("局域网只应保留原因代码")
	}
	var a account
	a.setLast(ReasonAuthFailed, msg.New("test.long", nil, strings.Repeat("x", maxLastErr+5)))
	if a.lastMsg != nil || len([]rune(a.lastErr)) != maxLastErr+1 {
		t.Fatal("截断后不应带出参数")
	}
}
func TestTunnelValidationMessages(t *testing.T) {
	e := newEnv(t).connected()
	_, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: NatFrp, ProxyID: "0"})
	if StatusCode(err) != 400 || msg.FromError(err).ID != "network.tunnel.invalid" {
		t.Fatal(err)
	}
	m := platformBroken(OpenFrp, 503)
	if m.ErrorMessage().Args["status"] != "503" || msg.Hint(m, m.Hint()).ID != "network.failure.retry" {
		t.Fatal(m)
	}
}

// 解不开的原因按系统区分。它是提示里的参数，要自带消息，译文里才不会夹中文。
func TestUnreadableCredentialsHint(t *testing.T) {
	e := newEnv(t)
	e.keys.bad[keyNatFrp] = true
	_, err := e.svc.Overview(context.Background(), NatFrp, false)
	hint := errhint.FromError(err)
	if StatusCode(err) != 409 || hint != "保存的凭据解不开，"+secret.UnreadableHintReason()+"，请重新连接" {
		t.Fatalf("%v，提示 %q", err, hint)
	}
	m := errhint.MessageFor(err, hint)
	if m == nil || m.ID != "network.failure.saved" {
		t.Fatalf("提示的消息 %#v", m)
	}
	if reason, _ := m.Args["reason"].(*msg.Message); reason == nil || reason.Text != secret.UnreadableHintReason() {
		t.Fatalf("原因没有消息 %#v", m.Args)
	}
}
