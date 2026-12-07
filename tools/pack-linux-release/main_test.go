package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackLinuxReleaseNormalizesLFAndPermissions(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "minedeck.bin")
	installPath := filepath.Join(dir, "install.sh")
	servicePath := filepath.Join(dir, "minedeck.service")
	outPath := filepath.Join(dir, "minedeck-linux-amd64.tar.gz")

	binBytes := append([]byte("\x7fELF"), bytes.Repeat([]byte{0x41}, 128)...)
	if err := os.WriteFile(binPath, binBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	installCRLF := "#!/usr/bin/env bash\r\nset -euo pipefail\r\necho ok\r\n"
	serviceCRLF := "[Unit]\r\nDescription=MineDeck\r\n[Service]\r\nUser=minedeck\r\n"
	if err := os.WriteFile(installPath, []byte(installCRLF), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(servicePath, []byte(serviceCRLF), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := packLinuxRelease(binPath, installPath, servicePath, outPath); err != nil {
		t.Fatalf("packLinuxRelease 失败: %v", err)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	type gotEntry struct {
		mode int64
		body []byte
		uid  int
		gid  int
	}
	got := map[string]gotEntry{}
	var order []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag != tar.TypeReg {
			t.Fatalf("条目 %s 应为普通文件，实际 type=%v", hdr.Name, hdr.Typeflag)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		order = append(order, hdr.Name)
		got[hdr.Name] = gotEntry{mode: hdr.Mode, body: b, uid: hdr.Uid, gid: hdr.Gid}
	}

	if strings.Join(order, ",") != "minedeck,install.sh,minedeck.service" {
		t.Fatalf("条目顺序或列表不对: %v", order)
	}
	if e := got["minedeck"]; e.mode != 0o755 || !bytes.Equal(e.body, binBytes) || e.uid != 0 || e.gid != 0 {
		t.Fatalf("minedeck 条目异常: mode=%#o len=%d uid=%d gid=%d", e.mode, len(e.body), e.uid, e.gid)
	}
	if e := got["install.sh"]; e.mode != 0o755 || bytes.Contains(e.body, []byte("\r")) || string(e.body) != strings.ReplaceAll(installCRLF, "\r\n", "\n") {
		t.Fatalf("install.sh 权限或 LF 转换不对: mode=%#o body=%q", e.mode, string(e.body))
	}
	if e := got["minedeck.service"]; e.mode != 0o644 || bytes.Contains(e.body, []byte("\r")) || string(e.body) != strings.ReplaceAll(serviceCRLF, "\r\n", "\n") {
		t.Fatalf("minedeck.service 权限或 LF 转换不对: mode=%#o body=%q", e.mode, string(e.body))
	}
}

func TestPackLinuxReleaseRejectsNonELF(t *testing.T) {
	dir := t.TempDir()
	badBin := filepath.Join(dir, "MineDeck.exe")
	installPath := filepath.Join(dir, "install.sh")
	servicePath := filepath.Join(dir, "minedeck.service")
	outPath := filepath.Join(dir, "out.tar.gz")

	_ = os.WriteFile(badBin, []byte("MZ-not-an-elf-binary"), 0o644)
	_ = os.WriteFile(installPath, []byte("#!/bin/sh\n"), 0o644)
	_ = os.WriteFile(servicePath, []byte("[Unit]\n"), 0o644)

	if err := packLinuxRelease(badBin, installPath, servicePath, outPath); err == nil || !strings.Contains(err.Error(), "ELF") {
		t.Fatalf("非 ELF 二进制必须被拒绝: %v", err)
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("失败后不应产生输出文件: %v", err)
	}
}
