package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/secret"
)

func TestMCPBridgeOptionsAndBridgeUseUnifiedDataDir(t *testing.T) {
	t.Cleanup(func() {
		app.SetDataDir("")
		secret.SetKeyDir("")
	})

	envDir := filepath.Join(t.TempDir(), "env-data")
	flagDir := filepath.Join(t.TempDir(), "flag-data")
	t.Setenv(app.EnvDataDir, envDir)
	app.SetDataDir("")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantExeDir := filepath.Dir(exe)

	// 1. 环境变量生效。
	optsEnv, err := mcpBridgeOptions(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("mcpBridgeOptions(env) 失败: %v", err)
	}
	if optsEnv.Dir != mcp.DataDir(envDir) {
		t.Fatalf("环境变量下 MCP Dir = %q, want %q", optsEnv.Dir, mcp.DataDir(envDir))
	}
	if optsEnv.Base != wantExeDir {
		t.Fatalf("MCP Base = %q, want %q", optsEnv.Base, wantExeDir)
	}

	// 2. -datadir 优先于环境变量，且能从指定数据目录读取 secrets.json 与 data/mcp/runtime.json 完成转发。
	app.SetDataDir(flagDir)
	if err := os.MkdirAll(mcp.DataDir(flagDir), 0o755); err != nil {
		t.Fatal(err)
	}
	const wantToken = "mcp-datadir-secret-token"
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		secret.SetKeyDir(flagDir)
		if err := secret.NewStore(filepath.Join(flagDir, "secrets.json")).Set(mcp.KeyName, wantToken); err != nil {
			t.Fatalf("写入 secrets.json 失败: %v", err)
		}
	} else {
		raw, _ := json.Marshal(map[string]string{mcp.KeyName: wantToken})
		if err := os.WriteFile(filepath.Join(flagDir, "secrets.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	rtBytes, _ := json.Marshal(mcp.Runtime{
		V:       1,
		PID:     os.Getpid(),
		Port:    port,
		Exe:     exe,
		Version: app.Version,
		Started: time.Now().Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(mcp.DataDir(flagDir), mcp.RuntimeFile), rtBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	var outBuf, errBuf bytes.Buffer
	reqLine := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	optsFlag, err := mcpBridgeOptions(strings.NewReader(reqLine), &outBuf, &errBuf)
	if err != nil {
		t.Fatalf("mcpBridgeOptions(flag) 失败: %v", err)
	}
	if optsFlag.Dir != mcp.DataDir(flagDir) {
		t.Fatalf("-datadir 下 MCP Dir = %q, want %q", optsFlag.Dir, mcp.DataDir(flagDir))
	}
	if err := mcp.Bridge(context.Background(), optsFlag); err != nil {
		t.Fatalf("mcp.Bridge 失败: %v (stderr=%s)", err, errBuf.String())
	}
	if gotAuth != "Bearer "+wantToken {
		t.Fatalf("转发请求未带指定数据目录的令牌：Authorization=%q", gotAuth)
	}
	if !strings.Contains(outBuf.String(), `"ok":true`) {
		t.Fatalf("未收到本地 MCP 服务回包：%q (stderr=%s)", outBuf.String(), errBuf.String())
	}
}
