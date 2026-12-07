package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"minedeck/internal/ops"
	"minedeck/internal/procutil"
)

// handleConsoleText 返回实例当前控制台缓冲的完整纯文本（展开 Java「... N more」省略堆栈，B4-04）。
// 带 ?download=1 时附加下载头，供控制台页「下载完整日志」使用。
func (s *Server) handleConsoleText(w http.ResponseWriter, r *http.Request) {
	if err := s.ops.Check(callerOfStream(r), "instance.console.tail"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	name := r.PathValue("name")
	i, err := s.mgr.Get(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	lines := procutil.ExpandMorePlain(i.Console.Lines())
	text := strings.Join(lines, "\n")
	if text != "" {
		text += "\n"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		dlName := sanitizeHTTPFilename(name) + "-console.txt"
		asciiName := strings.TrimSuffix(asciiFallbackFilename(dlName), ".zip")
		if !strings.HasSuffix(strings.ToLower(asciiName), ".txt") {
			asciiName = "console.txt"
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
			asciiName, url.PathEscape(dlName)))
	}
	_, _ = w.Write([]byte(text))
}
