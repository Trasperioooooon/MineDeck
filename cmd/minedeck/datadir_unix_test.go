//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
)

// 客户端只拿到 Config 生成的命令和参数，不继承主程序的数据目录设置。
func TestMCPBridgeFromConfig(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "我的 数据")
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(base, "secrets.json")
	raw, _ := json.Marshal(map[string]string{mcp.KeyName: "test-bridge-token"})
	if err := os.WriteFile(keyFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	svc := mcp.New(mcp.Options{Ops: ops.NewRegistry(nil), Dir: mcp.DataDir(base), Keys: secret.NewStore(keyFile), Exe: exe})
	if err := svc.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc)
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	svc.Start(port, port)
	defer svc.Stop()

	cfg, err := svc.Config()
	if err != nil {
		t.Fatal(err)
	}
	var client struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	for _, snippet := range cfg.Snippets {
		if snippet.ID == "claude" {
			if err := json.Unmarshal([]byte(snippet.Text), &client); err != nil {
				t.Fatal(err)
			}
		}
	}
	entry := client.MCPServers["minedeck"]
	if entry.Command != exe || len(entry.Args) == 0 || entry.Args[0] != "-mcp" {
		t.Fatalf("未生成桥的启动命令：%+v", entry)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, entry.Command, entry.Args...)
	cmd.Env = append(os.Environ(), cmdHelperEnv+"=mcp-bridge", app.EnvDataDir+"=")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}` + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || !bytes.Contains(out, []byte(`"protocolVersion":"2025-06-18"`)) {
		t.Fatalf("按生成的配置启动桥未能完成握手：%v，输出 %s，标准错误 %s", err, out, stderr.String())
	}
}
