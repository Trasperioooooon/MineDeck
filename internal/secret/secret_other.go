//go:build !windows && !linux

package secret

// macOS 等尚未实现钥匙串的平台：加解密一律报错，已有密文（dpapi: / keyfile:）一律按 ErrUnreadable 处理。
const prefix = ""

func protectWithDir([]byte, string) ([]byte, error)   { return nil, errUnsupported }
func unprotectWithDir([]byte, string) ([]byte, error) { return nil, errUnsupported }
