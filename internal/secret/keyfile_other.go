//go:build !linux

package secret

// KeyFileProblem 只有 Linux 使用主密钥文件，其他系统没有这项检查。
func KeyFileProblem() string { return "" }
