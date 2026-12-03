package main

import "testing"

func TestUIURL(t *testing.T) {
	if got, want := uiURL(51234, "abc123"), "http://127.0.0.1:51234/next/?token=abc123"; got != want {
		t.Errorf("窗口地址 %s，应为 %s", got, want)
	}
}
