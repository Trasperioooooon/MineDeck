package catalog

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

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
		if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
			"inst": "大厅", "path": path, "mode": "replace", "content": "typed-secret-value",
		})); err == nil {
			t.Fatalf("%s 不在能写的范围里，应该被拒", path)
		}
	}
	if _, err := reg.Do(ctx, human, "instance.config.write", ops.ArgsOf(map[string]any{
		"inst": "大厅", "path": "plugins/Skins/config.yml", "mode": "edit",
		"edits": []any{map[string]any{"find": "not-in-file", "replace": "ordinary-replacement"}},
	})); err == nil {
		t.Fatal("find 对不上应该失败")
	}

	recs, err := reg.Log.Query(ops.Query{Op: "instance.config.write"})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != len(secretPaths)+1 {
		t.Fatalf("应记 %d 条，记了 %d 条", len(secretPaths)+1, len(recs))
	}
	ordinaryKept := false
	for _, r := range recs {
		args := string(r.Args)
		if r.OK {
			t.Fatalf("这几次都该失败：%s", args)
		}
		if strings.Contains(args, "typed-secret-value") {
			t.Fatalf("名字像密钥文件的路径写失败时，正文不该进操作记录：%s", args)
		}
		if strings.Contains(args, "ordinary-replacement") {
			ordinaryKept = true
		}
	}
	if !ordinaryKept {
		t.Fatal("普通配置写失败时，逐处替换的内容应照旧留在记录里")
	}
}
