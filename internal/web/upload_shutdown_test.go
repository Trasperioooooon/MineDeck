package web

import (
	"context"
	"fmt"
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
