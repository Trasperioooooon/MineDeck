package dl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// B5-29：带校验值的文件下载中途断流后，下一趟发 Range 续传并整文件校验通过。
func TestFetchResumesWithHashAfterMidStreamDrop(t *testing.T) {
	oldWait := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = oldWait }()

	payload := bytes.Repeat([]byte("MineDeck-Resume-Chunk-0123456789"), 2048) // 64 KB
	sum := sha256Hex(payload)
	cut := len(payload) / 2
	var hits atomic.Int32
	var gotRange string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:cut])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			// 主动断开连接，模拟中途断流
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		gotRange = r.Header.Get("Range")
		start := 0
		if strings.HasPrefix(gotRange, "bytes=") {
			s, _, _ := strings.Cut(strings.TrimPrefix(gotRange, "bytes="), "-")
			start, _ = strconv.Atoi(s)
		}
		rest := payload[start:]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(len(rest)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(rest)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "server.jar")
	if err := Fetch(context.Background(), Request{
		URLs:   []string{srv.URL + "/server.jar"},
		Dest:   dest,
		SHA256: sum,
	}, nil); err != nil {
		t.Fatalf("续传应成功：%v", err)
	}
	if !strings.HasPrefix(gotRange, "bytes=") || gotRange == "bytes=0-" {
		t.Fatalf("第二趟应携带非零 Range，实际 %q", gotRange)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("落盘内容与原文件不一致（err=%v, len=%d）", err, len(got))
	}
}

// B5-29：服务端忽略 Range 返回 200 OK 时，清空旧残片从头写入，不会重复拼接。
func TestFetchResumeFallback200TruncatesPart(t *testing.T) {
	payload := bytes.Repeat([]byte("FULL200"), 1024)
	sum := sha256Hex(payload)
	dest := filepath.Join(t.TempDir(), "a.jar")
	if err := os.WriteFile(dest+".part", payload[:500], 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	if err := Fetch(context.Background(), Request{URLs: []string{srv.URL + "/a.jar"}, Dest: dest, SHA256: sum}, nil); err != nil {
		t.Fatalf("200 回退应成功：%v", err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("200 回退后文件内容损坏（len=%d, want=%d）", len(got), len(payload))
	}
}

// B5-29：换源续传拼出坏文件时，自动删掉残片并从字节 0 重下成功，不误报 ErrVerify。
func TestFetchResumeBadSpliceRetriesFromZero(t *testing.T) {
	payload := bytes.Repeat([]byte("GOODDATA"), 1024)
	sum := sha256Hex(payload)
	dest := filepath.Join(t.TempDir(), "spliced.jar")
	// 预先放半截错误内容，模拟前一个坏镜像留下的残片
	if err := os.WriteFile(dest+".part", bytes.Repeat([]byte("BAD!"), 256), 0o644); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
			s, _, _ := strings.Cut(strings.TrimPrefix(rng, "bytes="), "-")
			start, _ := strconv.Atoi(s)
			rest := payload[start:]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", strconv.Itoa(len(rest)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(rest)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	if err := Fetch(context.Background(), Request{URLs: []string{srv.URL + "/spliced.jar"}, Dest: dest, SHA256: sum}, nil); err != nil {
		t.Fatalf("拼接校验失败后应从头重下并成功：%v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("应先 206 校验失败再从头 200 重下（2 次），实际 %d 次", hits.Load())
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("重下后内容不对")
	}
}

// B5-29：无校验值且无 ETag 时绝不发送 Range 续传。
func TestFetchWithoutHashOrETagNeverResumes(t *testing.T) {
	payload := bytes.Repeat([]byte("NOHASH"), 512)
	dest := filepath.Join(t.TempDir(), "plain.bin")
	if err := os.WriteFile(dest+".part", payload[:200], 0o644); err != nil {
		t.Fatal(err)
	}
	var sawRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawRange = r.Header.Get("Range")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	if err := Fetch(context.Background(), Request{URLs: []string{srv.URL + "/plain.bin"}, Dest: dest}, nil); err != nil {
		t.Fatal(err)
	}
	if sawRange != "" {
		t.Fatalf("无校验值无 ETag 时不应发 Range，实际 %q", sawRange)
	}
}

// B5-29：无校验值但同 URL 带有 ETag 时，用 If-Range + Range 续传。
func TestFetchWithoutHashResumesWithETagIfRange(t *testing.T) {
	oldWait := retryWait
	retryWait = func(int) time.Duration { return time.Millisecond }
	defer func() { retryWait = oldWait }()

	payload := bytes.Repeat([]byte("ETAG-RESUME-1234"), 1024)
	cut := len(payload) / 2
	const etag = `"v1-abc"`
	var hits atomic.Int32
	var gotIfRange, gotRange string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("ETag", etag)
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:cut])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		gotRange = r.Header.Get("Range")
		gotIfRange = r.Header.Get("If-Range")
		start := 0
		if strings.HasPrefix(gotRange, "bytes=") {
			s, _, _ := strings.Cut(strings.TrimPrefix(gotRange, "bytes="), "-")
			start, _ = strconv.Atoi(s)
		}
		rest := payload[start:]
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(len(rest)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(rest)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "etag.bin")
	if err := Fetch(context.Background(), Request{URLs: []string{srv.URL + "/etag.bin"}, Dest: dest}, nil); err != nil {
		t.Fatalf("ETag If-Range 续传应成功：%v", err)
	}
	if gotIfRange != etag || !strings.HasPrefix(gotRange, "bytes=") {
		t.Fatalf("应带 If-Range=%q 与 Range，实际 If-Range=%q Range=%q", etag, gotIfRange, gotRange)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("文件内容不一致")
	}
}
