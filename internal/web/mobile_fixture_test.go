//go:build mobilefixture

package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/cloudssh/sshtest"
	"minedeck/internal/fakeserver"
	"minedeck/internal/inst"
)

// 备份要等压缩完成才会返回响应头。单独运行慢用例，避免每次包测试多等半分钟。
func TestMobileSlowBackup(t *testing.T) {
	e := newFullEnv(t)
	game, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(game.Dir, "world", "mobile.dat"))
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := io.CopyN(file, rand.Reader, 64<<20)
	if err = file.Close(); err != nil || writeErr != nil {
		t.Fatalf("write fixture: %v %v", err, writeErr)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/instances/生存服/backups" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(31 * time.Second):
			}
		}
		e.h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	var p phoneTest
	p.do(t, "new", nil, "")
	p.do(t, "open", map[string]any{"connection": map[string]any{
		"kind": "https", "address": srv.URL, "password": lanPass, "pin": fmt.Sprintf("%x", sha256.Sum256(srv.Certificate().Raw)),
	}}, "")
	p.do(t, "backup", nil, "")
	r := p.do(t, "backups", nil, "")
	var saved []inst.BackupInfo
	if json.Unmarshal(r.Data, &saved) != nil || len(saved) != 1 || saved[0].SizeMB < 63 {
		t.Fatal("expected one complete archive")
	}
}

// TestMobileFixture 仅供模拟器集成测试。三种入口全部只听开发机回环，
// 配置写入测试进程的临时文件夹，结束后连同临时存档一起清理。
func TestMobileFixture(t *testing.T) {
	e := newFullEnv(t)
	pass := rand.Text()
	settings, _ := json.Marshal(map[string]any{"lanPassword": pass, "listenLan": true})
	e.call(t, "PUT", "/api/config", string(settings), 200)
	t.Setenv(fakeserver.Env, "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	restore := inst.SetPortProbesForTest(map[int]string{}, nil)
	t.Cleanup(restore)
	if err = e.mgr.SetJava("生存服", 21, exe); err != nil {
		t.Fatal(err)
	}
	game, err := e.mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if game.Status() != "stopped" {
			_ = e.mgr.Kill(game.Name)
			for until := time.Now().Add(20 * time.Second); time.Now().Before(until) && game.Status() != "stopped"; {
				time.Sleep(30 * time.Millisecond)
			}
		}
	})
	tok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	lan := httptest.NewServer(e.h)
	secure := httptest.NewTLSServer(e.h)
	t.Cleanup(func() { lan.CloseClientConnections(); secure.CloseClientConnections(); lan.Close(); secure.Close() })
	port := lan.Listener.Addr().(*net.TCPAddr).Port
	line := fmt.Sprintf("http://127.0.0.1:%d/next/#token=%s\n", port, tok)
	ssh := sshtest.New(t, sshtest.Options{Password: pass, Target: lan.Listener.Addr().String(),
		Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Stdout: line} }})
	testConfig := map[string]any{
		"MD_TEST_HTTP": port, "MD_TEST_HTTPS": secure.Listener.Addr().(*net.TCPAddr).Port,
		"MD_TEST_SSH": ssh.Port(), "MD_TEST_HOSTKEY": ssh.HostKey(), "MD_TEST_PASSWORD": pass,
		"MD_TEST_CERT": fmt.Sprintf("%x", sha256.Sum256(secure.Certificate().Raw)),
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "mobile.json")
	data, err := json.Marshal(testConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Println("MOBILE_FIXTURE", file)
	for until := time.Now().Add(30 * time.Minute); time.Now().Before(until); {
		if _, err = os.Stat(filepath.Join(dir, "done")); err == nil {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}
