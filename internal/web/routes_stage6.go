package web

import "net/http"

// stage6Routes v3.3.0 阶段 6（AI 助手面板、工具箱）新加的路由都登记在这里，见 docs/计划/2026-11-30-v3.3.0-阶段3到6并行约定.md 第四节。
// 处理函数也尽量放在这个阶段自己的新文件里；要改已有的处理函数时，改动集中、尽量小。
func (s *Server) stage6Routes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/assistant/sessions/{id}", s.handleAssistantRename)
	mux.HandleFunc("PUT /api/assistant/sessions/{id}", s.handleAssistantRename)
	mux.HandleFunc("POST /api/assistant/sessions/{id}/fileread", s.handleAssistantFileRead)
}
