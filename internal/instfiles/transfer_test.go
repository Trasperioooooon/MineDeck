package instfiles

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zipEntry 测试用压缩包里的一项：Name 以 / 结尾是目录项，Link 为 true 时是包里自带的符号链接（内容是它指着的路径）。
type zipEntry struct {
	Name, Body string
	Link       bool
}

// writeZip 在 p 写一个压缩包。条目名原样写进去（不经过 zip.Writer 的检查以外的任何处理）。
func writeZip(t *testing.T, p string, entries []zipEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		fh := &zip.FileHeader{Name: e.Name, Method: zip.Deflate}
		if e.Link {
			fh.SetMode(fs.ModeSymlink | 0o777)
		}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.Body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// 上传同名的三种做法（方案第二节「上传」）：覆盖时旧的那份移进「最近删除」（标着「覆盖」）、跳过时不动、保留两份时新的加编号。
// 上传文件夹时，最上面一层同名按整项处理：保留两份时整个文件夹换成「名字 (2)」，里面的文件都跟着进去。
func TestFileMgrUploadModes(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{"config/a.toml": "OLD", "config/pack/x.txt": "oldx"})
	ctx := context.Background()

	res, err := openSpace(t, dir, false, false).Upload(ctx, "config", ModeSkip, partsOf("a.toml", "NEW", "b.toml", "B"))
	if err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "config", "a.toml")) != "OLD" || !contains(res.Skipped, "config/a.toml") || !contains(res.Saved, "config/b.toml") {
		t.Fatalf("跳过：同名的不动、不同名的照放：%+v", res)
	}

	res, err = openSpace(t, dir, false, false).Upload(ctx, "config", ModeRename, partsOf("a.toml", "NEW2", "pack/x.txt", "nx", "pack/y.txt", "ny"))
	if err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "config", "a (2).toml")) != "NEW2" || readText(t, filepath.Join(dir, "config", "a.toml")) != "OLD" {
		t.Fatalf("保留两份：新传的加编号：%v", tree(t, filepath.Join(dir, "config")))
	}
	if readText(t, filepath.Join(dir, "config", "pack (2)", "x.txt")) != "nx" || readText(t, filepath.Join(dir, "config", "pack (2)", "y.txt")) != "ny" ||
		readText(t, filepath.Join(dir, "config", "pack", "x.txt")) != "oldx" {
		t.Fatalf("上传文件夹时最上面一层整体加编号：%v", tree(t, filepath.Join(dir, "config")))
	}
	if len(res.Renamed) != 2 {
		t.Errorf("改了名的两项（a.toml、pack）都记下来：%+v", res.Renamed)
	}

	s := openSpace(t, dir, false, false)
	res, err = s.Upload(ctx, "config", ModeOverwrite, partsOf("a.toml", "NEW3"))
	if err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "config", "a.toml")) != "NEW3" || !contains(res.Saved, "config/a.toml") {
		t.Fatalf("覆盖：新的放上去：%+v", res)
	}
	list := openSpace(t, dir, false, false).TrashList()
	if len(list) != 1 || list[0].Why != "覆盖" || strings.Join(list[0].Items, ",") != "config/a.toml" {
		t.Fatalf("覆盖掉的旧文件应当进最近删除：%+v", list)
	}
	if readText(t, filepath.Join(batchFolder(dir, list[0].ID), batchFiles, "config", "a.toml")) != "OLD" {
		t.Fatal("最近删除里应当是旧的那份")
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}
	_, err = s.Upload(ctx, "config", "replace", partsOf("z.txt", "z"))
	wantErr(t, "mode 不认识", err, 400, "mode")
}

// 上传超过单次上限：停下、回 413，已经放好的留着，正在收的那个不留半截，临时文件夹清空。
func TestFileMgrUploadLimit(t *testing.T) {
	setLimit(t, &UploadLimit, 10)
	dir := newServerDir(t, map[string]string{"up/": ""})
	res, err := openSpace(t, dir, false, false).Upload(context.Background(), "up", ModeOverwrite,
		partsOf("a.bin", "123456", "b.bin", "abcdef", "c.bin", "x"))
	wantErr(t, "超过上限", err, 413, "上限")
	if res == nil || !contains(res.Saved, "up/a.bin") {
		t.Fatalf("超限之前放好的留着：%+v", res)
	}
	if got := tree(t, filepath.Join(dir, "up")); len(got) != 1 || got[0] != "a.bin" {
		t.Fatalf("超限的那个不留半截、后面的不再收：%v", got)
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}
}

