package web

import (
	"context"
	"fmt"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/instfiles"
)

func TestShutdownCleansPausedUpload(t *testing.T) {
	h, dir := newFilesServer(t)
	g := new(UploadGroup)
	srv := httptest.NewUnstartedServer(h)
	srv.Config.BaseContext = g.BaseContext
	srv.Start()
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	ct, body := multipartOf(t, [2]string{"a.toml", strings.Repeat("x", 128<<10)})
	// 先让上传写进暂存文件，后半段一直不发。原文件仍需完整保留。
	_, err = fmt.Fprintf(conn, "POST %s/upload?path=config&mode=overwrite HTTP/1.1\r\nHost: localhost\r\nX-Token: %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n%s", filesAPI, Token, ct, body.Len(), body.Bytes()[:body.Len()/2])
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, instfiles.StageDir)
	glob := filepath.Join(stage, "*", "f-*.part")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if files, _ := filepath.Glob(glob); len(files) == 1 {
			if st, err := os.Stat(files[0]); err == nil && st.Size() > 0 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("上传没有写入临时文件")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := g.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(stage); len(entries) != 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("退出前应清理临时文件夹：%v %v", entries, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "config", "a.toml")); err != nil || string(b) != "a = 1\n" {
		t.Errorf("原文件被改动，长度 %d，错误 %v", len(b), err)
	}
	req := httptest.NewRequestWithContext(g.BaseContext(nil), http.MethodPost, filesAPI+"/upload", body)
	req.Host = "localhost"
	req.RemoteAddr = net.JoinHostPort(net.IPv4(127, 0, 0, 1).String(), "52000")
	req.Header.Set("X-Token", Token)
	req.Header.Set("Content-Type", ct)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Errorf("退出时应拒绝后来的上传，实际 %d", res.Code)
	}
	if err := g.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

// 助手附件总量超过 16 MiB 后 net/http 会把文件写到系统临时目录。
// 三个附件均小于单件大小上限，第三个还没传完时退出。
func TestShutdownCleansMultipartAttachments(t *testing.T) {
	h, _ := newFilesServer(t)
	d := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, d)
	}
	g := new(UploadGroup)
	srv := httptest.NewUnstartedServer(h)
	srv.Config.BaseContext = g.BaseContext
	srv.Start()
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	body := multipart.NewWriter(conn)
	_, err = fmt.Fprintf(conn, "POST /api/assistant/sessions/fixture/messages HTTP/1.1\r\nHost: localhost\r\nX-Token: %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n", Token, body.FormDataContentType(), 24<<20)
	if err != nil {
		t.Fatal(err)
	}
	chunk := make([]byte, 1<<20)
	for i := range 3 {
		part, err := body.CreateFormFile("files", fmt.Sprintf("%d.png", i))
		if err != nil {
			t.Fatal(err)
		}
		for range 6 {
			if _, err := part.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
	}
	pending := func() bool {
		files, err := filepath.Glob(filepath.Join(d, "multipart-*"))
		if err != nil {
			t.Fatal(err)
		}
		return len(files) > 0
	}
	for end := time.Now().Add(10 * time.Second); !pending(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("附件未暂存到测试临时目录")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := g.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if pending() {
		t.Error("退出时尚有未传完的附件留在临时目录")
	}
}

func TestShutdownRejectsNewUploadsOnly(t *testing.T) {
	g := new(UploadGroup)
	if err := g.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := guardUploads(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	const messages = "/api/assistant/sessions/fixture/messages"
	for _, tc := range []struct {
		path, ct string
		want     int
	}{
		{messages, "application/json", http.StatusNoContent},
		{messages, "multipart/form-data; boundary=test", http.StatusServiceUnavailable},
		{"/api/bg", "multipart/form-data; boundary=test", http.StatusServiceUnavailable},
		{"/api/bg?name=a.png", "image/png", http.StatusServiceUnavailable},
	} {
		r := httptest.NewRequestWithContext(g.BaseContext(nil), http.MethodPost, tc.path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", tc.ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s 返回 %d，应为 %d", tc.path, tc.ct, w.Code, tc.want)
		}
	}
}
