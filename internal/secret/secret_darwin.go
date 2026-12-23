//go:build darwin

package secret

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	prefix  = keychainPrefix
	keySize = 32

	prodServiceName   = "com.minedeck.secret.v1"
	prodAccountName   = "master-key"
	testServicePrefix = "com.minedeck.secret.test."
	securityBinPath   = "/usr/bin/security"

	prodSecurityTimeout = 60 * time.Second
	testSecurityTimeout = 3 * time.Second

	// macOS Security.framework OSStatus 常量。
	osStatusUserCanceled          = -128
	osStatusAuthFailed            = -25293
	osStatusDuplicateItem         = -25299
	osStatusItemNotFound          = -25300
	osStatusInteractionNotAllowed = -25308

	// /usr/bin/security 常见退出码。
	securityExitNotAllowed = 36
	securityExitNotFound   = 44
	securityExitDuplicate  = 45
)

// 界面短提示（均经 hintcheck.CheckUIHint 校验：≤60 字、含中文、无扩展名/路径/英文短语）。
const (
	hintKeychainDenied           = "已取消钥匙串授权，当前无法读写已保存的密钥；请在系统弹窗中允许访问后再试"
	hintKeychainLocked           = "系统钥匙串已锁定或当前会话无法弹窗授权，请在本机桌面解锁登录钥匙串后再试，无需重填密钥"
	hintKeychainUnexpectedFailed = "访问系统钥匙串失败，已保存的密钥未受影响；请检查系统钥匙串状态后再试"
)

var (
	errKeychainItemNotFound  = errors.New("keychain item not found")
	errKeychainDuplicateItem = errors.New("keychain duplicate item")
	errKeychainUserCanceled  = errors.New("keychain user canceled")
	errKeychainLockedOrNoUI  = errors.New("keychain locked or interaction not allowed")

	keyCreateMu sync.Mutex

	backendMu     sync.RWMutex
	activeBackend keychainBackend = defaultKeychainBackend()
	activeService                 = prodServiceName
	activeAccount                 = prodAccountName

	reReturnedOSStatus = regexp.MustCompile(`returned\s+(-?[0-9]+)`)
)

// keychainUnavailableError 表示系统钥匙串暂时无法访问（用户点拒绝、钥匙串锁死、无交互会话）。
// 实现 Is(ErrKeyUnusable) 以复用不缓存负面结果、不删旧凭据的恢复链路，但不拼接 ErrKeyUnusable 的 Linux 文件文案。
type keychainUnavailableError struct {
	msg  string
	hint string
}

func (e *keychainUnavailableError) Error() string        { return e.msg }
func (e *keychainUnavailableError) Hint() string         { return e.hint }
func (e *keychainUnavailableError) Is(target error) bool { return target == ErrKeyUnusable }

// missingMasterKeyError 仅用于读路径：钥匙串中不存在主密钥（-25300），使 unsealError 归类为 ErrUnreadable（非暂时不可用）且不缓存负面结果。
type missingMasterKeyError struct{}

func (missingMasterKeyError) Error() string { return "系统钥匙串中找不到 MineDeck 主密钥" }
func (missingMasterKeyError) Is(target error) bool {
	return target == ErrKeyUnusable || target == fs.ErrNotExist
}

type keychainBackend interface {
	get(dir, service, account string) ([]byte, error)
	add(dir, service, account string, key []byte) error
	delete(dir, service, account string) error
}

func defaultKeychainBackend() keychainBackend {
	if testing.Testing() {
		return newMemoryKeychainBackend()
	}
	return &securityCLIBackend{timeout: prodSecurityTimeout}
}

func currentBackend() (keychainBackend, string, string) {
	backendMu.RLock()
	defer backendMu.RUnlock()
	return activeBackend, activeService, activeAccount
}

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
	key, err := readKeyForUnseal(dir)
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
		return nil, errors.New("密文校验未通过，当前钥匙串主密钥与加密该数据时的主密钥不一致")
	}
	return plain, nil
}

func readKeyForUnseal(dir string) ([]byte, error) {
	b, svc, acct := currentBackend()
	key, err := b.get(dir, svc, acct)
	if err == nil {
		return key, nil
	}
	return nil, mapBackendError(err, false)
}

