package instfiles

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 移动：不能移进自己里面、不能移到原来那一层；落点有同名的加编号；整项改名，不拷贝。
func TestFileMgrMove(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"a/inner/x.txt":  "x",
		"b.txt":          "B",
		"dest/b.txt":     "old",
		"dest/B (2).txt": "old2",
	})
	s := openSpace(t, dir, false, false)
	_, err := s.Move([]string{"a"}, "a/inner")
	wantErr(t, "移进自己里面", err, 400, "自己里面")
	_, err = s.Move([]string{"a"}, "a")
	wantErr(t, "移进自己", err, 400, "自己里面")
	_, err = s.Move([]string{"a/inner"}, "a")
	wantErr(t, "移到原来那一层", err, 400, "已在此文件夹中")
	moved, err := s.Move([]string{"b.txt"}, "dest")
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[0].To != "dest/b (3).txt" {
		t.Fatalf("落点有 b.txt 和只差大小写的 B (2).txt，应当放成 b (3).txt：%+v", moved)
	}
	if readText(t, filepath.Join(dir, "dest", "b.txt")) != "old" || readText(t, filepath.Join(dir, "dest", "b (3).txt")) != "B" || exists(filepath.Join(dir, "b.txt")) {
		t.Fatalf("移动结果不对：%v", tree(t, dir))
	}
	_, err = s.Move([]string{"nope.txt"}, "dest")
	wantErr(t, "移动不存在的", err, 404, "")
}

// 改名：只差大小写的改名可以；改成已有的名字（只差大小写也算）回 409，已有的那份不被覆盖；名字不能用的回 400。
func TestFileMgrRename(t *testing.T) {
	dir := newServerDir(t, map[string]string{"readme.txt": "R", "other.txt": "O", "Sub/x": "x"})
	s := openSpace(t, dir, false, false)
	got, err := s.Rename("readme.txt", "README.txt")
	if err != nil || got != "README.txt" {
		t.Fatalf("只差大小写的改名应当可以：%q %v", got, err)
	}
	ents, _ := os.ReadDir(dir)
	found := false
	for _, e := range ents {
		if e.Name() == "README.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("盘上的名字应当换成 README.txt：%v", tree(t, dir))
	}
	_, err = s.Rename("README.txt", "other.txt")
	wantErr(t, "改成已有的名字", err, 409, "已存在同名项")
	_, err = s.Rename("README.txt", "OTHER.TXT")
	wantErr(t, "改成只差大小写的已有名字", err, 409, "已存在同名项")
	if readText(t, filepath.Join(dir, "other.txt")) != "O" || readText(t, filepath.Join(dir, "README.txt")) != "R" {
		t.Fatal("改名失败时两份都不该动")
	}
	for _, bad := range []string{"a/b", "CON", "x.", "a:b", ""} {
		if _, err := s.Rename("README.txt", bad); err == nil {
			t.Errorf("名字 %q 不该能用", bad)
		}
	}
	if got, err := s.Rename("Sub", "sub"); err != nil || got != "sub" {
		t.Fatalf("文件夹只差大小写的改名：%q %v", got, err)
	}
}

// 新建：同名（只差大小写也算）回 409，不覆盖；新建文件是空的。
func TestFileMgrMkdirCreate(t *testing.T) {
	dir := newServerDir(t, map[string]string{"config/a.toml": "A"})
	s := openSpace(t, dir, false, false)
	if rel, err := s.Mkdir("config", "新文件夹"); err != nil || rel != "config/新文件夹" {
		t.Fatalf("新建文件夹：%q %v", rel, err)
	}
	if rel, err := s.Create("config", "b.toml"); err != nil || rel != "config/b.toml" || readText(t, filepath.Join(dir, "config", "b.toml")) != "" {
		t.Fatalf("新建空文件：%q %v", rel, err)
	}
	_, err := s.Create("config", "A.TOML")
	wantErr(t, "新建只差大小写的同名文件", err, 409, "已存在同名项")
	_, err = s.Mkdir("config", "a.toml")
	wantErr(t, "新建和文件同名的文件夹", err, 409, "已存在同名项")
	if readText(t, filepath.Join(dir, "config", "a.toml")) != "A" {
		t.Fatal("已有的文件被动了")
	}
	_, err = s.Create("config/a.toml", "x")
	wantErr(t, "在文件里新建", err, 400, whyNotDir)
}

// 复制：同名的加编号，原件不动；不能复制进自己里面。
func TestFileMgrCopy(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"pack/a.txt":   "A",
		"pack/s/b.txt": "B",
		"dest/pack/":   "",
		"one.txt":      "1",
	})
	s := openSpace(t, dir, false, false)
	res, err := s.Copy(context.Background(), []string{"pack", "one.txt"}, "dest", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Copied) != 2 || res.Copied[0].To != "dest/pack (2)" || res.Copied[1].To != "dest/one.txt" {
		t.Fatalf("复制结果不对：%+v", res)
	}
	if readText(t, filepath.Join(dir, "dest", "pack (2)", "s", "b.txt")) != "B" || readText(t, filepath.Join(dir, "pack", "a.txt")) != "A" {
		t.Fatalf("副本或原件不对：%v", tree(t, dir))
	}
	_, err = s.Copy(context.Background(), []string{"pack"}, "pack/s", nil)
	wantErr(t, "复制进自己里面", err, 400, "自己里面")
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}
}

