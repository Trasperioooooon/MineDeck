//go:build !windows && !darwin

package main

import "errors"

// 无窗口的平台没有外链入口。保留同一个分发表，以便各平台运行地址检查用例。
func shellOpenURL(string) error { return errors.New("此平台没有窗口宿主") }
