package main

import "testing"

// -next 只改路径：不带是旧界面 /，带上是新界面 /next/，端口和启动令牌照旧。
func TestUIURL(t *testing.T) {
	if got, want := uiURL(27333, "abc123", false), "http://127.0.0.1:27333/?token=abc123"; got != want {
		t.Errorf("不带 -next：%s，应为 %s", got, want)
	}
	if got, want := uiURL(51234, "abc123", true), "http://127.0.0.1:51234/next/?token=abc123"; got != want {
		t.Errorf("带上 -next：%s，应为 %s", got, want)
	}
}