// 上传前核对：名字不能用的、只差大小写重复的、落点是 MineDeck 自己文件的进 refused；真正上传时这些跳过（Skipped），别的照放。
func TestFileMgrUploadRefused(t *testing.T) {
	dir := newServerDir(t, map[string]string{"instance.json": "{}", "config/minedeck/t.json": "{}", "config/x.toml": "x"})
	s := openSpace(t, dir, false, false)
	files := []Incoming{
		{Name: "ok.txt", Size: 2}, {Name: "OK.TXT", Size: 2}, {Name: "instance.json", Size: 2}, {Name: ".minedeck/x", Size: 1},
		{Name: "config/minedeck/t.json", Size: 1}, {Name: "CON.txt", Size: 1}, {Name: "a:b.txt", Size: 1}, {Name: "../up.txt", Size: 1},
		{Name: "sub/bad?.txt", Size: 1}, {Name: "config/x.toml", Size: 3}, {Name: ".minedeck-creating", Size: 1},
	}
	c, _, err := s.UploadCheck("", files)
	if err != nil {
		t.Fatal(err)
	}
	wantRefused := []string{"../up.txt", ".minedeck-creating", ".minedeck/x", "CON.txt", "OK.TXT", "a:b.txt", "config/minedeck/t.json", "instance.json", "sub/bad?.txt"}
	if got := refusedNames(c.Refused); strings.Join(got, "|") != strings.Join(wantRefused, "|") {
		t.Fatalf("放不进来的：%v，应当是 %v", got, wantRefused)
	}
	if c.Count != 2 || c.Total != 5 || c.Limit != UploadLimit || strings.Join(c.Conflicts, ",") != "config" {
		t.Fatalf("核对结果：%+v", c)
	}
	res, err := s.Upload(context.Background(), "", ModeRename, partsOf("ok.txt", "ok", "OK.TXT", "dup", "instance.json", "{evil}",
		".minedeck/x", "x", "config/minedeck/t.json", "evil", "CON.txt", "c", "a:b.txt", "ab"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Saved, ",") != "ok.txt" || len(res.Skipped) != 6 {
		t.Fatalf("真正上传时放不进来的跳过：%+v", res)
	}
	if readText(t, filepath.Join(dir, "instance.json")) != "{}" || readText(t, filepath.Join(dir, "config", "minedeck", "t.json")) != "{}" ||
		exists(filepath.Join(dir, ".minedeck", "x")) || readText(t, filepath.Join(dir, "ok.txt")) != "ok" {
		t.Fatalf("盘上不对：%v", tree(t, dir))
	}
}

// 开着服时：往存档里传东西放不进来；覆盖 plugins 里已有的 jar 放不进来；往 plugins 里新放 jar 可以。
func TestFileMgrUploadWhileRunning(t *testing.T) {
	dir := liveTree(t, "world")
	s := openSpace(t, dir, true, false)
	c, _, err := s.UploadCheck("", []Incoming{{Name: "world/new.dat", Size: 1}, {Name: "plugins/b.jar", Size: 1}, {Name: "plugins/new.jar", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedNames(c.Refused); strings.Join(got, ",") != "plugins/b.jar,world/new.dat" {
		t.Fatalf("开着时存档和已有的 jar 放不进来：%+v", c.Refused)
	}
	res, err := s.Upload(context.Background(), "plugins", ModeOverwrite, partsOf("b.jar", "evil", "new.jar", "new"))
	if err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "plugins", "b.jar")) != "jar" || readText(t, filepath.Join(dir, "plugins", "new.jar")) != "new" ||
		!contains(res.Skipped, "plugins/b.jar") {
		t.Fatalf("开着时：已有的 jar 不覆盖、新 jar 照放：%+v", res)
	}
	_, _, err = s.UploadCheck("world", []Incoming{{Name: "x.dat", Size: 1}})
	wantErr(t, "开着时往存档里传", err, 400, whyWorldLive)
}

// 解压：包里自带的链接、往上走的、带冒号的、MineDeck 自己的文件、名字不能用的条目不解，别的照解；
// 先核对再解，核对时列出放不进来的和同名的。
func TestFileMgrUnzipRefusesBadEntries(t *testing.T) {
	dir := newServerDir(t, map[string]string{"instance.json": "{}", "dest/keep.txt": "keep"})
	writeZip(t, filepath.Join(dir, "in.zip"), []zipEntry{
		{Name: "good/a.txt", Body: "A"},
		{Name: "good/empty/"},
		{Name: "keep.txt", Body: "新的 keep"},
		{Name: "link", Body: "../../outside", Link: true},
		{Name: "a/../../up.txt", Body: "up"},
		{Name: "c:d.txt", Body: "colon"},
		{Name: "instance.json", Body: "{evil}"},
		{Name: ".minedeck/planted.txt", Body: "p"},
		{Name: "bad?.txt", Body: "q"},
	})
	s := openSpace(t, dir, false, false)
	c, _, err := s.UnzipCheck("in.zip", "")
	if err != nil {
		t.Fatalf("核对：%v", err)
	}
	refused := refusedNames(c.Refused)
	for _, want := range []string{"link", "a/../../up.txt", "c:d.txt", "instance.json", ".minedeck/planted.txt", "bad?.txt"} {
		if !contains(refused, want) {
			t.Errorf("%s 应当放不进来：%v", want, refused)
		}
	}
	if c.Count != 2 {
		t.Errorf("能解的是 good/a.txt、keep.txt 两个：%+v", c)
	}

	res, err := s.Unzip(context.Background(), "in.zip", "dest", ModeSkip, nil)
	if err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "dest", "good", "a.txt")) != "A" || !exists(filepath.Join(dir, "dest", "good", "empty")) {
		t.Fatalf("好的条目照解：%v", tree(t, filepath.Join(dir, "dest")))
	}
	if readText(t, filepath.Join(dir, "dest", "keep.txt")) != "keep" || !contains(res.Skipped, "dest/keep.txt") {
		t.Fatalf("跳过：同名的不动：%+v", res)
	}
	for _, p := range []string{filepath.Join(dir, "dest", "link"), filepath.Join(dir, "up.txt"), filepath.Join(dir, "dest", "up.txt"),
		filepath.Join(dir, "dest", "c"), filepath.Join(dir, "dest", "bad?.txt")} {
		if exists(p) {
			t.Errorf("不该解出 %s", p)
		}
	}
	if readText(t, filepath.Join(dir, "instance.json")) != "{}" {
		t.Fatal("instance.json 被动了")
	}
	// 解到根上时 instance.json 也放不进来
	if _, err := openSpace(t, dir, false, false).Unzip(context.Background(), "in.zip", "", ModeOverwrite, nil); err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "instance.json")) != "{}" || exists(filepath.Join(dir, ".minedeck", "planted.txt")) {
		t.Fatal("解到根上时 MineDeck 自己的文件不能被覆盖、不能往 .minedeck 里放")
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}
}

