//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/web"
)

func startLocalSocketServer(handler http.Handler) (sockPath string, stopFn func(), err error) {
	dataDir, err := app.EnsureDataDir()
	if err != nil {
		return "", nil, err
	}
	sockPath = filepath.Join(dataDir, "local.sock")
	_ = os.Remove(sockPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return "", nil, fmt.Errorf("无法创建本机管理套接字 %s：%w", sockPath, err)
	}
	if cerr := os.Chmod(sockPath, 0o600); cerr != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return "", nil, fmt.Errorf("设置 local.sock 权限失败：%w", cerr)
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
			return mcp.WithLocalSocket(ctx)
		},
	}
	go func() {
		if ser := srv.Serve(ln); ser != nil && !errors.Is(ser, http.ErrServerClosed) {
			_, _ = fmt.Fprintf(os.Stderr, "local.sock 服务退出: %v\n", ser)
		}
	}()
	return sockPath, func() {
		_ = srv.Close()
		_ = os.Remove(sockPath)
	}, nil
}

func callLocalSocket(dataRoot, apiPath string, payload any, out any) error {
	sockPath := filepath.Join(dataRoot, "data", "local.sock")
	if _, err := os.Stat(sockPath); err != nil {
		return fmt.Errorf("找不到运行中服务的管理套接字（%s）：%w", sockPath, err)
	}
	tok, err := web.ReadLocalTokenForCLI(dataRoot)
	if err != nil {
		return fmt.Errorf("读取本机令牌失败：%w", err)
	}
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	} else {
		bodyReader = bytes.NewReader([]byte("{}"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost"+apiPath, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Token", tok)

	d := &net.Dialer{Timeout: 3 * time.Second}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
				return d.DialContext(c, "unix", sockPath)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接运行中 MineDeck 失败：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errBody) == nil && errBody.Error != "" {
			return fmt.Errorf("%s (HTTP %d)", errBody.Error, resp.StatusCode)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func probeSingleWriter(dataDir string) (release func(), acquired bool, err error) {
	return acquireSingleInstance(dataDir)
}
