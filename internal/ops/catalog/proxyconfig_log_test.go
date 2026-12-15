package catalog

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// logRecordsOf 取这个操作的全部操作记录，每条整条编码成 JSON（参数、报错、来源都在里面），方便整条搜正文。
func logRecordsOf(t *testing.T, reg *ops.Registry, op string) []string {
	t.Helper()
	recs, err := reg.Log.Query(ops.Query{Op: op})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if r.OK {
			t.Fatalf("这几次都该失败：%s", b)
		}
		out = append(out, string(b))
	}
	return out
}

// 往名字像整份密钥的路径写（哪一层的 forwarding.secret、forwarding-secret、forwarding_secret、*.secret），
// 就算被白名单拒了，调用方给的正文也不进操作记录：失败的调用照样记一条（exec 不分成败都记）。
// 普通配置写失败时正文照旧留着，方便排查。
func TestFailedWriteToSecretNamedPathKeepsNoContentInLog(t *testing.T) {
	reg, _ := newProxyCatalog(t)
	ctx := context.Background()
	secretPaths := []string{
		"plugins/Skins/forwarding.secret",
		"plugins/Skins/forwarding-secret",
		"plugins/Skins/FORWARDING_SECRET",
		"config/proxy.secret",
	}
	for _, path := range secretPaths {
		_, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": path, "mode": "replace", "content": "typed-secret-value",
		}))
		// 要确认是被扩展名白名单拒的，不是别的原因提前失败
		if err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "不是配置文件") {
			t.Fatalf("%s 应被扩展名白名单拒绝：%v", path, err)
		}
	}
	_, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "edit",
		"edits": []any{map[string]any{"find": "not-in-file", "replace": "ordinary-replacement"}},
	}))
	if err == nil || !strings.Contains(err.Error(), "找不到要替换的原文") {
		t.Fatalf("普通配置应因 find 对不上而失败：%v", err)
	}

	recs := logRecordsOf(t, reg, "instance.config.write")
	if len(recs) != len(secretPaths)+1 {
		t.Fatalf("应记 %d 条，记了 %d 条", len(secretPaths)+1, len(recs))
	}
	ordinaryKept := false
	for _, r := range recs {
		if strings.Contains(r, "typed-secret-value") {
			t.Fatalf("名字像密钥文件的路径写失败时，正文不该出现在操作记录的任何地方（参数、报错）：%s", r)
		}
		if strings.Contains(r, "ordinary-replacement") {
			ordinaryKept = true
		}
	}
	if !ordinaryKept {
		t.Fatal("普通配置写失败时，逐处替换的内容应照旧留在记录里")
	}
}

// 路径本身清不干净的写请求（跳出服务器文件夹、绝对路径、盘符）一定会被拒，这时调用方给的 content、edits
// 一律不进操作记录：这种路径认不出是哪份文件，没法判断是不是密钥，宁可都不留。
func TestFailedWriteWithUncleanPathKeepsNoContentInLog(t *testing.T) {
	reg, _ := newProxyCatalog(t)
	ctx := context.Background()
	paths := []string{
		"../forwarding.secret",
		`C:\servers\forwarding.secret`,
		"/plugins/Demo/forwarding-secret",
		`..\config\proxy.secret`,
	}
	for _, path := range paths {
		for _, a := range []map[string]any{
			{"inst": "大厅", "path": path, "mode": "replace", "content": "unclean-path-secret"},
			{"inst": "大厅", "path": path, "mode": "edit", "edits": []any{map[string]any{"find": "unclean-path-find", "replace": "unclean-path-replace"}}},
		} {
			_, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(a))
			if err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "路径不对") {
				t.Fatalf("%s 应因路径不对被拒：%v", path, err)
			}
		}
	}
	// 两道各自兜住：执行时的 PrepareLog 自己也要去掉正文（redactArgs 另有单元测试）
	op := reg.Op("instance.config.write")
	for _, path := range paths {
		got := op.PrepareLog(ops.ArgsOf(map[string]any{"inst": "大厅", "path": path, "mode": "replace", "content": "unclean-path-secret"}), nil, ops.Errorf(400, "路径不对"))
		if strings.Contains(string(got), "unclean-path-secret") {
			t.Fatalf("PrepareLog 对清不干净的路径应去掉正文：%s", got)
		}
	}
	recs := logRecordsOf(t, reg, "instance.config.write")
	if len(recs) != 2*len(paths) {
		t.Fatalf("应记 %d 条，记了 %d 条", 2*len(paths), len(recs))
	}
	for _, r := range recs {
		for _, s := range []string{"unclean-path-secret", "unclean-path-find", "unclean-path-replace"} {
			if strings.Contains(r, s) {
				t.Fatalf("路径清不干净的写请求，正文不该出现在操作记录里（%s）：%s", s, r)
			}
		}
		if !strings.Contains(r, `"mode"`) {
			t.Fatalf("去掉正文以后，路径和模式还应留着：%s", r)
		}
	}
}
