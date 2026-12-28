package web

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/transfer"
)

// transferRoutes 实例交接包（.mdpack）的 HTTP 适配：导出、流式下载、上传 + 摘要、导入。
// 上传路径和整合包导入（/api/import/modpack）对称：multipart 里的 file 存进缓存目录的独立子目录，
// 再把缓存路径交给操作层——操作层只认这个子目录。
func (s *Server) transferRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/instances/{name}/transfer/export", s.handleTransferExport)
	mux.HandleFunc("GET /api/transfer/download/{taskId}", s.handleTransferDownload)
	mux.HandleFunc("POST /api/transfer/upload", s.handleTransferUpload)
	mux.HandleFunc("POST /api/transfer/import", func(w http.ResponseWriter, r *http.Request) {
		s.do(w, r, "instance.transfer.import", bodyArgs(r))
	})
}

func (s *Server) handleTransferDownload(w http.ResponseWriter, r *http.Request) {
	c := callerOfStream(r)
	if c.Source.AI() || c.Source == ops.SrcMCP {
		writeErr(w, http.StatusForbidden, errors.New("交接包可能包含敏感凭据，禁止由 AI 调用下载"))
		return
	}
	if err := s.ops.Check(c, "instance.transfer.export"); err != nil {
		writeErr(w, ops.CodeOf(err), err)
		return
	}
	if !c.Local && !c.RemoteAdmin {
		writeErr(w, http.StatusForbidden, errors.New("当前登录身份无权下载交接包"))
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	if taskID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("缺少任务编号"))
		return
	}
	transferDir := filepath.Join(app.CacheDir, "transfer")
	remoteDownloadsDir := transfer.RemoteDownloadsDir()
	if st, err := os.Stat(remoteDownloadsDir); err == nil && st.IsDir() {
		sweepUploads(remoteDownloadsDir)
	}

	tk := s.mgr.Tasks.Get(taskID)
	if tk == nil {
		writeErr(w, http.StatusNotFound, errors.New("找不到该交接包导出任务，可能已随重启清除"))
		return
	}
	snap := tk.Snapshot()
	if snap.Kind != "transfer-out" {
		writeErr(w, http.StatusBadRequest, errors.New("指定任务不是交接包导出"))
		return
	}
	if !snap.Ended || snap.Err != "" || snap.Cancelled || strings.TrimSpace(snap.Result) == "" {
		writeErr(w, http.StatusConflict, errors.New("交接包尚未导出完成或已失败"))
		return
	}
	if !strings.EqualFold(filepath.Ext(snap.Result), ".mdpack") {
		writeErr(w, http.StatusForbidden, errors.New("仅允许下载受控缓存目录内的 .mdpack 交接包"))
		return
	}
	f, err := inst.OpenFileInside(snap.Result, transferDir)
	if err != nil {
		if errors.Is(err, inst.ErrOutside) {
			writeErr(w, http.StatusForbidden, errors.New("交接包不在可下载缓存目录中，请在本机保存目录获取"))
			return
		}
		writeErr(w, http.StatusNotFound, errors.New("交接包文件已不存在或已过期清理"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeErr(w, http.StatusNotFound, errors.New("交接包文件不可读取"))
		return
	}

	dlName := filepath.Base(snap.Result)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		asciiFallbackTransferFilename(dlName), url.PathEscape(dlName)))
	http.ServeContent(w, r, dlName, st.ModTime(), f)
}

func asciiFallbackTransferFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" || !strings.HasSuffix(strings.ToLower(s), ".mdpack") {
		return "server.mdpack"
	}
	return s
}

// handleTransferExport 导出交接包。请求体比操作层的参数多一个 mkdir（「新建并导出」，可用性走查 R20）：
// 导出文件夹不在时先替用户建出来，只建最后一级、上一级必须已经在（transfer.MakeExportDir）。
// 主机路径只许本机指定（docs/设计与参考/API.md「主机路径仅本机可指定」）：局域网会话带 mkdir 一律 403，什么都不建。
// mkdir 不是 instance.transfer.export 的参数，取出来以后照常交给操作层（权限、操作记录都不变）；
// 文件夹是这次新建的、导出却没成（比如这期间有人点了启动）时，把这个空文件夹删掉，不留下一个没用的文件夹。
func (s *Server) handleTransferExport(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	created := ""
	rec := &statusRecorder{ResponseWriter: w}
	s.do(rec, r, "instance.transfer.export", func() (ops.Args, error) {
		defer r.Body.Close()
		if err := checkJSONContentType(r, false); err != nil {
			return nil, err
		}
		var m map[string]any
		if err := decodeJSON(limitedBody(r, maxJSONBody), &m); err != nil {
			return nil, bodyErr(err)
		}
		if m == nil {
			m = map[string]any{}
		}
		mk, _ := m["mkdir"].(bool)
		delete(m, "mkdir")
		if mk {
			if !callerOf(r).Local {
				return nil, &ops.Error{Code: http.StatusForbidden, Err: errors.New(ops.LocalOnlyMsg("新建导出文件夹仅支持在本机操作（远程管理时请在主机上操作）", "新建导出文件夹仅支持在经 SSH 转发打开的管理页里操作（远程管理时请在主机上操作）"))}
			}
			dest, _ := m["dest"].(string)
			dir, made, err := transfer.MakeExportDir(s.mgr, name, dest)
			if err != nil {
				return nil, err
			}
			if made {
				created = dir
			}
			m["dest"] = dir
		}
		m["inst"] = name
		return ops.ArgsOf(m), nil
	})
	if created != "" && rec.code >= http.StatusBadRequest {
		_ = os.Remove(created) // 只删得掉空文件夹：导出没开始，里面什么都没有
	}
}

