package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func sanitizeHTTPFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	s := strings.Trim(b.String(), ". ")
	if s == "" {
		return "backup"
	}
	return s
}

func asciiFallbackFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" || !strings.HasSuffix(strings.ToLower(s), ".zip") {
		return "backup.zip"
	}
	return s
}

// handleBackupDownload 浏览器直接下载指定备份文件（本机与局域网会话均可用，B4-08）。
func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	if err := s.ops.Check(callerOfStream(r), "instance.backups.list"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	name := r.PathValue("name")
	if _, err := s.mgr.Get(name); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	file := r.URL.Query().Get("file")
	src, err := s.mgr.BackupPath(name, file)
	if err != nil {
		switch {
		case errors.Is(err, inst.ErrBadBackupName):
			writeErr(w, http.StatusBadRequest, err)
		case errors.Is(err, inst.ErrBackupNotFound):
			writeErr(w, http.StatusNotFound, err)
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	f, err := os.Open(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, fmt.Errorf("备份文件不存在: %s", file))
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, fmt.Errorf("备份文件不存在: %s", file))
		return
	}
	dlName := sanitizeHTTPFilename(name) + "-" + filepath.Base(src)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		asciiFallbackFilename(dlName), url.PathEscape(dlName)))
	http.ServeContent(w, r, dlName, st.ModTime(), f)
}

// handleBackupSaveAs 本机原生窗口弹出系统「另存为」对话框并复制备份（B4-08）。
func (s *Server) handleBackupSaveAs(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "instance.backup.saveas", bodyArgs(r, "inst", r.PathValue("name")))
}
