//go:build linux

package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

const (
	prefix  = keyfilePrefix
	keySize = 32
)

var keyCreateMu sync.Mutex

func protectWithDir(plain []byte, dir string) ([]byte, error) {
	key, err := ensureAndReadKey(dir)
	if err != nil {
		return nil, err
	}
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func unprotectWithDir(sealed []byte, dir string) ([]byte, error) {
	key, err := readKey(dir)
	if err != nil {
		return nil, err
	}
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns+gcm.Overhead() {
		return nil, errors.New("密文格式或长度不对")
	}
	nonce, ciphertext := sealed[:ns], sealed[ns:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	return plain, nil
}

// KeyFileProblem 只检查已有的主密钥文件。文件还没创建时不报错，也不在这里建钥。
func KeyFileProblem() string {
	dir := KeyDir()
	if dir == "" {
		return ""
	}
	key, err := readKey(dir)
	clear(key)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if errors.Is(err, fs.ErrPermission) {
		return "运行 MineDeck 的用户没有权限读取主密钥文件"
	}
	return err.Error()
}

// readKey 用 O_NOFOLLOW 打开主密钥文件，并以 Fstat 强制核对为普通文件、长度 32 字节且无组/其他权限位。
func readKey(dir string) ([]byte, error) {
	if dir == "" {
		return nil, fmt.Errorf("%w：未设置主密钥目录", ErrKeyUnusable)
	}
	path := filepath.Join(dir, KeyFileName)
	var fd int
	err := ignoringEINTR(func() (err error) {
		fd, err = unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		return err
	})
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return nil, fmt.Errorf("%w：主密钥文件不能是符号链接", ErrKeyUnusable)
		}
		if errors.Is(err, unix.ENOENT) {
			return nil, fmt.Errorf("%w：%w", ErrKeyUnusable, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("%w：打开主密钥文件失败: %w", ErrKeyUnusable, err)
	}
	defer func() { _ = unix.Close(fd) }()

	var st unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstat(fd, &st) }); err != nil {
		return nil, fmt.Errorf("%w：读取主密钥文件状态失败: %w", ErrKeyUnusable, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, fmt.Errorf("%w：主密钥必须是普通文件", ErrKeyUnusable)
	}
	if st.Mode&0o077 != 0 {
		return nil, fmt.Errorf("%w：主密钥文件权限过宽（%04o），禁止组和其他用户访问（应为 0600）", ErrKeyUnusable, st.Mode&0o7777)
	}
	if st.Size != keySize {
		return nil, fmt.Errorf("%w：主密钥文件长度必须为 %d 字节（实际 %d 字节）", ErrKeyUnusable, keySize, st.Size)
	}
	if err := ignoringEINTR(func() error { return unix.SetNonblock(fd, false) }); err != nil {
		return nil, fmt.Errorf("%w：恢复主密钥文件读取模式失败: %w", ErrKeyUnusable, err)
	}

	buf := make([]byte, keySize+1)
	defer clear(buf)
	total := 0
	for total < len(buf) {
		n, rerr := unix.Read(fd, buf[total:])
		if rerr == unix.EINTR {
			continue
		}
		if rerr != nil {
			return nil, fmt.Errorf("%w：读取主密钥失败: %w", ErrKeyUnusable, rerr)
		}
		if n == 0 {
			break
		}
		total += n
	}
	if total != keySize {
		return nil, fmt.Errorf("%w：主密钥长度必须为 %d 字节（实际 %d 字节）", ErrKeyUnusable, keySize, total)
	}
	key := make([]byte, keySize)
	copy(key, buf[:keySize])
	return key, nil
}

// ensureAndReadKey 读主密钥；仅当主密钥不存在（ENOENT）时原子创建 32 字节 0600 主密钥。
// 若已有异常文件（符号链接、权限过宽、长度不对等），直接报错绝不覆盖。
func ensureAndReadKey(dir string) ([]byte, error) {
	if dir == "" {
		return nil, fmt.Errorf("%w：未设置主密钥目录", ErrKeyUnusable)
	}
	key, err := readKey(dir)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	keyCreateMu.Lock()
	defer keyCreateMu.Unlock()

	key, err = readKey(dir)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	st, statErr := os.Stat(dir)
	if statErr != nil {
		return nil, fmt.Errorf("%w：访问主密钥目录失败: %w", ErrKeyUnusable, statErr)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%w：主密钥目录位置不是文件夹: %s", ErrKeyUnusable, dir)
	}

	cand := make([]byte, keySize)
	defer clear(cand)
	if _, err := rand.Read(cand); err != nil {
		return nil, fmt.Errorf("生成随机主密钥失败: %w", err)
	}

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return nil, fmt.Errorf("生成主密钥临时文件名失败: %w", err)
	}
	tmpPath := filepath.Join(dir, ".secret.key-"+hex.EncodeToString(suffix[:])+".tmp")
	var tmpFD int
	err = ignoringEINTR(func() (err error) {
		tmpFD, err = unix.Open(tmpPath, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("创建主密钥临时文件失败: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := writeAll(tmpFD, cand); err != nil {
		_ = unix.Close(tmpFD)
		return nil, fmt.Errorf("写入主密钥失败: %w", err)
	}
	if err := ignoringEINTR(func() error { return unix.Fchmod(tmpFD, 0o600) }); err != nil {
		_ = unix.Close(tmpFD)
		return nil, fmt.Errorf("设置主密钥权限失败: %w", err)
	}
	if err := ignoringEINTR(func() error { return unix.Fsync(tmpFD) }); err != nil {
		_ = unix.Close(tmpFD)
		return nil, fmt.Errorf("刷盘主密钥失败: %w", err)
	}
	if err := ignoringEINTR(func() error { return unix.Close(tmpFD) }); err != nil {
		return nil, fmt.Errorf("关闭主密钥临时文件失败: %w", err)
	}

	keyPath := filepath.Join(dir, KeyFileName)
	pubErr := publishNewNoReplace(tmpPath, keyPath)
	if pubErr == nil {
		cleanupTmp = false
		syncDir(dir)
		log.Printf("已创建主密钥文件 %q。如果以前保存过密钥，而原来的主密钥文件已丢失，旧密钥已无法解开，请重新填写。", keyPath)
		return readKey(dir)
	}
	if errors.Is(pubErr, unix.EEXIST) {
		// 并发初始化时另一进程已先落盘主密钥，绝不覆盖，改读对方的主密钥。
		return readKey(dir)
	}
	return nil, fmt.Errorf("保存主密钥失败: %w", pubErr)
}

func publishNewNoReplace(tmpPath, keyPath string) error {
	err := ignoringEINTR(func() error {
		return unix.Renameat2(unix.AT_FDCWD, tmpPath, unix.AT_FDCWD, keyPath, unix.RENAME_NOREPLACE)
	})
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) {
		lerr := ignoringEINTR(func() error { return unix.Link(tmpPath, keyPath) })
		if lerr == nil {
			_ = os.Remove(tmpPath)
			return nil
		}
		return lerr
	}
	return err
}

func writeAll(fd int, b []byte) error {
	for len(b) > 0 {
		n, err := unix.Write(fd, b)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("short write")
		}
		b = b[n:]
	}
	return nil
}

func syncDir(dir string) {
	var fd int
	err := ignoringEINTR(func() (err error) {
		fd, err = unix.Open(dir, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		return err
	})
	if err != nil {
		return
	}
	_ = ignoringEINTR(func() error { return unix.Fsync(fd) })
	_ = unix.Close(fd)
}

func ignoringEINTR(fn func() error) error {
	for {
		if err := fn(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}
