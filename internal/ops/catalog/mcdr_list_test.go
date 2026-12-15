package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func TestInstanceListMCDR(t *testing.T) {
	reg, props := newCatalog(t)
	d := reg.Op("instance.list").Desc
	if !strings.Contains(d, "MCDReforged") || !strings.Contains(d, "不会启动 MCDR") || !strings.Contains(d, "只看 permission.yml 的默认权限档") {
		t.Fatalf("列表说明应准确告诉 AI MCDR 识别范围：%s", d)
	}
	if strings.Contains(d, "也不会读改 permission.yml") || strings.Contains(d, "不读取") {
		t.Fatalf("列表说明不应再说不读取 permission.yml：%s", d)
	}

	var before []struct {
		Name string
		MCDR *struct {
			Where string `json:"where"`
		} `json:"mcdr"`
		MCDRNoticeDismissed bool `json:"mcdrNoticeDismissed"`
	}
	if err := do(t, reg, human, "instance.list", `{}`, &before); err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 || before[0].MCDR != nil || before[0].MCDRNoticeDismissed {
		t.Fatalf("没有 MCDR 配置时不该带 mcdr 或 mcdrNoticeDismissed：%+v", before)
	}

	dir := filepath.Dir(props)
	root := filepath.Dir(dir)
	cfg := "working_directory: " + filepath.Base(dir) + "\nstart_command: |-\n  java -Xmx2G -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\nrcon:\n  password: super-secret-rcon\n"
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
	for _, leak := range []string{"super-secret-rcon", "SecretOwner", "paper.jar"} {
		if strings.Contains(text, leak) {
			t.Fatalf("列表不该带上 %s：%s", leak, text)
		}
	}

	// 插件目录变化时缓存应自动失效并更新计数。
	if err := os.WriteFile(filepath.Join(root, "plugins", "b.py"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bump := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filepath.Join(root, "plugins"), bump, bump)
	res2, err := reg.Do(t.Context(), human, "instance.list", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := json.Marshal(res2)
	if !strings.Contains(string(raw2), `"plugins":2`) {
		t.Fatalf("新增插件后缓存应失效并更新为 plugins:2：%s", raw2)
	}

	// 关闭页头 MCDR 提示：复用 instance.settings.set，持久化在 instance.json，不新建文件、不写 run.bat。
	runBatPath := filepath.Join(dir, "run.bat")
	if _, err := os.Stat(runBatPath); !os.IsNotExist(err) {
		t.Fatalf("前置条件应不存在 run.bat: %v", err)
	}
	// AI 调用 instance.settings.set 时 mcdrNoticeDismissed 会被 HumanParams 剥离，不能替用户关闭提示。
	aiCaller := ops.Caller{Source: ops.SrcAssistant, Actor: "AI"}
	aiRes, err := reg.Do(t.Context(), aiCaller, "instance.settings.set", ops.ArgsOf(map[string]any{
		"inst":                "生存服",
		"mcdrNoticeDismissed": true,
	}))
	if err != nil {
		t.Fatalf("AI 发起写操作应生成提案而不是报错：%v", err)
	}
	// 写操作由 AI 发起时只生成提案，不直接执行；提案里要执行的参数也不能带上只能由人决定的这一项。
	if prop, ok := aiRes.(*ops.Proposal); !ok {
		t.Fatalf("AI 发起写操作应只生成提案：%T", aiRes)
	} else if strings.Contains(string(prop.Args), "mcdrNoticeDismissed") {
		t.Fatalf("提案参数不应带 mcdrNoticeDismissed：%s", prop.Args)
	}
	if op := reg.Op("instance.settings.set"); op == nil {
		t.Fatal("缺少 instance.settings.set")
	} else if strings.Contains(string(op.AISchema()), "mcdrNoticeDismissed") {
		t.Fatalf("mcdrNoticeDismissed 应列在 HumanParams 中，不暴露给 AI：%s", op.AISchema())
	}

	entriesBefore, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(t.Context(), human, "instance.settings.set", ops.ArgsOf(map[string]any{
		"inst":                "生存服",
		"mcdrNoticeDismissed": true,
	})); err != nil {
		t.Fatalf("关闭 MCDR 提示应成功：%v", err)
	}
	if _, err := os.Stat(runBatPath); !os.IsNotExist(err) {
		t.Fatal("仅关闭 MCDR 提示时不该生成或改写 run.bat")
	}
	entriesAfter, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesAfter) != len(entriesBefore) {
		t.Fatalf("关闭 MCDR 提示不应往服务器目录新增文件：before=%d after=%d", len(entriesBefore), len(entriesAfter))
	}

	var after []struct {
		Name                string `json:"name"`
		MCDR                any    `json:"mcdr"`
		MCDRNoticeDismissed bool   `json:"mcdrNoticeDismissed"`
	}
	if err := do(t, reg, human, "instance.list", `{}`, &after); err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].MCDR == nil || !after[0].MCDRNoticeDismissed {
		t.Fatalf("关闭后列表应保留 mcdr 并带上 mcdrNoticeDismissed=true：%+v", after)
	}

	// 保存其它设置（如内存）不得冲掉 mcdrNoticeDismissed。
	if _, err := reg.Do(t.Context(), human, "instance.settings.set", ops.ArgsOf(map[string]any{
		"inst":  "生存服",
		"xmxMb": 3072,
	})); err != nil {
		t.Fatalf("随后修改内存应成功：%v", err)
	}
	// 模拟重启 MineDeck（重新加载 instance.json），关闭状态必须仍在。
	reloaded, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	instObj, err := reloaded.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	if !instObj.SettingsSnapshot().MCDRNoticeDismissed {
		t.Fatal("重开 MineDeck 后 mcdrNoticeDismissed 应从 instance.json 恢复为 true")
	}
}
