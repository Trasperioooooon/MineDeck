package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/machost"
)

type macFiles struct {
	panel     chan string
	downloads map[string]macTransfer
}

type macTransfer struct{ tmp, dest, folder string }

// WKDownload 要求目标不存在。先在目标旁创建私有目录，下载成功才替换用户所选文件。
// folder 是目标文件夹的显示名，提示里用。
func (f *macFiles) begin(id, path, folder string) (string, error) {
	if !filepath.IsAbs(path) || id == "" {
		return "", errors.New("无效的下载目标")
	}
	if f.downloads == nil {
		f.downloads = map[string]macTransfer{}
	}
	if _, ok := f.downloads[id]; ok {
		return "", errors.New("下载已开始")
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), ".minedeck-download-*")
	if err != nil {
		return "", err
	}
	t := macTransfer{filepath.Join(dir, "payload"), path, folder}
	f.downloads[id] = t
	return t.tmp, nil
}

func (f *macFiles) finish(id string, success bool) error {
	t, ok := f.downloads[id]
	if !ok {
		return nil
	}
	delete(f.downloads, id)
	defer os.Remove(filepath.Dir(t.tmp))
	defer os.Remove(t.tmp)
	if !success {
		return nil
	}
	st, err := os.Lstat(t.tmp)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("下载结果不是普通文件")
	}
	return os.Rename(t.tmp, t.dest)
}

func macFileName(raw string) string {
	name := strings.Map(func(c rune) rune {
		if c == '/' || c == ':' || unicode.IsControl(c) {
			return '_'
		}
		return c
	}, raw)
	name = strings.TrimLeft(strings.TrimSpace(name), ". ")
	if name == "" {
		return "download"
	}
	if len(name) <= 200 {
		return name
	}
	ext := filepath.Ext(name)
	if len(ext) > 32 {
		ext = ""
	}
	n := 200 - len(ext)
	for n > 0 && !utf8.RuneStart(name[n]) {
		n--
	}
	return name[:n] + ext
}

func (w *macWindow) panelRequest(save bool, title, name string) (string, error) {
	data, _ := json.Marshal(map[string]any{"save": save, "title": title, "name": macFileName(name)})
	w.shell.Post("panel", string(data))
	select {
	case result := <-w.panel:
		return result, nil
	case <-w.done:
		return "", errors.New("主窗口已退出")
	}
}

func (w *macWindow) external(raw string) error {
	return openExternalURL(raw, func(err error) { w.shell.Post("eval", openURLFailedJS(err)) })
}

// localTextFile 判断本机地址是否为随程序提供的文本，例如「关于」页的字体许可。这类链接要求打开新窗口，
// 由默认浏览器显示。带查询或片段的地址可能含令牌，不交出。
func localTextFile(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && !strings.ContainsAny(raw, "?#") && strings.HasSuffix(u.Path, ".txt")
}

func (w *macWindow) navigation(e machost.Event) string {
	raw := e.URL
	if e.Download {
		raw = strings.TrimPrefix(raw, "blob:")
	}
	switch classifyMainFrameNavigation(raw, w.base.String()) {
	case navAllow:
		if e.Download {
			return "download"
		}
		if !e.Popup {
			return "allow"
		}
		if localTextFile(raw) {
			_ = w.external(raw)
		}
	case navOpenExternal:
		if !e.Download && !e.Response {
			_ = w.external(raw)
		}
	}
	return "cancel"
}

// complete 收尾一次下载，并把结果告诉页面。没有选定位置的是用户取消，不提示。
func (w *macWindow) complete(e machost.Event) error {
	t, started := w.downloads[e.ID]
	err := w.finish(e.ID, e.Success)
	switch {
	case e.Status >= 400:
		err = fmt.Errorf("服务器返回 HTTP %d", e.Status)
	case !started:
		return nil
	case err == nil && !e.Success:
		err = errors.New(cmp.Or(e.Error, "下载中断"))
	}
	w.reportDownload(t.folder, err)
	return err
}

// reportDownload 的接收方是页面的 core/host.js。WebKit 没有自带的下载条，由界面弹提示。
func (w *macWindow) reportDownload(folder string, err error) {
	result := map[string]string{"folder": folder}
	if err != nil {
		log.Printf("保存下载失败：%v", err)
		result["error"] = err.Error()
	}
	data, _ := json.Marshal(result)
	w.shell.Post("eval", "window.__mdDownloadDone && window.__mdDownloadDone("+string(data)+")")
}

func (w *macWindow) fileEvent(e machost.Event) (any, error) {
	switch e.Kind {
	case "policy":
		return w.navigation(e), nil
	case "panel":
		select {
		case w.panel <- e.Path:
		default:
		}
		return nil, nil
	case "suggest":
		return macFileName(e.Name), nil
	case "destination":
		tmp, err := w.begin(e.ID, e.Path, e.Folder)
		if err != nil {
			w.reportDownload("", err)
		}
		return tmp, err
	case "complete":
		return nil, w.complete(e)
	}
	return nil, fmt.Errorf("未知的窗口事件 %q", e.Kind)
}
