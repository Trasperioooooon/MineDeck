//go:build darwin

package secret

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
)

const testAccountName = "test-master-key"

var (
	reTestServiceName = regexp.MustCompile(`^com\.minedeck\.secret\.test\.([0-9]+)-[0-9a-f]{16}$`)

	activeTestMu       sync.Mutex
	activeTestServices = map[string]string{} // service -> markerFilePath
)

func TestMain(m *testing.M) {
	sweepDeadTestKeychainMarkers()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		cleanupAllActiveTestServices()
		os.Exit(130)
	}()

	code := m.Run()
	cleanupAllActiveTestServices()
	os.Exit(code)
}

func testMarkerDir() (string, error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("minedeck-kc-test-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("钥匙串测试标记目录不是普通文件夹")
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// sweepDeadTestKeychainMarkers 清理历史异常崩溃（如 SIGKILL）遗留的专用测试条目，绝不扫描或列举用户钥匙串。
func sweepDeadTestKeychainMarkers() {
	dir, err := testMarkerDir()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cli := &securityCLIBackend{timeout: testSecurityTimeout}
	for _, ent := range entries {
		name := ent.Name()
		sub := reTestServiceName.FindStringSubmatch(name)
		if len(sub) != 2 {
			continue
		}
		pid, err := strconv.Atoi(sub[1])
		if err != nil || pid <= 0 {
			continue
		}
		if kerr := unix.Kill(pid, 0); !errors.Is(kerr, unix.ESRCH) {
			continue
		}
		_ = cli.delete("", name, testAccountName)
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func cleanupAllActiveTestServices() {
	activeTestMu.Lock()
	pending := make(map[string]string, len(activeTestServices))
	for k, v := range activeTestServices {
		pending[k] = v
	}
	activeTestServices = map[string]string{}
	activeTestMu.Unlock()

	if len(pending) == 0 {
		return
	}
	cli := &securityCLIBackend{timeout: testSecurityTimeout}
	for svc, marker := range pending {
		_ = cli.delete("", svc, testAccountName)
		if marker != "" {
			_ = os.Remove(marker)
		}
	}
}

func registerRealTestService(t *testing.T, cli *securityCLIBackend) string {
	t.Helper()
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatal(err)
	}
	svc := fmt.Sprintf("%s%d-%s", testServicePrefix, os.Getpid(), hex.EncodeToString(rnd[:]))
	if !reTestServiceName.MatchString(svc) {
		t.Fatalf("生成的测试服务名不符合隔离格式: %s", svc)
	}

	dir, err := testMarkerDir()
	if err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(dir, svc)
	fd, err := unix.Open(markerPath, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = unix.Write(fd, []byte(strconv.Itoa(os.Getpid())+"\n"))
	_ = unix.Close(fd)

	activeTestMu.Lock()
	activeTestServices[svc] = markerPath
	activeTestMu.Unlock()

	t.Cleanup(func() {
		delErr := cli.delete("", svc, testAccountName)
		if delErr != nil && !errors.Is(delErr, errKeychainItemNotFound) {
			t.Errorf("清理测试钥匙串条目 %s 失败: %v", svc, delErr)
		}
		if got, gerr := cli.get("", svc, testAccountName); !errors.Is(gerr, errKeychainItemNotFound) {
			clear(got)
			t.Errorf("清理后测试钥匙串条目 %s 仍未移除: err=%v", svc, gerr)
		}
		activeTestMu.Lock()
		delete(activeTestServices, svc)
		activeTestMu.Unlock()
		_ = os.Remove(markerPath)
	})
	return svc
}

func withStubBackend(t *testing.T, b keychainBackend, svc, acct string) {
	t.Helper()
	backendMu.Lock()
	oldB, oldSvc, oldAcct := activeBackend, activeService, activeAccount
	activeBackend, activeService, activeAccount = b, svc, acct
	backendMu.Unlock()

	readableMu.Lock()
	readable = map[string]bool{}
	readableMu.Unlock()

	t.Cleanup(func() {
		backendMu.Lock()
		activeBackend, activeService, activeAccount = oldB, oldSvc, oldAcct
		backendMu.Unlock()
		readableMu.Lock()
		readable = map[string]bool{}
		readableMu.Unlock()
	})
}

func bindTempDir(t *testing.T) string {
	t.Helper()
	old := KeyDir()
	dir := t.TempDir()
	SetKeyDir(dir)
	t.Cleanup(func() { SetKeyDir(old) })
	return dir
}

// userScopedFakeBackend 模拟真实 macOS 钥匙串行为：主密钥按 (service, account) 绑定当前用户，不绑文件夹路径。
type userScopedFakeBackend struct {
	mu       sync.Mutex
	items    map[string][]byte
	getErr   error
	addErr   error
	addCalls atomic.Int32
}

func newUserScopedFakeBackend() *userScopedFakeBackend {
	return &userScopedFakeBackend{items: map[string][]byte{}}
}

func (f *userScopedFakeBackend) slot(service, account string) string {
	return service + "\x00" + account
}

func (f *userScopedFakeBackend) get(_, service, account string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	v, ok := f.items[f.slot(service, account)]
	if !ok {
		return nil, errKeychainItemNotFound
	}
	out := make([]byte, len(v))
	copy(out, v)
	return out, nil
}

func (f *userScopedFakeBackend) add(_, service, account string, key []byte) error {
	f.addCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.addErr != nil {
		return f.addErr
	}
	k := f.slot(service, account)
	if _, exists := f.items[k]; exists {
		return errKeychainDuplicateItem
	}
	cp := make([]byte, len(key))
	copy(cp, key)
	f.items[k] = cp
	return nil
}

func (f *userScopedFakeBackend) delete(_, service, account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := f.slot(service, account)
	v, exists := f.items[k]
	if !exists {
		return errKeychainItemNotFound
	}
	clear(v)
	delete(f.items, k)
	return nil
}

func TestDarwinSealUnsealGCMFormatAndFolderMove(t *testing.T) {
	fake := newUserScopedFakeBackend()
	withStubBackend(t, fake, prodServiceName, prodAccountName)
	dirA := bindTempDir(t)

	for _, plain := range []string{"cf-token-abc", `a+b&c"d'e<f>g\h 中文 😀`, strings.Repeat("m", 4096)} {
		s1, err := Seal(plain)
		if err != nil {
			t.Fatalf("Seal failed: %v", err)
		}
		s2, err := Seal(plain)
		if err != nil {
			t.Fatalf("second Seal failed: %v", err)
		}
		if !strings.HasPrefix(s1, "keychain:") || !IsSealed(s1) {
			t.Fatalf("密文前缀不符: %.32q", s1)
		}
		if s1 == s2 {
			t.Fatal("同一明文连续两次加密应使用不同随机 Nonce")
		}
		got, err := Unseal(s1)
		if err != nil || got != plain {
			t.Fatalf("Unseal 不一致: err=%v len=%d", err, len(got))
		}
	}

	if s, err := Seal(""); s != "" || err != nil {
		t.Fatalf("空串应原样返回: %q %v", s, err)
	}
	if got, err := Unseal("legacy-plain-value"); got != "legacy-plain-value" || err != nil {
		t.Fatalf("旧版明文应原样返回: %q %v", got, err)
	}
	if fake.addCalls.Load() != 1 {
		t.Fatalf("主密钥应只在首次加密时创建 1 次，实际 %d 次", fake.addCalls.Load())
	}

	// 独立用标准库 AES-256-GCM 校验二进制布局 nonce(12B) || ciphertext || tag(16B)。
	sample, err := Seal("verify-gcm-layout")
	if err != nil {
		t.Fatal(err)
	}
	rawKey, err := fake.get(dirA, prodServiceName, prodAccountName)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(rawKey)
	blob, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sample, "keychain:"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := gcm.Open(nil, blob[:gcm.NonceSize()], blob[gcm.NonceSize():], nil)
	if err != nil || string(pt) != "verify-gcm-layout" {
		t.Fatalf("独立 AES-256-GCM 验算失败: err=%v", err)
	}

	// 模拟用户将整个数据目录挪动到新位置 dirB：因 Account 不绑路径，同一用户下无缝解开。
	stA := NewStore(filepath.Join(dirA, "secrets.json"))
	if err := stA.Set("ai.key", "moved-folder-secret"); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	copiedBytes, err := os.ReadFile(filepath.Join(dirA, "secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "secrets.json"), copiedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	SetKeyDir(dirB)
	stB := NewStore(filepath.Join(dirB, "secrets.json"))
	if got, err := stB.Get("ai.key"); err != nil || got != "moved-folder-secret" {
		t.Fatalf("移动数据目录后应无缝解开旧密文: err=%v", err)
	}
}

func TestDarwinTamperAndCrossPlatformPrefixes(t *testing.T) {
	fake := newUserScopedFakeBackend()
	withStubBackend(t, fake, prodServiceName, prodAccountName)
	bindTempDir(t)

	sealed, err := Seal("tamper-check-value")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "keychain:"))
	if err != nil {
		t.Fatal(err)
	}
	flip := func(i int) string {
		cp := append([]byte(nil), raw...)
		cp[i] ^= 0xff
		return "keychain:" + base64.StdEncoding.EncodeToString(cp)
	}

	cases := []struct {
		name string
		in   string
	}{
		{"empty", "keychain:"},
		{"bad-base64", "keychain:@@@not-base64@@@"},
		{"truncated", "keychain:" + base64.StdEncoding.EncodeToString(raw[:16])},
		{"tamper-nonce", flip(0)},
		{"tamper-body", flip(12)},
		{"tamper-tag", flip(len(raw) - 1)},
		{"windows-dpapi", "dpapi:AQAAANCMnd8BFdERjHoAwE/Cl+sBAAAA"},
		{"linux-keyfile", "keyfile:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
	}
	for _, tc := range cases {
		got, err := Unseal(tc.in)
		if got != "" || !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrKeyUnusable) {
			t.Fatalf("%s: 期望仅返回 ErrUnreadable，实际 got=%q err=%v", tc.name, got, err)
		}
		if Readable(tc.in) {
			t.Fatalf("%s: Readable 必须为 false", tc.name)
		}
		if strings.Contains(err.Error(), "cipher:") || strings.Contains(err.Error(), "authentication failed") {
			t.Fatalf("%s: 报错不应暴露英文底层密码学短语: %q", tc.name, err.Error())
		}
		if herr := hintcheck.CheckUIHint(errhint.FromError(err)); herr != nil {
			t.Fatalf("%s: Hint 不符合界面规范: %v", tc.name, herr)
		}
	}
}

func TestDarwinFourErrorScenariosAndUIHints(t *testing.T) {
	fake := newUserScopedFakeBackend()
	withStubBackend(t, fake, prodServiceName, prodAccountName)
	dir := bindTempDir(t)

	st := NewStore(filepath.Join(dir, "secrets.json"))
	if err := st.Set("cf.key", "initial-cf-secret"); err != nil {
		t.Fatal(err)
	}
	if err := st.Set("ai.key", "initial-ai-secret"); err != nil {
		t.Fatal(err)
	}
	origDisk, err := os.ReadFile(filepath.Join(dir, "secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	SetKeyDir(dir) // 清空已缓存的 readable

	// 场景 ①（用户点拒绝 -128）与场景 ②（钥匙串锁着 / 无图形会话 -25308 / -25293）：
	for _, sc := range []struct {
		name    string
		stubErr error
		wantSub string
	}{
		{"user-denied", errKeychainUserCanceled, "取消钥匙串授权"},
		{"locked-or-no-ui", errKeychainLockedOrNoUI, "系统钥匙串已锁定"},
	} {
		fake.mu.Lock()
		fake.getErr = sc.stubErr
		fake.mu.Unlock()

		// 读路径：归类 ErrKeyUnusable + ErrUnreadable，不混入 Linux 字样，不缓存负面结果。
		_, rerr := st.Get("cf.key")
		if !errors.Is(rerr, ErrKeyUnusable) || !errors.Is(rerr, ErrUnreadable) {
			t.Fatalf("%s 读错误分类不对: %v", sc.name, rerr)
		}
		if strings.Contains(rerr.Error(), "主密钥文件") || strings.Contains(rerr.Error(), "secret.key") {
			t.Fatalf("%s 读错误混入了 Linux 文件字样: %q", sc.name, rerr.Error())
		}
		rhint := errhint.FromError(rerr)
		if herr := hintcheck.CheckUIHint(rhint); herr != nil || !strings.Contains(rhint, sc.wantSub) {
			t.Fatalf("%s 读 Hint 不合规: hint=%q err=%v", sc.name, rhint, herr)
		}

		// 写路径：立即中止报错，不新建主密钥，不改写磁盘已存密文。
		beforeAdds := fake.addCalls.Load()
		werr := st.Set("cf.key", "should-not-overwrite")
		if !errors.Is(werr, ErrKeyUnusable) || fake.addCalls.Load() != beforeAdds {
			t.Fatalf("%s 写错误分类或建钥拦截不对: err=%v", sc.name, werr)
		}
		if !strings.HasPrefix(werr.Error(), "加密失败: ") || strings.Contains(werr.Error(), "主密钥文件") {
			t.Fatalf("%s 写错误文案不符: %q", sc.name, werr.Error())
		}
		whint := errhint.FromError(werr)
		if herr := hintcheck.CheckUIHint(whint); herr != nil || !strings.Contains(whint, sc.wantSub) {
			t.Fatalf("%s 写 Hint 不合规: hint=%q err=%v", sc.name, whint, herr)
		}
		afterDisk, _ := os.ReadFile(filepath.Join(dir, "secrets.json"))
		if !bytes.Equal(origDisk, afterDisk) {
			t.Fatalf("%s 出错后 secrets.json 被意外修改", sc.name)
		}

		// 解锁 / 允许访问后：无需重启或清缓存即可立即恢复读取。
		fake.mu.Lock()
		fake.getErr = nil
		fake.mu.Unlock()
		if got, err := st.Get("cf.key"); err != nil || got != "initial-cf-secret" {
			t.Fatalf("%s 恢复后读取失败: err=%v", sc.name, err)
		}
		SetKeyDir(dir)
	}

	// 场景 ③ / ④-a：主密钥被删或拷到尚无主密钥的新 Mac（钥匙串返回 -25300，而磁盘已有 keychain: 密文）。
	if err := fake.delete(dir, prodServiceName, prodAccountName); err != nil {
		t.Fatal(err)
	}
	SetKeyDir(dir)
	_, rerr := st.Get("cf.key")
	if !errors.Is(rerr, ErrUnreadable) || errors.Is(rerr, ErrKeyUnusable) {
		t.Fatalf("主密钥缺失读路径应仅返回 ErrUnreadable: %v", rerr)
	}
	if herr := hintcheck.CheckUIHint(errhint.FromError(rerr)); herr != nil {
		t.Fatalf("主密钥缺失读 Hint 不合规: %v", herr)
	}
	beforeAdds := fake.addCalls.Load()
	werr := st.Set("mcp.token", "new-token-must-be-blocked")
	if werr == nil || fake.addCalls.Load() != beforeAdds {
		t.Fatalf("磁盘已有密文且缺少主密钥时，写操作必须拒绝自动新建主密钥: err=%v", werr)
	}
	whint := errhint.FromError(werr)
	if herr := hintcheck.CheckUIHint(whint); herr != nil || !strings.Contains(whint, "停止新建") {
		t.Fatalf("防换钥写拦截 Hint 不合规: hint=%q err=%v", whint, herr)
	}
	afterDisk, _ := os.ReadFile(filepath.Join(dir, "secrets.json"))
	if !bytes.Equal(origDisk, afterDisk) {
		t.Fatal("防换钥拦截后 secrets.json 必须保持原样")
	}

	// 场景 ④-b：拷到已有另一把主密钥的新 Mac（AES-256-GCM 认证标签校验失败）。
	otherKey := bytes.Repeat([]byte{0x5a}, keySize)
	if err := fake.add(dir, prodServiceName, prodAccountName, otherKey); err != nil {
		t.Fatal(err)
	}
	SetKeyDir(dir)
	_, rerr = st.Get("cf.key")
	if !errors.Is(rerr, ErrUnreadable) || errors.Is(rerr, ErrKeyUnusable) {
		t.Fatalf("异机主密钥失配应返回 ErrUnreadable: %v", rerr)
	}
	if !strings.Contains(rerr.Error(), "密文校验未通过") || strings.Contains(rerr.Error(), "cipher:") {
		t.Fatalf("异机主密钥失配报错文案不符: %q", rerr.Error())
	}
	if herr := hintcheck.CheckUIHint(errhint.FromError(rerr)); herr != nil {
		t.Fatalf("异机主密钥失配 Hint 不合规: %v", herr)
	}
	// 用户主动重填单项 cf.key 时：用新机既有主密钥加密该项，不改写钥匙串主密钥，且保留未重填的 ai.key 原密文。
	beforeAdds = fake.addCalls.Load()
	if err := st.Set("cf.key", "reentered-on-new-mac"); err != nil {
		t.Fatalf("在新机已有主密钥下重填单项应成功: %v", err)
	}
	if fake.addCalls.Load() != beforeAdds {
		t.Fatal("新机已有主密钥时不应调 addKey")
	}
	if got, err := st.Get("cf.key"); err != nil || got != "reentered-on-new-mac" {
		t.Fatalf("重填项应可正常读回: err=%v", err)
	}
	if set, bad := st.State("ai.key"); set || !bad {
		t.Fatalf("未重填的旧项仍应保留在文件中并标为 unreadable: set=%v bad=%v", set, bad)
	}
}

func TestDarwinColdStartAntiKeyReplacement(t *testing.T) {
	t.Run("existing-secrets-json", func(t *testing.T) {
		fake := newUserScopedFakeBackend()
		withStubBackend(t, fake, prodServiceName, prodAccountName)
		dir := bindTempDir(t)
		p := filepath.Join(dir, "secrets.json")
		orig := []byte(`{"ai.key":"keychain:ExistingEncryptedPayload"}`)
		if err := os.WriteFile(p, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		err := NewStore(p).Set("cf.key", "cold-start-write")
		if err == nil || fake.addCalls.Load() != 0 {
			t.Fatalf("冷启动遇到已有 secrets.json 密文必须拒绝建钥: err=%v adds=%d", err, fake.addCalls.Load())
		}
		if herr := hintcheck.CheckUIHint(errhint.FromError(err)); herr != nil {
			t.Fatal(herr)
		}
		got, _ := os.ReadFile(p)
		if !bytes.Equal(orig, got) {
			t.Fatal("secrets.json 原密文不应被改动")
		}
	})

	t.Run("existing-tunnels-json-with-bom", func(t *testing.T) {
		fake := newUserScopedFakeBackend()
		withStubBackend(t, fake, prodServiceName, prodAccountName)
		dir := bindTempDir(t)
		p := filepath.Join(dir, "tunnels.json")
		orig := append([]byte("\xef\xbb\xbf"), []byte(`{"seq":1,"tunnels":[{"id":"tun1","credential":"keychain:ExistingTunnelCred"}]}`)...)
		if err := os.WriteFile(p, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Seal("cold-start-tunnel-write")
		if err == nil || fake.addCalls.Load() != 0 {
			t.Fatalf("冷启动遇到已有 tunnels.json 密文必须拒绝建钥: err=%v adds=%d", err, fake.addCalls.Load())
		}
		if herr := hintcheck.CheckUIHint(errhint.FromError(err)); herr != nil {
			t.Fatal(herr)
		}
		got, _ := os.ReadFile(p)
		if !bytes.Equal(orig, got) {
			t.Fatal("tunnels.json 原密文不应被改动")
		}
	})

	t.Run("corrupt-json-containing-keychain-prefix", func(t *testing.T) {
		fake := newUserScopedFakeBackend()
		withStubBackend(t, fake, prodServiceName, prodAccountName)
		dir := bindTempDir(t)
		p := filepath.Join(dir, "secrets.json")
		orig := []byte(`{"ai.key": "keychain:HalfDamagedFile`)
		if err := os.WriteFile(p, orig, 0o600); err != nil {
			t.Fatal(err)
		}
		err := NewStore(p).Set("cf.key", "cold-start-corrupt")
		if err == nil || fake.addCalls.Load() != 0 {
			t.Fatalf("坏 JSON 但含 keychain: 前缀时必须故障闭合拒绝建钥: err=%v adds=%d", err, fake.addCalls.Load())
		}
		got, _ := os.ReadFile(p)
		if !bytes.Equal(orig, got) {
			t.Fatal("原文件不应被改动")
		}
	})

	t.Run("unreadable-file-permission-fail-closed", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root 用户不受 0000 权限限制")
		}
		fake := newUserScopedFakeBackend()
		withStubBackend(t, fake, prodServiceName, prodAccountName)
		dir := bindTempDir(t)
		p := filepath.Join(dir, "secrets.json")
		if err := os.WriteFile(p, []byte(`{}`), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o600) })

		_, err := Seal("cold-start-unreadable")
		if !errors.Is(err, ErrKeyUnusable) || fake.addCalls.Load() != 0 {
			t.Fatalf("无法读取 secrets.json 时必须故障闭合拒绝建钥: err=%v adds=%d", err, fake.addCalls.Load())
		}
		if herr := hintcheck.CheckUIHint(errhint.FromError(err)); herr != nil {
			t.Fatal(herr)
		}
	})

	t.Run("empty-keydir-fail-closed", func(t *testing.T) {
		fake := newUserScopedFakeBackend()
		withStubBackend(t, fake, prodServiceName, prodAccountName)
		old := KeyDir()
		SetKeyDir("")
		t.Cleanup(func() { SetKeyDir(old) })

		_, err := Seal("no-dir-configured")
		if !errors.Is(err, ErrKeyUnusable) || fake.addCalls.Load() != 0 {
			t.Fatalf("未绑定数据目录时必须拒绝盲目新建主密钥: err=%v adds=%d", err, fake.addCalls.Load())
		}
		if herr := hintcheck.CheckUIHint(errhint.FromError(err)); herr != nil {
			t.Fatal(herr)
		}
	})
}

// raceDupBackend 模拟另一进程在 add 时抢先落盘返回 -25299 errSecDuplicateItem。
type raceDupBackend struct {
	*userScopedFakeBackend
	winnerKey []byte
	once      sync.Once
}

func (r *raceDupBackend) add(dir, service, account string, key []byte) error {
	var raced bool
	r.once.Do(func() {
		raced = true
		_ = r.userScopedFakeBackend.add(dir, service, account, r.winnerKey)
	})
	if raced {
		return errKeychainDuplicateItem
	}
	return r.userScopedFakeBackend.add(dir, service, account, key)
}

func TestDarwinConcurrentFirstSealAndDuplicateFallback(t *testing.T) {
	winner := bytes.Repeat([]byte{0x3c}, keySize)
	rb := &raceDupBackend{
		userScopedFakeBackend: newUserScopedFakeBackend(),
		winnerKey:             winner,
	}
	withStubBackend(t, rb, prodServiceName, prodAccountName)
	bindTempDir(t)

	const workers = 16
	sealed := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			sealed[idx], errs[idx] = Seal(fmt.Sprintf("concurrent-payload-%d", idx))
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Seal failed: %v", i, errs[i])
		}
		got, err := Unseal(sealed[i])
		if err != nil || got != fmt.Sprintf("concurrent-payload-%d", i) {
			t.Fatalf("worker %d Unseal failed: err=%v", i, err)
		}
	}
}

// unfaithfulAddBackend 模拟系统说主密钥存好了，读回来却没有（stored 为空），或者是另外一把。
type unfaithfulAddBackend struct {
	*userScopedFakeBackend
	stored []byte
}

func (u *unfaithfulAddBackend) add(dir, service, account string, _ []byte) error {
	if u.stored == nil {
		return nil
	}
	return u.userScopedFakeBackend.add(dir, service, account, u.stored)
}

// 新建的主密钥读不回来、或者读回来的不是刚写的那把，这次保存就要报错、不写盘：
// 拿内存里那把加密的话界面上会显示保存成功，下次启动却解不开了。
func TestDarwinNewMasterKeyMustReadBack(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored []byte
	}{
		{"missing", nil},
		{"different", bytes.Repeat([]byte{0x5e}, keySize)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withStubBackend(t, &unfaithfulAddBackend{userScopedFakeBackend: newUserScopedFakeBackend(), stored: tc.stored}, prodServiceName, prodAccountName)
			dir := bindTempDir(t)
			path := filepath.Join(dir, "secrets.json")
			err := NewStore(path).Set("cf.key", "first-secret")
			if !errors.Is(err, ErrKeyUnusable) {
				t.Fatalf("应按钥匙串暂时不可用报错，实际: %v", err)
			}
			if hint := errhint.FromError(err); hintcheck.CheckUIHint(hint) != nil {
				t.Fatalf("Hint 不合规: %q", hint)
			}
			if _, serr := os.Stat(path); !errors.Is(serr, fs.ErrNotExist) {
				t.Fatalf("没存成就不该写出 secrets.json: %v", serr)
			}
		})
	}
}

