package instfiles

import (
	"os"
	"path/filepath"
	"testing"
)

// 彻底删除、清理超出保留数的旧批次都不顺着目录联接往里删：删掉的文件夹里有一个指到服务器文件夹外面的联接，
// 清掉这一批以后外面的内容一个字节不少（removeTree 注释里说的核对就是这一条）。
func TestFileMgrPurgeDoesNotFollowJunction(t *testing.T) {
	steadyClock(t)
	dir := newServerDir(t, map[string]string{"data/own.txt": "own", "old/x.txt": "x"})
	outside := t.TempDir()
	put(t, outside, map[string]string{"keep.txt": "外面的文件", "deep/keep2.txt": "外面的第二个文件"})
	junction(t, filepath.Join(dir, "data", "out"), outside)
	junction(t, filepath.Join(dir, "old", "out"), outside)

	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"data"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Size != int64(len("own")) {
		t.Errorf("这一批的大小不该算上联接指着的外面的文件：%d", b.Size)
	}
	if n, err := s.Purge(b.ID); err != nil || n != 1 {
		t.Fatalf("彻底删除：%d %v", n, err)
	}
	checkOutside := func(when string) {
		t.Helper()
		if readText(t, filepath.Join(outside, "keep.txt")) != "外面的文件" || readText(t, filepath.Join(outside, "deep", "keep2.txt")) != "外面的第二个文件" {
			t.Fatalf("%s以后外面的文件被动了：%v", when, tree(t, outside))
		}
	}
	checkOutside("彻底删除")

	// 带联接的一批被挤出保留数时整批清掉，同样不顺着联接删
	first, err := openSpace(t, dir, false, false).Delete([]string{"old"})
	if err != nil {
		t.Fatal(err)
	}
	for k := 0; k < TrashKeep; k++ {
		name := "n" + string(rune('a'+k)) + ".txt"
		put(t, dir, map[string]string{name: "x"})
		if _, err := openSpace(t, dir, false, false).Delete([]string{name}); err != nil {
			t.Fatal(err)
		}
	}
	if exists(batchFolder(dir, first.ID)) {
		t.Fatal("带联接的那一批应当被挤掉")
	}
	checkOutside("清理旧批次")
}

// 恢复时来源要实际在这一批里面：这一批里的文件夹被换成了指到服务器文件夹外面的目录联接，恢复拒绝，外面的东西不被挪进来。
func TestFileMgrRestoreRefusesJunctionInBatch(t *testing.T) {
	dir := newServerDir(t, map[string]string{"d/x.txt": "x"})
	outside := t.TempDir()
	put(t, outside, map[string]string{"x.txt": "外面的文件"})
	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"d"})
	if err != nil {
		t.Fatal(err)
	}
	inBatch := filepath.Join(dir, ".minedeck", "已删除", "文件", b.ID, batchFiles, "d")
	if err := os.Rename(inBatch, inBatch+"-moved"); err != nil {
		t.Fatal(err)
	}
	junction(t, inBatch, outside)
	_, err = openSpace(t, dir, false, false).Restore(b.ID)
	wantErr(t, "这一批里的文件夹换成了指到外面的联接", err, 400, "指到了别处")
	if exists(filepath.Join(dir, "d")) {
		t.Error("不该放回任何东西")
	}
	if readText(t, filepath.Join(outside, "x.txt")) != "外面的文件" {
		t.Error("外面的文件不该被动")
	}
}
