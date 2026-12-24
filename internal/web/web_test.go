package web

import (
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
)

// bareServer 不带实例和隧道的路由（和 main 一样：注册表和助手共用一个 AI 接入层），程序目录取当时的 app.Base。
func bareServer() http.Handler {
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{AI: aiSvc, Port: 27333})
	return New(nil, nil, reg, catalog.NewAssistant(reg, aiSvc, Token))
}

func TestAppKeyFileError(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	const fake = "0123456789abcdef0123456789abcdef"
	check := func(want bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/app", nil)
		req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:52000"
		req.Header.Set("X-Token", Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var resp struct {
			Data map[string]any `json:"data"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp.Data == nil {
			t.Fatalf("应用信息响应异常，HTTP %d", rec.Code)
		}
		if strings.Contains(rec.Body.String(), fake) {
			t.Fatal("应用信息不应包含主密钥")
		}
		value, ok := resp.Data["keyFileError"]
		got, _ := value.(string)
		if ok != want || want && (got != secret.KeyFileProblem() || !strings.Contains(got, "0644")) {
			t.Fatal("keyFileError 应仅在主密钥文件不可用时给出当前原因")
		}
		if _, hasWarn := resp.Data["serviceUnitWarning"]; hasWarn {
			t.Fatalf("非 systemd 或正常环境下不应下发 serviceUnitWarning: %v", resp.Data["serviceUnitWarning"])
		}
	}
	check(false)
	if err := os.WriteFile(app.SecretKeyFile(), []byte(fake), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(app.SecretKeyFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	check(runtime.GOOS == "linux")
	if err := os.Chmod(app.SecretKeyFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	check(false)
}

// 下发配置的响应一律不得含访问密码哈希（回归：PUT /api/config 曾原样回传整个 app.Config，
// 每次保存设置都把 accessPasswordHash 发给前端，局域网登录的手机也不例外）。
func TestConfigResponsesHidePasswordHash(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir() // config.json 落到临时目录，不污染工作区
	secret.SetKeyDir(app.Base)
	h := bareServer()
	call := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000" // 关着局域网访问时还要连接来自本机
		req.Header.Set("X-Token", Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: HTTP %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}

	put := call("PUT", "/api/config", `{"lanPassword":"correct horse","listenLan":true}`)
	hash := app.GetConfig().AccessPasswordHash
	if !strings.HasPrefix(hash, "$2") {
		t.Fatalf("密码未存为 bcrypt 哈希: %q", hash)
	}
	got := call("GET", "/api/app", "")
	for name, body := range map[string]string{"PUT /api/config": put, "GET /api/app": got} {
		if strings.Contains(body, "accessPasswordHash") || strings.Contains(body, hash) {
			t.Errorf("%s 响应泄露了密码哈希: %s", name, body)
		}
	}

	// 前端仍须拿到保存后的配置，并能经 lanSet 得知已设密码
	var p struct {
		Data app.Config `json:"data"`
	}
	if err := json.Unmarshal([]byte(put), &p); err != nil || !p.Data.ListenLAN {
		t.Errorf("PUT /api/config 未返回保存后的配置: %s", put)
	}
	var a struct {
		Data struct {
			Config app.Config `json:"config"`
			LanSet bool       `json:"lanSet"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(got), &a); err != nil || !a.Data.LanSet || !a.Data.Config.ListenLAN {
		t.Errorf("GET /api/app 未如实告知密码状态: %s", got)
	}
}

// 内嵌字体：按 font/woff2 下发，带 ETag 且允许缓存（每次先问一下）；同一 ETag 再请求回 304，不重下 1.9 MB。
// 页面与脚本仍然 no-store，改了前端立即生效。
func TestFontsServedWithETag(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	get := func(path, inm string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000" // 关着局域网访问时还要连接来自本机
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, f := range []string{"Geist-latin.woff2", "GeistMono-latin.woff2", "NotoSansSC-gb2312.woff2"} {
		rec := get("/fonts/"+f, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", f, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "font/woff2" {
			t.Errorf("%s: Content-Type = %q", f, ct)
		}
		tag := rec.Header().Get("ETag")
		if !strings.HasPrefix(tag, `"`) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: ETag = %q, Cache-Control = %q", f, tag, rec.Header().Get("Cache-Control"))
		}
		if body := rec.Body.Bytes(); len(body) < 4 || string(body[:4]) != "wOF2" {
			t.Errorf("%s: 不是 WOFF2 文件", f)
		}
		if again := get("/fonts/"+f, tag); again.Code != http.StatusNotModified {
			t.Errorf("%s: 带 If-None-Match 再请求应回 304，实际 %d", f, again.Code)
		}
	}
	if rec := get("/fonts/fonts.css", ""); rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("fonts.css: HTTP %d, Content-Type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if cc := get("/themes.css", "").Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("页面应保持 no-store，实际 %q", cc)
	}
}

// 内嵌的网页文件按登记的类型下发（staticTypes）：脚本必须是 JavaScript 的类型，不然按模块加载时浏览器拒绝执行；
// 样式表必须是 text/css。ui 文件夹里每一种登记过的扩展名都抽一个文件请求一遍，没登记的扩展名也要报出来，免得以后加了新类型的文件忘了登记。
func TestStaticFilesServedWithRegisteredTypes(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	seen := map[string]string{} // 扩展名 → 抽到的那个文件
	if err := fs.WalkDir(uiFS, "ui", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(path.Ext(p))
		if _, ok := seen[ext]; !ok {
			seen[ext] = strings.TrimPrefix(p, "ui")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for ext, file := range seen {
		want, ok := staticTypes[ext]
		if !ok {
			if ext == ".txt" { // 字体的许可原文，浏览器不加载
				continue
			}
			t.Errorf("ui 里有 %s 文件（%s），但 staticTypes 没登记这种扩展名", ext, file)
			continue
		}
		req := httptest.NewRequest("GET", file, nil)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusMovedPermanently {
			t.Errorf("%s: HTTP %d", file, rec.Code)
			continue
		}
		if rec.Code == http.StatusMovedPermanently { // /index.html 会被文件服务改写到 /
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != want {
			t.Errorf("%s: Content-Type = %q，应为 %q", file, ct, want)
		}
	}
	for _, ext := range []string{".js", ".css", ".jpg"} {
		if _, ok := seen[ext]; !ok {
			t.Errorf("没有抽到 %s 文件，这条测试没有验到它", ext)
		}
	}
	// 登记的值本身也要对：上面只验了「下发的和登记的一致」
	for ext, want := range map[string]string{".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".jpg": "image/jpeg"} {
		if got := mime.TypeByExtension(ext); got != want {
			t.Errorf("%s 的类型是 %q，应为 %q", ext, got, want)
		}
	}
}

// 界面在根地址 /，旧地址 /next/… 是同一套文件的另一个入口（server.go 的 StripPrefix），不是跳转。minedeck url 打出来的地址、
// 老书签、更新以前就开着的页面都还在 /next/ 下：这一层看着多余，拿掉以后这些地址全是 404；改成跳转的话，登录框开着时
// 把 minedeck url 那一行贴进同一个标签页会整页重新载入、没保存的修改就没了（界面那一头的用例在
// tools/ui-dev/tests/remote-auth.test.js「同一个标签页里粘贴」、shell.test.js 的「两个入口」几条）。所以在这里盯住：
// 两个地址回的是同一个外壳页、不跳走；/next/ 下取得到脚本、样式表、图片，字体照样带 ETag；别的地址不受这一层影响。
func TestOldUIAddressStillServed(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	get := func(target, inm string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", target, nil)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000"
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// 两个入口下同一个文件：内容、类型、缓存和安全头都一样
	same := func(file, wantType string) string {
		t.Helper()
		root, old := get("/"+file, ""), get("/next/"+file, "")
		for name, rec := range map[string]*httptest.ResponseRecorder{"/" + file: root, "/next/" + file: old} {
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != wantType || rec.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatalf("%s: HTTP %d, Content-Type %q, Referrer-Policy %q", name, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Referrer-Policy"))
			}
		}
		if root.Body.String() != old.Body.String() || root.Header().Get("Cache-Control") != old.Header().Get("Cache-Control") {
			t.Errorf("/%s 和 /next/%s 回的不一样", file, file)
		}
		return root.Body.String()
	}
	const shellMark = `<script type="module" src="js/main.js">`
	if shell := same("", "text/html; charset=utf-8"); !strings.Contains(shell, shellMark) || strings.Contains(shell, "location.replace(") {
		t.Errorf("根地址和 /next/ 都应是界面的外壳，不跳走")
	}
	if cc := get("/next/", "").Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("/next/ 的页面应保持 no-store，实际 %q", cc)
	}
	// 带着令牌、嵌入模式、外观的查询串来，回的也是同一页，类型、缓存和安全头照旧（参数由页面里的脚本处理，服务端不看）
	for _, target := range []string{
		"/next/?embed=cloud&addr=203.0.113.9", "/next/?token=" + strings.Repeat("a", 32), "/next/?theme=light&scheme=nord&accent=teal",
		"/?embed=cloud&addr=203.0.113.9", "/?token=" + strings.Repeat("a", 32),
	} {
		rec := get(target, "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), shellMark) {
			t.Errorf("%s: HTTP %d，应是界面的外壳", target, rec.Code)
		}
		if ct, cc, rp := rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"), rec.Header().Get("Referrer-Policy"); ct != "text/html; charset=utf-8" || cc != "no-store" || rp != "no-referrer" {
			t.Errorf("%s: Content-Type %q, Cache-Control %q, Referrer-Policy %q", target, ct, cc, rp)
		}
	}
	same("js/main.js", "text/javascript; charset=utf-8")
	same("js/core/api.js", "text/javascript; charset=utf-8")
	same("styles/tokens.css", "text/css; charset=utf-8")
	same("themes.css", "text/css; charset=utf-8")
	same("img/logo-16.png", "image/png")
	// 字体在 /next/ 下照样带 ETag、允许缓存，同一 ETag 再请求回 304
	font := get("/next/fonts/Geist-latin.woff2", "")
	tag := font.Header().Get("ETag")
	if font.Code != http.StatusOK || font.Header().Get("Content-Type") != "font/woff2" || !strings.HasPrefix(tag, `"`) || font.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("/next/ 下的字体: HTTP %d, Content-Type %q, ETag %q, Cache-Control %q", font.Code, font.Header().Get("Content-Type"), tag, font.Header().Get("Cache-Control"))
	}
	if tag != get("/fonts/Geist-latin.woff2", "").Header().Get("ETag") {
		t.Errorf("两个入口下同一个字体的 ETag 应当一样")
	}
	if again := get("/next/fonts/Geist-latin.woff2", tag); again.Code != http.StatusNotModified {
		t.Errorf("/next/ 下的字体带 If-None-Match 再请求应回 304，实际 %d", again.Code)
	}
	for target, want := range map[string]string{
		"/next":                        "next/",
		"/next?embed=cloud&addr=a.b":   "next/?embed=cloud&addr=a.b",
		"/next/index.html":             "./",
		"/next/index.html?embed=cloud": "./?embed=cloud",
		"/next/js":                     "js/",
	} {
		if rec := get(target, ""); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want {
			t.Errorf("%s: HTTP %d, Location %q，应 301 到 %q", target, rec.Code, rec.Header().Get("Location"), want)
		}
	}
	// 这一层只套一次，也不把接口带进来
	for _, target := range []string{"/next/next/", "/next/nope.js", "/next/api/app", "/next/bg/x.png", "/next/_local/passwd", "/next/mcp"} {
		if rec := get(target, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: HTTP %d，应为 404", target, rec.Code)
		}
	}
}

// chromeColor 只收 #rrggbb（存为小写），格式不对整次拒绝、原值不变；空串清除。
func TestConfigChromeColor(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	put := func(body string) int {
		t.Helper()
		req := httptest.NewRequest("PUT", "/api/config", strings.NewReader(body))
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000" // 关着局域网访问时还要连接来自本机
		req.Header.Set("X-Token", Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := put(`{"chromeColor":"#EAE5D7"}`); code != http.StatusOK || app.GetConfig().ChromeColor != "#eae5d7" {
		t.Fatalf("合法颜色未保存：HTTP %d，存为 %q", code, app.GetConfig().ChromeColor)
	}
	for _, bad := range []string{`"red"`, `"#fff"`, `"#12345g"`, `"url(x)"`, `" #202020"`} {
		if code := put(`{"chromeColor":` + bad + `,"backupKeep":5}`); code != http.StatusBadRequest {
			t.Errorf("chromeColor=%s 应返回 400，实际 %d", bad, code)
		}
	}
	if c := app.GetConfig(); c.ChromeColor != "#eae5d7" || c.BackupKeep == 5 {
		t.Errorf("被拒绝的请求不应改动配置：chromeColor=%q backupKeep=%d", c.ChromeColor, c.BackupKeep)
	}
	if code := put(`{"chromeColor":""}`); code != http.StatusOK || app.GetConfig().ChromeColor != "" {
		t.Errorf("空串应清除：HTTP %d，仍为 %q", code, app.GetConfig().ChromeColor)
	}
}

// CurseForge API Key 只能写、不能读：保存后任何响应都不含 Key，改由 cfKeySet 告知是否已设置；
// config.json 里也没有明文（加密存在 secrets.json）。传空串仍是清除。
func TestConfigResponsesHideCFKey(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()
	call := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52000" // 关着局域网访问时还要连接来自本机
		req.Header.Set("X-Token", Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: HTTP %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	type appInfo struct {
		Data struct {
			CFKeySet    bool `json:"cfKeySet"`
			CFKeyBroken bool `json:"cfKeyBroken"`
		} `json:"data"`
	}
	state := func() appInfo {
		var a appInfo
		if err := json.Unmarshal([]byte(call("GET", "/api/app", "")), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := state(); a.Data.CFKeySet || a.Data.CFKeyBroken {
		t.Fatalf("初始应为未设置：%+v", a)
	}
	const key = "cf-secret-0123456789abcdef"
	put := call("PUT", "/api/config", `{"cfApiKey":"  `+key+`  ","backupKeep":7}`)
	got := call("GET", "/api/app", "")
	for name, body := range map[string]string{"PUT /api/config": put, "GET /api/app": got} {
		if strings.Contains(body, key) {
			t.Errorf("%s 响应里有 Key：%s", name, body)
		}
	}
	if a := state(); !a.Data.CFKeySet || a.Data.CFKeyBroken {
		t.Errorf("保存后 cfKeySet 应为 true：%+v", a)
	}
	if k := app.CFKey(); k != key {
		t.Errorf("保存的 Key 不对（应去掉首尾空白）：%q", k)
	}
	if b, _ := os.ReadFile(filepath.Join(app.Base, "config.json")); strings.Contains(string(b), key) || !strings.Contains(string(b), `"backupKeep": 7`) {
		t.Errorf("config.json 不对：%s", b)
	}
	call("PUT", "/api/config", `{"backupKeep":8}`) // 不带 cfApiKey：不动 Key
	if app.CFKey() != key {
		t.Error("没传 cfApiKey 却改动了 Key")
	}
	call("PUT", "/api/config", `{"cfApiKey":""}`)
	if a := state(); a.Data.CFKeySet || app.CFKey() != "" {
		t.Errorf("传空串应清除 Key：%+v", a)
	}
}
