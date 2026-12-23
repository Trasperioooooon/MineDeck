package web

import (
	"net/http"

	"minedeck/internal/ops"
)

// 资讯（底部胶囊「资讯」）的接口，约定见 docs/设计与参考/API.md「资讯」。只适配到操作层：仅人工、AI 不能调都在那里定。
func (s *Server) newsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/news", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "news.list", args(map[string]any{"wait": r.URL.Query().Get("wait") == "1"}))
	})
	mux.HandleFunc("POST /api/news/refresh", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "news.refresh", nil)
	})
	mux.HandleFunc("GET /api/news/projects", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "news.projects", nil)
	})
	mux.HandleFunc("GET /api/news/fit", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "news.fit", func() (ops.Args, error) {
			return ops.ArgsOf(map[string]any{"id": r.URL.Query().Get("id")}), nil
		})
	})
}
