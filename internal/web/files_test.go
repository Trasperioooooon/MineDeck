package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/instfiles"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

// 详情页「文件」（文件管理，2026-12-16）的网页层：上传（multipart，段名是 encodeURIComponent(相对路径)）、下载（一个文件原样、
// 几项打成 zip）、超限 413。规矩本身在 internal/instfiles 和 internal/ops/catalog 的用例里。

// newFilesServer 临时程序目录里一台停着的 Paper「生存服」，路由和 main 一样拼起来。返回处理器和服务器文件夹。
func newFilesServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(app.ServersDir, "s1")
	s, _ := json.Marshal(inst.Settings{Name: "生存服", Core: "paper", MC: "1.21.4", XmxMB: 2048})
	for rel, body := range map[string]string{
		"instance.json":     string(s),
		"server.properties": "motd=hi\n",
		"config/a.toml":     "a = 1\n",
		"config/中文 配置.yml":  "名字: 值\n",
		"notes.txt":         "笔记\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333})
	return New(mgr, nil, reg, catalog.NewAssistant(reg, catalog.NewAI(), Token)), dir
}

const filesAPI = "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D/files" // 生存服

// filesReq 本机、带令牌发一个请求。
func filesReq(h http.Handler, method, path, ctype string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52000"
	req.Header.Set("X-Token", Token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// multipartOf 一个上传请求体：每个文件一段，段名是 encodeURIComponent(相对路径)（和界面一样），filename 是最后一段。
func multipartOf(t *testing.T, files ...[2]string) (string, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range files {
		h := textproto.MIMEHeader{}
		name := strings.ReplaceAll(url.QueryEscape(f[0]), "+", "%20") // encodeURIComponent 不把空格写成 +
		h.Set("Content-Disposition", `form-data; name="`+name+`"; filename="`+lastSeg(f[0])+`"`)
		h.Set("Content-Type", "application/octet-stream")
		w, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return mw.FormDataContentType(), &buf
}

func lastSeg(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[i+1:]
	}
	return rel
}

// 上传：段名按 encodeURIComponent 解开，带子路径、中文和空格的名字照放；同名的按 mode；放不进来的跳过。
func TestFilesUploadMultipart(t *testing.T) {
	h, dir := newFilesServer(t)
	ctype, body := multipartOf(t,
		[2]string{"中文 名字.txt", "一"},
		[2]string{"sub/dir/b.txt", "二"},
		[2]string{"a.toml", "a = 2\n"},
		[2]string{"../up.txt", "上"},
	)
	rec := filesReq(h, "POST", filesAPI+"/upload?path=config&mode=rename", ctype, body)
	if rec.Code != 200 {
		t.Fatalf("上传：HTTP %d %s", rec.Code, rec.Body)
	}
	var res struct {
		Data struct {
			Saved   []string `json:"saved"`
			Skipped []string `json:"skipped"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"config/中文 名字.txt": "一", "config/sub/dir/b.txt": "二", "config/a (2).toml": "a = 2\n", "config/a.toml": "a = 1\n"} {
		if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err != nil || string(b) != want {
			t.Errorf("%s 应当是 %q：%q %v", rel, want, b, err)
		}
	}
	if len(res.Data.Skipped) != 1 || !strings.Contains(res.Data.Skipped[0], "up.txt") {
		t.Errorf("往上走的那段跳过：%+v", res.Data)
	}
	if _, err := os.Stat(filepath.Join(dir, "up.txt")); err == nil {
		t.Fatal("不该写到 config 外面")
	}

	rec = filesReq(h, "POST", filesAPI+"/upload?path=config&mode=overwrite", "application/json", strings.NewReader("{}"))
	if rec.Code != 400 {
		t.Errorf("不是 multipart 回 400：%d %s", rec.Code, rec.Body)
	}
}

// 上传超过单次上限：请求长度一看就超的直接 413、什么都不写；分段传的时候超的 413、超的那个不留半截。
func TestFilesUploadTooLarge(t *testing.T) {
	h, dir := newFilesServer(t)
	old := instfiles.UploadLimit
	instfiles.UploadLimit = 8
	t.Cleanup(func() { instfiles.UploadLimit = old })

	big := strings.Repeat("x", 2<<20) // 超过上限加 1 MiB 余量
	ctype, body := multipartOf(t, [2]string{"big.bin", big})
	rec := filesReq(h, "POST", filesAPI+"/upload?path=config&mode=overwrite", ctype, body)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("请求长度超过上限应当 413：%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "big.bin")); err == nil {
		t.Fatal("超限的不该留下")
	}

	ctype, body = multipartOf(t, [2]string{"ok.bin", "12345"}, [2]string{"over.bin", "abcdefgh"})
	rec = filesReq(h, "POST", filesAPI+"/upload?path=config&mode=overwrite", ctype, body)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("传的过程中合计超过上限应当 413：%d %s", rec.Code, rec.Body)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "config", "ok.bin")); err != nil || string(b) != "12345" {
		t.Errorf("超限之前传完的留着：%q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "over.bin")); err == nil {
		t.Error("超限的那个不留半截")
	}
	if left, _ := os.ReadDir(filepath.Join(dir, filepath.FromSlash(instfiles.StageDir))); len(left) != 0 {
		t.Errorf("临时文件夹应当清空：%d 项", len(left))
	}
}

// 下载：一个文件原样发，下载名带服务器名前缀（中文名按 RFC 5987 写在 filename* 里）；文件夹、几项一起打成 zip；
// 路径不对的回 400，MineDeck 自己的文件本机照常能下。
func TestFilesDownload(t *testing.T) {
	h, _ := newFilesServer(t)
	rec := filesReq(h, "GET", filesAPI+"/download?path="+url.QueryEscape("config/中文 配置.yml"), "", nil)
	if rec.Code != 200 || rec.Body.String() != "名字: 值\n" {
		t.Fatalf("单个文件原样下：%d %q", rec.Code, rec.Body)
	}
	_, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || params["filename"] != "生存服-中文 配置.yml" {
		t.Errorf("下载名带服务器名前缀：%q %v", rec.Header().Get("Content-Disposition"), err)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("下载的响应头：%v", rec.Header())
	}

	rec = filesReq(h, "GET", filesAPI+"/download?path=config&path=notes.txt", "", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("几项一起打成 zip：%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range zr.File {
		got[f.Name] = true
	}
	for _, want := range []string{"config/a.toml", "config/中文 配置.yml", "notes.txt"} {
		if !got[want] {
			t.Errorf("zip 里应当有 %s：%v", want, got)
		}
	}
	_, params, _ = mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if params["filename"] != "生存服.zip" {
		t.Errorf("根上几项的下载名是服务器名.zip：%q", params["filename"])
	}

	if rec := filesReq(h, "GET", filesAPI+"/download?path=instance.json", "", nil); rec.Code != 200 {
		t.Errorf("本机能下载 MineDeck 自己的文件（只读不等于不能下）：%d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"..%2Fx", "a%5Cb", "C%3A%2FWindows%2Fwin.ini"} {
		if rec := filesReq(h, "GET", filesAPI+"/download?path="+bad, "", nil); rec.Code != 400 {
			t.Errorf("路径 %s 应当 400：%d %s", bad, rec.Code, rec.Body)
		}
	}
	if rec := filesReq(h, "GET", filesAPI+"/download?path=nope.txt", "", nil); rec.Code != 404 {
		t.Errorf("不存在的回 404：%d %s", rec.Code, rec.Body)
	}
}

// 一般的操作走 s.do：列一层、新建、局域网开关本机能改。
func TestFilesRoutesBasic(t *testing.T) {
	h, dir := newFilesServer(t)
	rec := filesReq(h, "GET", filesAPI+"?path=config", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"a.toml"`) {
		t.Fatalf("列一层：%d %s", rec.Code, rec.Body)
	}
	rec = filesReq(h, "POST", filesAPI+"/mkdir", "application/json", strings.NewReader(`{"path":"config","name":"新文件夹"}`))
	if rec.Code != 200 {
		t.Fatalf("新建文件夹：%d %s", rec.Code, rec.Body)
	}
	if st, err := os.Stat(filepath.Join(dir, "config", "新文件夹")); err != nil || !st.IsDir() {
		t.Fatalf("应当建出来：%v", err)
	}
	rec = filesReq(h, "PUT", "/api/files/lan", "application/json", strings.NewReader(`{"write":true}`))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"read":true`) {
		t.Fatalf("本机打开写时读一起开：%d %s", rec.Code, rec.Body)
	}
	if r, w := app.LANFiles(); !r || !w {
		t.Fatalf("开关应当存进设置：%v %v", r, w)
	}
}
