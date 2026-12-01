package inst

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

const (
	serverIconMaxBytes = 256 * 1024 // 上传的 64×64 PNG 图标上限（256 KB）
	iconPreviewMax     = 512 * 1024 // 读取现有 server-icon.png / icon.png 预览上限
)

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
			return nil, fmt.Errorf("服务器图标格式不对，请上传 64×64 的 PNG 图片")
		}
		header := strings.ToLower(strings.TrimSpace(s[:idx]))
		if header != "data:image/png;base64" {
			return nil, fmt.Errorf("服务器图标须为 64×64 的 PNG 图片")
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
		return nil, fmt.Errorf("服务器图标内容为空")
	}
	if base64.StdEncoding.DecodedLen(len(s)) > serverIconMaxBytes+4 {
		return nil, fmt.Errorf("服务器图标文件过大（超过 256 KB）")
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("服务器图标编码无法解析")
	}
	if len(data) == 0 || len(data) > serverIconMaxBytes {
		return nil, fmt.Errorf("服务器图标文件过大（超过 256 KB）")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("服务器图标须为 64×64 的 PNG 图片")
	}
	if cfg.Width != 64 || cfg.Height != 64 {
		return nil, fmt.Errorf("服务器图标须为 64×64 的 PNG 图片（当前为 %d×%d）", cfg.Width, cfg.Height)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("服务器图标 PNG 内容已损坏")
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
