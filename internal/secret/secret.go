// Package secret 加密存放密钥：CurseForge API Key、穿透凭据、AI Key 与 MCP 令牌等。
//
//   - Windows：使用当前用户的 DPAPI 加密（前缀 "dpapi:"），绑定当前 Windows 登录凭据。
//   - Linux：使用数据目录下的 32 字节随机主密钥文件（secret.key，0600 权限）配合 AES-256-GCM 加密（前缀 "keyfile:"）。
//   - macOS：使用当前登录用户的系统钥匙串存放 32 字节随机主密钥，配合 AES-256-GCM 加密（前缀 "keychain:"）。
//   - 其他平台：暂不支持加密，密文读取一律返回 ErrUnreadable。
//
// 它防的是 config.json、secrets.json、tunnels.json 单独泄露（备份、交接包、网盘同步或贴日志）时把密钥一起带出去；
// 挡不住能读取主密钥文件或以同一账户运行的恶意程序。
package secret

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

const (
	// KeyFileName Linux 主密钥文件名（位于数据目录下，与 secrets.json 同级）。
	KeyFileName = "secret.key"

	dpapiPrefix    = "dpapi:"
	keyfilePrefix  = "keyfile:"
	keychainPrefix = "keychain:"
)

var knownPrefixes = []string{dpapiPrefix, keyfilePrefix, keychainPrefix}

var (
	// ErrKeyUnusable 主密钥文件暂时无法使用。先修复文件，不必重新填写密钥。
	ErrKeyUnusable = errors.New("主密钥文件不可用")
	errUnsupported = errors.New("当前平台暂不支持密钥加密存储")
)

// 主密钥文件有问题时，兼容原来只认 ErrUnreadable 的调用方，但不提示重填。
type keyReadError struct{ error }

func (e keyReadError) Unwrap() error        { return e.error }
func (e keyReadError) Is(target error) bool { return target == ErrUnreadable }
func (e keyReadError) Hint() string {
	var h interface{ Hint() string }
	if errors.As(e.error, &h) {
		if s := strings.TrimSpace(h.Hint()); s != "" {
			return s
		}
	}
	return "请检查数据目录下的主密钥文件，权限应为 0600，属主应为运行 MineDeck 的用户"
}

type unreadableError string

func (e unreadableError) Error() string { return string(e) }
func (e unreadableError) Hint() string {
	return "保存的密钥无法解开，" + UnreadableHintReason() + "，请重新填写"
}

// UnreadableHintReason 给界面提示（errhint，60 字以内、不带文件名）用的原因：按当前系统区分。
func UnreadableHintReason() string { return UnreadableHintReasonMessage().Text }

// UnreadableHintReasonMessage 同一个原因，带消息编号，供调用方嵌进自己的界面消息。
func UnreadableHintReasonMessage() *msg.Message {
	switch prefix {
	case dpapiPrefix:
		return msg.New("network.failure.savedAccount", nil, "可能换了电脑或系统账户")
	case keychainPrefix:
		return msg.New("network.failure.savedKeychain", nil, "可能换了电脑或钥匙串中的主密钥已丢失或变更")
	default:
		return msg.New("network.failure.savedKeyFile", nil, "可能换了机器或主密钥文件已丢失")
	}
}

// UnreadableReason 密文解不开时，按当前平台提示可能的原因。
func UnreadableReason() string {
	switch prefix {
	case dpapiPrefix:
		return "可能换了电脑或 Windows 用户"
	case keychainPrefix:
		return "可能换了电脑，或系统钥匙串中的 MineDeck 主密钥已丢失或与当前数据目录不匹配"
	default:
		return "数据目录下的主密钥文件 secret.key 可能已丢失或被替换"
	}
}

// ErrUnreadable 保存的密钥读不出来。提示重填前先用 errors.Is 检查 ErrKeyUnusable。
var ErrUnreadable error = unreadableError("保存的密钥读不出来。" + UnreadableReason() + "。请重新填写。")

