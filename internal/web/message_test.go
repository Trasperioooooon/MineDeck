package web

import (
	"encoding/json"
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
