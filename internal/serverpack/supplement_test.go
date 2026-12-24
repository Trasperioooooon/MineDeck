package serverpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/modpack"
)

func supplementPack(t *testing.T) *modpack.Pack {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pack.zip")
	if err := os.WriteFile(file, zipBytes(t, map[string][]byte{"manifest.json": []byte("{}")}), 0o644); err != nil {
		t.Fatal(err)
	}
	return &modpack.Pack{ZipPath: file}
}

func TestSupplementVerifiedOnly(t *testing.T) {
	dir, stage := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unverified.jar"), []byte("two"), 0644); err != nil {
		t.Fatal(err)
	}
	p := supplementPack(t)
	p.Pending = []modpack.PendingFile{{Path: "mods/a.jar", SHA1: sha1Hex([]byte("one"))}, {Path: "mods/unverified.jar"}}
	list, err := StagePack(t.Context(), p, stage, StageOptions{})
	if err != nil || len(list) != 2 || !list[0].Verifiable || list[1].Verifiable {
		t.Fatalf("可校验状态错误：%+v %v", list, err)
	}
	got, err := Supplement(t.Context(), list, dir, stage, StageOptions{})
	if err != nil || len(got) != 1 || got[0].Path != "mods/unverified.jar" {
		t.Fatalf("%v %v", err, got)
	}
	if _, err := os.Stat(filepath.Join(stage, "mods", "unverified.jar")); !os.IsNotExist(err) {
		t.Error("未校验文件不能直接补入")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Supplement(t.Context(), list, dir, t.TempDir(), StageOptions{}); err == nil {
		t.Error("校验不符应拒绝")
	}
}

func TestSupplementResolvedCurseForge(t *testing.T) {
	p := supplementPack(t)
	p.CFRefs = []modpack.CFRef{{ProjectID: 1, FileID: 2}}
	stage, dir := t.TempDir(), t.TempDir()
	want := []byte("verified jar")
	opt := StageOptions{
		ResolveCF: func(context.Context, []modpack.CFRef, string) ([]modpack.File, []modpack.CFRef, error) {
			return []modpack.File{{Path: "mods/cf.jar", SHA1: strings.ToUpper(sha1Hex(want))}}, nil, nil
		},
		Fetch: func(context.Context, modpack.File, string) error {
			return fmt.Errorf("SHA-1：%w", dl.ErrVerify)
		},
	}
	list, err := StagePack(t.Context(), p, stage, opt)
	if err != nil || len(list) != 1 || !list[0].Verifiable || list[0].Path != "mods/cf.jar" {
		t.Fatalf("下载校验失败的模组应能补齐：%+v %v", list, err)
	}
	writeFiles(t, dir, map[string]string{"cf.jar": "wrong"})
	if _, err := Supplement(t.Context(), list, dir, stage, opt); err == nil || !strings.Contains(err.Error(), "校验值不符") {
		t.Fatalf("应拒绝错误的同名模组：%v", err)
	}
	if _, err := os.Lstat(filepath.Join(stage, "mods", "cf.jar")); !os.IsNotExist(err) {
		t.Errorf("校验失败后工作区不应保留该文件：%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cf.jar")); err != nil || string(b) != "wrong" {
		t.Fatalf("不应修改本机来源文件：%q %v", b, err)
	}
	writeFiles(t, dir, map[string]string{"cf.jar": string(want)})
	left, err := Supplement(t.Context(), list, dir, stage, opt)
	if err != nil || len(left) != 0 {
		t.Fatalf("未能补齐 CurseForge 模组：%+v %v", left, err)
	}
	if b, err := os.ReadFile(filepath.Join(stage, "mods", "cf.jar")); err != nil || string(b) != string(want) {
		t.Fatalf("补入内容不符：%v", err)
	}
}

func TestSupplementRechecksPrevious(t *testing.T) {
	p := supplementPack(t)
	p.Pending = []modpack.PendingFile{{Path: "mods/a.jar", SHA1: sha1Hex([]byte("one"))}}
	stage, prev := t.TempDir(), t.TempDir()
	list, err := StagePack(t.Context(), p, stage, StageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, prev, map[string]string{"a.jar": "changed"})
	if _, err := Supplement(t.Context(), list, "", stage, StageOptions{PriorMods: prev}); err == nil || !strings.Contains(err.Error(), "校验值不符") {
		t.Fatalf("复用前应再次校验：%v", err)
	}
	if _, err := os.Lstat(filepath.Join(stage, "mods", "a.jar")); !os.IsNotExist(err) {
		t.Errorf("复用失败后工作区不应保留该文件：%v", err)
	}
}
