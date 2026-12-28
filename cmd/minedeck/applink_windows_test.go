package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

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