// statusRecorder 记下写回去的状态码（没调 WriteHeader 就是 200，记成 0）。
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// handleTransferUpload 接收 .mdpack 上传（multipart），存进缓存目录后正好读个摘要给向导展示。
func (s *Server) handleTransferUpload(w http.ResponseWriter, r *http.Request) {
	r, cleanup := beginUpload(w, r)
	defer cleanup()
	// 存文件的这半步留在网页层（和整合包上传一样不占单次操作记录）；摘要走 instance.transfer.scan
	s.do(w, r, "instance.transfer.scan", func() (ops.Args, error) {
		if err := parseUpload(w, r, transferUploadLimit, transferTooLarge); err != nil {
			return nil, err
		}
		file, hdr, err := uploadFormFile(r, "file")
		if err != nil {
			return nil, fmt.Errorf("缺少交接包文件")
		}
		defer file.Close()
		// 只拿上传名的扩展名做判断，落盘的名字自己起：上传名是对方给的，可以超长、可以带冒号
		// （写下来是备用数据流）、扩展名可以比整条名字的上限还长。
		ext := strings.ToLower(filepath.Ext(filepath.Base(hdr.Filename)))
		if ext != ".mdpack" && ext != ".zip" {
			shown := []rune(filepath.Base(hdr.Filename))
			if len(shown) > 40 {
				shown = append(shown[:40], '…')
			}
			return nil, fmt.Errorf("只支持 .mdpack 交接包（收到 %s）", string(shown))
		}
		dir := filepath.Join(app.CacheDir, "transfer", "import")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, ops.Wrap(500, err)
		}
		sweepUploads(dir) // 顺手清掉很早以前传了没导入的：交接包动辄几个 GB，不能攒着
		// 名字交给系统挑一个没用过的：原来按时间起名，Windows 的时钟走得粗，两次上传赶在同一刻就重名，报 500
		out, err := os.CreateTemp(dir, "*.mdpack")
		if err != nil {
			return nil, ops.Wrap(500, err)
		}
		dest := out.Name()
		cerr := copyUpload(r, out, file, hdr.Size, transferTooLarge)
		if werr := out.Close(); cerr == nil {
			cerr = ops.Wrap(500, werr)
		}
		if cerr != nil {
			os.Remove(dest) // 传了一半的不留：GB 级的半截文件最占地方
			return nil, fmt.Errorf("保存上传文件失败: %w", cerr)
		}
		// 落盘了就顺手校验：不是交接包、版本太新、类型不对的当场告诉用户并删掉，别等导入时才发现，也别留在缓存里占地方
		if _, err := transfer.Summarize(dest); err != nil {
			os.Remove(dest)
			return nil, err
		}
		return ops.ArgsOf(map[string]any{"file": dest}), nil
	})
}

// 上传的上限。包变量是为了测试能调小。
var (
	transferUploadLimit int64 = 8 << 30 // 交接包常以 GB 计
	modpackUploadLimit  int64 = 4 << 30
)

// 超过上限时给用户看的话。说清楚是太大了、上限是多少、还有什么别的办法：原来报的是
// 「上传解析失败: http: request body too large」，用户多半以为文件坏了，一遍遍重试。
const (
	transferTooLarge = "这个交接包超过了 8 GB 的上限，导不进来。世界这么大的服务器，把整个服务器文件夹拷到这台电脑上，再到「新建服务器」页选「接管本地服」。"
	modpackTooLarge  = "这个整合包超过了 4 GB 的上限，导不进来。"
)

type uploadedFile struct {
	Filename string
	Header   textproto.MIMEHeader
	Size     int64
	data     []byte
	tmpPath  string
}

func (u *uploadedFile) Open() (multipart.File, error) {
	if u.tmpPath != "" {
		return os.Open(u.tmpPath)
	}
	return memUploadedFile{Reader: bytes.NewReader(u.data)}, nil
}

