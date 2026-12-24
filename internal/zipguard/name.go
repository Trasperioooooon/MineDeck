package zipguard

import (
	"archive/zip"
	"encoding/binary"
	"hash/crc32"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Name 在拆分路径之前解码，避免把 GBK 双字节的后半个字节误作反斜杠。
// 旧压缩工具有时同时写入原始文件名和 Unicode Path 扩展，两者通过 CRC 关联。
// 目录识别与实际提取必须使用同一个名字，调用方仍需做路径和重名检查。
func Name(f *zip.File) string {
	name := f.Name
	if f.Flags&0x800 == 0 {
		for b := f.Extra; len(b) >= 4; {
			tag, n := binary.LittleEndian.Uint16(b), int(binary.LittleEndian.Uint16(b[2:]))
			b = b[4:]
			if n > len(b) {
				break
			}
			if tag == 0x7075 && n > 5 && b[0] == 1 && binary.LittleEndian.Uint32(b[1:]) == crc32.ChecksumIEEE([]byte(name)) && utf8.Valid(b[5:n]) {
				name = string(b[5:n])
				break
			}
			b = b[n:]
		}
		if !utf8.ValidString(name) {
			if decoded, err := simplifiedchinese.GB18030.NewDecoder().String(name); err == nil && !strings.ContainsRune(decoded, utf8.RuneError) {
				name = decoded
			}
		}
	}
	return strings.ReplaceAll(name, "\\", "/")
}
