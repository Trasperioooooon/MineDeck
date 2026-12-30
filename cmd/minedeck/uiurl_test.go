package main

import "testing"

func TestUIURL(t *testing.T) {
	for v, want := range map[string]string{
		"":     "http://127.0.0.1:51234/#token=abc123",
		"1":    "http://127.0.0.1:51234/?i18n=1#token=abc123",
		"0":    "http://127.0.0.1:51234/?i18n=0#token=abc123",
		"true": "http://127.0.0.1:51234/#token=abc123",
	} {
		t.Setenv("MINEDECK_I18N", v)
		if got := uiURL(51234, "abc123"); got != want {
			t.Errorf("MINEDECK_I18N=%q 时窗口地址 %s，应为 %s", v, got, want)
		}
	}
}
