//go:build linux

package tunnel

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
)

func TestTunnelKeyFileRecovery(t *testing.T) {
	prepareTunnelCredentialTest(t)
	const own, shared = "test-own-value", "test-shared-value"
	if err := app.SetFrpsToken(shared); err != nil {
		t.Fatal(err)
	}
	first := NewManager()
	a, err := first.Add(Tunnel{Provider: "custom", Name: "单独设置", ServerAddr: "frp.example.com", ServerPort: 7000, LocalPort: 25565, RemotePort: 30001, Credential: own})
	if err != nil {
		t.Fatal(err)
	}
	b, err := first.Add(Tunnel{Provider: "custom", Name: "全局设置", LocalPort: 25565, RemotePort: 30002})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(app.SecretKeyFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	if st := statusOf(t, m, a.ID); st.CredBroken || !st.HasCredential || st.Credential != "" {
		t.Fatal("权限异常时应保留凭据，不标记解不开，也不下发凭据")
	}
	for _, id := range []string{a.ID, b.ID} {
		err := m.Start(id)
		if !errors.Is(err, secret.ErrKeyUnusable) || statusOf(t, m, id).CredBroken {
			t.Fatal("主密钥文件不可用时应拒绝启动，不标记凭据损坏")
		}
		msg := err.Error()
		for _, want := range []string{"secret.key", "0644", "0600", "属主", "运行 MineDeck 的用户"} {
			if !strings.Contains(msg, want) {
				t.Errorf("启动提示缺少 %q", want)
			}
		}
		for _, bad := range []string{"删", "重新填写", own, shared, "keyfile:"} {
			if strings.Contains(msg, bad) {
				t.Fatal("主密钥文件暂时不可用时不应提示删除、重填或泄露凭据")
			}
		}
	}

	// 仍用同一个管理器。用假 frpc 截住启动，检查两种凭据都能重新读到。
	if err := os.Chmod(app.SecretKeyFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := frpcDir("custom")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frpc.exe"), fakeFrpcExe(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := startFrpc
	t.Cleanup(func() { startFrpc = old })
	stop := errors.New("测试里不起 frpc")
	for id, want := range map[string]string{a.ID: own, b.ID: shared} {
		startFrpc = func(cmd *exec.Cmd) error {
			if !slices.Contains(cmd.Env, frpTokenEnv+"="+tomlEscape(want)) {
				t.Fatal("修复权限后应把原凭据交给 frpc")
			}
			cmd.Err = stop
			return cmd.Start()
		}
		if err := m.Start(id); !errors.Is(err, stop) || statusOf(t, m, id).CredBroken {
			t.Fatalf("修复权限后应能直接启动隧道：%v", err)
		}
	}
}

func TestTunnelWrongKeyAfterPermissionRepair(t *testing.T) {
	tempBase(t)
	a, err := NewManager().Add(Tunnel{Provider: "openfrp", Name: "测试", ProxyID: "42", Credential: "test-value"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(app.SecretKeyFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	if statusOf(t, m, a.ID).CredBroken {
		t.Fatal("权限异常时还不能认定凭据解不开")
	}
	if err := os.WriteFile(app.SecretKeyFile(), make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(app.SecretKeyFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(a.ID); err == nil || errors.Is(err, secret.ErrKeyUnusable) || !statusOf(t, m, a.ID).CredBroken {
		t.Fatal("权限恢复后换了主密钥，确实解不开的凭据应标记出来")
	}
	if !statusOf(t, NewManager(), a.ID).CredBroken {
		t.Fatal("主密钥不匹配，重新读入时也应标记凭据解不开")
	}
}
