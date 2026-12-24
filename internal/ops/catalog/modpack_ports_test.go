package catalog

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"minedeck/internal/modpack"
	"minedeck/internal/ops"
)

func TestModpackPortsDecodedNames(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	for _, encoding := range []string{"UTF-8", "GBK", "UnicodePath"} {
		t.Run(encoding, func(t *testing.T) {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			for rel, data := range map[string]string{
				"server.properties": "server-port=80\n",
				"variables.txt":     "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\n",
				"mods/a.jar":        "jar",
			} {
				name := "服务端/" + rel
				h := &zip.FileHeader{Name: name, NonUTF8: encoding != "UTF-8"}
				switch encoding {
				case "GBK":
					raw, err := simplifiedchinese.GBK.NewEncoder().String(name)
					if err != nil {
						t.Fatal(err)
					}
					h.Name = raw
				case "UnicodePath":
					h.Name = "server/" + rel
					extra := binary.LittleEndian.AppendUint16(nil, 0x7075)
					extra = binary.LittleEndian.AppendUint16(extra, uint16(5+len(name)))
					extra = binary.LittleEndian.AppendUint32(append(extra, 1), crc32.ChecksumIEEE([]byte(h.Name)))
					h.Extra = append(extra, name...)
				}
				w, err := zw.CreateHeader(h)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "server.zip")
			if err := os.WriteFile(file, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			p, err := modpack.Parse(file)
			if err != nil || p.Format != modpack.FormatServer || p.Root != "服务端" {
				t.Fatalf("服务端识别错误：%+v %v", p, err)
			}
			if err := checkModpackPortsNonLocal(&cat{}, caller, p, 0); ops.CodeOf(err) != 403 {
				t.Errorf("远程导入端口 80 应返回 403，实际为 %v", err)
			}
		})
	}
}
