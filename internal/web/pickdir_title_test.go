package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// POST /api/pickdir 把请求体（新界面带的对话框标题）交给操作层；旧界面发的是空请求体，照样能用，不报 400。
// 操作层换成只记参数的假操作：真的那个会在桌面上弹对话框。
func TestPickDirRouteForwardsTitle(t *testing.T) {
	var got []string
	reg := ops.NewRegistry(nil)
	reg.Register(&ops.Op{Name: "host.pickdir", Title: "选择文件夹", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			got = append(got, string(a))
			return map[string]string{"path": ""}, nil
		}})
	s := &Server{ops: reg}
	for _, c := range []struct{ body, want string }{
		{`{"title":"选择 MineDeck 存放位置"}`, `{"title":"选择 MineDeck 存放位置"}`},
		{``, `{}`},
		{`{}`, `{}`},
	} {
		got = nil
		r := httptest.NewRequest(http.MethodPost, "/api/pickdir", strings.NewReader(c.body))
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("X-Token", Token)
		w := httptest.NewRecorder()
		s.handlePickDir(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("请求体 %q：状态码 %d，响应 %s", c.body, w.Code, w.Body.String())
			continue
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("请求体 %q：操作层收到的参数应为 %s，实际 %q", c.body, c.want, got)
		}
	}
}
