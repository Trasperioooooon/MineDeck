package main

import (
	"os"
	"path/filepath"
	"slices"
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
		tmp, err := f.begin("one", dst, "文稿")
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

// 每次下载只告诉页面一个结果。选了取消的不提示，服务器报错的不当成文件存下来。
func TestMacDownloadReport(t *testing.T) {
	const call = "evalwindow.__mdDownloadDone && window.__mdDownloadDone("
	for _, c := range []struct {
		name  string
		start bool
		done  machost.Event
		want  string
	}{
		{"存好", true, machost.Event{Success: true}, `{"folder":"文稿"}`},
		{"中途断开", true, machost.Event{Error: "网络连接已中断"}, `{"error":"网络连接已中断","folder":"文稿"}`},
		{"没有原因", true, machost.Event{}, `{"error":"下载中断","folder":"文稿"}`},
		{"选了取消", false, machost.Event{Error: "已取消"}, ""},
		{"服务器报错", false, machost.Event{Status: 404}, `{"error":"服务器返回 HTTP 404","folder":""}`},
	} {
		dir, shell := t.TempDir(), &fakeMacShell{}
		w := newMacWindow(shell, uiURL(27333, ""), nil)
		if c.start {
			tmp, err := w.event(machost.Event{Kind: "destination", ID: "1", Path: filepath.Join(dir, "a.txt"), Folder: "文稿"})
			if err != nil {
				t.Fatal(c.name, err)
			}
			if err := os.WriteFile(tmp.(string), []byte("new"), 0o600); err != nil {
				t.Fatal(c.name, err)
			}
		}
		c.done.Kind, c.done.ID = "complete", "1"
		_, _ = w.event(c.done)
		_, _ = w.event(machost.Event{Kind: "complete", ID: "1", Error: "已取消"}) // WebKit 取消以后还会再报一次失败
		var want []string
		if c.want != "" {
			want = []string{call + c.want + ")"}
		}
		if !slices.Equal(shell.calls, want) {
			t.Errorf("%s：%q，应为 %q", c.name, shell.calls, want)
		}
	}
	shell := &fakeMacShell{}
	w := newMacWindow(shell, uiURL(27333, ""), nil)
	if _, err := w.event(machost.Event{Kind: "destination", ID: "1", Path: filepath.Join(t.TempDir(), "没有这个文件夹", "a.txt")}); err == nil || len(shell.calls) != 1 || !strings.Contains(shell.calls[0], `"error":`) {
		t.Errorf("位置写不进去时应提示：%v %q", err, shell.calls)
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
