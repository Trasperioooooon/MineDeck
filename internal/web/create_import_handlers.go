package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

func (s *Server) handleMemCap(w http.ResponseWriter, r *http.Request) {
	m := map[string]any{}
	if name := r.URL.Query().Get("inst"); name != "" {
		m["inst"] = name
	}
	s.do(w, r, "app.memcap", args(m))
}

func (s *Server) handleNetInterfaces(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "app.net.interfaces", nil)
}

func (s *Server) handleLanBroadcastSet(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "instance.lanbroadcast.set", bodyArgs(r, "inst", r.PathValue("name")))
}

// handleImportModpackUpload 两步导入整合包第一步（B3-09）：支持 multipart file 上传或本机 JSON { path }，
// 暂存到缓存目录后调用 instance.import.scan 返回摘要与 uploadId。
func (s *Server) handleImportModpackUpload(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if err := s.ops.Check(c, "instance.import.scan"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	dir := filepath.Join(app.CacheDir, "import")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 500, ops.Wrap(500, err))
		return
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	var dest, fileName string

	if strings.HasPrefix(ct, "application/json") {
		if !c.Local {
			writeErr(w, 403, errors.New(ops.LocalOnlyMsg("指定主机路径扫描整合包仅支持在本机操作", "指定主机路径扫描整合包仅支持在经 SSH 转发打开的管理页里操作")))
			return
		}
		defer r.Body.Close()
		var body struct {
			Path string `json:"path"`
		}
		if err := decodeJSON(limitedBody(r, maxJSONBody), &body); err != nil {
			err = bodyErr(err)
			writeErr(w, ops.CodeOf(err), err)
			return
		}
		srcPath := strings.TrimSpace(body.Path)
		if srcPath == "" {
			writeErr(w, 400, fmt.Errorf("请先选择整合包压缩文件"))
			return
		}
		st, err := os.Stat(srcPath)
		if err != nil || st.IsDir() {
			writeErr(w, 400, fmt.Errorf("找不到指定的整合包文件"))
			return
		}
		if st.Size() > modpackUploadLimit {
			writeErr(w, 413, fmt.Errorf("%s", modpackTooLarge))
			return
		}
		in, err := os.Open(srcPath)
		if err != nil {
			writeErr(w, 400, fmt.Errorf("无法读取整合包文件: %w", err))
			return
		}
		defer in.Close()
		out, err := os.CreateTemp(dir, "*.zip")
		if err != nil {
			writeErr(w, 500, ops.Wrap(500, err))
			return
		}
		dest = out.Name()
		_, cerr := io.Copy(out, io.LimitReader(in, modpackUploadLimit+1))
		if werr := out.Close(); cerr == nil {
			cerr = werr
		}
		if cerr != nil {
			_ = os.Remove(dest)
			writeErr(w, 500, fmt.Errorf("复制整合包到缓存失败: %w", cerr))
			return
		}
		fileName = filepath.Base(srcPath)
	} else {
		r, cleanup := beginUpload(w, r)
		defer cleanup()
		if err := parseUpload(w, r, modpackUploadLimit, modpackTooLarge); err != nil {
			writeErr(w, ops.CodeOf(err), err)
			return
		}
		file, hdr, err := uploadFormFile(r, "file")
		if err != nil {
			writeErr(w, 400, fmt.Errorf("缺少整合包文件"))
			return
		}
		defer file.Close()
		out, err := os.CreateTemp(dir, "*.zip")
		if err != nil {
			writeErr(w, 500, ops.Wrap(500, err))
			return
		}
		dest = out.Name()
		cerr := copyUpload(r, out, file, hdr.Size, modpackTooLarge)
		if werr := out.Close(); cerr == nil {
			cerr = ops.Wrap(500, werr)
		}
		if cerr != nil {
			_ = os.Remove(dest)
			writeErr(w, ops.CodeOf(cerr), fmt.Errorf("保存上传文件失败: %w", cerr))
			return
		}
		fileName = hdr.Filename
	}

	res, err := s.ops.Do(r.Context(), c, "instance.import.scan", ops.ArgsOf(map[string]any{
		"file":     dest,
		"fileName": fileName,
	}))
	if err != nil {
		_ = os.Remove(dest)
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) handleImportModpackDiscard(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "instance.import.discard", bodyArgs(r))
}

func (s *Server) handleImportModpackCreate(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if err := s.ops.Check(c, "instance.import.create"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	defer r.Body.Close()
	if err := checkJSONContentType(r, false); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	var m map[string]any
	if err := decodeJSON(limitedBody(r, maxJSONBody), &m); err != nil {
		err = bodyErr(err)
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	if m == nil {
		m = map[string]any{}
	}
	port := 25565
	switch pv := m["port"].(type) {
	case json.Number:
		if n, err := pv.Int64(); err == nil && n >= 1 && n <= 65535 {
			port = int(n)
		}
	case float64:
		if int(pv) >= 1 && int(pv) <= 65535 {
			port = int(pv)
		}
	}
	if busy := s.mgr.CheckFormPort(port); busy != nil {
		writePortBusyErr(w, busy)
		return
	}
	res, err := s.ops.Do(r.Context(), c, "instance.import.create", ops.ArgsOf(m))
	if err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) handleWorldLaunchersList(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "world.launchers.list", nil)
}

func (s *Server) handleWorldLaunchersAdd(w http.ResponseWriter, r *http.Request) {
	s.do(w, r, "world.launchers.add", bodyArgs(r))
}

func (s *Server) handleWorldLaunchersRemove(w http.ResponseWriter, r *http.Request) {
	if q := strings.TrimSpace(r.URL.Query().Get("path")); q != "" {
		s.do(w, r, "world.launchers.remove", args(map[string]any{"path": q}))
		return
	}
	s.do(w, r, "world.launchers.remove", bodyArgs(r))
}