// 解压超过上限（合计大小、文件个数）：不解，什么都不留。
func TestFileMgrUnzipLimits(t *testing.T) {
	dir := newServerDir(t, map[string]string{"dest/": ""})
	writeZip(t, filepath.Join(dir, "in.zip"), []zipEntry{{Name: "a.txt", Body: "123456"}, {Name: "b.txt", Body: "abcdef"}, {Name: "c.txt", Body: "x"}})
	ctx := context.Background()

	setLimit(t, &UnzipMaxBytes, 10)
	_, err := openSpace(t, dir, false, false).Unzip(ctx, "in.zip", "dest", ModeOverwrite, nil)
	wantErr(t, "解出来合计超过上限", err, 400, "上限")
	if got := tree(t, filepath.Join(dir, "dest")); len(got) != 0 {
		t.Fatalf("超过上限不解：%v", got)
	}
	UnzipMaxBytes = 1 << 30

	setLimit(t, &UnzipMaxFiles, 2)
	_, _, err = openSpace(t, dir, false, false).UnzipCheck("in.zip", "dest")
	wantErr(t, "文件个数超过上限", err, 400, "超过 2 个")
	_, err = openSpace(t, dir, false, false).Unzip(ctx, "in.zip", "dest", ModeOverwrite, nil)
	wantErr(t, "文件个数超过上限", err, 400, "超过 2 个")
	if got := tree(t, filepath.Join(dir, "dest")); len(got) != 0 {
		t.Fatalf("超过上限不解：%v", got)
	}
	if got := stageLeft(t, dir); len(got) != 0 {
		t.Fatalf("临时文件夹应当清空：%v", got)
	}

	put(t, dir, map[string]string{"notzip.txt": "x"})
	_, _, err = openSpace(t, dir, false, false).UnzipCheck("notzip.txt", "dest")
	wantErr(t, "不是 zip", err, 400, "不是 zip")
}

