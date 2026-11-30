package web

import "net/http"

func (s *Server) handleMemCap(w http.ResponseWriter, r *http.Request) {
	m := map[string]any{}
	if name := r.URL.Query().Get("inst"); name != "" {
		m["inst"] = name
	}
	s.do(w, r, "app.memcap", args(m))
}

func (s *Server) handleNetInterfaces(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "app.net.interfaces", nil)
}

func (s *Server) handleLanBroadcastSet(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "instance.lanbroadcast.set", bodyArgs(r, "inst", r.PathValue("name")))
}
