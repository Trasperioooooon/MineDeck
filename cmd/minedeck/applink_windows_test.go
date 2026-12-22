package main

import (
	"errors"
	"testing"
)

// 只把清单里的协议交给系统：file、http、别家程序的协议都不行。
func TestOpenAppLinkAllowList(t *testing.T) {
	old := launchURL
	t.Cleanup(func() { launchURL = old })
	var got []string
	launchURL = func(s string) error { got = append(got, s); return nil }
	for _, bad := range []string{"", "cursor", "file:///C:/Windows/System32/calc.exe", "https://example.com", "ms-settings:about", "CURSOR://x", " cursor://x"} {
		if openAppLink(bad) == nil {
			t.Errorf("不该打开 %q", bad)
		}
	}
	for _, good := range []string{"cursor://x", "vscode:mcp/install?x", "trae-cn://x", "cherrystudio://x"} {
		if err := openAppLink(good); err != nil {
			t.Errorf("%s：%v", good, err)
		}
	}
	if len(got) != 4 {
		t.Errorf("交给系统的：%v", got)
	}
	launchURL = func(string) error { return errors.New("x") }
	if openAppLink("cursor://x") == nil {
		t.Error("打开失败要报出来")
	}
	if schemeRegistered("minedeck-no-such-scheme") {
		t.Error("没有登记的协议不该当作装了")
	}
}