// 解压的三种同名做法和上传一样：覆盖时旧的进最近删除，保留两份时最上面一层加编号。
func TestFileMgrUnzipModes(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{"dest/cfg/a.toml": "OLD"})
	writeZip(t, filepath.Join(dir, "in.zip"), []zipEntry{{Name: "cfg/a.toml", Body: "NEW"}, {Name: "cfg/b.toml", Body: "B"}})
	ctx := context.Background()
	if _, err := openSpace(t, dir, false, false).Unzip(ctx, "in.zip", "dest", ModeRename, nil); err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "dest", "cfg (2)", "a.toml")) != "NEW" || readText(t, filepath.Join(dir, "dest", "cfg", "a.toml")) != "OLD" {
		t.Fatalf("保留两份：%v", tree(t, filepath.Join(dir, "dest")))
	}
	if _, err := openSpace(t, dir, false, false).Unzip(ctx, "in.zip", "dest", ModeOverwrite, nil); err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "dest", "cfg", "a.toml")) != "NEW" || readText(t, filepath.Join(dir, "dest", "cfg", "b.toml")) != "B" {
		t.Fatalf("覆盖：文件夹合并、同名文件换新：%v", tree(t, filepath.Join(dir, "dest")))
	}
	list := openSpace(t, dir, false, false).TrashList()
	if len(list) != 1 || list[0].Why != "覆盖" || !contains(list[0].Items, "dest/cfg/a.toml") {
		t.Fatalf("覆盖掉的旧文件进最近删除：%+v", list)
	}
}

// 启动时清临时文件夹：只清很久没动过的，新的留着；不顺着链接往里删由 removeTree 管（见 trash_windows_test.go）。
func TestFileMgrSweepStaging(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		StageDir + "/old-1/f-1.part": "half",
		StageDir + "/new-1/f-1.part": "half",
		"config/a.toml":              "a",
	})
	oldDir := filepath.Join(dir, filepath.FromSlash(StageDir), "old-1")
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(oldDir, past, past); err != nil {
		t.Fatal(err)
	}
	if n := SweepStaging(dir, time.Hour); n != 1 {
		t.Fatalf("应当清掉一项：%d", n)
	}
	if exists(oldDir) || !exists(filepath.Join(dir, filepath.FromSlash(StageDir), "new-1")) || !exists(filepath.Join(dir, "config", "a.toml")) {
		t.Fatalf("只清旧的：%v", tree(t, dir))
	}
}

// 上传、解压时进来的文件和已有的文件夹同名，或者路径中间那一段已经是个文件：放不进来，进 refused。
// 覆盖模式下也不替人把整个文件夹挪进「最近删除」、原位换成一个文件（2026-12-17 写用例时提出、主会话定的做法）。
func TestFileMgrIncomingFileVsFolder(t *testing.T) {
	dir := newServerDir(t, map[string]string{"plugins/a/config.yml": "x", "notes.txt": "n"})
	s := openSpace(t, dir, false, false)
	c, _, err := s.UploadCheck("", []Incoming{{Name: "plugins", Size: 3}, {Name: "notes.txt/inner.txt", Size: 1}, {Name: "ok.txt", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, r := range c.Refused {
		why[r.Name] = r.Why
	}
	if !strings.Contains(why["plugins"], "文件夹") || !strings.Contains(why["notes.txt/inner.txt"], "notes.txt") || why["ok.txt"] != "" {
		t.Fatalf("refused 不对：%+v", c.Refused)
	}
	if c.Count != 1 {
		t.Fatalf("能放进来的应当只有 ok.txt：%+v", c)
	}
	parts := []*Part{{Name: "plugins", Body: strings.NewReader("abc")}, {Name: "ok.txt", Body: strings.NewReader("k")}}
	k := 0
	res, err := s.Upload(context.Background(), "", ModeOverwrite, func() (*Part, error) {
		if k >= len(parts) {
			return nil, io.EOF
		}
		k++
		return parts[k-1], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(dir, "plugins")); err != nil || !st.IsDir() {
		t.Fatalf("plugins 文件夹应当原样还在：%v", err)
	}
	if len(res.Skipped) != 1 || len(res.Saved) != 1 {
		t.Fatalf("应当跳过 plugins、保存 ok.txt：%+v", res)
	}
}
