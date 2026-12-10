package web

import "net/http"

// 开启远程语音（#48）：点「启动」时问一次、联机页的语音卡一键开启。查看状态、开启（后台任务，仅人工、仅本机）、
// 记下「不需要」（仅人工，不记操作记录）。
func (s *Server) voiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/instances/{name}/voice", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.voice.get", instArg(r))
	})
	mux.HandleFunc("POST /api/instances/{name}/voice/setup", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.voice.setup", optionalBodyArgs(r, "inst", r.PathValue("name")))
	})
	mux.HandleFunc("PUT /api/instances/{name}/voice/ask", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.voice.ask.set", bodyArgs(r, "inst", r.PathValue("name")))
	})
}
