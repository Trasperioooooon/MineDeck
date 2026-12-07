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
// 不是 JSON 对象的（数组、数字、半截 JSON）回 400，超过 maxJSONBody 的回 413，都不交给操作层：只有空请求体算 {}，
// 别的解析错误不能也当成空对象放行（2026-12-05 复审）。上限调小来测，免得真造几兆的请求体。
// 操作层换成只记参数的假操作：真的那个会在桌面上弹对话框。
func TestPickDirRouteForwardsTitle(t *testing.T) {
	oldMax := maxJSONBody
	t.Cleanup(func() { maxJSONBody = oldMax })
	maxJSONBody = 64 << 10
	var got []string
	reg := ops.NewRegistry(nil)
	reg.Register(&ops.Op{Name: "host.pickdir", Title: "选择文件夹", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			got = append(got, string(a))
			return map[string]string{"path": ""}, nil
		}})
	s := &Server{ops: reg}
	for _, c := range []struct {
		body, want string // want：交给操作层的参数（不该交过去的为空）
		code       int
	}{
		{`{"title":"选择 MineDeck 存放位置"}`, `{"title":"选择 MineDeck 存放位置"}`, http.StatusOK},
		{``, `{}`, http.StatusOK},
		{`{}`, `{}`, http.StatusOK},
		{`[]`, "", http.StatusBadRequest},
		{`123`, "", http.StatusBadRequest},
		{`{"title":`, "", http.StatusBadRequest},
		{`{"title":"` + strings.Repeat("x", int(maxJSONBody)) + `"}`, "", http.StatusRequestEntityTooLarge},
	} {
		got = nil
		r := httptest.NewRequest(http.MethodPost, "/api/pickdir", strings.NewReader(c.body))
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("X-Token", Token)
		if c.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		s.handlePickDir(w, r)
		if w.Code != c.code {
			t.Errorf("请求体 %.40q：状态码 %d，应为 %d，响应 %.200s", c.body, w.Code, c.code, w.Body.String())
			continue
		}
		if c.code != http.StatusOK {
			if len(got) != 0 {
				t.Errorf("请求体 %.40q：回了 %d 就不该交给操作层，实际收到 %q", c.body, c.code, got)
			}
			continue
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("请求体 %q：操作层收到的参数应为 %s，实际 %q", c.body, c.want, got)
		}
	}
}
