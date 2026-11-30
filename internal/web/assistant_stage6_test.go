package web

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"minedeck/internal/assistant"
)

func TestAssistantStage6RenameAndMultipartAttachments(t *testing.T) {
	e := newFullEnv(t)
	llm := e.useFakeLLM(t)

	// 1. 状态里带 vision 字段
	var stResp struct {
		Data assistant.Status `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "GET", "/api/assistant", "", 200).Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if !stResp.Data.Vision {
		t.Fatalf("GET /api/assistant 应带 vision=true：%+v", stResp.Data)
	}

	// 2. 新建会话并用 PATCH 和 PUT 改名
	sid := e.newSession(t, "")
	var r1, r2 sessResp
	if err := json.Unmarshal(e.call(t, "PATCH", "/api/assistant/sessions/"+sid, `{"title":"排查启动崩溃"}`, 200).Body.Bytes(), &r1); err != nil {
		t.Fatal(err)
	}
	if r1.Data.Title != "排查启动崩溃" {
		t.Fatalf("PATCH 改名失败：%+v", r1.Data)
	}
	if err := json.Unmarshal(e.call(t, "PUT", "/api/assistant/sessions/"+sid, `{"title":"确认内存配置"}`, 200).Body.Bytes(), &r2); err != nil {
		t.Fatal(err)
	}
	if r2.Data.Title != "确认内存配置" {
		t.Fatalf("PUT 改名失败：%+v", r2.Data)
	}
	e.call(t, "PATCH", "/api/assistant/sessions/"+sid, `{"title":"   "}`, 400)

	// 3. multipart 发送带 PNG + .log.gz 的消息
	llm.queue(llmText("收到图片和压缩日志。"))
	var pngBuf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	im.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	if err := png.Encode(&pngBuf, im); err != nil {
		t.Fatal(err)
	}
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("[12:00:00 ERROR] Something failed\n"))
	_ = zw.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("text", "请帮我看附件")
	p0, _ := mw.CreateFormFile("file_0", "screen.png")
	_, _ = p0.Write(pngBuf.Bytes())
	p1, _ := mw.CreateFormFile("file_1", "2026-11-30.log.gz")
	_, _ = p1.Write(gzBuf.Bytes())
	_ = mw.Close()

	ct := mw.FormDataContentType()
	e.call(t, "POST", "/api/assistant/sessions/"+sid+"/messages", body.String(), 200, func(r *http.Request) {
		r.Header.Set("Content-Type", ct)
	})

	v := e.settle(t, sid)
	if len(v.Items) < 2 {
		t.Fatalf("应收到助手回复：%+v", v.Items)
	}
	if len(v.Items[0].Files) != 2 {
		t.Fatalf("用户条目应有 2 个附件：%+v", v.Items[0].Files)
	}
	if !strings.HasPrefix(v.Items[0].Files[0].Thumb, "data:image/") {
		t.Fatalf("图片附件应带缩略图：%+v", v.Items[0].Files[0])
	}
	reqs := llm.requests()
	if len(reqs) == 0 || !strings.Contains(reqs[0], `"type":"image_url"`) || !strings.Contains(reqs[0], "Something failed") {
		t.Fatalf("发给 AI 的请求未包含图片与解压后的日志：%v", reqs)
	}

	// 4. 确认原有 JSON 发消息路径仍然兼容
	llm.queue(llmText("纯文字正常。"))
	e.call(t, "POST", "/api/assistant/sessions/"+sid+"/messages", `{"text":"纯文字追问"}`, 200)
	v2 := e.settle(t, sid)
	if got := lastText(v2); got != "纯文字正常。" {
		t.Fatalf("纯文字回复不对：%q", got)
	}
}
