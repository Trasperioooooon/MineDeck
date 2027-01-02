package web

import "net/http"

// accountRoutes 穿透平台账户（OpenFrp、樱花穿透），见 internal/frpacct 和 API.md「穿透平台账户」。
// 除了看连接状态（GET /api/accounts），全部仅本机；处理逻辑在 ops/catalog/accounts.go。报错时错误自己带的几项
// （alreadyOnPlatform、platformDeleted、reason）由 writeErr 合进响应。
func (s *Server) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/accounts", func(w http.ResponseWriter, r *http.Request) { s.do(w, r, "account.status", nil) })
	read := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query().Get("refresh")
			s.do(w, r, name, args(map[string]any{"provider": r.PathValue("provider"), "refresh": q == "1" || q == "true"}))
		}
	}
	mux.HandleFunc("GET /api/accounts/{provider}/overview", read("account.overview"))
	mux.HandleFunc("GET /api/accounts/{provider}/nodes", read("account.nodes"))
	mux.HandleFunc("GET /api/accounts/{provider}/tunnels", read("account.tunnels"))
	mux.HandleFunc("POST /api/accounts/openfrp/authorize", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.openfrp.authorize", nil)
	})
	mux.HandleFunc("POST /api/accounts/openfrp/authorize/cancel", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.openfrp.cancel", nil)
	})
	mux.HandleFunc("PUT /api/accounts/natfrp/key", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.natfrp.connect", bodyArgs(r))
	})
	mux.HandleFunc("DELETE /api/accounts/{provider}", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.disconnect", args(map[string]any{"provider": r.PathValue("provider")}))
	})
	mux.HandleFunc("POST /api/accounts/{provider}/tunnels", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.tunnel.create", bodyArgs(r, "provider", r.PathValue("provider")))
	})
	mux.HandleFunc("POST /api/accounts/{provider}/tunnels/import", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.tunnel.import", bodyArgs(r, "provider", r.PathValue("provider")))
	})
	mux.HandleFunc("DELETE /api/accounts/{provider}/tunnels/{proxyId}", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.tunnel.remote.delete", args(map[string]any{
			"provider": r.PathValue("provider"), "proxyId": r.PathValue("proxyId"), "account": r.URL.Query().Get("account"),
		}))
	})
	mux.HandleFunc("DELETE /api/tunnels/{id}/with-platform", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "account.tunnel.delete", args(map[string]any{"id": r.PathValue("id")}))
	})
}