// 把服务器文件夹本身（路径空串）复制进它自己的一个子文件夹：同「不能复制进自己里面」，应当拒绝。
//
// 实际：planCopy 用 under(dest, 源) 判「进自己里面」，源是根时 RealRel 是空串，under("dest", "") 为假（transfer.go:93），
// 于是整台服务器连同 .minedeck、config/minedeck 会被复制进 dest/<服务器文件夹名>。
// 操作层够不着：instance.files.copy 的 paths 每一项要 1 到 4096 个字，空串在参数校验时就 400 了；这里只是 instfiles 这一层的缺口，
// 以后有别的入口直接调 Space.Copy 时才会碰上。按低优先级报。
func TestFileMgrCopyRootIntoSubfolder(t *testing.T) {
	knownBug(t, "（低，操作层够不着）复制的源是服务器文件夹本身（空串）时，「不能复制进自己里面」没拦住（transfer.go planCopy 的 under 对空串不成立）")
	dir := newServerDir(t, map[string]string{"dest/": "", "notes.txt": "n", ".minedeck/config-backups/velocity.toml~1": "forwarding-secret = \"old\"\n"})
	s := openSpace(t, dir, false, false)
	_, err := s.PlanCopy([]string{""}, "dest")
	wantErr(t, "把服务器文件夹复制进 dest", err, 400, "自己里面")
}

// 复制、压缩到一半取消：目标处不留半截的副本或压缩包，临时文件夹清空（方案第二节「上传」「压缩、解压」，第四节「上传和解压的上限」）。
func TestFileMgrCancelLeavesNothing(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	files := map[string]string{}
	for k := 0; k < 4; k++ {
		files["big/f"+string(rune('a'+k))+".bin"] = string(big)
	}
	files["dest/"] = ""
	dir := newServerDir(t, files)

	ctx, cancel := context.WithCancel(context.Background())
	_, err := openSpace(t, dir, false, false).Copy(ctx, []string{"big"}, "dest", func(done, total int64) {
		if done > 0 && done < total {
			cancel()
		}
	})
	cancel()
	if err == nil {
		t.Fatal("复制到一半取消应当返回错误")
	}
	if got := tree(t, filepath.Join(dir, "dest")); len(got) != 0 {
		t.Fatalf("取消的复制不该在目标处留下东西：%v", got)
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}

	ctx, cancel = context.WithCancel(context.Background())
	_, _, err = openSpace(t, dir, false, false).Compress(ctx, []string{"big"}, func(done, total int64) {
		if done > 0 && done < total {
			cancel()
		}
	})
	cancel()
	if err == nil {
		t.Fatal("压缩到一半取消应当返回错误")
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			t.Fatalf("取消的压缩不该留下压缩包：%s", e.Name())
		}
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}
}

// 压缩的名字：一项是「名字.zip」（文件去掉扩展名），几项是「那一层的名字.zip」，重名加编号；几项不在同一层的拒绝。
func TestFileMgrCompressNaming(t *testing.T) {
	dir := newServerDir(t, map[string]string{"notes.txt": "n", "sub/a.txt": "a", "sub/b.txt": "b", "other/c.txt": "c", "pack/x": "x"})
	s := openSpace(t, dir, false, false)
	ctx := context.Background()
	for _, c := range []struct {
		paths []string
		want  string
	}{
		{[]string{"notes.txt"}, "notes.zip"},
		{[]string{"notes.txt"}, "notes (2).zip"},
		{[]string{"pack"}, "pack.zip"},
		{[]string{"sub/a.txt", "sub/b.txt"}, "sub/sub.zip"},
		{[]string{"notes.txt", "pack"}, "srv.zip"},
	} {
		rel, st, err := s.Compress(ctx, c.paths, nil)
		if err != nil || rel != c.want {
			t.Fatalf("压缩 %v 应当生成 %s：%q %v", c.paths, c.want, rel, err)
		}
		if st.Files == 0 {
			t.Errorf("%s 里应当有文件", rel)
		}
	}
	got := zipEntriesOf(t, []byte(readText(t, filepath.Join(dir, "sub", "sub.zip"))))
	if got["a.txt"] != "a" || got["b.txt"] != "b" || len(got) != 2 {
		t.Errorf("几项放在包的根上：%v", got)
	}
	_, _, err := s.Compress(ctx, []string{"sub/a.txt", "other/c.txt"}, nil)
	wantErr(t, "不在同一层的几项", err, 400, "不在同一个文件夹")
}
