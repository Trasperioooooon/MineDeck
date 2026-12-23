package tunnel

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestAttack_T14_FrpcTarGzAndZipEscape 验证 frpc 解压器 extractFlat 对 .tar.gz 与 .zip 中
// ../canary.txt、绝对路径、软链接（tar.TypeSymlink / zip ModeSymlink）及硬链接（tar.TypeLink）的拦截与外部哨兵零触碰。
func TestAttack_T14_FrpcTarGzAndZipEscape(t *testing.T) {
	sandbox := t.TempDir()
	canaryPath := filepath.Join(sandbox, "canary.txt")
	const canaryText = "TUNNEL_OUTSIDE_CANARY_SAFE"
	if err := os.WriteFile(canaryPath, []byte(canaryText), 0o644); err != nil {
		t.Fatal(err)
	}
	checkCanary := func(tag string) {
		t.Helper()
		b, err := os.ReadFile(canaryPath)
		if err != nil || string(b) != canaryText {
			t.Fatalf("%s 外部哨兵被破坏: err=%v content=%q", tag, err, string(b))
		}
	}

	var tgzBuf bytes.Buffer
	gzw := gzip.NewWriter(&tgzBuf)
	tw := tar.NewWriter(gzw)
	writeTarReg := func(name, content string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(content))})
		_, _ = tw.Write([]byte(content))
	}
	writeTarReg("../canary.txt", "OVERWRITE_TAR_REL")
	writeTarReg("frp_0.61/../../canary.txt", "OVERWRITE_TAR_NESTED")
	writeTarReg("/canary.txt", "OVERWRITE_TAR_ABS")
	_ = tw.WriteHeader(&tar.Header{Name: "sym_canary", Typeflag: tar.TypeSymlink, Linkname: "../canary.txt", Mode: 0o777})
	_ = tw.WriteHeader(&tar.Header{Name: "hard_canary", Typeflag: tar.TypeLink, Linkname: canaryPath, Mode: 0o644})
	writeTarReg("frp_0.61/LICENSE", "Apache-2.0")
	_ = tw.Close()
	_ = gzw.Close()

	tgzPath := filepath.Join(sandbox, "evil_frpc.tar.gz")
	if err := os.WriteFile(tgzPath, tgzBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	destTar := filepath.Join(sandbox, "dest_tar")
	_, _ = extractFlat(tgzPath, destTar)
	checkCanary("tar.gz")
	for _, fn := range []string{"sym_canary", "hard_canary"} {
		if _, err := os.Lstat(filepath.Join(destTar, fn)); err == nil {
			t.Errorf("tar.gz 软/硬链接条目 %s 不应被解出", fn)
		}
	}

	var zBuf bytes.Buffer
	zw := zip.NewWriter(&zBuf)
	for _, en := range []string{"../canary.txt", "sub/../../canary.txt", `..\canary.txt`} {
		w, _ := zw.Create(en)
		_, _ = w.Write([]byte("OVERWRITE_ZIP"))
	}
	sh := &zip.FileHeader{Name: "sym_zip"}
	sh.SetMode(fs.ModeSymlink | 0o777)
	sw, _ := zw.CreateHeader(sh)
	_, _ = sw.Write([]byte("../canary.txt"))
	lw, _ := zw.Create("frp_0.61/LICENSE")
	_, _ = lw.Write([]byte("Apache-2.0"))
	_ = zw.Close()

	zipPath := filepath.Join(sandbox, "evil_frpc.zip")
	if err := os.WriteFile(zipPath, zBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	destZip := filepath.Join(sandbox, "dest_zip")
	_, _ = extractFlat(zipPath, destZip)
	checkCanary("zip")
	if _, err := os.Lstat(filepath.Join(destZip, "sym_zip")); err == nil {
		t.Errorf("zip 软链接条目 sym_zip 不应被解出")
	}
}
