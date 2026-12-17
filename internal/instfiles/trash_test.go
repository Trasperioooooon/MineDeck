package instfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// batchFolder 一批在盘上的文件夹。
func batchFolder(dir, id string) string {
	return filepath.Join(dir, filepath.FromSlash(TrashDir), id)
}

// 删除整项挪进 .minedeck/已删除/文件/<批次>/files/<原来的路径>，带一份 batch.json；最近删除列得出来；
// 恢复放回原位置，原位置已有同名的加编号；放回去以后这一批的文件夹清掉（方案第二节「删除和最近删除」）。
func TestFileMgrDeleteAndRestore(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{
		"config/a.toml":       "A",
		"plugins/P/x.yml":     "X",
		"plugins/P/sub/y.yml": "Y",
		"notes.txt":           "n",
	})
	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"config/a.toml", "plugins/P"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Count != 2 || b.Size != 3 || b.ID == "" {
		t.Fatalf("这一批应当是 2 项、3 字节：%+v", b)
	}
	files := filepath.Join(batchFolder(dir, b.ID), batchFiles)
	if readText(t, filepath.Join(files, "config", "a.toml")) != "A" || readText(t, filepath.Join(files, "plugins", "P", "sub", "y.yml")) != "Y" {
		t.Fatalf("删掉的东西应当按原来的路径放进这一批：%v", tree(t, batchFolder(dir, b.ID)))
	}
	if !exists(filepath.Join(batchFolder(dir, b.ID), batchMeta)) {
		t.Fatal("这一批应当有 batch.json")
	}
	if exists(filepath.Join(dir, "config", "a.toml")) || exists(filepath.Join(dir, "plugins", "P")) {
		t.Fatal("原位置应当没有了")
	}
	list := s.TrashList()
	if len(list) != 1 || list[0].ID != b.ID || list[0].Count != 2 || strings.Join(list[0].Items, ",") != "config/a.toml,plugins/P" {
		t.Fatalf("最近删除应当列出这一批：%+v", list)
	}

	// 原位置又有了一个同名的：恢复时加编号，新的那份不动
	put(t, dir, map[string]string{"config/a.toml": "NEW"})
	s = openSpace(t, dir, false, false)
	moved, err := s.Restore(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 2 {
		t.Fatalf("应当放回 2 项：%+v", moved)
	}
	if readText(t, filepath.Join(dir, "config", "a.toml")) != "NEW" || readText(t, filepath.Join(dir, "config", "a (2).toml")) != "A" {
		t.Fatalf("原位置有同名的应当加编号放回：%v", tree(t, filepath.Join(dir, "config")))
	}
	if readText(t, filepath.Join(dir, "plugins", "P", "sub", "y.yml")) != "Y" {
		t.Fatal("文件夹应当整个放回")
	}
	if exists(batchFolder(dir, b.ID)) || len(s.TrashList()) != 0 {
		t.Fatal("恢复完这一批应当清掉")
	}

	// 选中的里面一项在另一项里面：只挪外面那一项，算一项
	b2, err := s.Delete([]string{"plugins/P/sub/y.yml", "plugins/P"})
	if err != nil || b2.Count != 1 {
		t.Fatalf("文件夹和它里面的文件一起选，只算外面那一项：%+v %v", b2, err)
	}
}

// 恢复时原来的上一层已经没了：照原路径建出来再放回去。
func TestFileMgrRestoreRecreatesParent(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{"a/b/c.txt": "C"})
	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"a/b/c.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if _, err := openSpace(t, dir, false, false).Restore(b.ID); err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(dir, "a", "b", "c.txt")) != "C" {
		t.Fatal("应当放回原路径")
	}
}

