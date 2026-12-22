//go:build darwin

package secret

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
	hintKeychainExistingRefused  = "检测到已有加密密钥但钥匙串缺少主密钥；为防旧密钥作废已停止新建，请先恢复钥匙串或移走旧密钥文件"
	hintKeychainCheckDirFailed   = "无法读取数据目录核对已有密钥，为防误换主密钥已停止保存；请检查数据目录读写权限后再试"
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

// keychainUnavailableError 表示系统钥匙串暂时无法访问（用户点拒绝、钥匙串锁死、无交互会话或目录防损核对受阻）。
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

// existingCiphertextError 用于写路径：磁盘已有 keychain: 密文但钥匙串缺少主密钥时拒绝自动新建主密钥。
type existingCiphertextError struct {
	msg  string
	hint string
}

func (e *existingCiphertextError) Error() string { return e.msg }
func (e *existingCiphertextError) Hint() string  { return e.hint }

func errExistingMacCiphertext() error {
	return &existingCiphertextError{
		msg:  "无法保存新密钥：数据目录（secrets.json 或 tunnels.json）中已存在加密过的旧密钥，但系统钥匙串中找不到 MineDeck 主密钥（可能主密钥被误删，或数据目录是从另一台 Mac 复制过来的）。为防止覆盖后导致原有密钥永久无法恢复，程序未自动新建主密钥。若原钥匙串可从备份或迁移助理恢复，请先恢复钥匙串；若确认放弃旧密钥并在本机重新配置，请先备份或移走数据目录下的 secrets.json（及清理 tunnels.json 中的旧凭据）后再重新保存。",
		hint: hintKeychainExistingRefused,
	}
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

	if err := checkNoExistingMacCiphertext(dir); err != nil {
		return nil, err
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
	if addErr == nil && !bytes.Equal(got, cand) {
		clear(got)
		return nil, &keychainUnavailableError{
			msg:  "无法保存密钥：写入后从系统钥匙串读回的主密钥和写入的不一致，请检查系统钥匙串状态后再试。",
			hint: hintKeychainUnexpectedFailed,
		}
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

// checkNoExistingMacCiphertext 在新建主密钥前核查当前数据目录下是否已有 keychain: 密文。
// 任何目录缺失、非文件夹、读文件权限错误或坏 JSON 含 keychain: 字节均故障闭合拒绝建钥。
func checkNoExistingMacCiphertext(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return &keychainUnavailableError{
			msg:  "无法保存密钥：未设置数据目录，无法核对磁盘是否已有加密密钥，已停止自动新建钥匙串主密钥。",
			hint: hintKeychainCheckDirFailed,
		}
	}
	st, err := os.Stat(dir)
	if err != nil {
		return &keychainUnavailableError{
			msg:  fmt.Sprintf("无法保存密钥：访问数据目录失败（%v），无法核对是否已有加密密钥，已停止自动新建钥匙串主密钥。", err),
			hint: hintKeychainCheckDirFailed,
		}
	}
	if !st.IsDir() {
		return &keychainUnavailableError{
			msg:  "无法保存密钥：数据目录位置不是文件夹，已停止自动新建钥匙串主密钥。",
			hint: hintKeychainCheckDirFailed,
		}
	}

	if err := checkSecretsFileNoMacCiphertext(filepath.Join(dir, "secrets.json")); err != nil {
		return err
	}
	if err := checkTunnelsFileNoMacCiphertext(filepath.Join(dir, "tunnels.json")); err != nil {
		return err
	}
	return nil
}

func checkSecretsFileNoMacCiphertext(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &keychainUnavailableError{
			msg:  fmt.Sprintf("无法保存密钥：读取数据目录下的 secrets.json 失败（%v），无法确认其中是否已有加密密钥，已停止自动新建钥匙串主密钥。", err),
			hint: hintKeychainCheckDirFailed,
		}
	}
	defer clear(raw)

	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(trimmed, &m); err != nil {
		if bytes.Contains(trimmed, []byte(keychainPrefix)) {
			return errExistingMacCiphertext()
		}
		return nil
	}
	for _, v := range m {
		if strings.HasPrefix(v, keychainPrefix) {
			return errExistingMacCiphertext()
		}
	}
	return nil
}

func checkTunnelsFileNoMacCiphertext(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &keychainUnavailableError{
			msg:  fmt.Sprintf("无法保存密钥：读取数据目录下的 tunnels.json 失败（%v），无法确认其中是否已有加密凭据，已停止自动新建钥匙串主密钥。", err),
			hint: hintKeychainCheckDirFailed,
		}
	}
	defer clear(raw)

	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &top); err != nil {
		if bytes.Contains(trimmed, []byte(keychainPrefix)) {
			return errExistingMacCiphertext()
		}
		return nil
	}
	rawTunnels, hasTunnels := top["tunnels"]
	if !hasTunnels {
		if bytes.Contains(trimmed, []byte(keychainPrefix)) {
			return errExistingMacCiphertext()
		}
		return nil
	}
	var tunnels []struct {
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(rawTunnels, &tunnels); err != nil {
		if bytes.Contains(trimmed, []byte(keychainPrefix)) {
			return errExistingMacCiphertext()
		}
		return nil
	}
	for _, t := range tunnels {
		if strings.HasPrefix(t.Credential, keychainPrefix) {
			return errExistingMacCiphertext()
		}
	}
	return nil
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