// IsSealed 是否已是加密后的写法（识别各平台已知的密文前缀 "dpapi:"、"keyfile:" 等）。
// 跨平台拷来的密文也必须判为已加密，绝不能被 Unseal 当成旧版明文返回。
func IsSealed(s string) bool {
	for _, p := range knownPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func stripActivePrefix(s string) (string, bool) {
	if prefix == "" || !strings.HasPrefix(s, prefix) {
		return "", false
	}
	return s[len(prefix):], true
}

// SetKeyDir 绑定主密钥文件所在的数据目录，并清空可读缓存（防止测试连续切换目录时命中旧缓存）。
func SetKeyDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir != "" {
		dir = filepath.Clean(dir)
	}
	keyDirMu.Lock()
	keyDir = dir
	keyDirMu.Unlock()

	readableMu.Lock()
	readable = map[string]bool{}
	readableDir = dir
	readableMu.Unlock()
}

// KeyDir 返回当前绑定的主密钥目录（未绑定时为空串）。
func KeyDir() string {
	keyDirMu.RLock()
	defer keyDirMu.RUnlock()
	return keyDir
}

// Seal 加密明文，返回带当前平台前缀的 BASE64 密文；空串原样返回。
func Seal(plain string) (string, error) {
	return sealWithDir(plain, KeyDir())
}

func sealWithDir(plain, dir string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if prefix == "" {
		return "", fmt.Errorf("加密失败: %w", errUnsupported)
	}
	b := []byte(plain)
	defer clear(b)
	out, err := protectWithDir(b, dir)
	if err != nil {
		return "", fmt.Errorf("加密失败: %w", err)
	}
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Unseal 解开 Seal 的结果。不带任何已知密文前缀的按旧版明文原样返回；
// 解不开时返回 ErrUnreadable；主密钥文件在却不能用的，还能用 errors.Is 认出 ErrKeyUnusable。
// 明文缓冲区用完即清零；返回的 string 没法清零，调用方用完尽快丢掉。
func Unseal(s string) (string, error) {
	return unsealWithDir(s, KeyDir())
}

func unsealWithDir(s, dir string) (string, error) {
	if !IsSealed(s) {
		return s, nil
	}
	encoded, ok := stripActivePrefix(s)
	if !ok {
		return "", fmt.Errorf("%w（非当前系统的加密格式）", ErrUnreadable)
	}
	blob, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", ErrUnreadable
	}
	b, err := unprotectWithDir(blob, dir)
	if err != nil {
		return "", unsealError(err)
	}
	defer clear(b)
	return string(b), nil
}

func unsealError(err error) error {
	if errors.Is(err, ErrKeyUnusable) {
		if errors.Is(err, os.ErrNotExist) {
			return ErrUnreadable
		}
		return keyReadError{err}
	}
	return fmt.Errorf("%w（%v）", ErrUnreadable, err)
}

// Readable 只判断密文能不能解开（不带已知密文前缀的旧明文算能）：解出来的明文缓冲区立即清零，不转成字符串。
// 结果按密文及主密钥目录缓存，查状态不必每次都解密；主密钥文件暂时不可用（如权限异常）时不缓存 false，
// 以便修复权限后自动恢复。
func Readable(s string) bool {
	return CheckReadable(s) == nil
}

// CheckReadable 同 Readable，但能区分主密钥文件暂时不可用和密文本身解不开。
func CheckReadable(s string) error {
	return checkReadableWithDir(s, KeyDir())
}

