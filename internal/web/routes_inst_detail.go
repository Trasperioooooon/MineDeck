package web

import "net/http"

// stage4Routes v3.3.0 阶段 4（服务器详情页）新加的路由都登记在这里，见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
// 处理函数也尽量放在这个阶段自己的新文件里；要改已有的处理函数时，改动集中、尽量小。
func (s *Server) stage4Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/instances/{name}/icon", s.handleInstanceIcon)
	mux.HandleFunc("GET /api/instances/{name}/backups/download", s.handleBackupDownload)
	mux.HandleFunc("POST /api/instances/{name}/backups/save-as", s.handleBackupSaveAs)
	mux.HandleFunc("GET /api/instances/{name}/console/text", s.handleConsoleText)
	mux.HandleFunc("POST /api/tunnels/{id}/switch", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "tunnel.switch", bodyArgs(r, "id", r.PathValue("id")))
	})
	mux.HandleFunc("POST /api/tunnels/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "tunnel.move", bodyArgs(r, "id", r.PathValue("id")))
	})
	mux.HandleFunc("PUT /api/tunnels/{id}/autostart", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "tunnel.autostart.set", bodyArgs(r, "id", r.PathValue("id")))
	})
	mux.HandleFunc("GET /api/instances/{name}/addons", func(w http.ResponseWriter, r *http.Request) {
		m := map[string]any{"inst": r.PathValue("name")}
		if v := r.URL.Query().Get("updates"); v != "" {
			m["updates"] = v != "0" && v != "false"
		}
		if v := r.URL.Query().Get("fresh"); v != "" { // 人点了「刷新」：不用记着的 Modrinth 查询结果
			m["fresh"] = v != "0" && v != "false"
		}
		s.do(w, r, "instance.addons.list", args(m))
	})
	mux.HandleFunc("POST /api/instances/{name}/mods/update", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.mods.update", bodyArgs(r, "inst", r.PathValue("name")))
	})
	mux.HandleFunc("PUT /api/instances/{name}/build", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.build.set", bodyArgs(r, "inst", r.PathValue("name")))
	})
	// 重新安装核心（B5-34）：没有请求体
	mux.HandleFunc("POST /api/instances/{name}/core/reinstall", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.core.reinstall", args(map[string]any{"inst": r.PathValue("name")}))
	})
}
