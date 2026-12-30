package dl

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

type closeBody struct {
	io.Reader
	done func()
}

func (b closeBody) Close() error { b.done(); return nil }

func TestDownloadedPartDisappears(t *testing.T) {
	for _, stage := range []string{"校验前", "改名前"} {
		t.Run(stage, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "part-test")
			if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			remove := func() {
				if err := os.Remove(dst + ".part"); err != nil {
					t.Fatal(err)
				}
			}
			restore := SetRetryWait(func(int) time.Duration { return 0 })
			defer restore()
			old := atomicfile.Hook
			defer func() { atomicfile.Hook = old }()
			n := 0
			hc := &http.Client{Transport: atomicRoundTripper(func(*http.Request) (*http.Response, error) {
				n++
				body := closeBody{strings.NewReader("new"), func() {
					if stage == "校验前" {
						remove()
					}
				}}
				return &http.Response{StatusCode: 200, Header: make(http.Header), ContentLength: 3, Body: body}, nil
			})}
			if stage == "改名前" {
				atomicfile.Hook = func(path string) {
					if path == dst {
						remove()
					}
				}
			}
			sum := sha256.Sum256([]byte("new"))
			err := Fetch(t.Context(), Request{URLs: []string{"https://one.example/file", "https://two.example/file"}, Dest: dst, SHA256: hex.EncodeToString(sum[:]), Client: hc}, nil)
			if err == nil || !strings.Contains(errhint.FromError(err), "临时文件") || !errors.Is(err, os.ErrNotExist) || n != 1 {
				t.Fatalf("应保留系统错误并停止换源，尝试 %d 次，错误 %v", n, err)
			}
			if !errors.Is(err, ErrPartGone) {
				t.Fatal("调用方应能识别临时文件消失")
			}
			// 安装任务把下载错误嵌入上层消息，提示则沿错误链单独读取。
			outer := msg.Errorf("test.install", msg.Args{"error": msg.Cause(err)}, "安装失败：%w", err)
			cause, _ := msg.FromError(outer).Args["error"].(*msg.Message)
			hint := errhint.MessageFor(outer, errhint.FromError(outer))
			for key, m := range map[string]*msg.Message{"errorMsg": cause, "hintMsg": hint} {
				if m == nil || m.ID != "download.partGone" || m.Text != ErrPartGone.Error() {
					t.Errorf("%s 应保留 download.partGone，实际 %#v", key, m)
				}
			}
			if data, err := os.ReadFile(dst); err != nil || string(data) != "old" {
				t.Fatal("原文件不应被替换")
			}
		})
	}
}

func TestMissingPartNeedsExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, part := range []string{filepath.Join(dir, "gone", "f.part"), filepath.Join(dir, "exists.part")} {
		if filepath.Dir(part) == dir {
			if err := os.WriteFile(part, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := missingPart(part, os.ErrNotExist); err != os.ErrNotExist {
			t.Fatalf("目标目录消失或临时文件仍在时应保留原错误，实际 %v", err)
		}
	}
}
