package inst

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
)

// aliceOnline 假的 Mojang 给 Alice 回的正版 UUID（和离线算出来的不一样）。
const aliceOnline = "01234567-89ab-cdef-0123-456789abcdef"

// stubMojang 把查正版 UUID 的地址换成本机的假服务：names 里的玩家回 UUID（32 位、不带横线），别的回 404。返回被问了几次。
func stubMojang(t *testing.T, names map[string]string) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		name := path.Base(r.URL.Path)
		id, ok := names[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"id":%q,"name":%q}`, strings.ReplaceAll(id, "-", ""), name)
	}))
	t.Cleanup(srv.Close)
	old := mojangProfileBase
	t.Cleanup(func() { mojangProfileBase = old })
	mojangProfileBase = srv.URL + "/"
	return &hits
}

// publishServerPack 走登记前的最后一段（同 importServerPackAsync 交给 runCreateWith 的）：解压服务端包，再按导入页写白名单开关、图标和初始白名单玩家。
// createdOnline 是新建那几步按导入页写进 server.properties 的正版验证设置（installedForge 写的是离线）。
func publishServerPack(t *testing.T, m *Manager, name string, createdOnline bool, files map[string]string, req CreateReq) (*tasks.Task, string) {
	t.Helper()
	pack, err := modpack.Parse(zipOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	i, dir := installedForge(t, name, "25590")
	props := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(props, []byte(fmt.Sprintf("server-port=25590\nonline-mode=%t\nmotd=MineDeck 服务器\n", createdOnline)), 0o644); err != nil {
		t.Fatal(err)
	}
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	req.Name, req.XmxMB, req.Port, req.EULA = name, 6144, 25590, true
	publish := withCreateWhitelistCtx(context.Background(), tk, req, func(i *Instance) error {
		return applyServerPack(context.Background(), tk, len(createSteps), pack, req, i)
	})
	if err := publish(i); err != nil {
		t.Fatalf("登记前那一段失败：%v\n日志：%v", err, tk.Snapshot().Log)
	}
	return tk, dir
}

// whitelistOf 读 whitelist.json：名字（小写）→ UUID；同一个名字出现两次算错。
func whitelistOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, e := range readPlayerFile(filepath.Join(dir, "whitelist.json")) {
		k := strings.ToLower(e.Name)
		if _, dup := out[k]; dup {
			t.Errorf("whitelist.json 里 %s 出现了两次", e.Name)
		}
		out[k] = e.UUID
	}
	return out
}

// 服务端包的 server.properties 和导入页上的正版验证不一样：初始白名单玩家的 UUID 按包里那份算（服务端开起来认的是它），
// 不按新建那几步照导入页写的。两个方向都试：包里离线、导入页正版；包里正版、导入页离线。
func TestServerPackWhitelistFollowsPackOnlineMode(t *testing.T) {
	m, _ := importEnv(t)
	hits := stubMojang(t, map[string]string{"Alice": aliceOnline})

	_, dir := publishServerPack(t, m, "wloff", true, map[string]string{
		"variables.txt":     spcVariables,
		"mods/a.jar":        "mod",
		"server.properties": "online-mode=false\n",
	}, CreateReq{OnlineMode: true, Whitelist: true, WhitelistPlayers: []string{"Alice"}})
	if got := whitelistOf(t, dir)["alice"]; got != offlineUUID("Alice") {
		t.Errorf("包里是离线服，Alice 应是离线 UUID %s，实际 %q", offlineUUID("Alice"), got)
	}
	if hits.Load() != 0 {
		t.Errorf("离线服不该去查正版 UUID（查了 %d 次）", hits.Load())
	}

	_, dir = publishServerPack(t, m, "wlon", false, map[string]string{
		"variables.txt":     spcVariables,
		"mods/a.jar":        "mod",
		"server.properties": "online-mode=true\n",
	}, CreateReq{OnlineMode: false, Whitelist: true, WhitelistPlayers: []string{"Alice"}})
	if got := whitelistOf(t, dir)["alice"]; got != aliceOnline {
		t.Errorf("包里是正版服，Alice 应是正版 UUID %s，实际 %q", aliceOnline, got)
	}
}

// 包里带着 server-icon.png 和 whitelist.json，导入页上也给了图标和初始白名单玩家：两边都不报成「和核心重名」；
// 图标用导入页上的；包里名单里的玩家留着，导入页上的玩家合进去，同名的按这台服务器算出来的 UUID 盖掉、不重复。
func TestServerPackKeepsPackListsAndUserExtras(t *testing.T) {
	m, _ := importEnv(t)
	stubMojang(t, nil)
	icon := makeTestPNG(t, 64, 64)
	tk, dir := publishServerPack(t, m, "wlmerge", true, map[string]string{
		"variables.txt":     spcVariables,
		"mods/a.jar":        "mod",
		"server.properties": "online-mode=false\n",
		"server-icon.png":   "包里的图标",
		"whitelist.json": `[{"uuid":"00000000-0000-0000-0000-00000000b0b0","name":"Bob"},` +
			`{"uuid":"` + aliceOnline + `","name":"alice"},{"uuid":"ffffffff-0000-0000-0000-000000000000","name":"ALICE"}]`,
	}, CreateReq{OnlineMode: true, Whitelist: true, WhitelistPlayers: []string{"Alice"}, Icon: base64.StdEncoding.EncodeToString(icon)})
	if w := warningOf(tk, "import-skipped"); w != nil {
		t.Errorf("包里的图标、名单不该报成没装进来：%+v", w)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "server-icon.png")); err != nil || !bytes.Equal(got, icon) {
		t.Errorf("图标应是导入页上给的那个：%v", err)
	}
	wl := whitelistOf(t, dir)
	if len(wl) != 2 || wl["bob"] != "00000000-0000-0000-0000-00000000b0b0" || wl["alice"] != offlineUUID("Alice") {
		t.Errorf("名单应是包里的 Bob 加上按离线算的 Alice（同名的盖掉、只留一条）：%v", wl)
	}
}

// 写初始白名单的几种边角：server.properties 在、没写 online-mode 的按服务端默认的正版算；
// 正版没查到时，名单里原来就有的留着原来那条、不给警告，原来没有的先写离线 UUID 并给 whitelist-uuid 警告。
func TestWriteInitialWhitelist(t *testing.T) {
	m, _ := importEnv(t)
	stubMojang(t, map[string]string{"Alice": aliceOnline})
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"server.properties": "motd=没写正版验证\n",
		"whitelist.json":    `[{"uuid":"11111111-2222-3333-4444-555555555555","name":"Carol"}]`,
	})
	tk, _ := m.Tasks.New("测试", []string{"写入配置"})
	if err := writeInitialWhitelist(context.Background(), tk, dir, []string{"Alice", "Carol", "Dave"}, false); err != nil {
		t.Fatal(err)
	}
	wl := whitelistOf(t, dir)
	if wl["alice"] != aliceOnline {
		t.Errorf("没写 online-mode 时服务端按正版开，Alice 应是正版 UUID：%v", wl)
	}
	if wl["carol"] != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("没查到正版 UUID 的 Carol 应留着名单里原来那条：%v", wl)
	}
	if wl["dave"] != offlineUUID("Dave") {
		t.Errorf("没查到正版 UUID、名单里也没有的 Dave 应先写离线 UUID：%v", wl)
	}
	w := warningOf(tk, "whitelist-uuid")
	if w == nil || !strings.Contains(w.Note, "Dave") || strings.Contains(w.Note, "Carol") {
		t.Errorf("只有先写了离线 UUID 的 Dave 该进警告：%+v", w)
	}
	// 任务日志按实际写的分开说：查到正版 UUID 的、留着原来那条的、先写离线 UUID 的（2026-12-05 复审：以前一句「3 位玩家，按正版模式算的」
	// 后面紧跟着「没查到 Carol」，前后矛盾）
	log := strings.Join(tk.Snapshot().Log, "\n")
	for _, want := range []string{
		"已写入初始白名单（1 位玩家，按正版模式查到的 UUID）",
		"没查到 Carol 的正版 UUID，白名单里原来就有，留着原来那一条",
		"没查到 Dave 的正版 UUID，先写入了离线 UUID",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("任务日志里应有「%s」：\n%s", want, log)
		}
	}
	if strings.Contains(log, "3 位玩家") {
		t.Errorf("不该说三位都是按正版算的：\n%s", log)
	}

	// 离线的照旧一句：都按离线算
	off := t.TempDir()
	writeTree(t, off, map[string]string{"server.properties": "online-mode=false\n"})
	tk2, _ := m.Tasks.New("测试", []string{"写入配置"})
	if err := writeInitialWhitelist(context.Background(), tk2, off, []string{"Alice", "Bob"}, true); err != nil {
		t.Fatal(err)
	}
	if log := strings.Join(tk2.Snapshot().Log, "\n"); !strings.Contains(log, "已写入初始白名单（2 位玩家，按离线模式算的 UUID）") {
		t.Errorf("离线服应说两位都按离线算：\n%s", log)
	}
}

// 查正版 UUID 的时候任务被取消了（或者导入的总时限到了）：不当成连不上 Mojang、接着给后面的玩家写离线 UUID 挂警告，
// 直接按取消返回。以前这条警告留在按「已取消」结束的任务上，首页把它归进「已完成，含提示」（2026-12-05 复审）。
func TestWriteInitialWhitelistStopsWhenCancelled(t *testing.T) {
	m, _ := importEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		cancel() // 查第一位玩家的时候用户点了取消
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	old := mojangProfileBase
	t.Cleanup(func() { mojangProfileBase = old })
	mojangProfileBase = srv.URL + "/"

	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"server.properties": "online-mode=true\n"})
	tk, _ := m.Tasks.New("测试", []string{"写入配置"})
	err := writeInitialWhitelist(ctx, tk, dir, []string{"Alice", "Bob", "Carol"}, true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消以后应按取消返回：%v", err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("取消以后不该再查后面的玩家（查了 %d 次）", n)
	}
	if wl := whitelistOf(t, dir); len(wl) != 0 {
		t.Errorf("取消以后不该给谁写离线 UUID：%v", wl)
	}
	if w := warningOf(tk, "whitelist-uuid"); w != nil {
		t.Errorf("取消不是没查到，不该挂 whitelist-uuid 警告：%+v", w)
	}
	if log := strings.Join(tk.Snapshot().Log, "\n"); strings.Contains(log, "白名单") {
		t.Errorf("取消以后不该说写了白名单：\n%s", log)
	}
}

// 建服、导入失败或者取消了就没有这台服务器：whitelist-uuid 警告（开服后去白名单里改）指着的服务器不存在，收尾时不留。
// 新建、导入整合包、导入现成服务端、导入服务端包四个入口都经 failCreate 收尾。
func TestFailCreateDropsWhitelistWarning(t *testing.T) {
	mg := tasks.NewManager()
	whitelistWarn := tasks.Warning{Kind: "whitelist-uuid", Title: "1 位白名单玩家未查到正版 UUID"}
	other := tasks.Warning{Kind: "java-req", Title: "别的提示"}

	cancelled, ctx := mg.New("创建服务器 取消", []string{"写入配置"})
	cancelled.EnableCancel()
	cancelled.AddWarning(whitelistWarn)
	cancelled.AddWarning(other)
	mg.Cancel(cancelled.ID())
	failCreate(cancelled, ctx.Err(), nil)

	failed, _ := mg.New("创建服务器 失败", []string{"写入配置"})
	failed.AddWarning(whitelistWarn)
	failCreate(failed, errors.New("写 instance.json 失败"), nil)

	leftover, _ := mg.New("创建服务器 没清干净", []string{"写入配置"})
	leftover.AddWarning(whitelistWarn)
	failCreate(leftover, errors.New("写 instance.json 失败"), errors.New("文件被占用"))

	for _, tk := range []*tasks.Task{cancelled, failed, leftover} {
		if w := warningOf(tk, "whitelist-uuid"); w != nil {
			t.Errorf("%s：收尾时应去掉 whitelist-uuid 警告：%+v", tk.Snapshot().Title, w)
		}
	}
	if sn := cancelled.Snapshot(); !sn.Cancelled {
		t.Errorf("取消的照旧按「已取消」结束：%+v", sn)
	}
	if warningOf(cancelled, "java-req") == nil {
		t.Error("别的告警不归这里管，不该一起去掉")
	}
}
