package cloudconn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
)

// 不注入内存存储，走真的 app.Secrets()（Windows 上是 DPAPI，Linux 上是主密钥文件）：
// 密码和会话加密落进 secrets.json，文件里没有明文；重建管理器以后靠存下的会话免密恢复，不再登录。
func TestRealSecretsStore(t *testing.T) {
	r := newRemote(t, false)
	_, _ = setup(t) // 只借它准备临时的 app.Base、配置和主密钥目录
	// macOS 等平台还没有本机加密存储（internal/secret/secret_other.go 一律报错）；云服务器只在 Windows 版用
	if _, err := secret.Seal("probe"); err != nil {
		t.Skipf("这个平台没有本机加密存储，跳过：%v", err)
	}
	m := New(Options{Port: 27333, FrameOK: func() bool { return true }})
	defer m.Close()
	id := add(t, "真存储", r.URL)
	yes := true
	connect(t, m, id, testPassword, &yes, Connected)
	m.Close()

	raw, err := os.ReadFile(app.SecretsFile())
	if err != nil {
		t.Fatalf("应当写出 secrets.json：%v", err)
	}
	if strings.Contains(string(raw), testPassword) {
		t.Fatal("secrets.json 里不应当出现明文密码")
	}
	for _, key := range []string{passwordKey(id), "cloud." + id + ".session"} {
		if set, unreadable := app.Secrets().State(key); !set || unreadable {
			t.Fatalf("%s 应当已加密存好（set=%v unreadable=%v）", key, set, unreadable)
		}
	}
	if filepath.Dir(app.SecretsFile()) != app.Base {
		t.Fatalf("secrets.json 应当在临时目录里：%s", app.SecretsFile())
	}

	before := r.logins.Load()
	m2 := New(Options{Port: 27333, FrameOK: func() bool { return true }})
	defer m2.Close()
	connect(t, m2, id, "", nil, Connected)
	if r.logins.Load() != before {
		t.Fatal("重建管理器以后应当靠存下的会话恢复，不再登录")
	}
}
