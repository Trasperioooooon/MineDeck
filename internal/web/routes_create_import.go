package web

import "net/http"

// stage3Routes v3.3.0 阶段 3（新建、导入、任务页）新加的路由都登记在这里，见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
// 处理函数也尽量放在这个阶段自己的新文件里；要改已有的处理函数时，改动集中、尽量小。
func (s *Server) stage3Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memcap", s.handleMemCap)
	mux.HandleFunc("GET /api/net/interfaces", s.handleNetInterfaces)
	mux.HandleFunc("PUT /api/instances/{name}/lan-broadcast", s.handleLanBroadcastSet)
	mux.HandleFunc("POST /api/import/modpack/upload", s.handleImportModpackUpload)
	mux.HandleFunc("POST /api/import/modpack/convert", func(w http.ResponseWriter, r *http.Request) { s.do(w, r, "instance.import.convert", bodyArgs(r)) })
	mux.HandleFunc("POST /api/import/modpack/discard", s.handleImportModpackDiscard)
	mux.HandleFunc("POST /api/import/modpack/create", s.handleImportModpackCreate)
	mux.HandleFunc("GET /api/world/launchers", s.handleWorldLaunchersList)
	mux.HandleFunc("POST /api/world/launchers", s.handleWorldLaunchersAdd)
	mux.HandleFunc("DELETE /api/world/launchers", s.handleWorldLaunchersRemove)
}
