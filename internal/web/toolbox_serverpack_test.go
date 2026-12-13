package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"minedeck/internal/toolbox"
)

// 整合包转服务端包的接口：读本机路径、存本机文件夹、直接导入只限本机；局域网能上传、能看状态。
// 转换编号格式不对报 400，找不到报 404；上传的不是整合包时报 400，暂存文件不留。
func TestToolboxServerPackRoutes(t *testing.T) {
	e := newFullEnv(t)
	login := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	cookies := login.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("登录没有下发 Cookie")
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(login.Body.Bytes(), &lr)
	lan := []reqOpt{fromLAN, noToken, func(r *http.Request) {
		r.AddCookie(cookies[0])
		if lr.Data.CSRFToken != "" {
			r.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
		}
	}}
	sid := strings.Repeat("a", 24)
	for _, c := range []struct{ path, body string }{
		{"/api/toolbox/serverpack/analyze", `{"source":"file","path":"C:/pack.zip"}`},
		{"/api/toolbox/serverpack/analyze", `{"source":"folder","path":"C:/.minecraft"}`},
		{"/api/toolbox/serverpack/" + sid + "/save", `{"destDir":"C:/out"}`},
	} {
		if rec := e.call(t, "POST", c.path, c.body, 403, lan...); !strings.Contains(rec.Body.String(), "本机") {
			t.Errorf("%s 局域网应 403：%s", c.path, rec.Body.String())
		}
	}
	remoteCode := 403
	if isRemoteAdminPlatformAllowed() {
		remoteCode = 404
	}
	for _, c := range []struct{ path, body string }{
		{"/api/toolbox/serverpack/" + sid + "/import", ``},
		{"/api/toolbox/serverpack/" + sid + "/trust", `{"hosts":["mediafilez.forgecdn.net"]}`},
	} {
		e.call(t, "POST", c.path, c.body, 401, fromLAN, noToken)
		e.call(t, "POST", c.path, c.body, remoteCode, lan...)
	}
	e.call(t, "GET", "/api/toolbox/serverpack/"+sid, "", 404, lan...)
	e.call(t, "GET", "/api/toolbox/serverpack/bad", "", 400)
	e.call(t, "GET", "/api/toolbox/serverpack/"+sid+"/download", "", 404)
	if rec := e.call(t, "POST", "/api/toolbox/serverpack/"+sid+"/verify", `{"eula":false}`, 400); !strings.Contains(rec.Body.String(), "EULA") {
		t.Errorf("没同意 EULA：%s", rec.Body.String())
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "x.zip")
	fw.Write([]byte("not a zip"))
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/toolbox/serverpack/upload", &body)
	req.Host = "192.168.1.5:27333"
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, o := range lan {
		o(req)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("局域网上传的不是整合包应 400（能上传，但认不出）：%d %s", rec.Code, rec.Body.String())
	}
	if ents, _ := os.ReadDir(toolbox.DefaultServerPackUploadDir()); len(ents) != 0 {
		t.Errorf("没开始分析的暂存文件应删掉：%d", len(ents))
	}
}
