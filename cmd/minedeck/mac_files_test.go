package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"minedeck/internal/machost"
)

func TestMacNavigation(t *testing.T) {
	w := newMacWindow(&fakeMacShell{}, uiURL(27333, ""), nil)
	const local = "http://127.0.0.1:27333/"
	for _, c := range []struct {
		raw             string
		download, popup bool
		want            string
	}{
		{local, false, false, "allow"}, {local, false, true, "cancel"}, {local, true, false, "download"},
		{"file:///tmp/test", false, false, "cancel"}, {"blob:" + local + "opaque", true, false, "download"},
		{"https://example.com", true, false, "cancel"}, {"blob:https://example.com/a", true, false, "cancel"},
	} {
		e := machost.Event{URL: c.raw, Download: c.download, Popup: c.popup}
		if got := w.navigation(e); got != c.want {
			t.Errorf("%s: %s", c.raw, got)
		}
	}
	if _, err := w.event(macMessage("hostOpenURL", "file:///tmp/test")); err == nil {
		t.Fatal("拒绝本地文件")
	}
}

// 要开新窗口的地址：外链和随程序提供的文本交给默认浏览器，其余本机地址不交出，免得带出令牌。
func TestMacPopupHandsOff(t *testing.T) {
	old := launchURL
	t.Cleanup(func() { launchURL = old })
	opened := make(chan string, 1)
	launchURL = func(s string) error { opened <- s; return nil }
	w := newMacWindow(&fakeMacShell{}, uiURL(27333, ""), nil)
	const local = "http://127.0.0.1:27333/"
	for _, c := range []struct {
		raw  string
		open bool
	}{
		{local + "fonts/OFL-Geist.txt", true}, {"https://example.com/a", true},
		{local, false}, {local + "#token=00ff", false}, {local + "fonts/OFL-Geist.txt?token=00ff", false},
		{local + "fonts/OFL-Geist.txt#token=00ff", false}, {local + "api/app", false}, {"file:///tmp/a.txt", false},
	} {
		if got := w.navigation(machost.Event{URL: c.raw, Popup: true}); got != "cancel" {
			t.Errorf("%s: %s", c.raw, got)
		}
		wait := 50 * time.Millisecond
		if c.open {
			wait = 2 * time.Second
		}
		select {
		case got := <-opened:
			if !c.open || got != c.raw {
				t.Errorf("不应打开 %s", got)
			}
		case <-time.After(wait):
			if c.open {
				t.Errorf("没有打开 %s", c.raw)
			}
		}
	}
}

func TestMacDownload(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "中文 空格.zip")
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	var f macFiles
	for _, success := range []bool{false, true} {
		tmp, err := f.begin("one", dst)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(tmp, []byte("new"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = f.finish("one", success); err != nil {
			t.Fatal(err)
		}
		want := "old"
		if success {
			want = "new"
		}
		got, err := os.ReadFile(dst)
		if err != nil || string(got) != want {
			t.Fatal(string(got), err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
	}
}
func TestMacDownloadName(t *testing.T) {
	for _, raw := range []string{"..", "..//a:b", "\x01a/b", strings.Repeat("长", 100) + ".zip"} {
		name := macFileName(raw)
		if !utf8.ValidString(name) || strings.ContainsAny(name, "/:\x01") || name == "" || name[0] == '.' || len(name) > 200 {
			t.Error(name)
		}
	}
	if macFileName("备份 1.zip") != "备份 1.zip" {
		t.Fatal("name changed")
	}
}
