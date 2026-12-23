//go:build !windows && !linux && !darwin

package secret

// 尚未实现本机密钥存储的其他平台：加解密一律报错，已有密文（dpapi: / keyfile: / keychain:）一律按 ErrUnreadable 处理。
const prefix = ""

func protectWithDir([]byte, string) ([]byte, error)   { return nil, errUnsupported }
func unprotectWithDir([]byte, string) ([]byte, error) { return nil, errUnsupported }