func checkReadableWithDir(s, dir string) error {
	if !IsSealed(s) {
		return nil
	}
	encoded, ok := stripActivePrefix(s)
	if !ok {
		return ErrUnreadable
	}
	readableMu.Lock()
	if dir != readableDir {
		readable = map[string]bool{}
		readableDir = dir
	}
	ok, hit := readable[s]
	readableMu.Unlock()
	if !hit {
		if blob, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			if b, err := unprotectWithDir(blob, dir); err == nil {
				clear(b)
				ok = true
			} else if errors.Is(err, ErrKeyUnusable) {
				return unsealError(err) // 主密钥文件缺失或不可用时不缓存
			}
		}
		readableMu.Lock()
		if readableDir == dir {
			readable[s] = ok
		}
		readableMu.Unlock()
	}
	if !ok {
		return ErrUnreadable
	}
	return nil
}

var (
	keyDirMu    sync.RWMutex
	keyDir      string
	readableMu  sync.Mutex
	readableDir string
	readable    = map[string]bool{}
)

// Store 一个 JSON 文件里的一组密钥，形如 {"cf.key": "dpapi:…"} 或 {"cf.key": "keyfile:…"}，文件权限 0600。
// 每次读写都直接读写文件，内存里不留明文。
type Store struct{ path string }

// fileMu 串行化所有 Store 的读-改-写（同一文件可能有多个 Store 值）。
var fileMu sync.Mutex

// errCorrupt secrets.json 不是合法的 JSON（手改坏了、写到一半断电）。
var errCorrupt = errors.New("格式不对")

func NewStore(path string) *Store { return &Store{path: path} }

func (s *Store) resolveKeyDir() string {
	if d := KeyDir(); d != "" {
		return d
	}
	if s.path == "" {
		return ""
	}
	d := filepath.Dir(s.path)
	// 若传入无目录的裸文件名且尚未调用 SetKeyDir，避免误把 secret.key 落到当前工作目录。
	if d == "." && !strings.HasPrefix(s.path, "."+string(filepath.Separator)) && !strings.HasPrefix(s.path, "./") {
		return ""
	}
	return d
}

func (s *Store) load() (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	// 用编辑器存过的可能带 BOM，json 不认：当成坏文件的话，下次保存会从空的重建，没重填的密钥就都没了
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &m); err != nil {
		return nil, errhint.Wrap(fmt.Errorf("%s %w: %v", s.path, errCorrupt, err), "密钥存储文件坏了，重新填写并保存即可自动重建")
	}
	return m, nil
}

// Get 取出并解密一项；没有这一项返回空串；解不开返回 ErrUnreadable。
func (s *Store) Get(name string) (string, error) {
	fileMu.Lock()
	m, err := s.load()
	fileMu.Unlock()
	if err != nil {
		return "", err
	}
	if m[name] == "" {
		return "", nil
	}
	return unsealWithDir(m[name], s.resolveKeyDir())
}

// State 不解出明文，只说这一项是否已设置、能否解开。文件读不了或格式坏了，也按「解不开、要重填」报。
func (s *Store) State(name string) (set, unreadable bool) {
	fileMu.Lock()
	m, err := s.load()
	fileMu.Unlock()
	switch {
	case err != nil:
		return false, true
	case m[name] == "":
		return false, false
	case checkReadableWithDir(m[name], s.resolveKeyDir()) != nil:
		return false, true
	}
	return true, false
}

// Set 加密后存入一项；plain 为空串时删除这一项。先写临时文件再改名，写到一半断电也不会留下半个文件。
func (s *Store) Set(name, plain string) error {
	var sealed string
	if plain != "" {
		var err error
		if sealed, err = sealWithDir(plain, s.resolveKeyDir()); err != nil {
			return err
		}
	}
	fileMu.Lock()
	defer fileMu.Unlock()
	m, err := s.load()
	if errors.Is(err, errCorrupt) {
		// 坏掉的文件里什么也解不出来，从空的重新开始，否则用户永远存不进新的密钥
		log.Printf("%v，已重新建立", err)
		m, err = map[string]string{}, nil
	}
	if err != nil {
		return err
	}
	if sealed == "" {
		if _, ok := m[name]; !ok {
			return nil
		}
		delete(m, name)
	} else {
		m[name] = sealed
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
