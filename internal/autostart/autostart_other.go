//go:build !windows && !darwin

// 无界面版由系统服务管理启动。
package autostart

import "errors"

func Enabled() bool { return false }

func Set(on bool) error { return errors.New("开机自启仅支持 Windows") }

func RemoveLegacy() error { return nil }
