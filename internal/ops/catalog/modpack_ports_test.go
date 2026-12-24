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
	"minedeck/internal/serverpack"
)

func TestModpackPortsCleanPaths(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	for _, tc := range []struct {
		name, root, body string
		override         bool
	}{
		{"overrides/./server.properties", "", "server-port=80\n", true},
		{"overrides/sub/../server.properties", "", "server-port=80\n", true},
		{"a/../velocity.toml", "", "bind = \":80\"\n", false},
		{"srv/./config.yml", "srv", "listeners:\n- host: ':80'\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string][]byte{tc.name: []byte(tc.body)}
			if tc.override {
				files["modrinth.index.json"] = []byte(`{"formatVersion":1,"dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},"files":[]}`)
			} else {
				prefix := tc.root
				if prefix != "" {
					prefix += "/"
				}
				files[prefix+"variables.txt"] = serverpack.RenderVariables("forge", "1.20.1", "47.4.29", "")
				files[prefix+"mods/a.jar"] = []byte("jar")
			}
			p, err := modpack.Parse(makeStage3Zip(t, t.TempDir(), files))
			if err != nil || p.Root != tc.root || (p.Format == modpack.FormatServer) == tc.override {
				t.Fatalf("整合包识别错误：%+v %v", p, err)
			}
			if err := checkModpackPortsNonLocal(&cat{}, caller, p, 25565); ops.CodeOf(err) != 403 {
				t.Errorf("化简后位于根目录的端口配置应返回 403，实际为 %v", err)
			}
		})
	}
}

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
