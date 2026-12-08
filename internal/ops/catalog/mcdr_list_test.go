package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstanceListMCDR(t *testing.T) {
	reg, props := newCatalog(t)
	if d := reg.Op("instance.list").Desc; !strings.Contains(d, "MCDReforged") || !strings.Contains(d, "不会启动 MCDR") {
		t.Fatalf("列表说明应告诉 AI 不要去操作 MCDR：%s", d)
	}
	var before []struct {
		Name string
		MCDR *struct {
			Where string `json:"where"`
		} `json:"mcdr"`
	}
	if err := do(t, reg, human, "instance.list", `{}`, &before); err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 || before[0].MCDR != nil {
		t.Fatalf("没有 MCDR 配置时不该带 mcdr：%+v", before)
	}

	dir := filepath.Dir(props)
	root := filepath.Dir(dir)
	cfg := "working_directory: " + filepath.Base(dir) + "\nstart_command: echo hi\nhandler: bukkit_handler\nplugin_directories:\n- plugins\nrcon:\n  password: super-secret-rcon\n"
	if err := os.WriteFile(filepath.Join(root, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plugins", "a.mcdr"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "permission.yml"), []byte("default_level: owner\nowner:\n- SecretOwner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := reg.Do(t.Context(), human, "instance.list", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"where":"parent"`, `"plugins":1`, `"hasPermission":true`} {
		if !strings.Contains(text, want) {
			t.Fatalf("列表应带 %s：%s", want, text)
		}
	}
	for _, leak := range []string{"super-secret-rcon", "SecretOwner"} {
		if strings.Contains(text, leak) {
			t.Fatalf("列表不该带上 %s：%s", leak, text)
		}
	}
}
