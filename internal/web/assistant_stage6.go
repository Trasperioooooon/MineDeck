package web

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"minedeck/internal/assistant"
	"minedeck/internal/ops"
)

const assistantUploadMaxBytes = 64 << 20 // 最多 6 个附件（图片上限 10 MB）加表单头余量

// handleAssistantRename 修改会话标题（B6-06：PATCH / PUT /api/assistant/sessions/{id}）。
func (s *Server) handleAssistantRename(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title string `json:"title"`
	}
	if err := body(r, &b); err != nil {
		reply(w, nil, err)
		return
	}
	v, err := s.asst.Rename(callerOf(r), r.PathValue("id"), b.Title)
	reply(w, v, err)
}

// handleAssistantFileRead 处理 B6-04 读取本机文件确认卡片的决定（POST /api/assistant/sessions/{id}/fileread，仅本机）。
func (s *Server) handleAssistantFileRead(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
	}
	if err := body(r, &b); err != nil {
		reply(w, nil, err)
		return
	}
	v, err := s.asst.DecideFileRead(callerOf(r), r.PathValue("id"), b.ID, b.Decision)
	reply(w, v, err)
}

// handleAssistantSendMultipart 接收带附件的 multipart 消息提交（B6-01）。
// 字段：text、attach（"1" / "true"）、thumbs（可选 JSON map[string]string，键为下标或字段名）、file_0..file_5 或 files。
func (s *Server) handleAssistantSendMultipart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, assistantUploadMaxBytes)
	defer r.Body.Close()
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			reply(w, nil, ops.Errorf(413, "本次上传的附件总大小超过了 64 MB 上限"))
			return
		}
		reply(w, nil, ops.Errorf(400, "解析上传附件失败：%v", err))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	text := r.FormValue("text")
	attachRaw := strings.ToLower(strings.TrimSpace(r.FormValue("attach")))
	attach := attachRaw == "1" || attachRaw == "true"

	thumbs := map[string]string{}
	if raw := strings.TrimSpace(r.FormValue("thumbs")); raw != "" {
		_ = json.Unmarshal([]byte(raw), &thumbs)
	}

	type filePart struct {
		order int
		key   string
		hdr   *multipart.FileHeader
	}
	var parts []filePart
	if r.MultipartForm != nil {
		for field, hs := range r.MultipartForm.File {
			if field == "files" {
				for idx, h := range hs {
					parts = append(parts, filePart{order: 100 + idx, key: strconv.Itoa(idx), hdr: h})
				}
				continue
			}
			if idxStr, ok := strings.CutPrefix(field, "file_"); ok {
				n, err := strconv.Atoi(idxStr)
				if err != nil || n < 0 {
					continue
				}
				for _, h := range hs {
					parts = append(parts, filePart{order: n, key: idxStr, hdr: h})
				}
			}
		}
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].order < parts[j].order })
	if len(parts) > assistant.MaxFilesPerMsg {
		reply(w, nil, ops.Errorf(400, "一条消息最多附带 %d 个附件", assistant.MaxFilesPerMsg))
		return
	}

	uploads := make([]assistant.UploadFile, 0, len(parts))
	for _, p := range parts {
		if p.hdr.Size > assistant.MaxImageBytes {
			reply(w, nil, ops.Errorf(400, "附件「%s」超过了单个文件 10 MB 上限", p.hdr.Filename))
			return
		}
		f, err := p.hdr.Open()
		if err != nil {
			reply(w, nil, ops.Errorf(400, "读取附件「%s」失败", p.hdr.Filename))
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, assistant.MaxImageBytes+1))
		_ = f.Close()
		if err != nil {
			reply(w, nil, ops.Errorf(400, "读取附件「%s」失败", p.hdr.Filename))
			return
		}
		if len(data) > assistant.MaxImageBytes {
			reply(w, nil, ops.Errorf(400, "附件「%s」超过了单个文件 10 MB 上限", p.hdr.Filename))
			return
		}
		thumb := thumbs[p.key]
		if thumb == "" {
			thumb = thumbs["file_"+p.key]
		}
		uploads = append(uploads, assistant.UploadFile{
			Name:  p.hdr.Filename,
			Data:  data,
			Thumb: thumb,
		})
	}

	reply(w, "ok", s.asst.SendWithFiles(callerOf(r), r.PathValue("id"), text, attach, uploads))
}
