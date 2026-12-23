package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"minedeck/internal/casewire"
)

// server 对外的接口。按地址限速在 Nginx 那边做；这里不记录来访地址。
type server struct {
	s *store

	mu   sync.Mutex
	kb   []byte // 公开条目的缓存：谁都能取，不能让每次都去查库
	etag string
	at   time.Time
}

const kbTTL = 5 * time.Minute

func (v *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/cases/health", func(w http.ResponseWriter, r *http.Request) {
		if err := v.s.db.PingContext(r.Context()); err != nil {
			reply(w, 500, "数据库打不开")
			return
		}
		reply(w, 200, "")
	})
	mux.HandleFunc("POST /api/cases", v.submit)
	mux.HandleFunc("DELETE /api/cases", v.withdraw)
	mux.HandleFunc("GET /api/kb", v.export)
	return mux
}

func reply(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": code == 200, "error": msg})
}

func (v *server) submit(w http.ResponseWriter, r *http.Request) {
	var sub casewire.Submission
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, casewire.MaxBody)).Decode(&sub); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			reply(w, http.StatusRequestEntityTooLarge, "内容太长")
			return
		}
		reply(w, 400, "请求格式不对")
		return
	}
	if err := sub.Check(); err != nil {
		reply(w, 400, err.Error())
		return
	}
	v.done(w, "存报告", v.s.put(r.Context(), sub))
}

func (v *server) withdraw(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get(casewire.TokenHeader)
	if !casewire.ValidToken(token) {
		reply(w, 400, "凭证格式不对")
		return
	}
	v.done(w, "撤回报告", v.s.withdraw(r.Context(), token))
}

func (v *server) done(w http.ResponseWriter, what string, err error) {
	switch {
	case err == nil:
		reply(w, 200, "")
	case errors.Is(err, errFull):
		reply(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, errToken):
		reply(w, 403, err.Error())
	default:
		log.Println(what+"失败:", err)
		reply(w, 500, "服务器出错")
	}
}

// export 发布了的条目，GitHub 上的工作流每天来取。
func (v *server) export(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.kb == nil || time.Since(v.at) > kbTTL {
		k, err := v.s.export(r.Context())
		if err != nil {
			v.done(w, "导出条目", err)
			return
		}
		v.kb = encodeJSON(k)
		v.etag, v.at = `"`+casewire.Digest(string(v.kb))[:16]+`"`, time.Now()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", v.etag)
	if r.Header.Get("If-None-Match") == v.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(v.kb)
}
