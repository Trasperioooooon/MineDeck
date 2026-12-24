package zipguard

import (
	"archive/zip"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func TestUnicodePathMatchesOriginalName(t *testing.T) {
	raw := "client/mods/a.jar"
	unicode := "整合包/mods/a.jar"
	b := make([]byte, 9)
	binary.LittleEndian.PutUint16(b, 0x7075)
	binary.LittleEndian.PutUint16(b[2:], uint16(5+len(unicode)))
	b[4] = 1
	binary.LittleEndian.PutUint32(b[5:], crc32.ChecksumIEEE([]byte(raw)))
	f := &zip.File{FileHeader: zip.FileHeader{Name: raw, Extra: append(b, unicode...)}}
	if got := Name(f); got != unicode {
		t.Fatalf("Unicode Path 未采用：%q", got)
	}
	f.Extra[5] ^= 1
	if got := Name(f); got != raw {
		t.Fatalf("原始文件名不匹配时应忽略扩展：%q", got)
	}
	f.Extra[5] ^= 1
	f.Flags = 0x800
	if got := Name(f); got != raw {
		t.Fatalf("显式 UTF-8 应优先：%q", got)
	}
}