type memUploadedFile struct {
	*bytes.Reader
}

func (memUploadedFile) Close() error { return nil }

func uploadSpoolDir() string {
	if app.CacheDir != "" {
		return filepath.Join(app.CacheDir, "uploads")
	}
	return os.TempDir()
}

func uploadFormFile(r *http.Request, field string) (multipart.File, *uploadedFile, error) {
	if b := uploadOf(r); b != nil {
		if files := b.getParsedFiles(); files != nil {
			if list := files[field]; len(list) > 0 {
				f, err := list[0].Open()
				return f, list[0], err
			}
			return nil, nil, http.ErrMissingFile
		}
	}
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return nil, nil, err
	}
	return f, &uploadedFile{Filename: hdr.Filename, Header: hdr.Header, Size: hdr.Size}, nil
}

func uploadFormFiles(r *http.Request) map[string][]*uploadedFile {
	if b := uploadOf(r); b != nil {
		if files := b.getParsedFiles(); files != nil {
			return files
		}
	}
	if r.MultipartForm == nil {
		return nil
	}
	out := make(map[string][]*uploadedFile, len(r.MultipartForm.File))
	for k, list := range r.MultipartForm.File {
		for _, hdr := range list {
			_ = hdr
			out[k] = append(out[k], &uploadedFile{Filename: hdr.Filename, Header: hdr.Header, Size: hdr.Size, tmpPath: ""})
		}
	}
	return out
}

// parseUpload 解析 multipart 上传，大文件分片直接落盘到 <CacheDir>/uploads/（绝不写入内存盘 /tmp）。
func parseUpload(w http.ResponseWriter, r *http.Request, limit int64, tooLarge string) (err error) {
	spoolDir := uploadSpoolDir()
	defer func() {
		var space *diskguard.NoSpace
		if errors.As(err, &space) {
			err = tempNoSpaceError(spoolDir, space)
		}
		err = uploadError(r, err, tooLarge)
	}()
	limit += 1 << 20
	if r.ContentLength > limit {
		return ops.Errorf(http.StatusRequestEntityTooLarge, "%s", tooLarge)
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	var lease *diskguard.Lease
	needSpoolCheck := r.ContentLength < 0 || r.ContentLength > multipartMemory
	if needSpoolCheck {
		if merr := os.MkdirAll(spoolDir, 0o750); merr != nil {
			return fmt.Errorf("准备上传暂存目录失败: %w", merr)
		}
		l, lerr := diskguard.Acquire(r.Context(), spoolDir, diskguard.Options{Shared: true, Need: max(r.ContentLength, 0), Query: uploadDiskFree})
		if lerr != nil {
			return lerr
		}
		lease = l
		defer lease.Close()
		r.Body = &readerCloser{Reader: lease.Reader(r.Body), Closer: r.Body}
	}

	mr, merr := r.MultipartReader()
	if merr != nil {
		return fmt.Errorf("上传解析失败: %w", merr)
	}

	formValues := make(url.Values)
	filesMap := make(map[string][]*uploadedFile)
	remFieldMem := multipartMemory + (10 << 20)
	remFileMem := multipartMemory
	spoolCleaned := false

	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			var big *http.MaxBytesError
			if errors.As(perr, &big) || strings.Contains(perr.Error(), "request body too large") {
				return ops.Errorf(http.StatusRequestEntityTooLarge, "%s", tooLarge)
			}
			return fmt.Errorf("上传解析失败: %w", perr)
		}

		name := part.FormName()
		if name == "" {
			_ = part.Close()
			continue
		}
		if part.FileName() == "" {
			var buf bytes.Buffer
			n, rerr := io.CopyN(&buf, part, remFieldMem+1)
			_ = part.Close()
			if rerr != nil && !errors.Is(rerr, io.EOF) {
				var big *http.MaxBytesError
				if errors.As(rerr, &big) || strings.Contains(rerr.Error(), "request body too large") {
					return ops.Errorf(http.StatusRequestEntityTooLarge, "%s", tooLarge)
				}
				return fmt.Errorf("上传解析失败: %w", rerr)
			}
			remFieldMem -= n
			if remFieldMem < 0 {
				return fmt.Errorf("上传附带表单字段过多")
			}
			formValues.Add(name, buf.String())
			continue
		}

		// 文件段：先尝读入内存预算；超出 multipartMemory 则流式落到 <CacheDir>/uploads/ 临时文件
		var headBuf bytes.Buffer
		limitMem := max(remFileMem, 0)
		_, rerr := io.CopyN(&headBuf, part, limitMem+1)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			_ = part.Close()
			var big *http.MaxBytesError
			if errors.As(rerr, &big) || strings.Contains(rerr.Error(), "request body too large") {
				return ops.Errorf(http.StatusRequestEntityTooLarge, "%s", tooLarge)
			}
			return fmt.Errorf("上传解析失败: %w", rerr)
		}
		if int64(headBuf.Len()) <= limitMem {
			_ = part.Close()
			b := headBuf.Bytes()
			remFileMem -= int64(len(b))
			filesMap[name] = append(filesMap[name], &uploadedFile{
				Filename: part.FileName(),
				Header:   part.Header,
				Size:     int64(len(b)),
				data:     b,
			})
			continue
		}

		// 超出内存预算：落盘到 <CacheDir>/uploads/
		if lease == nil {
			l, lerr := diskguard.Acquire(r.Context(), spoolDir, diskguard.Options{Shared: true, Need: max(r.ContentLength, 0), Query: uploadDiskFree})
			if lerr != nil {
				_ = part.Close()
				return lerr
			}
			lease = l
			defer lease.Close()
		}
		if err := os.MkdirAll(spoolDir, 0o750); err != nil {
			_ = part.Close()
			return fmt.Errorf("准备上传暂存目录失败: %w", err)
		}
		if !spoolCleaned {
			sweepUploads(spoolDir)
			spoolCleaned = true
		}
		tmpF, cerr := os.CreateTemp(spoolDir, ".upload-*")
		if cerr != nil {
			_ = part.Close()
			return fmt.Errorf("创建上传暂存文件失败: %w", cerr)
		}
		tmpPath := tmpF.Name()
		if ub := uploadOf(r); ub != nil {
			ub.addSpoolPath(tmpPath)
		}
		n1, werr := tmpF.Write(headBuf.Bytes())
		var n2 int64
		if werr == nil {
			n2, werr = io.Copy(lease.Writer(tmpF), part)
		}
		_ = part.Close()
		if cerr2 := tmpF.Close(); werr == nil {
			werr = cerr2
		}
		if werr != nil {
			_ = os.Remove(tmpPath)
			var big *http.MaxBytesError
			if errors.As(werr, &big) || strings.Contains(werr.Error(), "request body too large") {
				return ops.Errorf(http.StatusRequestEntityTooLarge, "%s", tooLarge)
			}
			var noSpace *diskguard.NoSpace
			if errors.As(werr, &noSpace) {
				return werr
			}
			return fmt.Errorf("保存上传暂存文件失败: %w", werr)
		}
		filesMap[name] = append(filesMap[name], &uploadedFile{
			Filename: part.FileName(),
			Header:   part.Header,
			Size:     int64(n1) + n2,
			tmpPath:  tmpPath,
		})
	}

	r.Form = formValues
	r.PostForm = formValues
	if ub := uploadOf(r); ub != nil {
		ub.setParsedFiles(filesMap)
	}

	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return err
	}
	if b := uploadOf(r); b != nil {
		if b.stop() || r.Context().Err() != nil {
			return r.Context().Err()
		}
	}
	return nil
}

