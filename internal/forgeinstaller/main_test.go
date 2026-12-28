package forgeinstaller

import (
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl/dltest"
)

// TestMain 限制下载客户端只连接本机测试服务器。配置、日志和共享缓存都写入临时目录。
func TestMain(m *testing.M) {
	dltest.NoInternet()
	dir, err := os.MkdirTemp("", "forgeinstaller-test")
	if err != nil {
		panic(err)
	}
	app.Base = dir
	app.CacheDir = filepath.Join(dir, "cache")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
