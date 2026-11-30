package web

import "net/http"

// stage5Routes v3.3.0 阶段 5（全局设置、引导页、下载与更新）新加的路由都登记在这里，见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
// 处理函数也尽量放在这个阶段自己的新文件里；要改已有的处理函数时，改动集中、尽量小。
func (s *Server) stage5Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/tasks/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "task.retry", args(map[string]any{"id": r.PathValue("id")}))
	})
	mux.HandleFunc("POST /api/javas/check", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "java.check", bodyArgs(r))
	})
	mux.HandleFunc("POST /api/javas/redownload", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "java.redownload", bodyArgs(r))
	})
	mux.HandleFunc("PUT /api/ai/read-files", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "ai.readfiles.set", bodyArgs(r))
	})
}