// 钥匙串锁着时查到的「读不出来」不能记下来：解锁以后同一份密文马上就能读，不用重启，也不用重填。
func TestDarwinLockedStateIsNotCached(t *testing.T) {
	fake := newUserScopedFakeBackend()
	withStubBackend(t, fake, prodServiceName, prodAccountName)
	dir := bindTempDir(t)
	st := NewStore(filepath.Join(dir, "secrets.json"))
	if err := st.Set("ai.key", "kept-secret"); err != nil {
		t.Fatal(err)
	}
	setGetErr := func(err error) {
		fake.mu.Lock()
		fake.getErr = err
		fake.mu.Unlock()
	}
	SetKeyDir(dir) // 清空可读缓存，和刚启动时一样
	setGetErr(errKeychainLockedOrNoUI)
	for i := 0; i < 2; i++ {
		if set, unreadable := st.State("ai.key"); set || !unreadable {
			t.Fatalf("锁着时应报读不出来: set=%v unreadable=%v", set, unreadable)
		}
	}
	setGetErr(nil)
	if set, unreadable := st.State("ai.key"); !set || unreadable {
		t.Fatalf("解锁后应马上恢复: set=%v unreadable=%v", set, unreadable)
	}
}

func TestDarwinSecurityCLIGuardsAndArgvZeroLeak(t *testing.T) {
	// 1. 错误码解析验证
	errCases := []struct {
		stderr string
		want   error
	}{
		{"security: SecKeychainSearchCopyNext: not found\nfind-generic-password: returned -25300", errKeychainItemNotFound},
		{"add-generic-password: returned -25299", errKeychainDuplicateItem},
		{"User canceled the operation.\nreturned -128", errKeychainUserCanceled},
		{"find-generic-password: returned -25308", errKeychainLockedOrNoUI},
		{"find-generic-password: returned -25293", errKeychainLockedOrNoUI},
	}
	for _, tc := range errCases {
		if got := classifySecurityError(errors.New("exit"), tc.stderr); !errors.Is(got, tc.want) {
			t.Fatalf("classify(%q) = %v, want %v", tc.stderr, got, tc.want)
		}
	}

	// 2. 测试模式下真实后端访问生产 Service 必须立即 panic
	cli := &securityCLIBackend{timeout: testSecurityTimeout}
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 未按预期触发隔离 panic", name)
			}
		}()
		fn()
	}
	mustPanic("get-prod-service", func() { _, _ = cli.get("", prodServiceName, prodAccountName) })
	mustPanic("add-prod-service", func() { _ = cli.add("", prodServiceName, prodAccountName, make([]byte, keySize)) })
	mustPanic("delete-prod-service", func() { _ = cli.delete("", prodServiceName, prodAccountName) })

	// 3. 验证子进程命令行 argv 仅含 "-i"，绝不含密钥、Service 或 Account，且 stdin 不含 "-U"
	tmp := t.TempDir()
	argvFile := filepath.Join(tmp, "argv.txt")
	stdinKindFile := filepath.Join(tmp, "stdin_check.txt")
	fakeScript := filepath.Join(tmp, "fake-security.sh")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + strconv.Quote(argvFile) + "\n" +
		"line=$(cat)\n" +
		"case \"$line\" in\n" +
		"  *\" -U \"*|*\" -U\"*) echo 'HAS_U_FLAG' > " + strconv.Quote(stdinKindFile) + " ;;\n" +
		"  add-generic-password*) echo 'ADD_WITHOUT_U' > " + strconv.Quote(stdinKindFile) + " ;;\n" +
		"esac\n"
	if err := os.WriteFile(fakeScript, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	mockCLI := &securityCLIBackend{timeout: testSecurityTimeout, binOverride: fakeScript}
	testKey := bytes.Repeat([]byte{0x42}, keySize)
	testSvc := testServicePrefix + "1-0123456789abcdef"
	if err := mockCLI.add("", testSvc, testAccountName, testKey); err != nil {
		t.Fatalf("mockCLI.add failed: %v", err)
	}
	argvRaw, err := os.ReadFile(argvFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(argvRaw)) != "-i" {
		t.Fatalf("子进程 argv 必须仅为 -i，实际行数/长度=%d", len(argvRaw))
	}
	kindRaw, err := os.ReadFile(stdinKindFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(kindRaw)) != "ADD_WITHOUT_U" {
		t.Fatalf("stdin 子命令检查未通过（严禁含 -U）: %q", strings.TrimSpace(string(kindRaw)))
	}
}

