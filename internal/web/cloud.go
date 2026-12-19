package web

import (
	"net/http"
)

// 「云服务器」列表的接口（方案 docs/计划/2026-12-15-云服务器连接-草图说明.md 第二节「设置 → 云服务器」），
// 约定见 docs/设计与参考/API.md「云服务器」。四个路由都只适配到操作层（cloud.servers.*）：
// 仅本机、仅人工、Linux 无界面版上不可用这些规矩都在操作层，这里不另写一套。
func (s *Server) cloudRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cloud/servers", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "cloud.servers.list", nil)
	})
	mux.HandleFunc("POST /api/cloud/servers", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "cloud.servers.add", optionalBodyArgs(r))
	})
	mux.HandleFunc("PUT /api/cloud/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		// 路径里的 id 并进参数
		s.do(w, r, "cloud.servers.update", optionalBodyArgs(r, "id", r.PathValue("id")))
	})
	mux.HandleFunc("DELETE /api/cloud/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "cloud.servers.delete", args(map[string]any{"id": r.PathValue("id")}))
	})
}
