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

// 上一次做到一半程序没了留下的「编号.part」：一小时以后照常列出来，能恢复。
func TestFileMgrStalePartBatchListed(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "a"})
	s := openSpace(t, dir, false, false)
	b, err := s.newBatch("")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.add(resolve(t, s, "a.txt")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * stalePart)
	if err := os.Chtimes(b.dir, old, old); err != nil {
		t.Fatal(err)
	}
	l := s.TrashList()
	if len(l) != 1 || !strings.HasSuffix(l[0].ID, partSuffix) {
		t.Fatalf("留下的半批应当列出来：%+v", l)
	}
	if _, err := openSpace(t, dir, false, false).Restore(l[0].ID); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "a.txt")) {
		t.Error("应当恢复了 a.txt")
	}
}

// 做得久的一批：每挪进一项都碰一下文件夹的修改时间，不会做到一半就被当成上次留下的半批列出来。
func TestFileMgrLongBatchStaysHidden(t *testing.T) {
	dir := newServerDir(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	s := openSpace(t, dir, false, false)
	b, err := s.newBatch("")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.add(resolve(t, s, "a.txt")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * stalePart)
	if err := os.Chtimes(b.dir, old, old); err != nil {
		t.Fatal(err)
	}
	if err := b.add(resolve(t, s, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if n := len(s.TrashList()); n != 0 {
		t.Fatalf("还在做的一批不该列出来：%d", n)
	}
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
