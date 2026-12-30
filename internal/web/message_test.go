package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
)

type webHint struct{ error }

func (e webHint) Unwrap() error           { return e.error }
func (webHint) Hint() string              { return "提示" }
func (webHint) HintMessage() *msg.Message { return msg.New("test.hint", nil, "提示") }
func (webHint) ErrorFields() map[string]any {
	return map[string]any{"errorMsg": "覆盖", "hintMsg": "覆盖", "extra": true}
}

func TestWebMessages(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	e := webHint{bodyErr(&http.MaxBytesError{Limit: 1 << 20})}
	w := httptest.NewRecorder()
	writeErr(w, ops.CodeOf(e), e)
	var v struct {
		Error, Hint       string
		ErrorMsg, HintMsg *msg.Message
		Extra             bool
	}
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || w.Code != 413 || v.Error != "请求的内容太大了（超过 1 MB），没有处理" || v.Hint != "提示" || !v.Extra || v.ErrorMsg == nil || v.ErrorMsg.ID != "request.server.tooLarge" || v.HintMsg == nil || v.HintMsg.ID != "test.hint" || !strings.Contains(w.Body.String(), `"maxSize":{"bytes":1048576}`) {
		t.Fatal(w.Body.String())
	}
	for _, path := range []string{"/api/app", "/mcp", "/mcp/", "/"} {
		w := httptest.NewRecorder()
		writeForbiddenHost(w, httptest.NewRequest("GET", path, nil), "demo.example", "")
		if w.Code != 403 || strings.Contains(w.Body.String(), "errorMsg") != (path == "/api/app") {
			t.Fatal(path, w.Body.String())
		}
	}
}

func refused() error {
	return &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 443}, Err: errors.New("connection refused")}
}

// 断网时的提示由 errhint 按底层错误补上，和错误链自带的提示一样要带消息。MCP 的响应不带。
func TestFallbackHintMessage(t *testing.T) {
	err := ops.Wrap(502, fmt.Errorf("获取列表失败：%w", refused()))
	for _, path := range []string{"/api/mcversions", "/mcp"} {
		w := httptest.NewRecorder()
		writeRequestErr(w, httptest.NewRequest("GET", path, nil), 502, err)
		var v struct {
			Error, Hint string
			HintMsg     *msg.Message
			SafeSummary bool
		}
		if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
			t.Fatal(e)
		}
		if v.Error != err.Error() || v.Hint != "连不上远端服务器，请检查网络、代理或稍后再试" || !v.SafeSummary {
			t.Errorf("%s：%s", path, w.Body)
		}
		if web := path != "/mcp"; (v.HintMsg != nil) != web || web && v.HintMsg.ID != "request.hint.unreachable" {
			t.Errorf("%s：提示的消息 %#v", path, v.HintMsg)
		}
	}
}

// 平台报错的正文不带底层细节，提示仍按底层错误的种类给。TLS 警报只能从底层原文认出。
func TestPlatformFailureHintMessage(t *testing.T) {
	e := newAcctEnv(t)
	for _, c := range []struct {
		fail     error
		id, hint string
	}{
		{refused(), "request.hint.unreachable", "连不上远端服务器，请检查网络、代理或稍后再试"},
		{&net.OpError{Op: "remote error", Err: errors.New("tls: handshake failure")}, "request.hint.tls", "安全连接握手失败，请检查系统时间、代理或网络环境"},
	} {
		e.plat.fail = c.fail
		w := e.call(t, "PUT", "/api/accounts/natfrp/key", `{"accessKey":"`+acctKey+`"}`, 502)
		var v struct {
			Error, Hint       string
			ErrorMsg, HintMsg *msg.Message
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if v.Error != "连不上 樱花穿透，请检查网络后重试" || v.ErrorMsg == nil || v.ErrorMsg.ID != "network.failure.unreachable" {
			t.Errorf("%s：报错变了 %s", c.id, w.Body)
		}
		if v.Hint != c.hint || v.HintMsg == nil || v.HintMsg.ID != c.id {
			t.Errorf("%s：提示不符 %s", c.id, w.Body)
		}
	}
}
