package web

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/diskguard"
	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
	"minedeck/internal/ops"
)

// 报错链上有错误另给了一句人话（Hint()）时，响应里另放 hint；error 照旧是完整原文。没有就不带 hint。
func TestWriteErrHint(t *testing.T) {
	ae := &ai.APIError{Status: 402, Type: "insufficient_quota", Message: "You exceeded your current quota"}
	rec := httptest.NewRecorder()
	writeErr(rec, 502, ops.Wrap(502, fmt.Errorf("gpt-5：%w", ae)))
	var body struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Hint  string `json:"hint"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 502 || body.OK || body.Error != "gpt-5："+ae.Error() || body.Hint != "账户余额不足" {
		t.Fatalf("%d %+v", rec.Code, body)
	}

	rec = httptest.NewRecorder()
	writeErr(rec, 400, errors.New("请先停止服务器再删除"))
	var plain map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &plain); err != nil {
		t.Fatal(err)
	}
	if _, ok := plain["hint"]; ok || plain["error"] != "请先停止服务器再删除" {
		t.Fatalf("没有人话时不该带 hint：%v", plain)
	}

	// 认不出的状态码：Hint() 是空串，也不带 hint
	rec = httptest.NewRecorder()
	writeErr(rec, 502, ops.Wrap(502, &ai.APIError{Status: 418}))
	plain = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &plain)
	if _, ok := plain["hint"]; ok {
		t.Fatalf("空的 Hint 不该带出去：%v", plain)
	}
}

func TestWriteErrFallbackHints(t *testing.T) {
	read := func(code int, err error) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		writeErr(rec, code, err)
		var body map[string]any
		if uerr := json.Unmarshal(rec.Body.Bytes(), &body); uerr != nil {
			t.Fatal(uerr)
		}
		return body
	}

	ns := &diskguard.NoSpace{Need: 2 << 30, Free: 512 << 20, Volume: "D 盘"}
	b1 := read(500, fmt.Errorf("写出失败：%w", ns))
	if h, _ := b1["hint"].(string); !strings.HasPrefix(h, "D 盘剩余空间不足") {
		t.Fatalf("diskguard.NoSpace 未输出预期 hint：%v", b1)
	} else if herr := hintcheck.CheckUIHint(h); herr != nil {
		t.Fatal(herr)
	}
	if b1["error"] != "写出失败："+ns.Error() {
		t.Fatalf("error 原文被改了：%v", b1["error"])
	}

	b2 := read(500, fmt.Errorf("保存配置：%w", os.ErrPermission))
	if h, _ := b2["hint"].(string); !strings.Contains(h, "权限") {
		t.Fatalf("权限错误应兜底 hint：%v", b2)
	} else if herr := hintcheck.CheckUIHint(h); herr != nil {
		t.Fatal(herr)
	}

	b3 := read(400, fmt.Errorf("打开整合包：%w", zip.ErrFormat))
	if h, _ := b3["hint"].(string); !strings.Contains(h, "压缩包损坏") {
		t.Fatalf("损坏压缩包应兜底 hint：%v", b3)
	} else if herr := hintcheck.CheckUIHint(h); herr != nil {
		t.Fatal(herr)
	}
}

func TestWriteErrSafeSummary(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{errors.New("服务器正在运行"), true},
		{errors.New("上传失败"), false},
		{errors.New("压缩失败：logs/output.log"), false},
		{errhint.Wrap(errors.New("fork/exec java: not found"), "找不到 Java"), true},
		{errhint.Wrap(errors.New("文件损坏"), "读取失败：logs/output.log"), false},
		{errhint.Wrap(errors.New("文件损坏"), "上传失败"), false},
	} {
		rec := httptest.NewRecorder()
		writeErr(rec, 409, ops.Wrap(409, tc.err))
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if rec.Code != 409 || m["ok"] != false || m["error"] != tc.err.Error() || m["safeSummary"] != tc.want {
			t.Errorf("摘要标志或原文错误：%v", m)
		}
	}
}
