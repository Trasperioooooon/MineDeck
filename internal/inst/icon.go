package inst

import (
	"minedeck/internal/msg"

	"bytes"
	"encoding/base64"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// ServerIconFile Minecraft 服务端根目录里的图标文件名。
	ServerIconFile = "server-icon.png"
	// ServerIconMaxBytes 上传与下发 64×64 PNG 图标的字节上限（256 KB）。
	ServerIconMaxBytes = 256 * 1024
	serverIconMaxBytes = ServerIconMaxBytes
	iconPreviewMax     = 512 * 1024 // 读取现有 server-icon.png / icon.png 预览上限
)

type serverIconCacheEntry struct {
	mtimeNano int64
	size      int64
	valid     bool
}

var serverIconCache sync.Map // dir -> serverIconCacheEntry

// ValidateServerIconBytes 校验服务器图标字节：须为非空、不超过 256 KB、合法且尺寸严格为 64×64 的 PNG。
func ValidateServerIconBytes(data []byte) error {
	if len(data) == 0 || len(data) > ServerIconMaxBytes {
		return msg.Errorf("create.icon.server.size", nil, "服务器图标文件过大（超过 256 KB）")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return msg.Errorf("create.icon.server.png", nil, "服务器图标须为 64×64 的 PNG 图片")
	}
	if cfg.Width != 64 || cfg.Height != 64 {
		return msg.Errorf("create.icon.server.dimensions", msg.Args{"width": cfg.Width, "height": cfg.Height}, "服务器图标须为 64×64 的 PNG 图片（当前为 %d×%d）", cfg.Width, cfg.Height)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return msg.Errorf("create.icon.server.corrupt", nil, "服务器图标 PNG 内容已损坏")
	}
	return nil
}

type serverIconMeta struct {
	modTime   time.Time
	mtimeNano int64
	size      int64
}

// readServerIcon 从服务器文件夹安全读取 server-icon.png 并返回实际打开句柄的修改时间与大小。
// 只认普通文件（不跟符号链接与目录联接）、按句柄核对真实落点在 dir 内，且须通过 64×64 PNG 校验。
func readServerIcon(dir string) ([]byte, serverIconMeta, bool) {
	if strings.TrimSpace(dir) == "" {
		return nil, serverIconMeta{}, false
	}
	p := filepath.Join(dir, ServerIconFile)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > ServerIconMaxBytes {
		return nil, serverIconMeta{}, false
	}
	f, err := OpenFileInside(p, dir)
	if err != nil {
		return nil, serverIconMeta{}, false
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil || !fst.Mode().IsRegular() || fst.Size() <= 0 || fst.Size() > ServerIconMaxBytes {
		return nil, serverIconMeta{}, false
	}
	meta := serverIconMeta{
		modTime:   fst.ModTime(),
		mtimeNano: fst.ModTime().UnixNano(),
		size:      fst.Size(),
	}
	data, err := io.ReadAll(io.LimitReader(f, ServerIconMaxBytes+1))
	if err != nil {
		return nil, serverIconMeta{}, false
	}
	if int64(len(data)) != fst.Size() {
		// 读写期间文件长度变化，不将此次统计信息写入缓存键。
		meta.size = 0
	}
	if err := ValidateServerIconBytes(data); err != nil {
		return nil, meta, false
	}
	return data, meta, true
}

// ReadServerIcon 从服务器文件夹安全读取 server-icon.png：只认普通文件（不跟符号链接与目录联接）、
// 按句柄核对真实落点在 dir 内，且须通过 64×64 PNG 校验；不存在或不合格一律返回 ok=false。
func ReadServerIcon(dir string) ([]byte, time.Time, bool) {
	data, meta, ok := readServerIcon(dir)
	if !ok {
		return nil, time.Time{}, false
	}
	return data, meta.modTime, true
}

// CheckServerIcon 检查服务器文件夹里是否存在合格的 server-icon.png 并返回修改时间（供实例摘要生成防缓存 iconUrl）。
// 每次调用均执行 Lstat 与真实路径核对，仅在普通文件的修改时间与大小未变时复用上次 PNG 解码校验结果。
func CheckServerIcon(dir string) (time.Time, bool) {
	if strings.TrimSpace(dir) == "" {
		return time.Time{}, false
	}
	p := filepath.Join(dir, ServerIconFile)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > ServerIconMaxBytes {
		serverIconCache.Delete(dir)
		return time.Time{}, false
	}
	rootReal, err := RealPathStrict(dir)
	if err != nil {
		return time.Time{}, false
	}
	iconReal, err := RealPathStrict(p)
	if err != nil || iconReal == rootReal || !InsideReal(rootReal, iconReal) {
		serverIconCache.Delete(dir)
		return time.Time{}, false
	}
	mtimeNano := st.ModTime().UnixNano()
	if cached, ok := serverIconCache.Load(dir); ok {
		ent := cached.(serverIconCacheEntry)
		if ent.mtimeNano == mtimeNano && ent.size == st.Size() {
			return st.ModTime(), ent.valid
		}
	}
	_, meta, valid := readServerIcon(dir)
	if meta.size > 0 {
		serverIconCache.Store(dir, serverIconCacheEntry{mtimeNano: meta.mtimeNano, size: meta.size, valid: valid})
	} else {
		serverIconCache.Delete(dir)
	}
	if !valid {
		return time.Time{}, false
	}
	return meta.modTime, true
}

// DecodeServerIcon 校验前端提交的服务器图标（允许 data:image/png;base64,... 或纯 base64），
// 要求必须是合法 PNG 且尺寸严格为 64×64（Minecraft 服务端 server-icon.png 规范）。空字符串返回 nil, nil。
func DecodeServerIcon(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if strings.HasPrefix(strings.ToLower(s), "data:") {
		idx := strings.IndexByte(s, ',')
		if idx < 0 {
			return nil, msg.Errorf("create.icon.server.type", nil, "服务器图标格式不对，请上传 64×64 的 PNG 图片")
		}
		header := strings.ToLower(strings.TrimSpace(s[:idx]))
		if header != "data:image/png;base64" {
			return nil, msg.Errorf("create.icon.server.format", nil, "服务器图标须为 64×64 的 PNG 图片")
		}
		s = s[idx+1:]
	}
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if len(s) == 0 {
		return nil, msg.Errorf("create.icon.server.empty", nil, "服务器图标内容为空")
	}
	if base64.StdEncoding.DecodedLen(len(s)) > serverIconMaxBytes+4 {
		return nil, msg.Errorf("create.icon.server.limit", nil, "服务器图标文件过大（超过 256 KB）")
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, msg.Errorf("create.icon.server.encoding", nil, "服务器图标编码无法解析")
	}
	if err := ValidateServerIconBytes(data); err != nil {
		return nil, err
	}
	return data, nil
}

// EncodeIconDataURL 校验 PNG 字节并编码为 data URL（预览用途，不强制 64×64，但限制尺寸 <= 512×512）。
func EncodeIconDataURL(pngBytes []byte) string {
	if len(pngBytes) == 0 || len(pngBytes) > iconPreviewMax {
		return ""
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
}

// ReadDirIconDataURL 读取目录下的 server-icon.png 并转为 data URL（不存在或损坏时返回空串）。
func ReadDirIconDataURL(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	p := filepath.Join(dir, "server-icon.png")
	st, err := os.Stat(p)
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > iconPreviewMax {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return EncodeIconDataURL(b)
}
