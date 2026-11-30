package web

import "net/http"

func (s *Server) handleMemCap(w http.ResponseWriter, r *http.Request) {
	m := map[string]any{}
	if name := r.URL.Query().Get("inst"); name != "" {
		m["inst"] = name
	}
	s.do(w, r, "app.memcap", args(m))
}
