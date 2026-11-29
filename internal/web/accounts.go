package web

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"minedeck/internal/errhint"
	"minedeck/internal/ops"
)

// accountRoutes 穿透平台账户（OpenFrp、樱花穿透），见 internal/frpacct 和 API.md「穿透平台账户」。
// 除了看连接状态（GET /api/accounts），全部仅本机；处理逻辑在 ops/catalog/accounts.go。
func (s *Server) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/accounts", func(w http.ResponseWriter, r *http.Request) { s.doAccount(w, r, "account.status", nil) })
	read := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query().Get("refresh")
			s.doAccount(w, r, name, args(map[string]any{"provider": r.PathValue("provider"), "refresh": q == "1" || q == "true"}))
		}
	}
	mux.HandleFunc("GET /api/accounts/{provider}/overview", read("account.overview"))
	mux.HandleFunc("GET /api/accounts/{provider}/nodes", read("account.nodes"))
	mux.HandleFunc("GET /api/accounts/{provider}/tunnels", read("account.tunnels"))
	mux.HandleFunc("POST /api/accounts/openfrp/authorize", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.openfrp.authorize", nil)
	})
	mux.HandleFunc("POST /api/accounts/openfrp/authorize/cancel", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.openfrp.cancel", nil)
	})
	mux.HandleFunc("PUT /api/accounts/natfrp/key", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.natfrp.connect", bodyArgs(r))
	})
	mux.HandleFunc("DELETE /api/accounts/{provider}", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.disconnect", args(map[string]any{"provider": r.PathValue("provider")}))
	})
	mux.HandleFunc("POST /api/accounts/{provider}/tunnels", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.tunnel.create", bodyArgs(r, "provider", r.PathValue("provider")))
	})
	mux.HandleFunc("POST /api/accounts/{provider}/tunnels/import", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.tunnel.import", bodyArgs(r, "provider", r.PathValue("provider")))
	})
	mux.HandleFunc("DELETE /api/tunnels/{id}/with-platform", func(w http.ResponseWriter, r *http.Request) {
		s.doAccount(w, r, "account.tunnel.delete", args(map[string]any{"id": r.PathValue("id")}))
	})
}

// doAccount 同 do，只是报错时把错误自己带的几项（「平台上已经有了」的 alreadyOnPlatform、平台上已删的 platformDeleted、
// 凭据失效的 reason）合进 {ok:false,error,hint}，界面靠它们分辨该怎么说。
func (s *Server) doAccount(w http.ResponseWriter, r *http.Request, name string, parse func() (ops.Args, error)) {
	c := callerOf(r)
	if err := s.ops.Check(c, name); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	var a ops.Args
	if parse != nil {
		var err error
		if a, err = parse(); err != nil {
			writeErr(w, ops.CodeOf(err), err)
			return
		}
	}
	res, err := s.ops.Do(r.Context(), c, name, a)
	if err != nil {
		writeErrFields(w, ops.CodeOf(err), err)
		return
	}
	writeJSON(w, res)
}

// writeErrFields 同 writeErr，另外合进错误链上 ErrorFields() 给的几项（没有时和 writeErr 一样）。
func writeErrFields(w http.ResponseWriter, code int, err error) {
	var f interface{ ErrorFields() map[string]any }
	if !errors.As(err, &f) || len(f.ErrorFields()) == 0 {
		writeErr(w, code, err)
		return
	}
	body := map[string]any{}
	maps.Copy(body, f.ErrorFields())
	body["ok"], body["error"] = false, err.Error()
	if hint := errhint.FromError(err); hint != "" {
		body["hint"] = hint
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