// ensureAndReadKey 读主密钥；只有钥匙串报找不到这一项（见 classifySecurityError）才新建一把。
// 没有主密钥时，数据目录里可能还留着以前加密的内容：文件夹是从另一台 Mac 拷来的，或者钥匙串里那把被删了。
// 那些在这台 Mac 上解不开，界面提示的是重新填写，所以照样新建，和 Windows、Linux 一致；没重填的旧密文不去动它。
// 锁着、点了拒绝、超时、读出来的格式不对都不新建：主密钥可能还在，这时换一把，本来还能用的密钥就都解不开了。
func ensureAndReadKey(dir string) ([]byte, error) {
	b, svc, acct := currentBackend()
	key, err := b.get(dir, svc, acct)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, errKeychainItemNotFound) {
		return nil, mapBackendError(err, true)
	}

	keyCreateMu.Lock()
	defer keyCreateMu.Unlock()

	b, svc, acct = currentBackend()
	key, err = b.get(dir, svc, acct)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, errKeychainItemNotFound) {
		return nil, mapBackendError(err, true)
	}

	cand := make([]byte, keySize)
	defer clear(cand)
	if _, err := rand.Read(cand); err != nil {
		return nil, fmt.Errorf("生成随机主密钥失败: %w", err)
	}

	addErr := b.add(dir, svc, acct, cand)
	if addErr != nil && !errors.Is(addErr, errKeychainDuplicateItem) {
		return nil, mapBackendError(addErr, true)
	}
	// 自己新建的，还是另一个进程抢先写了（报重复，绝不覆盖），都以从钥匙串读回来的那把为准。
	// 系统说存好了却读不回、或者读回来的不是刚写的那把，就当没存成：拿内存里那把去加密，下次启动就解不开了，
	// 而启动时迁移 CurseForge 明文的那一步，存成以后会把原文清掉。
	got, err := b.get(dir, svc, acct)
	if err != nil {
		return nil, mapBackendError(err, true)
	}
	if addErr == nil {
		if !bytes.Equal(got, cand) {
			clear(got)
			return nil, &keychainUnavailableError{
				msg:  "无法保存密钥：写入后从系统钥匙串读回的主密钥和写入的不一致，请检查系统钥匙串状态后再试。",
				hint: hintKeychainUnexpectedFailed,
			}
		}
		// 运行中主密钥被删、这里换了一把：以前查过「能解开」的都不作数，重新查
		readableMu.Lock()
		readable = map[string]bool{}
		readableMu.Unlock()
		log.Print("已在系统钥匙串中创建 MineDeck 主密钥。如果以前保存过密钥，而原来的主密钥已丢失或留在另一台 Mac 上，旧密钥已无法解开，请重新填写。")
	}
	return got, nil
}

func mapBackendError(err error, writeOp bool) error {
	switch {
	case errors.Is(err, errKeychainItemNotFound):
		if !writeOp {
			return missingMasterKeyError{}
		}
		return &keychainUnavailableError{
			msg:  "无法保存密钥：写入后在系统钥匙串中未读回主密钥，请检查系统钥匙串状态后再试。",
			hint: hintKeychainUnexpectedFailed,
		}
	case errors.Is(err, errKeychainUserCanceled):
		if writeOp {
			return &keychainUnavailableError{
				msg:  "无法保存密钥：你取消或拒绝了系统钥匙串访问授权。重试并在弹窗中点击「允许」或「始终允许」后再保存。",
				hint: hintKeychainDenied,
			}
		}
		return &keychainUnavailableError{
			msg:  "无法读取已保存的密钥：你取消或拒绝了系统钥匙串访问授权。已保存的密钥未受影响，重试并在弹窗中点击「允许」或「始终允许」即可恢复。",
			hint: hintKeychainDenied,
		}
	case errors.Is(err, errKeychainLockedOrNoUI):
		if writeOp {
			return &keychainUnavailableError{
				msg:  "无法保存密钥：系统钥匙串处于锁定状态，或当前会话无法弹出授权窗口。请先解锁登录钥匙串后再保存。",
				hint: hintKeychainLocked,
			}
		}
		return &keychainUnavailableError{
			msg:  "无法读取已保存的密钥：系统钥匙串处于锁定状态，或当前会话无法弹出授权窗口。已保存的密钥未受影响，请在本机桌面解锁登录钥匙串（或在终端运行 security unlock-keychain）后再试。",
			hint: hintKeychainLocked,
		}
	default:
		if writeOp {
			return &keychainUnavailableError{
				msg:  fmt.Sprintf("无法保存密钥：访问系统钥匙串失败（%v）。", err),
				hint: hintKeychainUnexpectedFailed,
			}
		}
		return &keychainUnavailableError{
			msg:  fmt.Sprintf("无法读取已保存的密钥：访问系统钥匙串失败（%v）。已保存的密钥未受影响。", err),
			hint: hintKeychainUnexpectedFailed,
		}
	}
}

