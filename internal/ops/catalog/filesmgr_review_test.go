package catalog

import (
	"strings"
	"testing"

	"minedeck/internal/instfiles"
	"minedeck/internal/ops"
)

// 2026-12-17 Codex 复审提的几条，改完补的用例（操作层）。

// 备份名：斜杠两边带下划线的两个路径不撞名；文件名以 .kept 结尾的不和别的文件的恢复前留存撞名；太长的截短，一段不超过 255 字节。
func TestFileMgrBackupKeyReviewCases(t *testing.T) {
	if backupKey("config/a_/b.yml") == backupKey("config/a/_b.yml") {
		t.Errorf("config/a_/b.yml 和 config/a/_b.yml 不该撞名：%q", backupKey("config/a_/b.yml"))
	}
	kept := backupKey("forwarding.secret") + ".kept~"
	if strings.HasPrefix(kept, backupKey("forwarding.secret.kept")+"~") {
		t.Errorf("「forwarding.secret.kept」的备份前缀不该认得出 forwarding.secret 的恢复前留存：%q", backupKey("forwarding.secret.kept"))
	}
	long := "config/" + strings.Repeat("a", 300) + ".toml"
	if k := backupKey(long); len(k)+len(".kept~20261217-000000.000") > 255 {
		t.Errorf("备份名太长：%d 字节", len(k))
	}
}

// 解压前核对的返回照 API.md：大小叫 size，放不进来的用 path。
func TestFileMgrUnzipCheckShape(t *testing.T) {
	reg, mgr, _ := newFilesCatalog(t)
	human := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	z, err := fmDo(t, reg, human, "instance.files.zip", map[string]any{"inst": "生存服", "paths": []string{"config"}})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitTask(t, mgr, z["taskId"].(string)); s.Err != "" {
		t.Fatal(s.Err)
	}
	res, err := fmDo(t, reg, human, "instance.files.unzip.check", map[string]any{"inst": "生存服", "path": "config.zip", "to": ""})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res["size"]; !ok || res["total"] != nil {
		t.Errorf("应当回 size，不回 total：%v", res)
	}
	refused, _ := res["refused"].([]any)
	if len(refused) == 0 {
		t.Fatalf("config/minedeck 那几个文件应当放不进来：%v", res)
	}
	if m, _ := refused[0].(map[string]any); m["path"] == nil || m["why"] == nil {
		t.Errorf("放不进来的那几条用 path、why：%v", refused[0])
	}
}

// 保存以后超过编辑区的上限：回 413，不写进去（存进去以后自己就打不开了）。
func TestFileMgrWriteOverEditMax(t *testing.T) {
	reg, _, _ := newFilesCatalog(t)
	human := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	old := instfiles.EditMax
	instfiles.EditMax = 64
	t.Cleanup(func() { instfiles.EditMax = old })
	d := fmRead(t, reg, human, "生存服", "config/a.toml")
	_, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/a.toml", "content": strings.Repeat("x", 200), "base": d["hash"]})
	fmWant(t, "保存以后超过上限", err, 413, "MB")
}

// 停着服时往根上传一个普通文件：开始时按目标往大里占了存档的位，可一个文件都没放进存档，「当前世界从哪份备份还原」不清掉。
func TestFileMgrRootUploadKeepsWorldFrom(t *testing.T) {
	reg, mgr, _ := newFilesCatalog(t)
	human := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if _, err := fmUpload(t, reg, human, "生存服", "", instfiles.ModeOverwrite, fmParts("README.txt", "hi")); err != nil {
		t.Fatal(err)
	}
	i, _ := mgr.Get("生存服")
	if i.WorldFromSnapshot() == nil {
		t.Error("只传了一个普通文件，不该清掉 WorldFrom")
	}
}