func TestDarwinRealKeychainRoundTripAndDualByteDistributions(t *testing.T) {
	if _, err := exec.LookPath(securityBinPath); err != nil {
		t.Skipf("未找到 %s: %v", securityBinPath, err)
	}
	cli := &securityCLIBackend{timeout: testSecurityTimeout}
	svc := registerRealTestService(t, cli)

	// 3s 无交互只读探针：若当前环境登录钥匙串锁着或禁止交互（如无 GUI SSH 会话），跳过真钥匙串集成测试而不挂死。
	if got, err := cli.get("", svc, testAccountName); err != nil {
		if errors.Is(err, errKeychainLockedOrNoUI) {
			t.Skipf("当前会话登录钥匙串处于锁定或禁止交互状态，跳过真钥匙串集成测试")
		}
		if !errors.Is(err, errKeychainItemNotFound) {
			t.Fatalf("初始查找不存在的专用测试条目应返回未找到，实际: %v", err)
		}
	} else {
		clear(got)
		t.Fatal("全新的随机测试条目在创建前不应已存在")
	}

	// 条目还不存在时直接 Seal：在真钥匙串上走一遍「第一次保存」，新建主密钥、读回核对、加密、解密。
	t.Run("first-save", func(t *testing.T) {
		withStubBackend(t, cli, svc, testAccountName)
		bindTempDir(t)
		sealed, err := Seal("real-keychain-first-save")
		if err != nil {
			if errhint.FromError(err) == hintKeychainLocked {
				t.Skipf("新建主密钥时钥匙串已锁定或禁止交互，跳过")
			}
			t.Fatalf("真钥匙串第一次保存失败: %v", err)
		}
		if plain, err := Unseal(sealed); err != nil || plain != "real-keychain-first-save" {
			t.Fatalf("真钥匙串第一次保存后解不开: err=%v", err)
		}
		if err := cli.delete("", svc, testAccountName); err != nil {
			t.Fatalf("删除第一次保存新建的测试条目失败: %v", err)
		}
	})

	// 第一组：32 字节全部落在可打印 ASCII 区间（0x41..0x60），覆盖 security -w 裸读双格式陷阱。
	asciiKey := make([]byte, keySize)
	defer clear(asciiKey)
	for i := range asciiKey {
		asciiKey[i] = byte(0x41 + (i % 32))
	}
	if err := cli.add("", svc, testAccountName, asciiKey); err != nil {
		if errors.Is(err, errKeychainLockedOrNoUI) {
			t.Skipf("写入测试钥匙串条目时钥匙串已锁定或禁止交互，跳过")
		}
		t.Fatalf("写入第一组测试主密钥失败: %v", err)
	}

	// 不带 -U 重复写入必须报 errKeychainDuplicateItem（-25299）且绝不覆盖原值。
	otherKey := bytes.Repeat([]byte{0x7a}, keySize)
	defer clear(otherKey)
	if err := cli.add("", svc, testAccountName, otherKey); !errors.Is(err, errKeychainDuplicateItem) {
		t.Fatalf("重复新增同名测试条目应返回重复错误，实际: %v", err)
	}

	got1, err := cli.get("", svc, testAccountName)
	if err != nil {
		t.Fatalf("读回第一组测试主密钥失败: %v", err)
	}
	equal1 := bytes.Equal(got1, asciiKey)
	clear(got1)
	if !equal1 {
		t.Fatal("可打印 ASCII 分布的 32 字节主密钥往返不一致")
	}

	// 通过顶层 Seal / Unseal 走一遍真实钥匙串端到端加解密。
	withStubBackend(t, cli, svc, testAccountName)
	dir := bindTempDir(t)
	sealed, err := Seal("real-keychain-e2e-verify")
	if err != nil {
		t.Fatalf("真实钥匙串 Seal 失败: %v", err)
	}
	if !strings.HasPrefix(sealed, "keychain:") {
		t.Fatalf("真实钥匙串密文前缀错误")
	}
	plain, err := Unseal(sealed)
	if err != nil || plain != "real-keychain-e2e-verify" {
		t.Fatalf("真实钥匙串 Unseal 失败: err=%v", err)
	}
	_ = dir

	// 删除后再测第二组：含 0x00、0x0a、0x0d、0x7f、0x80、0xff 控制与高位字节分布。
	if err := cli.delete("", svc, testAccountName); err != nil {
		t.Fatalf("删除第一组测试条目失败: %v", err)
	}
	if leaked, err := cli.get("", svc, testAccountName); !errors.Is(err, errKeychainItemNotFound) {
		clear(leaked)
		t.Fatalf("删除后复查应返回未找到，实际: %v", err)
	}

	binKey := []byte{
		0x00, 0x0a, 0x0d, 0x7f, 0x80, 0xff, 0x01, 0xfe,
		0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x81,
		0x92, 0xa3, 0xb4, 0xc5, 0xd6, 0xe7, 0xf8, 0x09,
		0x1b, 0x2c, 0x3d, 0x4e, 0x5f, 0x6a, 0x7b, 0x8c,
	}
	defer clear(binKey)
	if err := cli.add("", svc, testAccountName, binKey); err != nil {
		t.Fatalf("写入第二组二进制测试主密钥失败: %v", err)
	}
	got2, err := cli.get("", svc, testAccountName)
	if err != nil {
		t.Fatalf("读回第二组二进制测试主密钥失败: %v", err)
	}
	equal2 := bytes.Equal(got2, binKey)
	clear(got2)
	if !equal2 {
		t.Fatal("含控制与高位字节的 32 字节主密钥往返不一致")
	}
}
