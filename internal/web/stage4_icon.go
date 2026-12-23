package web

import (
	"fmt"
	"net/http"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

// handleInstanceIcon 返回服务器文件夹里的 server-icon.png（补 4）。
// 仅认普通文件且须过 64×64 PNG 校验，不收任何额外路径参数；不存在、链接或不合格一律回 404。
func (s *Server) handleInstanceIcon(w http.ResponseWriter, r *http.Request) {
	if err := s.ops.Check(callerOfStream(r), "instance.list"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	name := r.PathValue("name")
	i, err := s.mgr.Get(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	data, _, ok := inst.ReadServerIcon(i.Dir)
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("该服务器没有可用的图标"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
