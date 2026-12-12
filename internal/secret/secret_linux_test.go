//go:build linux

package secret

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if dir := os.Getenv("MINEDECK_TEST_SEAL_WORKER_DIR"); dir != "" {
		id := os.Getenv("MINEDECK_TEST_SEAL_WORKER_ID")
		barrier := os.NewFile(3, "barrier")
		if barrier != nil {
			_, _ = io.ReadAll(barrier)
			_ = barrier.Close()
		}
		SetKeyDir(dir)
		sealed, err := Seal("worker-secret-" + id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "worker %s Seal failed: %v\n", id, err)
			os.Exit(2)
		}
		fmt.Println(sealed)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func bindTempKeyDir(t *testing.T) string {
	t.Helper()
	old := KeyDir()
	dir := t.TempDir()
	SetKeyDir(dir)
	t.Cleanup(func() { SetKeyDir(old) })
	return dir
}

func TestLinuxSealUnsealAndRawKeyFileAndGCMFormat(t *testing.T) {
	dir := bindTempKeyDir(t)
	keyPath := filepath.Join(dir, KeyFileName)

	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("预期初始无 %s，实际 err=%v", KeyFileName, err)
	}

	s1, err := Seal("cf-test-token")
	if err != nil {
		t.Fatalf("Seal s1 failed: %v", err)
	}
	s2, err := Seal("cf-test-token")
	if err != nil {
		t.Fatalf("Seal s2 failed: %v", err)
	}

	if !strings.HasPrefix(s1, "keyfile:") || !strings.HasPrefix(s2, "keyfile:") {
		t.Fatalf("Linux 密文必须以 keyfile: 开头：s1=%q s2=%q", s1, s2)
	}
	if strings.HasPrefix(s1, "dpapi:") {
		t.Fatalf("Linux 密文不应以 dpapi: 开头：%q", s1)
	}
	if !IsSealed(s1) {
		t.Fatalf("IsSealed(%q) 应为 true", s1)
	}
	if s1 == s2 {
		t.Fatal("两次 Seal 同一明文应生成不同随机 Nonce，密文不应相同")
	}

	if got, err := Unseal(s1); err != nil || got != "cf-test-token" {
		t.Fatalf("Unseal s1 got=%q err=%v", got, err)
	}
	if got, err := Unseal(s2); err != nil || got != "cf-test-token" {
		t.Fatalf("Unseal s2 got=%q err=%v", got, err)
	}
	if !Readable(s1) || !Readable(s2) {
		t.Fatal("Readable 应对合法密文返回 true")
	}

	info, err := os.Lstat(keyPath)
	if err != nil {
		t.Fatalf("stat %s failed: %v", KeyFileName, err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("%s 必须是普通文件: mode=%v", KeyFileName, info.Mode())
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("%s 权限必须是 0600，实际 %04o", KeyFileName, info.Mode().Perm())
	}
	if info.Size() != keySize {
		t.Fatalf("%s 大小必须是 %d 字节，实际 %d", KeyFileName, keySize, info.Size())
	}

	keyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s1, "keyfile:"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= gcm.NonceSize()+gcm.Overhead() {
		t.Fatalf("密文过短: len=%d", len(raw))
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil || string(pt) != "cf-test-token" {
		t.Fatalf("独立 AES-256-GCM 解密校验失败: pt=%q err=%v", string(pt), err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != KeyFileName {
			t.Fatalf("目录中遗留未清理文件: %s", e.Name())
		}
	}
}

func TestLinuxUnsealFailures(t *testing.T) {
	dir := bindTempKeyDir(t)

	// 密钥文件尚不存在时，Unseal 与 Readable 绝不能悄悄创建新主密钥。
	if problem := KeyFileProblem(); problem != "" {
		t.Fatalf("主密钥文件还不存在时不应报警：%s", problem)
	}
	if err := CheckReadable("keyfile:AAAA"); !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrKeyUnusable) {
		t.Fatalf("主密钥文件缺失不应误报为文件暂时不可用：%v", err)
	}
	if got, err := Unseal("keyfile:AAAA"); !errors.Is(err, ErrUnreadable) || got != "" {
		t.Fatalf("缺失主密钥时 Unseal 应返回 ErrUnreadable: got=%q err=%v", got, err)
	}
	if Readable("keyfile:AAAA") {
		t.Fatal("缺失主密钥时 Readable 应返回 false")
	}
	if _, err := os.Stat(filepath.Join(dir, KeyFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Unseal 不应创建 %s: %v", KeyFileName, err)
	}

	// 明文原样兼容。
	if got, err := Unseal("legacy-plain-token"); err != nil || got != "legacy-plain-token" {
		t.Fatalf("旧明文应原样返回: got=%q err=%v", got, err)
	}

	sealed, err := Seal("top-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "keyfile:"))
	if err != nil {
		t.Fatal(err)
	}

	tamperAt := func(idx int) string {
		cp := append([]byte(nil), raw...)
		cp[idx] ^= 0xff
		return "keyfile:" + base64.StdEncoding.EncodeToString(cp)
	}

	badInputs := []struct {
		name  string
		input string
	}{
		{"empty-payload", "keyfile:"},
		{"bad-base64", "keyfile:!!!not-base64!!!"},
		{"truncated", "keyfile:" + base64.StdEncoding.EncodeToString(raw[:16])},
		{"tampered-nonce", tamperAt(0)},
		{"tampered-ciphertext", tamperAt(12)},
		{"tampered-tag", tamperAt(len(raw) - 1)},
		{"cross-platform-dpapi", "dpapi:AQAAANCMnd8BFdERjHoAwE/Cl+sBAAAA"},
	}
	for _, tc := range badInputs {
		got, err := Unseal(tc.input)
		if errors.Is(err, ErrKeyUnusable) || errors.Is(CheckReadable(tc.input), ErrKeyUnusable) {
			t.Fatalf("%s: 密文解不开不应误报为主密钥文件不可用", tc.name)
		}
		if !errors.Is(err, ErrUnreadable) || got != "" {
			t.Fatalf("%s: 预期 ErrUnreadable，实际 got=%q err=%v", tc.name, got, err)
		}
		if Readable(tc.input) {
			t.Fatalf("%s: Readable 应返回 false", tc.name)
		}
	}

	// 换另一把主密钥（不同数据目录）必须解不开。
	otherDir := t.TempDir()
	SetKeyDir(otherDir)
	if _, err := Seal("other-secret"); err != nil {
		t.Fatal(err)
	}
	if err := CheckReadable(sealed); !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrKeyUnusable) || KeyFileProblem() != "" {
		t.Fatal("换了一把有效的主密钥，只应报密文解不开")
	}
	if got, err := Unseal(sealed); !errors.Is(err, ErrUnreadable) || got != "" {
		t.Fatalf("不同主密钥目录应返回 ErrUnreadable: got=%q err=%v", got, err)
	}
	if Readable(sealed) {
		t.Fatal("不同主密钥目录时 Readable 应返回 false")
	}

	// 空 KeyDir 与不存在的目录必须明确报错，且绝不能自动创建已失联的数据目录。
	SetKeyDir("")
	if _, err := Seal("no-dir"); err == nil {
		t.Fatal("空 KeyDir 时 Seal 应报错")
	}
	if got, err := Unseal(sealed); !errors.Is(err, ErrUnreadable) || got != "" {
		t.Fatalf("空 KeyDir 时 Unseal 应返回 ErrUnreadable: got=%q err=%v", got, err)
	}

	missingDir := filepath.Join(t.TempDir(), "unmounted-dir")
	SetKeyDir(missingDir)
	if _, err := Seal("missing-dir"); err == nil {
		t.Fatal("主密钥目录不存在时 Seal 应报错，避免重新创建已失联挂载点")
	}
	if _, err := os.Stat(missingDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Seal 不应创建不存在的主密钥目录: %v", err)
	}
}

func TestKeyFileProblemAndStoreRecovery(t *testing.T) {
	dir := bindTempKeyDir(t)
	st := NewStore(filepath.Join(dir, "secrets.json"))
	const plain = "temporary-test-value"
	if err := st.Set("ai.key", plain); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, KeyFileName)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	problem := KeyFileProblem()
	if !strings.Contains(problem, "权限过宽（0644）") || !strings.Contains(problem, "0600") || strings.Contains(problem, plain) {
		t.Fatal("权限异常应说明当前权限和所需权限，不应包含密钥")
	}
	got, err := st.Get("ai.key")
	if got != "" || !errors.Is(err, ErrKeyUnusable) || !errors.Is(err, ErrUnreadable) || strings.Contains(err.Error(), "重新填写") || strings.Contains(err.Error(), plain) {
		t.Fatal("主密钥文件不可用时应保留错误原因，不应返回密钥或提示重填")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get("ai.key"); err != nil || got != plain || KeyFileProblem() != "" {
		t.Fatal("修复权限后应立即可以读出原值并清除提示")
	}
}

func TestKeyFileValidationRejectsWeakModeSymlinkTypeAndSize(t *testing.T) {
	// 1. 宽松权限（含组或其他人任意权限位）必须拒绝读取、拒绝 Readable、且拒绝 Seal 覆盖；改回 0600 后能恢复读取（未误缓存 unusable）。
	for _, badMode := range []os.FileMode{0o644, 0o640, 0o604, 0o777, 0o601, 0o610} {
		t.Run(fmt.Sprintf("weak-mode-%04o", badMode), func(t *testing.T) {
			dir := bindTempKeyDir(t)
			sealed, err := Seal("recoverable-secret")
			if err != nil {
				t.Fatal(err)
			}
			keyPath := filepath.Join(dir, KeyFileName)
			origKey, err := os.ReadFile(keyPath)
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Chmod(keyPath, badMode); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(CheckReadable(sealed), ErrKeyUnusable) || KeyFileProblem() == "" {
				t.Fatalf("mode %04o: 应能区分主密钥文件不可用", badMode)
			}
			if got, err := Unseal(sealed); !errors.Is(err, ErrUnreadable) || got != "" {
				t.Fatalf("mode %04o: Unseal 应返回 ErrUnreadable，实际 got=%q err=%v", badMode, got, err)
			}
			if Readable(sealed) {
				t.Fatalf("mode %04o: Readable 应返回 false", badMode)
			}
			if _, err := Seal("must-not-overwrite"); err == nil {
				t.Fatalf("mode %04o: Seal 必须拒绝使用或覆盖宽松权限密钥文件", badMode)
			}
			afterKey, err := os.ReadFile(keyPath)
			if err != nil || !bytes.Equal(origKey, afterKey) {
				t.Fatalf("mode %04o: 原密钥文件不应被覆盖或损坏", badMode)
			}

			// 修回 0600 后必须能立即恢复读取，不能把宽松权限缓存成永久不可读。
			if err := os.Chmod(keyPath, 0o600); err != nil {
				t.Fatal(err)
			}
			if !Readable(sealed) {
				t.Fatalf("mode %04o 修复为 0600 后 Readable 应恢复为 true", badMode)
			}
			if got, err := Unseal(sealed); err != nil || got != "recoverable-secret" {
				t.Fatalf("mode %04o 修复为 0600 后 Unseal 应恢复成功: got=%q err=%v", badMode, got, err)
			}
		})
	}

	// 2. 仅属主只读 0400 满足 mode & 0o077 == 0，应允许读取使用。
	t.Run("owner-readonly-0400-allowed", func(t *testing.T) {
		dir := bindTempKeyDir(t)
		sealed, err := Seal("readonly-ok")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, KeyFileName), 0o400); err != nil {
			t.Fatal(err)
		}
		if got, err := Unseal(sealed); err != nil || got != "readonly-ok" {
			t.Fatalf("0400 权限应允许 Unseal: got=%q err=%v", got, err)
		}
		if !Readable(sealed) {
			t.Fatal("0400 权限应允许 Readable 返回 true")
		}
	})

	// 3. 合法目标符号链接与悬空符号链接都必须被 O_NOFOLLOW 拒绝，且不能顺着写入目标路径。
	t.Run("symlink-rejected-without-following", func(t *testing.T) {
		dir := bindTempKeyDir(t)
		target := filepath.Join(dir, "real.key")
		rawKey := bytes.Repeat([]byte{0x42}, keySize)
		if err := os.WriteFile(target, rawKey, 0o600); err != nil {
			t.Fatal(err)
		}
		linkPath := filepath.Join(dir, KeyFileName)
		if err := os.Symlink(target, linkPath); err != nil {
			t.Fatal(err)
		}
		// 构造一个用 target 加密的合法密文，确认不是因为密文无效才拒绝。
		block, _ := aes.NewCipher(rawKey)
		gcm, _ := cipher.NewGCM(block)
		nonce := bytes.Repeat([]byte{0x07}, gcm.NonceSize())
		ct := gcm.Seal(nonce, nonce, []byte("symlink-secret"), nil)
		sealed := "keyfile:" + base64.StdEncoding.EncodeToString(ct)

		if !errors.Is(CheckReadable(sealed), ErrKeyUnusable) || !strings.Contains(KeyFileProblem(), "符号链接") {
			t.Fatal("主密钥文件是符号链接时应说明原因")
		}
		if got, err := Unseal(sealed); !errors.Is(err, ErrUnreadable) || got != "" {
			t.Fatalf("符号链接必须被拒绝并返回 ErrUnreadable: got=%q err=%v", got, err)
		}
		if Readable(sealed) {
			t.Fatal("符号链接时 Readable 必须为 false")
		}
		if _, err := Seal("refuse-symlink"); err == nil {
			t.Fatal("符号链接存在时 Seal 必须失败")
		}
		gotTarget, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(gotTarget, rawKey) {
			t.Fatal("符号链接目标文件不应被改写")
		}

		// 悬空符号链接也不得被 Seal 穿透创建目标文件。
		if err := os.Remove(linkPath); err != nil {
			t.Fatal(err)
		}
		danglingTarget := filepath.Join(dir, "dangling.target")
		if err := os.Symlink(danglingTarget, linkPath); err != nil {
			t.Fatal(err)
		}
		if _, err := Seal("refuse-dangling"); err == nil {
			t.Fatal("悬空符号链接存在时 Seal 必须失败")
		}
		if _, err := os.Lstat(danglingTarget); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("不得顺着悬空符号链接创建目标文件: %v", err)
		}
	})

	// 4. 长度不是 32 字节（0 / 31 / 33）的密钥文件必须拒绝读取且拒绝 Seal 覆盖。
	for _, badSize := range []int{0, 31, 33} {
		t.Run(fmt.Sprintf("bad-size-%d", badSize), func(t *testing.T) {
			dir := bindTempKeyDir(t)
			keyPath := filepath.Join(dir, KeyFileName)
			content := bytes.Repeat([]byte{0x5a}, badSize)
			if err := os.WriteFile(keyPath, content, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(keyPath, 0o600); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(CheckReadable("keyfile:AAAA"), ErrKeyUnusable) || !strings.Contains(KeyFileProblem(), "长度") {
				t.Fatalf("size %d: 应说明主密钥文件长度异常", badSize)
			}
			if got, err := Unseal("keyfile:AAAA"); !errors.Is(err, ErrUnreadable) || got != "" {
				t.Fatalf("size %d: Unseal 应返回 ErrUnreadable: got=%q err=%v", badSize, got, err)
			}
			if _, err := Seal("must-not-clobber"); err == nil {
				t.Fatalf("size %d: Seal 必须拒绝覆盖异常长度的密钥文件", badSize)
			}
			after, err := os.ReadFile(keyPath)
			if err != nil || !bytes.Equal(after, content) {
				t.Fatalf("size %d: 原文件不应被覆盖", badSize)
			}
		})
	}

	// 5. 非常规文件类型（目录、命名管道 FIFO）必须立即非阻塞拒绝。
	t.Run("directory-rejected", func(t *testing.T) {
		dir := bindTempKeyDir(t)
		keyPath := filepath.Join(dir, KeyFileName)
		if err := os.Mkdir(keyPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(CheckReadable("keyfile:AAAA"), ErrKeyUnusable) || !strings.Contains(KeyFileProblem(), "普通文件") {
			t.Fatal("主密钥文件是目录时应说明原因")
		}
		if got, err := Unseal("keyfile:AAAA"); !errors.Is(err, ErrUnreadable) || got != "" {
			t.Fatalf("目录应被拒绝: got=%q err=%v", got, err)
		}
		if _, err := Seal("dir-present"); err == nil {
			t.Fatal("密钥路径是目录时 Seal 必须失败")
		}
	})

	t.Run("fifo-rejected-nonblocking", func(t *testing.T) {
		dir := bindTempKeyDir(t)
		keyPath := filepath.Join(dir, KeyFileName)
		if err := unix.Mkfifo(keyPath, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := Unseal("keyfile:AAAA")
			if !errors.Is(err, ErrUnreadable) {
				done <- fmt.Errorf("Unseal fifo got err=%v, want ErrUnreadable", err)
				return
			}
			if _, err := Seal("fifo-present"); err == nil {
				done <- errors.New("Seal fifo should fail")
				return
			}
			done <- nil
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("打开 FIFO 密钥文件发生阻塞（缺少 O_NONBLOCK）")
		}
	})
}

func TestKeyFileConcurrentGoroutinesSeal(t *testing.T) {
	dir := bindTempKeyDir(t)
	const n = 24
	start := make(chan struct{})
	sealed := make([]string, n)
	errs := make([]error, n)

	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			sealed[idx], errs[idx] = Seal("goroutine-secret-" + strconv.Itoa(idx))
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range n {
		if errs[i] != nil {
			t.Fatalf("goroutine %d Seal failed: %v", i, errs[i])
		}
		got, err := Unseal(sealed[i])
		if err != nil || got != "goroutine-secret-"+strconv.Itoa(i) {
			t.Fatalf("goroutine %d 密钥被覆盖或不一致: got=%q err=%v", i, got, err)
		}
	}

	info, err := os.Stat(filepath.Join(dir, KeyFileName))
	if err != nil || info.Mode().Perm() != 0o600 || info.Size() != keySize {
		t.Fatalf("并发创建后 %s 元数据异常: info=%v err=%v", KeyFileName, info, err)
	}
}

func TestKeyFileConcurrentMultiProcessSeal(t *testing.T) {
	dir := bindTempKeyDir(t)
	const workers = 8

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	type proc struct {
		cmd    *exec.Cmd
		stdout bytes.Buffer
		stderr bytes.Buffer
	}
	procs := make([]*proc, workers)
	for i := range workers {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(),
			"MINEDECK_TEST_SEAL_WORKER_DIR="+dir,
			"MINEDECK_TEST_SEAL_WORKER_ID="+strconv.Itoa(i),
		)
		cmd.ExtraFiles = []*os.File{r}
		p := &proc{cmd: cmd}
		cmd.Stdout = &p.stdout
		cmd.Stderr = &p.stderr
		if err := cmd.Start(); err != nil {
			_ = r.Close()
			_ = w.Close()
			t.Fatalf("start worker %d failed: %v", i, err)
		}
		procs[i] = p
	}
	_ = r.Close()
	// 同一瞬间释放全部子进程同时抢先创建 secret.key。
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	created := 0
	for i, p := range procs {
		if err := p.cmd.Wait(); err != nil {
			t.Fatalf("worker %d failed: %v (stderr=%q)", i, err, p.stderr.String())
		}
		msg := p.stderr.String()
		created += strings.Count(msg, "已创建主密钥文件")
		if strings.Contains(msg, "worker-secret-") || strings.Contains(msg, "keyfile:") {
			t.Fatal("建钥日志中不得包含密钥或密文")
		}
		if strings.Contains(msg, "已创建主密钥文件") && (!strings.Contains(msg, filepath.Join(dir, KeyFileName)) || !strings.Contains(msg, "丢失") || !strings.Contains(msg, "重新填写")) {
			t.Fatal("建钥日志应说明文件位置和原主密钥丢失的后果")
		}
		out := strings.TrimSpace(p.stdout.String())
		if !strings.HasPrefix(out, "keyfile:") {
			t.Fatalf("worker %d 输出非法密文: %q", i, out)
		}
		got, err := Unseal(out)
		want := "worker-secret-" + strconv.Itoa(i)
		if err != nil || got != want {
			t.Fatalf("多进程并发创建主密钥发生互相覆盖！worker %d got=%q want=%q err=%v", i, got, want, err)
		}
	}

	if created != 1 {
		t.Fatalf("只有成功创建主密钥文件的进程应记录一次，实际记录了 %d 次", created)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != KeyFileName {
		t.Fatalf("多进程并发后目录应仅含 %s，实际 %v", KeyFileName, entries)
	}
}

func TestSetKeyDirClearsReadableCacheAndStoreFallback(t *testing.T) {
	dirA := bindTempKeyDir(t)
	sealedA, err := Seal("secret-a")
	if err != nil {
		t.Fatal(err)
	}
	if !Readable(sealedA) {
		t.Fatal("dirA 下 Readable 应先命中 true")
	}

	dirB := t.TempDir()
	SetKeyDir(dirB)
	if _, err := Seal("secret-b"); err != nil {
		t.Fatal(err)
	}
	if Readable(sealedA) {
		t.Fatal("SetKeyDir 切换到 dirB 后不得命中 dirA 的 readable 缓存")
	}

	SetKeyDir(dirA)
	if !Readable(sealedA) {
		t.Fatal("切回 dirA 后 Readable 应恢复为 true")
	}

	// Store 在未调 SetKeyDir 时回退使用其路径所在目录，但传入裸文件名不得落到工作目录。
	SetKeyDir("")
	storeDir := t.TempDir()
	st := NewStore(filepath.Join(storeDir, "secrets.json"))
	if err := st.Set("cf.key", "fallback-val"); err != nil {
		t.Fatalf("Store.Set 回退目录失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(storeDir, KeyFileName)); err != nil {
		t.Fatalf("Store 应在自身目录下生成 %s: %v", KeyFileName, err)
	}
	if got, err := st.Get("cf.key"); err != nil || got != "fallback-val" {
		t.Fatalf("Store.Get 回退目录读回不一致: got=%q err=%v", got, err)
	}

	bare := NewStore("secrets.json")
	if err := bare.Set("cf.key", "should-fail"); err == nil {
		t.Fatal("未调 SetKeyDir 且传入裸文件名时应拒绝，防止把 secret.key 写入当前工作目录")
	}
}
