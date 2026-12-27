package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"minedeck/internal/assistant"
	"minedeck/internal/ops"
)

func TestProposalConfirmPageDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source ops.Source
		ui     bool
		want   ops.Outcome
	}{
		{"刷新助手页面", ops.SrcAssistant, true, ops.OutDone},
		{"普通接口调用", ops.SrcAssistant, false, ops.OutInvalid},
		{"外部工具提案", ops.SrcMCP, true, ops.OutInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := ops.NewRegistry(nil)
			s := &Server{ops: reg, asst: &assistant.Service{}}
			until := time.Now().Add(time.Minute)
			ctx, cancel := context.WithDeadline(t.Context(), until)
			defer cancel()
			// 确认已被接受，复查和执行尚未返回时，模拟浏览器因刷新而关闭请求。
			reg.OnConfirming(func(*ops.Proposal) { cancel() })
			var outcome ops.Outcome
			reg.OnResolve(func(r ops.Resolution) { outcome = r.Outcome })
			runs := 0
			reg.Register(&ops.Op{
				Name: "test.update", Title: "修改测试设置", Level: ops.Write,
				Preview: func(ctx context.Context, _ ops.Caller, _ ops.Args) (*ops.Plan, error) {
					return &ops.Plan{Summary: "核对设置"}, ctx.Err()
				},
				Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
					runs++
					if d, ok := ctx.Deadline(); !ok || !d.Equal(until) {
						t.Error("原来的超时时间没有保留")
					}
					return "完成", ctx.Err()
				},
			})
			v, err := reg.Do(t.Context(), ops.Caller{Source: tc.source, Local: true}, "test.update", nil)
			if err != nil {
				t.Fatal(err)
			}
			id := v.(*ops.Proposal).ID
			ctx = withReqAuthInfo(ctx, reqAuthInfo{DirectLocal: true, TokenAuth: true})
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/ops/proposals/"+id+"/confirm", strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", id)
			if tc.ui {
				fromUI(req)
			}
			rec := httptest.NewRecorder()
			s.handleProposalConfirm(rec, req)
			if outcome != tc.want || ctx.Err() == nil || reg.Proposal(id) != nil {
				t.Fatalf("中断请求后的结果为 %s，期望 %s，响应 %s", outcome, tc.want, rec.Body)
			}
			wantRuns, wantCode := 0, 409
			if tc.want == ops.OutDone {
				wantRuns, wantCode = 1, 200
			}
			if runs != wantRuns || rec.Code != wantCode {
				t.Fatalf("执行了 %d 次，响应码 %d", runs, rec.Code)
			}
		})
	}
}
