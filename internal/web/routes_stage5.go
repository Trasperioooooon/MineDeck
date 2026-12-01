package web

import (
	"errors"
	"io"
	"net/http"

	"minedeck/internal/ops"
)

// optionalBodyArgs 允许请求体为空（视为 {}）；非空时按 JSON 对象解析并合并路径参数 kv。
func optionalBodyArgs(r *http.Request, kv ...string) func() (ops.Args, error) {
	return func() (ops.Args, error) {
		defer r.Body.Close()
		var m map[string]any
		if err := decodeJSON(limitedBody(r, maxJSONBody), &m); err != nil && !errors.Is(err, io.EOF) {
			return nil, bodyErr(err)
		}
		if m == nil {
			m = map[string]any{}
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return ops.ArgsOf(m), nil
	}
}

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
	mux.HandleFunc("POST /api/javas/download", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "java.download", bodyArgs(r))
	})
	mux.HandleFunc("POST /api/bg", s.handleBGUpload)
	mux.HandleFunc("DELETE /api/bg/{name}", s.handleBGDelete)
	mux.HandleFunc("GET /api/relocate/check", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.relocate.check", nil)
	})
	mux.HandleFunc("POST /api/relocate", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.relocate.execute", bodyArgs(r))
	})
	mux.HandleFunc("PUT /api/ai/read-files", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "ai.readfiles.set", bodyArgs(r))
	})
	mux.HandleFunc("DELETE /api/trusted-hosts", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.trustedhost.remove", func() (ops.Args, error) {
			a, err := optionalBodyArgs(r)()
			if err != nil {
				return nil, err
			}
			// 兼容 ?host=...&scope=... 查询参数与 JSON body 两种传参方式
			if qHost := r.URL.Query().Get("host"); qHost != "" {
				m := map[string]any{"host": qHost}
				if qScope := r.URL.Query().Get("scope"); qScope != "" {
					m["scope"] = qScope
				}
				return ops.ArgsOf(m), nil
			}
			return a, nil
		})
	})
	mux.HandleFunc("GET /api/cache", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.cache.get", nil)
	})
	mux.HandleFunc("POST /api/cache/clean", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.cache.clean", optionalBodyArgs(r))
	})
	mux.HandleFunc("GET /api/update/status", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.update.status", nil)
	})
	mux.HandleFunc("POST /api/update/download", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "app.update.download", optionalBodyArgs(r))
	})
}