// securityCLIBackend 通过 /usr/bin/security -i 标准输入管道读写钥匙串，进程 argv 零密钥参数。
type securityCLIBackend struct {
	timeout     time.Duration
	binOverride string // 仅测试验证 argv 隔离时覆盖二进制路径
}

func (s *securityCLIBackend) binPath() string {
	if s.binOverride != "" {
		return s.binOverride
	}
	return securityBinPath
}

func (s *securityCLIBackend) effectiveTimeout() time.Duration {
	if s.timeout > 0 {
		return s.timeout
	}
	return prodSecurityTimeout
}

func assertRealKeychainServiceAllowed(service string, isDelete bool) {
	if testing.Testing() && !strings.HasPrefix(service, testServicePrefix) {
		panic("secret: 测试模式下真实钥匙串后端严禁访问非测试条目: " + service)
	}
	if isDelete && (!testing.Testing() || !strings.HasPrefix(service, testServicePrefix)) {
		panic("secret: 严禁删除非测试钥匙串条目: " + service)
	}
}

func isSafeKeychainToken(tok string) bool {
	if tok == "" {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func (s *securityCLIBackend) runInteractive(stdinCmd []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.effectiveTimeout())
	defer cancel()

	cmd := exec.CommandContext(ctx, s.binPath(), "-i")
	cmd.Stdin = bytes.NewReader(stdinCmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	defer clear(stdout.Bytes())
	defer clear(stderr.Bytes())

	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errKeychainLockedOrNoUI
		}
		return nil, classifySecurityError(err, stderr.String())
	}

	out := make([]byte, stdout.Len())
	copy(out, stdout.Bytes())
	return out, nil
}

func (s *securityCLIBackend) get(_, service, account string) ([]byte, error) {
	assertRealKeychainServiceAllowed(service, false)
	if !isSafeKeychainToken(service) || !isSafeKeychainToken(account) {
		return nil, errors.New("钥匙串条目标识包含非法字符")
	}

	var cmdBuf bytes.Buffer
	cmdBuf.WriteString("find-generic-password -s ")
	cmdBuf.WriteString(service)
	cmdBuf.WriteString(" -a ")
	cmdBuf.WriteString(account)
	cmdBuf.WriteString(" -w\n")
	stdinBytes := cmdBuf.Bytes()
	defer clear(stdinBytes)

	out, err := s.runInteractive(stdinBytes)
	if err != nil {
		return nil, err
	}
	defer clear(out)

	trimmed := bytes.TrimSpace(out)
	if len(trimmed) != keySize*2 {
		return nil, fmt.Errorf("钥匙串主密钥编码长度异常（期望 %d 字节，实际 %d 字节）", keySize*2, len(trimmed))
	}
	key := make([]byte, keySize)
	n, derr := hex.Decode(key, trimmed)
	if derr != nil || n != keySize {
		clear(key)
		return nil, errors.New("钥匙串主密钥十六进制格式异常")
	}
	return key, nil
}