var multipartMemory int64 = 64 << 20 // 测试调小，以触发暂存目录落盘。
var uploadDiskFree = diskguard.Free  // 测试注入查询失败和余量不足，生产使用真实卷查询。

type readerCloser struct {
	io.Reader
	io.Closer
}

func tempNoSpaceError(spoolDir string, space *diskguard.NoSpace) error {
	if vol := filepath.VolumeName(spoolDir); vol != "" {
		return ops.Errorf(http.StatusInsufficientStorage, "上传暂存目录（%s，磁盘 %s）空间不足，请先腾出空间：%v", spoolDir, vol, space)
	}
	return ops.Errorf(http.StatusInsufficientStorage, "上传暂存目录（%s）所在磁盘空间不足，请先腾出空间：%v", spoolDir, space)
}

var _ = mime.FormatMediaType

// copyUpload 仅覆盖系统临时文件／内存到缓存的复制，不持锁解析包或启动后续导入。
// 同样只查余量、不排队：文件已经收完了，这时候再让请求挂着等别的操作，对方只会看到传到头却不结束。
func copyUpload(r *http.Request, out *os.File, src io.Reader, size int64, tooLarge string) error {
	lease, err := diskguard.Acquire(r.Context(), filepath.Dir(out.Name()), diskguard.Options{Shared: true, Need: max(size, 0), Query: uploadDiskFree})
	if err != nil {
		return uploadError(r, ops.Wrap(500, err), tooLarge)
	}
	defer lease.Close()
	_, err = io.Copy(lease.Writer(out), src)
	if err == nil {
		err = r.Context().Err()
	}
	return uploadError(r, ops.Wrap(500, err), tooLarge)
}

// sweepUploads 清掉上传目录里 24 小时还没导入的包（导入任务自己会删用完的；这是给传完没用的兜底）。
func sweepUploads(dir string) {
	transfer.SweepExpiredFiles(dir, 24*time.Hour)
}
