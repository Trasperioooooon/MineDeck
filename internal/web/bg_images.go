package web

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"minedeck/internal/atomicfile"
	"minedeck/internal/ops"
)

const maxBGUploadBytes = 25 << 20 // 25 MiB

func listBGImages() []string {
	var imgs []string
	if ents, err := os.ReadDir(bgDir()); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			if _, ok := bgExt[strings.ToLower(filepath.Ext(e.Name()))]; ok {
				imgs = append(imgs, e.Name())
			}
		}
	}
	sort.Strings(imgs)
	if imgs == nil {
		imgs = []string{}
	}
	return imgs
}

// detectImageExt 按文件头魔数核对上传内容确为允许的位图格式（绝不放行 SVG/HTML/脚本），返回规范扩展名。
func detectImageExt(data []byte) (string, bool) {
	if len(data) < 12 {
		return "", false
	}
	// PNG
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return ".png", true
	}
	// JPEG
	if bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return ".jpg", true
	}
	// GIF
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return ".gif", true
	}
	// WebP: RIFF....WEBP
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return ".webp", true
	}
	// BMP
	if bytes.HasPrefix(data, []byte("BM")) {
		return ".bmp", true
	}
	// AVIF: ....ftypavif / ftypavis
	if bytes.Equal(data[4:8], []byte("ftyp")) {
		head := data[8:min(len(data), 32)]
		if bytes.Contains(head, []byte("avif")) || bytes.Contains(head, []byte("avis")) {
			return ".avif", true
		}
	}
	return "", false
}

func sanitizeBGBaseName(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	var b strings.Builder
	for _, r := range stem {
		switch {
		case unicode.IsControl(r), strings.ContainsRune(`\/:*?"<>|`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	stem = strings.Trim(strings.TrimSpace(b.String()), ". ")
	if stem == "" {
		stem = "wallpaper"
	}
	if runes := []rune(stem); len(runes) > 64 {
		stem = string(runes[:64])
	}
	return stem
}

func allowBGCaller(c ops.Caller) bool {
	if !c.Source.Human() || c.Source.AI() || c.Source == ops.SrcMCP {
		return false
	}
	return c.Local || c.RemoteAdmin
}

func allowBGManage(w http.ResponseWriter, r *http.Request, action string) bool {
	c := callerOf(r)
	if !c.Source.Human() || c.Source.AI() || c.Source == ops.SrcMCP {
		writeErr(w, http.StatusForbidden, fmt.Errorf("%s仅支持人工操作", action))
		return false
	}
	if allowBGCaller(c) {
		return true
	}
	if info, ok := authInfoOf(r); ok {
		if !info.TokenAuth && !info.LocalMedia && info.Session == nil {
			writeErr(w, http.StatusUnauthorized, fmt.Errorf("需要登录"))
			return false
		}
	} else if !hasToken(r) {
		writeErr(w, http.StatusUnauthorized, fmt.Errorf("需要登录"))
		return false
	}
	if isRemoteAdminPlatformAllowed() {
		writeErr(w, http.StatusForbidden, errors.New(ops.LocalOnlyMsg(action+"仅支持在本机或远程管理员会话下操作", action+"仅支持在经 SSH 转发打开的管理页里或远程管理员会话下操作")))
	} else {
		writeErr(w, http.StatusForbidden, errors.New(ops.LocalOnlyMsg(action+"仅支持在本机操作", action+"仅支持在经 SSH 转发打开的管理页里操作")))
	}
	return false
}

// handleBGUpload 上传一张背景图到 <app.Base>/bg/（本机或已登录远程管理员，最大 25 MiB，支持 multipart file 或原始图片请求体）。
func (s *Server) handleBGUpload(w http.ResponseWriter, r *http.Request) {
	if !allowBGManage(w, r, "更换背景图") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBGUploadBytes+64*1024)
	defer r.Body.Close()

	var (
		data     []byte
		origName string
		err      error
	)
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err = r.ParseMultipartForm(maxBGUploadBytes); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("图片体积过大或表单格式不对（最大 25 MB）"))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		f, hdr, ferr := r.FormFile("file")
		if ferr != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("请选择要上传的图片文件"))
			return
		}
		defer f.Close()
		origName = hdr.Filename
		data, err = io.ReadAll(io.LimitReader(f, maxBGUploadBytes+1))
	} else {
		origName = r.URL.Query().Get("name")
		data, err = io.ReadAll(io.LimitReader(r.Body, maxBGUploadBytes+1))
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("读取图片失败：%v", err))
		return
	}
	if len(data) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("上传的图片是空的"))
		return
	}
	if len(data) > maxBGUploadBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Errorf("图片不能超过 25 MB"))
		return
	}

	magicExt, ok := detectImageExt(data)
	if !ok {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("仅支持 PNG、JPG、WebP、GIF、AVIF、BMP 格式的图片"))
		return
	}
	ext := strings.ToLower(filepath.Ext(origName))
	if _, allowed := bgExt[ext]; !allowed {
		ext = magicExt
	}
	// .jpeg / .jpg 都对应 image/jpeg，其它格式以文件头检测结果为准，避免伪造扩展名
	if bgExt[ext] != bgExt[magicExt] {
		ext = magicExt
	}

	dir := bgDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("创建壁纸文件夹失败：%v", err))
		return
	}
	stem := sanitizeBGBaseName(origName)
	name := stem + ext
	for n := 2; n < 1000; n++ {
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("%s-%d%s", stem, n, ext)
	}
	if err := atomicfile.Write(filepath.Join(dir, name), data, 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("保存壁纸失败：%v", err))
		return
	}
	writeJSON(w, map[string]any{"name": name, "images": listBGImages()})
}

// handleBGDelete 删除 bg/ 目录内指定的一张背景图（本机或已登录远程管理员）。
func (s *Server) handleBGDelete(w http.ResponseWriter, r *http.Request) {
	if !allowBGManage(w, r, "删除背景图") {
		return
	}
	raw := r.PathValue("name")
	name := filepath.Base(raw)
	if raw == "" || name != raw || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("无效的图片文件名"))
		return
	}
	if _, ok := bgExt[strings.ToLower(filepath.Ext(name))]; !ok {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("无效的图片文件名"))
		return
	}
	target := filepath.Join(bgDir(), name)
	removed := false
	if err := os.Remove(target); err == nil {
		removed = true
	} else if !os.IsNotExist(err) {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("删除壁纸失败：%v", err))
		return
	}
	writeJSON(w, map[string]any{"removed": removed, "images": listBGImages()})
}
