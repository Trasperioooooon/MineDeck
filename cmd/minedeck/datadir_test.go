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

func TestRootWarning(t *testing.T) {
	msg := rootWarning("linux", 0)
	for _, want := range []string{"服务器和插件", "root", "普通用户", "安装脚本", "服务"} {
		if !strings.Contains(msg, want) {
			t.Errorf("root 提醒缺少 %q：%q", want, msg)
		}
	}
	if rootWarning("linux", 1000) != "" || rootWarning("darwin", 0) != "" || rootWarning("windows", 0) != "" {
		t.Fatal("仅在 Linux 上有效用户为 root 时才应提醒")
	}
}

func TestValidateDataDir(t *testing.T) {
	for _, tc := range []struct {
		goos, flagDir, envDir, want string
	}{
		{"windows", "data", "", "参数 -datadir"},
		{"windows", "", "data", "环境变量 MINEDECK_DATA_DIR"},
		{"windows", "data", "env", "参数 -datadir"},
		{"windows", "", "", ""},
		{"linux", "data", "env", ""},
		{"linux", "", "env", ""},
		{"linux", "", "", ""},
		{"darwin", "data", "env", ""},
		{"darwin", "", "env", ""},
		{"darwin", "", "", ""},
	} {
		err := validateDataDir(tc.goos, tc.flagDir, tc.envDir)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%+v 应放行：%v", tc, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "仅在 Linux 和 macOS 上可用") {
			t.Errorf("%+v 应指出不支持的数据目录入口，实际为 %v", tc, err)
		}
	}
}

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
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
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

// -minimized 的帮助文字按系统：Windows 上照旧；Linux 上没有窗口和托盘，不提它们能做什么。
func TestMinimizedUsageByOS(t *testing.T) {
	if got := minimizedUsage("windows"); got != "启动后隐藏窗口到托盘（配合开机自启）" {
		t.Errorf("Windows 的帮助变了：%q", got)
	}
	if got := minimizedUsage("linux"); strings.Contains(got, "隐藏窗口到托盘") {
		t.Errorf("Linux：%q", got)
	}
}
