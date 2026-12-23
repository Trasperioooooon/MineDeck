package instfiles

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// worldFiles 一台开过的 Paper 服务器里和存档有关的几样东西。
func worldFiles() map[string]string {
	return map[string]string{
		"server.properties":           "level-name=world\n",
		"world/level.dat":             "LEVEL",
		"world/session.lock":          "\u2603",
		"world/region/r.0.0.mca":      "REGION",
		"world_nether/session.lock":   "\u2603",
		"world_nether/DIM-1/r.0.mca":  "NETHER",
		"world_the_end/session.lock":  "\u2603",
		"world_the_end/DIM1/r.0.mca":  "END",
		"backup/":                     "",
		"plugins/note/session.lock.x": "名字只是像",
	}
}

// zipBodies 压缩包里各个文件的内容（目录项不算）。
func zipBodies(t *testing.T, b []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(body)
	}
	return out
}

// checkWorldOut 开着服时把三个存档文件夹压缩、打包、复制各走一遍：都要做完，除了 session.lock 一样不少。
func checkWorldOut(t *testing.T, dir string) {
	t.Helper()
	ctx := context.Background()
	worlds := []string{"world", "world_nether", "world_the_end"}
	want := map[string]string{
		"world/level.dat": "LEVEL", "world/region/r.0.0.mca": "REGION",
		"world_nether/DIM-1/r.0.mca": "NETHER", "world_the_end/DIM1/r.0.mca": "END",
	}

	s := openSpace(t, dir, true, false)
	items, err := s.PlanRead(worlds)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	st, err := s.WriteZip(ctx, &buf, items, nil)
	if err != nil {
		t.Fatalf("打包下载存档：%v", err)
	}
	if got := zipBodies(t, buf.Bytes()); !reflect.DeepEqual(got, want) || st.Files != len(want) {
		t.Fatalf("包里应当是除 session.lock 以外的全部文件：%v（记了 %d 个）", got, st.Files)
	}

	made, _, err := openSpace(t, dir, true, false).Compress(ctx, worlds, nil)
	if err != nil {
		t.Fatalf("压缩存档：%v", err)
	}
	zipped, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(made)))
	if err != nil {
		t.Fatal(err)
	}
	if got := zipBodies(t, zipped); !reflect.DeepEqual(got, want) {
		t.Fatalf("压缩出来的 %s：%v", made, got)
	}

	if _, err := openSpace(t, dir, true, false).Copy(ctx, worlds, "backup", nil); err != nil {
		t.Fatalf("复制存档：%v", err)
	}
	wantTree := []string{
		"world", "world/level.dat", "world/region", "world/region/r.0.0.mca",
		"world_nether", "world_nether/DIM-1", "world_nether/DIM-1/r.0.mca",
		"world_the_end", "world_the_end/DIM1", "world_the_end/DIM1/r.0.mca",
	}
	sort.Strings(wantTree)
	if got := tree(t, filepath.Join(dir, "backup")); !reflect.DeepEqual(got, wantTree) {
		t.Fatalf("复制出来的：%v", got)
	}
}

// 存档里的 session.lock 不进压缩包和副本；只是名字像的照带；单独选中它时照常复制，不当成没这回事。
func TestSessionLockLeftOut(t *testing.T) {
	dir := newServerDir(t, worldFiles())
	checkWorldOut(t, dir)

	ctx := context.Background()
	s := openSpace(t, dir, false, false)
	res, err := s.Copy(ctx, []string{"plugins", "world/session.lock"}, "backup", nil)
	if err != nil || len(res.Copied) != 2 {
		t.Fatalf("复制：%+v %v", res, err)
	}
	for _, p := range []string{"backup/plugins/note/session.lock.x", "backup/session.lock"} {
		if !exists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("应当有 %s", p)
		}
	}
}