func (s *securityCLIBackend) add(_, service, account string, key []byte) error {
	assertRealKeychainServiceAllowed(service, false)
	if !isSafeKeychainToken(service) || !isSafeKeychainToken(account) {
		return errors.New("钥匙串条目标识包含非法字符")
	}
	if len(key) != keySize {
		return fmt.Errorf("主密钥长度必须为 %d 字节", keySize)
	}

	hexBuf := make([]byte, keySize*2)
	defer clear(hexBuf)
	hex.Encode(hexBuf, key)

	// 严禁传 -U，从底层命令参数封死覆盖已有主密钥的可能。
	prefixPart := "add-generic-password -s " + service + " -a " + account + " -w "
	stdinBytes := make([]byte, 0, len(prefixPart)+len(hexBuf)+1)
	stdinBytes = append(stdinBytes, prefixPart...)
	stdinBytes = append(stdinBytes, hexBuf...)
	stdinBytes = append(stdinBytes, '\n')
	defer clear(stdinBytes)

	out, err := s.runInteractive(stdinBytes)
	clear(out)
	return err
}

func (s *securityCLIBackend) delete(_, service, account string) error {
	assertRealKeychainServiceAllowed(service, true)
	if !isSafeKeychainToken(service) || !isSafeKeychainToken(account) {
		return errors.New("钥匙串条目标识包含非法字符")
	}

	stdinBytes := []byte("delete-generic-password -s " + service + " -a " + account + "\n")
	defer clear(stdinBytes)

	out, err := s.runInteractive(stdinBytes)
	clear(out)
	return err
}

// classifySecurityError 仅从退出码与 stderr 提取 OSStatus 整数或固定无敏错误类别，绝不拼入 stdout 或任何凭据。
func classifySecurityError(runErr error, stderrText string) error {
	if m := reReturnedOSStatus.FindStringSubmatch(stderrText); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil {
			switch code {
			case osStatusItemNotFound:
				return errKeychainItemNotFound
			case osStatusDuplicateItem:
				return errKeychainDuplicateItem
			case osStatusUserCanceled:
				return errKeychainUserCanceled
			case osStatusInteractionNotAllowed, osStatusAuthFailed:
				return errKeychainLockedOrNoUI
			default:
				return fmt.Errorf("OSStatus %d", code)
			}
		}
	}

	lower := strings.ToLower(stderrText)
	switch {
	case strings.Contains(lower, "could not be found in the keychain"):
		return errKeychainItemNotFound
	case strings.Contains(lower, "already exists in the keychain"):
		return errKeychainDuplicateItem
	case strings.Contains(lower, "user canceled"):
		return errKeychainUserCanceled
	case strings.Contains(lower, "user interaction is not allowed") || strings.Contains(lower, "passphrase you entered is not correct"):
		return errKeychainLockedOrNoUI
	}

	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		switch exitErr.ExitCode() {
		case securityExitNotFound:
			return errKeychainItemNotFound
		case securityExitDuplicate:
			return errKeychainDuplicateItem
		case securityExitNotAllowed:
			return errKeychainLockedOrNoUI
		default:
			return fmt.Errorf("security 退出码 %d", exitErr.ExitCode())
		}
	}
	return errors.New("启动系统 security 工具失败")
}

// memoryKeychainBackend 仅供 go test 默认使用：按归一化入参 dir + service + account 分桶保存 32 字节主密钥。
type memoryKeychainBackend struct {
	mu   sync.Mutex
	keys map[string][]byte
}

func newMemoryKeychainBackend() *memoryKeychainBackend {
	return &memoryKeychainBackend{keys: map[string][]byte{}}
}

func memBucketKey(dir, service, account string) string {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir != "" {
		cleanDir = filepath.Clean(cleanDir)
	}
	return cleanDir + "\x00" + service + "\x00" + account
}

func (m *memoryKeychainBackend) get(dir, service, account string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.keys[memBucketKey(dir, service, account)]
	if !ok {
		return nil, errKeychainItemNotFound
	}
	out := make([]byte, len(v))
	copy(out, v)
	return out, nil
}

func (m *memoryKeychainBackend) add(dir, service, account string, key []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := memBucketKey(dir, service, account)
	if _, exists := m.keys[k]; exists {
		return errKeychainDuplicateItem
	}
	cp := make([]byte, len(key))
	copy(cp, key)
	m.keys[k] = cp
	return nil
}

func (m *memoryKeychainBackend) delete(dir, service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := memBucketKey(dir, service, account)
	v, exists := m.keys[k]
	if !exists {
		return errKeychainItemNotFound
	}
	clear(v)
	delete(m.keys, k)
	return nil
}
