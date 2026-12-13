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
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/assistant"
	"minedeck/internal/tunnel"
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

func checkLinuxFileReadDenied(t *testing.T, v assistant.View, ids ...string) {
	t.Helper()
	if v.Waiting {
		t.Fatal("Linux 下不应等待确认读取文件")
	}
	for _, id := range ids {
		var found bool
		for _, it := range v.Items {
			for _, ti := range it.Tools {
				if ti.ID == id {
					found = ti.Status == "error" && ti.Proposal == nil && strings.Contains(ti.Error, "Linux 服务端模式已禁用")
				}
			}
		}
		if !found {
			t.Fatalf("Linux 下应直接拒绝 file_read 调用 %s", id)
		}
	}
}

func TestAssistantStage6FileReadEndpointAndLANExclusion(t *testing.T) {
	e := newFullEnv(t)
	llm := e.useFakeLLM(t)

	// 在 MineDeck 目录外准备一个客户端日志
	extDir := t.TempDir()
	extLog := filepath.Join(extDir, "latest.log")
	if err := os.WriteFile(extLog, []byte("[10:00:00] Connecting to 192.168.1.9:25575\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sid := e.newSession(t, "")
	argBytes, _ := json.Marshal(map[string]string{
		"path":   extLog,
		"reason": "核对客户端连接端口",
	})
	llm.queue(
		llmTool("c_rd1", "file_read", string(argBytes)),
		llmText("日志显示客户端连的是 25575。"),
	)
	e.call(t, "POST", "/api/assistant/sessions/"+sid+"/messages", `{"text":"我连不上自己的服务器"}`, 200)
	v := e.settle(t, sid)
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDenied(t, v, "c_rd1")
		reqs := llm.requests()
		if len(reqs) == 0 || strings.Contains(reqs[0], `"file_read"`) || !strings.Contains(reqs[0], "当前运行于 Linux 服务端模式") {
			t.Fatal("Linux 本机会话应说明 file_read 已关闭，且工具清单中不能有它")
		}
		path := "/api/assistant/sessions/" + sid + "/fileread"
		e.call(t, "POST", path, `{"id":"rd_missing","decision":"once"}`, 403, fromLAN)
		e.call(t, "POST", path, `{"id":"rd_missing","decision":"always"}`, 403)
	} else {
		if !v.Waiting {
			t.Fatalf("ask 档下读取外部文件应挂起等待确认：%+v", v)
		}
		var readID string
		for _, it := range v.Items {
			for _, ti := range it.Tools {
				if ti.Proposal != nil && ti.Proposal.Kind == "read" {
					readID = ti.Proposal.ID
				}
			}
		}
		if readID == "" {
			t.Fatalf("未找到 file.read 确认卡片：%+v", v.Items)
		}

		// 局域网请求 POST /fileread 必须 403
		e.call(t, "POST", "/api/assistant/sessions/"+sid+"/fileread", `{"id":"`+readID+`","decision":"once"}`, 403, fromLAN)
		// 非法 decision 400
		e.call(t, "POST", "/api/assistant/sessions/"+sid+"/fileread", `{"id":"`+readID+`","decision":"bogus"}`, 400)
		// 未知卡片 404
		e.call(t, "POST", "/api/assistant/sessions/"+sid+"/fileread", `{"id":"rd_missing","decision":"once"}`, 404)

		// 本机批准 always，并校验 /api/ai/settings 同步更新为 always
		e.call(t, "POST", "/api/assistant/sessions/"+sid+"/fileread", `{"id":"`+readID+`","decision":"always"}`, 200)
		vAfter := e.settle(t, sid)
		if vAfter.Waiting || lastText(vAfter) != "日志显示客户端连的是 25575。" {
			t.Fatalf("批准后未正常继续回复：%+v", vAfter)
		}
		settingsBody := e.call(t, "GET", "/api/ai/settings", "", 200).Body.String()
		if !strings.Contains(settingsBody, `"readFiles":"always"`) {
			t.Fatalf("批准 always 后 GET /api/ai/settings 应返回 readFiles=always：%s", settingsBody)
		}
	}

	// 确认局域网会话请求给 AI 的工具列表里不包含 file_read
	lanRec := e.call(t, "POST", "/api/assistant/sessions", `{}`, 200, fromLAN)
	var lanSess sessResp
	if err := json.Unmarshal(lanRec.Body.Bytes(), &lanSess); err != nil {
		t.Fatal(err)
	}
	llm.queue(llmText("局域网回复。"))
	e.call(t, "POST", "/api/assistant/sessions/"+lanSess.Data.ID+"/messages", `{"text":"帮我读主机文件"}`, 200, fromLAN)
	_ = e.settle(t, lanSess.Data.ID)
	reqs := llm.requests()
	lastReq := reqs[len(reqs)-1]
	if strings.Contains(lastReq, `"file_read"`) {
		t.Fatalf("局域网会话发给 AI 的工具清单绝不能包含 file_read：%s", lastReq)
	}
}

// 产品里的接线：助手不论哪一档都不读的 MineDeck 自己的文件，由 catalog.NewAssistant 从 app、tunnel 定义的位置传进去。
// 接线断了的话，程序目录根下的 config.json、tunnels.json 会被当成程序目录里的普通文件，不问就读走。
func TestAssistantFileReadProtectsOwnFilesInRealAssembly(t *testing.T) {
	e := newFullEnv(t)
	llm := e.useFakeLLM(t)
	for _, p := range []string{app.ConfigFile(), tunnel.ListFile()} {
		if err := os.WriteFile(p, []byte(`{"source":"WIRING_MARKER"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sid := e.newSession(t, "")
	args := func(p string) string { return jsStr(map[string]string{"path": p, "reason": "看看设置"}) }
	llm.queue(
		llmTool("c_cfg", "file_read", args(app.ConfigFile())),
		llmTool("c_tun", "file_read", args(tunnel.ListFile())),
		llmText("这两个文件不能读。"),
	)
	e.call(t, "POST", "/api/assistant/sessions/"+sid+"/messages", `{"text":"看看 MineDeck 的设置文件"}`, 200)
	v := e.settle(t, sid)
	got := map[string]string{}
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			got[ti.ID] = ti.Status
		}
	}
	if runtime.GOOS == "linux" {
		checkLinuxFileReadDenied(t, v, "c_cfg", "c_tun")
	} else if got["c_cfg"] != "secret" || got["c_tun"] != "secret" {
		t.Fatalf("程序目录根下的 config.json、tunnels.json 应拦为 secret：%v", got)
	}
	for _, r := range llm.requests() {
		if strings.Contains(r, "WIRING_MARKER") {
			t.Fatal("MineDeck 自己的设置文件内容发给了 AI")
		}
	}
}
