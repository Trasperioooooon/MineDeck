package instfiles

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 2026-12-17 Codex 复审提的几条，改完补的用例。

// 恢复「最近删除」里的转发密钥：原位置已有新的一份时不加编号放回去（加了编号的副本按文件身份认不出来，局域网就读得到旧密钥），
// 这一批原样留着。
func TestFileMgrRestoreProxyMainNoNumberedCopy(t *testing.T) {
	dir := newServerDir(t, map[string]string{"forwarding.secret": "old-secret", "velocity.toml": "bind = 1\n"})
	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"forwarding.secret"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, map[string]string{"forwarding.secret": "new-secret"})
	_, err = openSpace(t, dir, false, false).Restore(b.ID)
	wantErr(t, "原位置已有 forwarding.secret 时恢复", err, 409, "原位置已有")
	if readText(t, filepath.Join(dir, "forwarding.secret")) != "new-secret" {
		t.Error("现在的这一份不该被动")
	}
	for _, p := range tree(t, dir) {
		if strings.HasPrefix(p, "forwarding (") {
			t.Errorf("不该放出加了编号的副本：%s", p)
		}
	}
	if len(openSpace(t, dir, false, false).TrashList()) != 1 {
		t.Error("这一批应当原样留在最近删除里")
	}
}

// 恢复时还有放不回去的（这里是这一批里多出来、记录里没有的一项）：这一批留着，不连没恢复的一起删掉。
func TestFileMgrRestoreKeepsBatchWithLeftovers(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	s := openSpace(t, dir, false, false)
	b, err := s.Delete([]string{"a.txt", "b.txt"})
	if err != nil {
		t.Fatal(err)
	}
	// 记录里只剩 a.txt：b.txt 还在这一批的 files 里，恢复不会动它
	meta := filepath.Join(dir, ".minedeck", "已删除", "文件", b.ID, batchMeta)
	if err := os.WriteFile(meta, []byte(`{"id":"`+b.ID+`","items":["a.txt"],"count":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = openSpace(t, dir, false, false).Restore(b.ID)
	wantErr(t, "还剩一项没能恢复", err, 409, "还有 1 项没能恢复")
	if !exists(filepath.Join(dir, "a.txt")) {
		t.Error("a.txt 应当恢复了")
	}
	if !exists(filepath.Join(dir, ".minedeck", "已删除", "文件", b.ID, batchFiles, "b.txt")) {
		t.Error("没恢复的 b.txt 应当还在最近删除里，不能被连这一批一起删掉")
	}
	// 清单按实际还剩的重写：不再列已经放回去的 a.txt，记录里漏掉的 b.txt 列出来，再恢复一次就都放回去了
	l := openSpace(t, dir, false, false).TrashList()
	if len(l) != 1 || len(l[0].Items) != 1 || l[0].Items[0] != "b.txt" || l[0].Count != 1 {
		t.Fatalf("清单应当只剩 b.txt：%+v", l)
	}
	if _, err := openSpace(t, dir, false, false).Restore(b.ID); err != nil {
		t.Fatalf("再恢复一次：%v", err)
	}
	if !exists(filepath.Join(dir, "b.txt")) || len(openSpace(t, dir, false, false).TrashList()) != 0 {
		t.Error("第二次恢复以后 b.txt 放回去了、这一批没了")
	}
}

// 做到一半的一批（还是「编号.part」）不出现在最近删除里，也不能按编号恢复、彻底删除；做完才出现。
func TestFileMgrBatchHiddenUntilClosed(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "a"})
	s := openSpace(t, dir, false, false)
	b, err := s.newBatch("覆盖")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.add(resolve(t, s, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if n := len(s.TrashList()); n != 0 {
		t.Fatalf("做到一半的一批不该列出来：%d", n)
	}
	part := b.meta.ID + partSuffix // 做的过程中文件夹叫这个名字
	_, err = s.Purge(part)
	wantErr(t, "做到一半的一批按编号彻底删除", err, 404, "还在删除中")
	_, err = s.Restore(part)
	wantErr(t, "做到一半的一批按编号恢复", err, 404, "还在删除中")
	if err := b.close(); err != nil {
		t.Fatal(err)
	}
	if l := s.TrashList(); len(l) != 1 || l[0].ID != b.meta.ID {
		t.Fatalf("做完以后应当列出来：%+v", l)
	}
}

// 上一次做到一半程序没了留下的「编号.part」（这个进程里没登记为在做）：照常列出来，能恢复；里面删掉的空文件夹也放回去。
func TestFileMgrLeftoverPartBatchListed(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "a", "empty/": "", "tree/sub/": "", "tree/x.txt": "x"})
	s := openSpace(t, dir, false, false)
	b, err := s.newBatch("")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a.txt", "empty", "tree"} {
		if err := b.add(resolve(t, s, rel)); err != nil {
			t.Fatal(err)
		}
	}
	activeBatches.Delete(batchKey(b.dir)) // 当成程序在写记录之前没了：没有 batch.json，也不再登记
	l := s.TrashList()
	if len(l) != 1 || !strings.HasSuffix(l[0].ID, partSuffix) {
		t.Fatalf("留下的半批应当列出来：%+v", l)
	}
	if _, err := openSpace(t, dir, false, false).Restore(l[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a.txt", "empty", "tree/sub", "tree/x.txt"} {
		if !exists(filepath.Join(dir, filepath.FromSlash(rel))) {
			t.Errorf("应当恢复了 %s", rel)
		}
	}
	if n := len(openSpace(t, dir, false, false).TrashList()); n != 0 {
		t.Errorf("都放回去了，这一批应当没了：%d", n)
	}
}

// 还在做的一批不管多久没动（上传一个大文件超过一小时、两次覆盖之间没碰文件夹）都不列、不能按编号动，也不会被清理带走。
func TestFileMgrLongBatchStaysHidden(t *testing.T) {
	old := TrashKeep
	TrashKeep = 1
	t.Cleanup(func() { TrashKeep = old })
	dir := newServerDir(t, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c"})
	s := openSpace(t, dir, false, false)
	b, err := s.newBatch("覆盖")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.add(resolve(t, s, "a.txt")); err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(b.dir, long, long); err != nil {
		t.Fatal(err)
	}
	if n := len(s.TrashList()); n != 0 {
		t.Fatalf("还在做的一批不该列出来：%d", n)
	}
	_, err = s.Purge(b.meta.ID + partSuffix)
	wantErr(t, "还在做的一批按编号彻底删除", err, 404, "还在删除中")
	for _, rel := range []string{"b.txt", "c.txt"} { // 别处又删了两批，超出保留数要清理旧批
		if _, err := openSpace(t, dir, false, false).Delete([]string{rel}); err != nil {
			t.Fatal(err)
		}
	}
	if !exists(b.dir) {
		t.Fatal("还在做的一批不该被清理旧批次带走")
	}
	if err := b.close(); err != nil {
		t.Fatal(err)
	}
}

// 两个窗口同时恢复两批 forwarding.secret：两次都过了计划，先放回去的那一批成功，后一批不加编号、回 409、原样留着。
func TestFileMgrRestoreProxyMainInterleaved(t *testing.T) {
	dir := newServerDir(t, map[string]string{"forwarding.secret": "first", "velocity.toml": "bind = 1\n"})
	b1, err := openSpace(t, dir, false, false).Delete([]string{"forwarding.secret"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, map[string]string{"forwarding.secret": "second"})
	b2, err := openSpace(t, dir, false, false).Delete([]string{"forwarding.secret"})
	if err != nil {
		t.Fatal(err)
	}
	s1, s2 := openSpace(t, dir, false, false), openSpace(t, dir, false, false)
	d1, m1, i1, _, err := s1.planRestore(b1.ID)
	if err != nil {
		t.Fatal(err)
	}
	d2, m2, i2, _, err := s2.planRestore(b2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.applyRestore(d1, m1, i1); err != nil {
		t.Fatal(err)
	}
	_, err = s2.applyRestore(d2, m2, i2)
	wantErr(t, "后一批放回去时原位置已经有了", err, 409, "原位置已有")
	if readText(t, filepath.Join(dir, "forwarding.secret")) != "first" {
		t.Error("先放回去的那一份不该被动")
	}
	for _, p := range tree(t, dir) {
		if strings.HasPrefix(p, "forwarding (") {
			t.Errorf("不该放出加编号的副本：%s", p)
		}
	}
	if !exists(filepath.Join(d2, batchFiles, "forwarding.secret")) {
		t.Error("后一批应当原样留在最近删除里")
	}
}

// 整个文件夹放回去时也按里面的东西落到哪里查：删的时候是普通文件夹，后来 level-name 指到了它里面。
func TestFileMgrRestoreFolderChecksTree(t *testing.T) {
	dir := newServerDir(t, map[string]string{"server.properties": "level-name=world\n", "worlds/main/level.dat": "lv"})
	b, err := openSpace(t, dir, false, false).Delete([]string{"worlds"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, map[string]string{"server.properties": "level-name=worlds/main\n"})
	if h, err := openSpace(t, dir, false, false).PlanRestore(b.ID); err != nil || h != "修改存档文件" {
		t.Errorf("停着时放回去要占存档的位：%q %v", h, err)
	}
	_, err = openSpace(t, dir, true, false).PlanRestore(b.ID)
	wantErr(t, "开着服放回里面有存档的文件夹", err, 400, whyWorldLive)
}

// 把一个里面有 minedeck 的文件夹改名成 config（根上还没有 config）：等于往 config/minedeck 里放东西，拒绝。
// level-name 是 worlds/main 时，开着服把里面有 main 的文件夹移成 worlds 也拒绝。
func TestFileMgrTreeLandsOnProtected(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"server.properties": "level-name=worlds/main\n",
		"x/minedeck/t.json": "{}",
		"y/main/level.dat":  "lv",
		"stuff/a.txt":       "a",
	})
	s := openSpace(t, dir, false, false)
	_, err := s.PlanRename("x", "config")
	wantErr(t, "改名成 config 会带进 config/minedeck", err, 400, "config/minedeck")
	run := openSpace(t, dir, true, false)
	_, err = run.PlanRename("y", "worlds")
	wantErr(t, "开着服把有 main 的文件夹改名成 worlds", err, 400, whyWorldLive)
	if h, err := s.PlanRename("y", "worlds"); err != nil || h != "修改存档文件" {
		t.Errorf("停着时要占存档的位：%q %v", h, err)
	}
	if _, err := s.PlanRename("stuff", "config"); err != nil {
		t.Errorf("里面没有 minedeck 的照常能改名成 config：%v", err)
	}
	// 移动、复制也一样按落点查
	put(t, dir, map[string]string{"m/config/minedeck/t.json": "{}", "n/worlds/main/level.dat": "lv"})
	s = openSpace(t, dir, false, false)
	_, err = s.PlanMove([]string{"m/config"}, "")
	wantErr(t, "把带 minedeck 的 config 移到根上", err, 400, "config/minedeck")
	_, err = s.PlanCopy([]string{"m/config"}, "")
	wantErr(t, "把带 minedeck 的 config 复制到根上", err, 400, "config/minedeck")
	run = openSpace(t, dir, true, false)
	_, err = run.PlanMove([]string{"n/worlds"}, "")
	wantErr(t, "开着服把有 main 的 worlds 移到根上", err, 400, whyWorldLive)
	_, err = run.PlanCopy([]string{"n/worlds"}, "")
	wantErr(t, "开着服把有 main 的 worlds 复制到根上", err, 400, whyWorldLive)
}

// 上传：放不进来的那一段也算进单次上限，超了回 413、不留半截。
func TestFileMgrUploadSkippedPartsCountTowardLimit(t *testing.T) {
	old := UploadLimit
	UploadLimit = 10
	t.Cleanup(func() { UploadLimit = old })
	dir := newServerDir(t, map[string]string{})
	s := openSpace(t, dir, false, false)
	parts := []*Part{{Name: "CON.txt", Body: strings.NewReader("0123456789abc")}, {Name: "ok.txt", Body: strings.NewReader("k")}}
	k := 0
	_, err := s.Upload(context.Background(), "", ModeRename, func() (*Part, error) {
		if k >= len(parts) {
			return nil, io.EOF
		}
		k++
		return parts[k-1], nil
	})
	wantErr(t, "跳过的那段超了上限", err, 413, "上限")
	if exists(filepath.Join(dir, "ok.txt")) {
		t.Error("超限以后后面的不该再保存")
	}
}

// 跳过、保留两份时，核对以后才冒出来的同名项（另一个窗口刚在同一个新文件夹里放了同名文件）不覆盖：报 409，原来那份不动。
func TestFileMgrUploadNestedConflictAppearsLater(t *testing.T) {
	for _, mode := range []string{ModeSkip, ModeRename} {
		dir := newServerDir(t, map[string]string{})
		s := openSpace(t, dir, false, false)
		parts := []*Part{{Name: "cfg/a.txt", Body: strings.NewReader("a")}, {Name: "cfg/b.txt", Body: strings.NewReader("new")}}
		k := 0
		_, err := s.Upload(context.Background(), "", mode, func() (*Part, error) {
			if k == 1 { // 第一份放好以后，别处在同一个新文件夹里放了 b.txt
				put(t, dir, map[string]string{"cfg/b.txt": "theirs"})
			}
			if k >= len(parts) {
				return nil, io.EOF
			}
			k++
			return parts[k-1], nil
		})
		wantErr(t, mode+"：后来冒出来的同名项", err, 409, "已存在同名项")
		if readText(t, filepath.Join(dir, "cfg", "b.txt")) != "theirs" {
			t.Errorf("%s：别处放进去的那份不该被覆盖", mode)
		}
		if n := len(openSpace(t, dir, false, false).TrashList()); n != 0 {
			t.Errorf("%s：不该有被覆盖进最近删除的：%d", mode, n)
		}
	}
}
