package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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
}

// TestMCDRNoticeDismiss 关掉详情页头的 MCDR 提示是单独一步操作 instance.mcdrnotice.dismiss（作者 12-16 定）：
// 只给界面用、进操作记录、标题看得懂；世界被占着时照样能关；只改 instance.json 里这一项，不重写 run.bat。
func TestMCDRNoticeDismiss(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := t.Context()
	const name = "生存服"
	const opName = "instance.mcdrnotice.dismiss"
	i, err := mgr.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	dir := i.Dir
	root := filepath.Dir(dir)
	cfg := "working_directory: " + filepath.Base(dir) + "\nstart_command: java -jar paper.jar nogui\nhandler: bukkit_handler\nplugin_directories:\n- plugins\n"
	if err := os.WriteFile(filepath.Join(root, "config.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	type row struct {
		Name                string          `json:"name"`
		MCDR                json.RawMessage `json:"mcdr"`
		MCDRNoticeDismissed bool            `json:"mcdrNoticeDismissed"`
	}
	list := func() row {
		t.Helper()
		var rows []row
		if err := do(t, reg, localUI, "instance.list", `{}`, &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Fatalf("列表：%+v", rows)
		}
		return rows[0]
	}
	if r := list(); len(r.MCDR) == 0 || r.MCDRNoticeDismissed {
		t.Fatalf("关之前应认出 MCDR、还没关：%+v", r)
	}

	// 先让 run.bat 存在（照常保存一次内存），再把它的修改时间拨回一小时前，好看出后面有没有被重写。
	if _, err := reg.Do(ctx, localUI, "instance.settings.set", ops.ArgsOf(map[string]any{"inst": name, "xmxMb": 3072})); err != nil {
		t.Fatal(err)
	}
	script := "run.bat"
	if runtime.GOOS == "linux" { // Linux 上生成的启动脚本是 run.sh（见 writeRunScript）
		script = "run.sh"
	}
	runBat := filepath.Join(dir, script)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(runBat, past, past); err != nil {
		t.Fatal(err)
	}
	batBefore, err := os.ReadFile(runBat)
	if err != nil {
		t.Fatal(err)
	}

	// AI（应用内助手、MCP）调不了，工具清单里也没有
	for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP} {
		ai := ops.Caller{Source: src, Actor: "AI"}
		if _, err := reg.Do(ctx, ai, opName, ops.ArgsOf(map[string]any{"inst": name})); ops.CodeOf(err) != 403 {
			t.Fatalf("%s 调 %s 应 403：%v", src, opName, err)
		}
		for _, op := range reg.Available(ai) {
			if op.Name == opName {
				t.Fatalf("%s 的工具清单里不该有 %s", src, opName)
			}
		}
	}
	if r := list(); r.MCDRNoticeDismissed {
		t.Fatalf("AI 调用被拒以后不该关掉：%+v", r)
	}

	// 设置接口不再管这一项：传了也不会关掉
	if strings.Contains(string(reg.Op("instance.settings.set").AISchema()), "mcdrNoticeDismissed") {
		t.Fatal("instance.settings.set 不该再有 mcdrNoticeDismissed 参数")
	}
	_, _ = reg.Do(ctx, localUI, "instance.settings.set", ops.ArgsOf(map[string]any{"inst": name, "mcdrNoticeDismissed": true}))
	if r := list(); r.MCDRNoticeDismissed {
		t.Fatalf("instance.settings.set 不该还能关掉 MCDR 提示：%+v", r)
	}
	if err := os.Chtimes(runBat, past, past); err != nil { // 上面那次设置保存会照常重写 run.bat，拨回去再比
		t.Fatal(err)
	}
	batBefore, _ = os.ReadFile(runBat)
	settingsRecs, _ := reg.Log.Query(ops.Query{Op: "instance.settings.set"})

	// 世界被占着（换地图这类任务）时照样能关
	release, err := mgr.BeginWorldChange(name, "换地图")
	if err != nil {
		t.Fatal(err)
	}
	_, err = reg.Do(ctx, localUI, opName, ops.ArgsOf(map[string]any{"inst": name}))
	release()
	if err != nil {
		t.Fatalf("世界被占着时也应能关掉 MCDR 提示：%v", err)
	}
	if r := list(); len(r.MCDR) == 0 || !r.MCDRNoticeDismissed {
		t.Fatalf("关掉以后列表应保留 mcdr、mcdrNoticeDismissed 为 true：%+v", r)
	}

	// 操作记录：一条「关掉 MCDR 提示」，不再借「修改启动与内存」
	recs, _ := reg.Log.Query(ops.Query{Op: opName})
	if len(recs) != 1 || !recs[0].OK || recs[0].Inst != name || recs[0].Src != ops.SrcUI {
		t.Fatalf("操作记录应有一条成功的 %s：%+v", opName, recs)
	}
	if title := reg.Op(recs[0].Op).Title; title != "关掉 MCDR 提示" {
		t.Fatalf("操作记录的标题：%q", title)
	}
	if after, _ := reg.Log.Query(ops.Query{Op: "instance.settings.set"}); len(after) != len(settingsRecs) {
		t.Fatalf("关提示不该再记成 instance.settings.set：前 %d 条，后 %d 条", len(settingsRecs), len(after))
	}

	// run.bat 没被重写：内容和修改时间都不变
	st, err := os.Stat(runBat)
	if err != nil {
		t.Fatal(err)
	}
	batAfter, _ := os.ReadFile(runBat)
	if !st.ModTime().Equal(past) || string(batAfter) != string(batBefore) {
		t.Fatalf("关提示不该重写 run.bat：修改时间 %v（原来 %v），内容变了 %v", st.ModTime(), past, string(batAfter) != string(batBefore))
	}

	// 已经关了再点一次照常成功；服务器不存在照常报错
	if _, err := reg.Do(ctx, localUI, opName, ops.ArgsOf(map[string]any{"inst": name})); err != nil {
		t.Fatalf("再关一次应照常成功：%v", err)
	}
	if _, err := reg.Do(ctx, localUI, opName, ops.ArgsOf(map[string]any{"inst": "不存在的服"})); err == nil {
		t.Fatal("服务器不存在时应报错")
	}

	// 重开 MineDeck（重新读 instance.json）以后还是关着的；之后保存别的设置也不会冲掉
	if _, err := reg.Do(ctx, localUI, "instance.settings.set", ops.ArgsOf(map[string]any{"inst": name, "xmxMb": 2048})); err != nil {
		t.Fatal(err)
	}
	reloaded, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	ri, err := reloaded.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	if !ri.SettingsSnapshot().MCDRNoticeDismissed {
		t.Fatal("重开以后 mcdrNoticeDismissed 应从 instance.json 读回 true")
	}
}
