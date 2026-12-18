package web

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// 大文件上传暂存已迁入 <CacheDir>/uploads/（绝不写系统临时目录 /tmp）：
//   - 临时盘 os.TempDir() 余量只有 1 字节时，小文件与超过 multipartMemory 的大文件仍可照常上传；
//   - 当 <CacheDir>/uploads/ 所在卷余量不足时，超过 multipartMemory 或长度未知的上传应报 507，并写明暂存目录与盘符；
//   - 小于 multipartMemory 的上传整段留在内存、不落暂存文件，照常成功。
func TestUploadChecksTempDiskOnlyWhenSpoolingPossible(t *testing.T) {
	e := newFullEnv(t)
	oldFree := uploadDiskFree
	t.Cleanup(func() { uploadDiskFree = oldFree })

	under := func(parent, target string) bool {
		if parent == "" {
			return false
		}
		p := strings.ToLower(filepath.Clean(parent))
		c := strings.ToLower(filepath.Clean(target))
		return c == p || strings.HasPrefix(c, p+string(filepath.Separator))
	}

	// 1. 就算系统临时盘 os.TempDir() 只剩 1 字节、CacheDir 空间充足：大/小上传都不触碰系统临时盘，应当成功
	tempSpool := t.TempDir()
	t.Setenv("TMP", tempSpool)
	t.Setenv("TEMP", tempSpool)
	uploadDiskFree = func(p string) (int64, error) {
		if under(app.CacheDir, p) {
			return 1 << 40, nil
		}
		return 1, nil
	}

	oldMem := multipartMemory
	multipartMemory = 16
	t.Cleanup(func() { multipartMemory = oldMem })

	bigViaCleanCache := multipartRequest(t, "/api/transfer/upload", "pack.mdpack", mdpackBytes(true))
	bigViaCleanCache.Host = "127.0.0.1"
	bigViaCleanCache.RemoteAddr = "127.0.0.1:52000"
	resClean := httptest.NewRecorder()
	e.h.ServeHTTP(resClean, bigViaCleanCache)
	if resClean.Code != 200 {
		t.Fatalf("系统临时盘空间紧张时走 CacheDir/uploads 暂存应当成功：HTTP %d %s", resClean.Code, resClean.Body.String())
	}
	if ents, _ := os.ReadDir(tempSpool); len(ents) != 0 {
		t.Fatalf("不应往系统临时盘写入任何暂存文件：%v", ents)
	}

	// 2. 缓存暂存目录 <CacheDir>/uploads/ 空间不足，而小文件（<= multipartMemory）留在内存不查盘，仍成功
	multipartMemory = 64 << 20
	uploadDiskFree = func(p string) (int64, error) {
		if under(filepath.Join(app.CacheDir, "uploads"), p) {
			return 1, nil
		}
		return 1 << 40, nil
	}
	smallReq := multipartRequest(t, "/api/transfer/upload", "pack.mdpack", mdpackBytes(true))
	smallReq.Host = "127.0.0.1"
	smallReq.RemoteAddr = "127.0.0.1:52000"
	smallRes := httptest.NewRecorder()
	e.h.ServeHTTP(smallRes, smallReq)
	if smallRes.Code != 200 {
		t.Fatalf("小文件上传不应被暂存盘余量拦截：HTTP %d %s", smallRes.Code, smallRes.Body.String())
	}

	// 3. 超过 multipartMemory 时走 <CacheDir>/uploads/ 盘余量检查并报 507
	multipartMemory = 16
	bigReq := multipartRequest(t, "/api/transfer/upload", "pack.mdpack", mdpackBytes(true))
	bigReq.Host = "127.0.0.1"
	bigReq.RemoteAddr = "127.0.0.1:52000"
	bigRes := httptest.NewRecorder()
	e.h.ServeHTTP(bigRes, bigReq)
	if bigRes.Code != 507 {
		t.Fatalf("超过 multipartMemory 的上传应返回 507：HTTP %d %s", bigRes.Code, bigRes.Body.String())
	}
	msg := bigRes.Body.String()
	if !strings.Contains(msg, "暂存") {
		t.Fatalf("报错应写明是上传暂存目录：%s", msg)
	}
	if vol := filepath.VolumeName(app.CacheDir); vol != "" && !strings.Contains(msg, vol) {
		t.Fatalf("报错应带上盘符 %q：%s", vol, msg)
	}

	// 4. 恢复默认 64 MiB 后，长度未知（ContentLength == -1）的上传同样按 <CacheDir>/uploads/ 查并报 507
	multipartMemory = 64 << 20
	unkReq := multipartRequest(t, "/api/transfer/upload", "pack.mdpack", mdpackBytes(true))
	rawBody := new(bytes.Buffer)
	_, _ = rawBody.ReadFrom(unkReq.Body)
	unkReq2 := httptest.NewRequest("POST", "/api/transfer/upload", struct{ *bytes.Buffer }{rawBody})
	unkReq2.Header = unkReq.Header.Clone()
	unkReq2.Host = "127.0.0.1"
	unkReq2.RemoteAddr = "127.0.0.1:52000"
	unkReq2.ContentLength = -1
	unkRes := httptest.NewRecorder()
	e.h.ServeHTTP(unkRes, unkReq2)
	if unkRes.Code != 507 || !strings.Contains(unkRes.Body.String(), "暂存") {
		t.Fatalf("长度未知的上传应按暂存目录检查报 507 并写明「暂存」：HTTP %d %s", unkRes.Code, unkRes.Body.String())
	}
}