// 彻底删除一批：这一批的文件夹整个没了，别的批不动；编号不对、不存在的回 400、404。
func TestFileMgrPurge(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	s := openSpace(t, dir, false, false)
	b1, err := s.Delete([]string{"a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := s.Delete([]string{"b.txt"})
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Purge(b1.ID)
	if err != nil || n != 1 {
		t.Fatalf("彻底删除应当回 1 项：%d %v", n, err)
	}
	if exists(batchFolder(dir, b1.ID)) || !exists(batchFolder(dir, b2.ID)) {
		t.Fatal("只删这一批")
	}
	_, err = s.Purge(b1.ID)
	wantErr(t, "再删一次", err, 404, "")
	for _, bad := range []string{"../../x", "20261216-090000.000-1/../..", "x", ""} {
		_, err = s.Purge(bad)
		wantErr(t, "编号 "+bad, err, 400, "编号不对")
	}
}

// 只留最近 10 批：第 11、12 批进来时最早的两批整批清掉（方案第八节第 5 条）。
func TestFileMgrTrashKeepsLatestTen(t *testing.T) {
	steadyClock(t)
	files := map[string]string{}
	for k := 0; k < 12; k++ {
		files["f"+string(rune('a'+k))+".txt"] = "x"
	}
	dir := newServerDir(t, files)
	var ids []string
	for k := 0; k < 12; k++ {
		b, err := openSpace(t, dir, false, false).Delete([]string{"f" + string(rune('a'+k)) + ".txt"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
	}
	list := openSpace(t, dir, false, false).TrashList()
	if len(list) != TrashKeep {
		t.Fatalf("应当只留 %d 批：%d", TrashKeep, len(list))
	}
	if list[0].ID != ids[11] || list[len(list)-1].ID != ids[2] {
		t.Fatalf("新的在前，最早的两批清掉：头 %s 尾 %s，应当是 %s、%s", list[0].ID, list[len(list)-1].ID, ids[11], ids[2])
	}
	for _, old := range ids[:2] {
		if exists(batchFolder(dir, old)) {
			t.Errorf("最早的批 %s 应当整批清掉", old)
		}
	}
}

// 同一毫秒里连删几次（或者系统时间往回调过）：批次编号是「时间-序号」，序号不补零，按编号字符串排时「-9」排在「-10」前面，
// 「新的在前」和「只留最近 10 批」都会认错哪一批最早。
//
// 实际：batches() 按 ID 字符串倒序（trash.go:216），批次 -9 比后来的 -10…-19 排得更靠前，清理时留下了最早的 -9、清掉了 -10。
// 平常用很难碰上（两次删除落在同一毫秒），按低优先级报。
func TestFileMgrTrashOrderWithinSameMillisecond(t *testing.T) {
	knownBug(t, "（低）同一毫秒内的批次按编号字符串排序，序号位数不同时新旧颠倒，只留 10 批时清错（trash.go batches 的排序）")
	old := trashNow
	fixed := trashNow()
	trashNow = func() time.Time { return fixed }
	t.Cleanup(func() { trashNow = old })
	oldSeq := batchSeq.Load()
	batchSeq.Store(7) // 接下来的批次序号是 8、9、10……，跨过一位数到两位数
	t.Cleanup(func() { batchSeq.Store(max(oldSeq, batchSeq.Load())) })

	files := map[string]string{}
	for k := 0; k < 11; k++ {
		files["g"+string(rune('a'+k))+".txt"] = "x"
	}
	dir := newServerDir(t, files)
	var ids []string
	for k := 0; k < 11; k++ {
		b, err := openSpace(t, dir, false, false).Delete([]string{"g" + string(rune('a'+k)) + ".txt"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
	}
	list := openSpace(t, dir, false, false).TrashList()
	if len(list) != TrashKeep || list[0].ID != ids[10] {
		t.Errorf("新的在前：头一批应当是最后删的 %s，实际 %s", ids[10], list[0].ID)
	}
	if exists(batchFolder(dir, ids[0])) || !exists(batchFolder(dir, ids[1])) {
		t.Errorf("应当清掉最早的 %s、留下 %s", ids[0], ids[1])
	}
}
