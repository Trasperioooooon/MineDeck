package web

import "net/http"

// stage4Routes v3.3.0 阶段 4（服务器详情页）新加的路由都登记在这里，见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
// 处理函数也尽量放在这个阶段自己的新文件里；要改已有的处理函数时，改动集中、尽量小。
func (s *Server) stage4Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/instances/{name}/backups/download", s.handleBackupDownload)
	mux.HandleFunc("POST /api/instances/{name}/backups/save-as", s.handleBackupSaveAs)
	mux.HandleFunc("GET /api/instances/{name}/console/text", s.handleConsoleText)
	mux.HandleFunc("POST /api/tunnels/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "tunnel.move", bodyArgs(r, "id", r.PathValue("id")))
	})
}
