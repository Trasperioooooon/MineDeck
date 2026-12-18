package web

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"time"

	"minedeck/internal/instfiles"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
)

// 详情页「文件」（文件管理，2026-12-16）的接口，约定见 docs/设计与参考/API.md「服务器文件」。
// 一般的操作走 s.do；上传、下载是流式的，数据经 context 交给操作层（catalog.WithUpload / WithDownload），
// 权限（仅人工、局域网开关）和操作记录照常由统一入口管，不在这里另写一套。
func (s *Server) filesRoutes(mux *http.ServeMux) {
	body := func(op string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { s.do(w, r, op, bodyArgs(r, "inst", r.PathValue("name"))) }
	}
	query := func(op string, keys ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			m := queryMap(r, keys...)
			m["inst"] = r.PathValue("name")
			s.do(w, r, op, args(m))
		}
	}
	mux.HandleFunc("GET /api/instances/{name}/files", query("instance.files.list", "path"))
	mux.HandleFunc("GET /api/instances/{name}/files/text", query("instance.files.read", "path"))
	mux.HandleFunc("PUT /api/instances/{name}/files/text", body("instance.files.write"))
	mux.HandleFunc("POST /api/instances/{name}/files/undo", body("instance.files.undo"))
	mux.HandleFunc("POST /api/instances/{name}/files/mkdir", body("instance.files.mkdir"))
	mux.HandleFunc("POST /api/instances/{name}/files/create", body("instance.files.create"))
	mux.HandleFunc("POST /api/instances/{name}/files/rename", body("instance.files.rename"))
	mux.HandleFunc("POST /api/instances/{name}/files/move", body("instance.files.move"))
	mux.HandleFunc("POST /api/instances/{name}/files/copy", body("instance.files.copy"))
	mux.HandleFunc("POST /api/instances/{name}/files/delete", body("instance.files.delete"))
	mux.HandleFunc("POST /api/instances/{name}/files/zip", body("instance.files.zip"))
	mux.HandleFunc("POST /api/instances/{name}/files/unzip/check", body("instance.files.unzip.check"))
	mux.HandleFunc("POST /api/instances/{name}/files/unzip", body("instance.files.unzip"))
	mux.HandleFunc("POST /api/instances/{name}/files/upload/check", body("instance.files.upload.check"))
	mux.HandleFunc("POST /api/instances/{name}/files/upload", s.handleFilesUpload)
	mux.HandleFunc("GET /api/instances/{name}/files/download", s.handleFilesDownload)
	mux.HandleFunc("POST /api/instances/{name}/files/save-as", body("instance.files.saveas"))
	mux.HandleFunc("GET /api/instances/{name}/files/trash", query("instance.files.trash.list"))
	mux.HandleFunc("POST /api/instances/{name}/files/trash/restore", body("instance.files.trash.restore"))
	mux.HandleFunc("POST /api/instances/{name}/files/trash/purge", body("instance.files.trash.purge"))
	mux.HandleFunc("PUT /api/files/lan", func(w http.ResponseWriter, r *http.Request) { s.do(w, r, "files.lan.set", bodyArgs(r)) })
}

// filesUploadSlack 请求体比文件本身多出 multipart 的分隔线：界面按文件大小拦，这里留 1 MiB 余量（同交接包上传）。
const filesUploadSlack = 1 << 20

// handleFilesUpload 上传：multipart 一段一段读（不先存进系统临时文件夹），每段的段名是 encodeURIComponent(相对路径)。
// ?path= 传到哪个文件夹，?mode= 同名的怎么办。
func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if err := s.ops.Check(c, "instance.files.upload"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	limit := instfiles.UploadLimit + filesUploadSlack
	if r.ContentLength > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("上传的内容超过单次 4 GB 的上限，没有保存"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("上传的格式不对（要 multipart/form-data）"))
		return
	}
	next := func() (*instfiles.Part, error) {
		for {
			part, err := mr.NextPart()
			if err != nil {
				var big *http.MaxBytesError
				if errors.As(err, &big) {
					return nil, ops.Errorf(http.StatusRequestEntityTooLarge, "上传的内容超过单次 4 GB 的上限，后面的没有保存")
				}
				return nil, err // io.EOF：没有了
			}
			if part.FileName() == "" { // 不是文件的段（界面不会发）：读完跳过
				_, _ = io.Copy(io.Discard, part)
				continue
			}
			name, err := url.PathUnescape(part.FormName())
			if err != nil {
				return nil, errors.New("文件名的写法不对")
			}
			return &instfiles.Part{Name: name, Body: part}, nil
		}
	}
	q := r.URL.Query()
	a := ops.ArgsOf(map[string]any{"inst": r.PathValue("name"), "path": q.Get("path"), "mode": q.Get("mode")})
	res, err := s.ops.Do(catalog.WithUpload(r.Context(), next), c, "instance.files.upload", a)
	if err != nil {
		writeErr(w, ops.CodeOf(bodyErr(err)), bodyErr(err))
		return
	}
	writeJSON(w, res)
}

// handleFilesDownload 下载：?path= 可以给几个。一个文件原样发，文件夹或几项打成 zip 边打边发。
// 已经开始发了以后出错（打包到一半读不了某个文件）：断开连接，让浏览器显示下载失败，不留一个看着完整、其实缺东西的 zip。
func (s *Server) handleFilesDownload(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if err := s.ops.Check(c, "instance.files.download"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	sink := &httpFilesSink{w: w, r: r}
	a := ops.ArgsOf(map[string]any{"inst": r.PathValue("name"), "paths": r.URL.Query()["path"]})
	_, err := s.ops.Do(catalog.WithDownload(r.Context(), sink), c, "instance.files.download", a)
	if err == nil {
		return
	}
	if !sink.started {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	panic(http.ErrAbortHandler)
}

type httpFilesSink struct {
	w       http.ResponseWriter
	r       *http.Request
	started bool
}

func (h *httpFilesSink) header(name, ctype string) {
	hd := h.w.Header()
	hd.Set("Content-Type", ctype)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.started = true
}

func (h *httpFilesSink) File(name string, f *os.File, st os.FileInfo) error {
	h.header(name, "application/octet-stream")
	http.ServeContent(h.w, h.r, name, st.ModTime(), f)
	return nil
}

func (h *httpFilesSink) Bytes(name string, b []byte, _ time.Time) error {
	h.header(name, "application/octet-stream")
	_, err := h.w.Write(b)
	return err
}

func (h *httpFilesSink) Zip(name string) (io.Writer, error) {
	h.header(name, "application/zip")
	return h.w, nil
}
