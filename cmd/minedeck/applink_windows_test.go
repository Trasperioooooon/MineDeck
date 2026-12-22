package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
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

// 卸载后留下的登记不算装了：点「添加」会没有反应。
func TestSchemeRegisteredNeedsProgram(t *testing.T) {
	const scheme = "minedeck-test-scheme"
	base := `Software\Classes\` + scheme
	t.Cleanup(func() {
		for _, k := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ""} {
			_ = registry.DeleteKey(registry.CURRENT_USER, base+k)
		}
	})
	set := func(path, name, value string) {
		t.Helper()
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if err := k.SetStringValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
	set(base, "URL Protocol", "")
	if schemeRegistered(scheme) {
		t.Error("没有打开命令的不该当作装了")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	set(base+`\shell\open\command`, "", `"`+exe+`" --open-url -- "%1"`)
	if !schemeRegistered(scheme) {
		t.Error("程序在的应当作装了")
	}
	set(base+`\shell\open\command`, "", `"`+filepath.Join(t.TempDir(), "gone.exe")+`" "%1"`)
	if schemeRegistered(scheme) {
		t.Error("程序已经不在的不该当作装了")
	}
}
