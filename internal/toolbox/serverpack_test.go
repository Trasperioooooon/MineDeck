package toolbox

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/serverpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/sidecheck"
	"minedeck/internal/tasks"
)

func spZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, b := range files {
		w, _ := zw.Create(n)
		w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func spSHA(b []byte) string { s := sha1.Sum(b); return hex.EncodeToString(s[:]) }

// spEnv 一个工具箱服务：下载、装核心、起服全是假的；放好一个合成的 mrpack 到上传文件夹。
func spEnv(t *testing.T) (*Service, string, *tasks.Manager) {
	t.Helper()
	tm := tasks.NewManager()
	s := New(Options{DataDir: t.TempDir(), CacheDir: t.TempDir(), Tasks: tm})
	srv := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"srv\"\nversion=\"1\"\n"), "data/srv/recipes/a.json": []byte("{}")})
	cli := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\nclientSideOnly=true\n[[mods]]\nmodId=\"zoom\"\nversion=\"1\"\n")})
	blobs := map[string][]byte{"https://cdn.modrinth.com/data/a/srv.jar": srv, "https://cdn.modrinth.com/data/b/zoom.jar": cli}
	index := fmt.Sprintf(`{"formatVersion":1,"name":"测试包","versionId":"1.0","dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},"files":[
{"path":"mods/srv.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/a/srv.jar"]},
{"path":"mods/zoom.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/b/zoom.jar"]}]}`, spSHA(srv), spSHA(cli))
	s.hooks.fetch = func(_ context.Context, f modpack.File, dest string) error {
		os.MkdirAll(filepath.Dir(dest), 0o755)
		return os.WriteFile(dest, blobs[f.URLs[0]], 0o644)
	}
	s.hooks.diskFree = func(string) (int64, error) { return 100 << 30, nil }
	up := s.ServerPackUploadDir()
	os.MkdirAll(up, 0o755)
	p := filepath.Join(up, "a.mrpack")
	os.WriteFile(p, spZip(t, map[string][]byte{
		"modrinth.index.json":             []byte(index),
		"overrides/config/srv.toml":       []byte("a=1"),
		"overrides/options.txt":           []byte("fov"),
		"overrides/saves/world/level.dat": []byte("lv"),
	}), 0o644)
	return s, p, tm
}

func waitTask(t *testing.T, tm *tasks.Manager, id string) tasks.Snapshot {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if sn := tm.Get(id).Snapshot(); sn.Ended {
			return sn
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("任务 %s 没结束", id)
	return tasks.Snapshot{}
}

func errCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

// 整条：上传 → 分析（三栏、默认处置）→ 没同意 EULA 拒绝 → 开服验证（验证文件夹里有同意过的 eula.txt、只在本机听、
// 客户端模组禁用；验证完文件夹删掉）→ 生成 → 下载、直接导入的副本（原件还在）→ 放弃。
func TestServerPackSession(t *testing.T) {
	s, upload, tm := spEnv(t)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload, FileName: "a.mrpack"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, start.TaskID); sn.Err != "" || sn.Kind != spTaskKind {
		t.Fatalf("分析失败：%+v", sn)
	}
	if _, err := os.Stat(upload); !os.IsNotExist(err) {
		t.Errorf("上传的文件应挪进会话文件夹")
	}
	v, err := s.GetServerPack(start.Session)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]sidecheck.Group{}
	for _, m := range v.Mods {
		groups[m.File] = m.Group
		if m.File == "zoom.jar" && !m.Disable {
			t.Errorf("客户端模组默认禁用")
		}
	}
	if groups["srv.jar"] != sidecheck.GroupServer || groups["zoom.jar"] != sidecheck.GroupClient || v.Info.Core != mcsrc.CoreForge {
		t.Fatalf("三栏：%v %+v", groups, v.Info)
	}
	if v.VerifyNeed <= v.StageBytes || v.CacheFree <= 0 || v.DefaultKey == "" {
		t.Errorf("磁盘估算：%+v", v)
	}

	if _, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session}}); errCode(err) != 400 || !strings.Contains(err.Error(), "EULA") {
		t.Fatalf("没同意 EULA 应拒绝：%v", err)
	}
	if _, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session, Choices: map[string]bool{"../x.jar": true}}, EULA: true}); errCode(err) != 400 {
		t.Fatalf("处置里不认识的文件应拒绝：%v", err)
	}

	var seen struct {
		dir, props, eula string
		disabled, core   bool
	}
	s.hooks.installCore = func(_ context.Context, tk *tasks.Task, spec inst.CoreSpec, dir string) (inst.CoreInstall, error) {
		os.MkdirAll(filepath.Join(dir, "libraries"), 0o755)
		os.WriteFile(filepath.Join(dir, "libraries", "core.jar"), []byte("core"), 0o644)
		os.WriteFile(filepath.Join(dir, "eula.txt"), []byte("eula=true\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\nmotd=x\n", spec.Port)), 0o644)
		if spec.Core != mcsrc.CoreForge || spec.Build != "47.4.29" {
			t.Errorf("装核心的参数：%+v", spec)
		}
		return inst.CoreInstall{JavaPath: "java", LaunchArgs: []string{"-jar", "x"}}, nil
	}
	s.hooks.boot = func(_ context.Context, opt serverpack.BootOptions) (serverpack.BootResult, error) {
		seen.dir = opt.Dir
		b, _ := os.ReadFile(filepath.Join(opt.Dir, "server.properties"))
		seen.props = string(b)
		e, _ := os.ReadFile(filepath.Join(opt.Dir, "eula.txt"))
		seen.eula = string(e)
		_, err := os.Stat(filepath.Join(opt.Dir, "mods", "zoom.jar.disabled"))
		seen.disabled = err == nil
		c, _ := os.ReadFile(filepath.Join(opt.Dir, "libraries", "core.jar"))
		seen.core = string(c) == "core"
		return serverpack.BootResult{Ready: true, Took: 3 * time.Second, Lines: []string{"Done"}, LineCount: 1}, nil
	}
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, vs.TaskID); sn.Err != "" {
		t.Fatalf("验证任务：%+v", sn)
	}
	if !strings.Contains(seen.props, "server-ip=127.0.0.1") || !strings.Contains(seen.props, "enable-rcon=false") || !strings.Contains(seen.props, "level-name=world") ||
		!strings.Contains(seen.eula, "eula=true") || !seen.disabled || !seen.core {
		t.Errorf("验证文件夹：%+v", seen)
	}
	if _, err := os.Stat(seen.dir); !os.IsNotExist(err) {
		t.Errorf("验证完临时文件夹应删掉：%v", err)
	}
	v, _ = s.GetServerPack(start.Session)
	if v.Verify == nil || !v.Verify.Passed || v.Verify.PlanKey != v.DefaultKey {
		t.Fatalf("验证结果：%+v", v.Verify)
	}

	// 起不来：任务失败、结果里有原因；处置改了，planKey 跟着变
	s.hooks.boot = func(context.Context, serverpack.BootOptions) (serverpack.BootResult, error) {
		return serverpack.BootResult{ExitErr: "exit status 1", Lines: []string{"[main/FATAL]: boom"}}, nil
	}
	vs, err = s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session, Choices: map[string]bool{"zoom.jar": false}}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, vs.TaskID); sn.Err == "" {
		t.Fatalf("起不来时任务应失败")
	}
	v, _ = s.GetServerPack(start.Session)
	if v.Verify == nil || v.Verify.Passed || v.Verify.PlanKey == v.DefaultKey || v.Verify.Reason == "" {
		t.Fatalf("没通过的结果：%+v", v.Verify)
	}

	bs, err := s.BuildServerPack(SPPlanReq{Session: start.Session})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, bs.TaskID); sn.Err != "" {
		t.Fatalf("生成：%+v", sn)
	}
	path, name, _, err := s.ServerPackDownload(start.Session)
	if err != nil || name != "测试包-1.0-服务端.zip" {
		t.Fatalf("下载：%q %q %v", path, name, err)
	}
	pk, err := modpack.Parse(path)
	if err != nil || !pk.InstallCore || pk.Loader != "47.4.29" {
		t.Fatalf("产物导入读回：%+v %v", pk, err)
	}
	importDir := filepath.Join(t.TempDir(), "import")
	cp, _, err := s.ImportCopy(context.Background(), start.Session, importDir)
	if err != nil || filepath.Dir(cp) != importDir {
		t.Fatalf("导入副本：%q %v", cp, err)
	}
	os.Remove(cp) // 导入那边用完会删它收到的文件
	if _, err := os.Stat(path); err != nil {
		t.Errorf("会话里的产物不该跟着没：%v", err)
	}
	dest := t.TempDir()
	if got, err := s.SaveServerPack(context.Background(), SPSaveReq{Session: start.Session, DestDir: dest, Form: "folder"}); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(filepath.Join(got, "mods", "zoom.jar.disabled")); err != nil {
		t.Errorf("存成文件夹：%v", err)
	}
	if _, err := s.SaveServerPack(context.Background(), SPSaveReq{Session: start.Session, DestDir: dest}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveServerPack(context.Background(), SPSaveReq{Session: start.Session, DestDir: dest}); errCode(err) != 409 {
		t.Errorf("同名的不覆盖：%v", err)
	}
	if err := s.DiscardServerPack(start.Session); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetServerPack(start.Session); errCode(err) != 404 {
		t.Errorf("放弃以后找不到：%v", err)
	}
}

// spReady 分析好一个会话（spEnv 那个合成的整合包）。
func spReady(t *testing.T, s *Service, tm *tasks.Manager, upload string) string {
	t.Helper()
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload, FileName: "a.mrpack"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, start.TaskID); sn.Err != "" {
		t.Fatalf("分析失败：%+v", sn)
	}
	return start.Session
}

// 存进本机文件夹、直接导入之前查目标所在盘的余量（照 diskguard 另留 256 MiB），不够回 507、什么都不留；
// 存压缩包用随机的临时名、只在目标不存在时放上去，复制途中目标那里冒出同名文件也不盖掉（409）；
// 文件夹形式的名字和压缩包一样过一遍 winname。
func TestServerPackSaveGuards(t *testing.T) {
	s, upload, tm := spEnv(t)
	id := spReady(t, s, tm, upload)
	bs, err := s.BuildServerPack(SPPlanReq{Session: id})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, bs.TaskID); sn.Err != "" {
		t.Fatalf("生成：%+v", sn)
	}
	ctx := context.Background()
	dest := t.TempDir()
	importDir := filepath.Join(t.TempDir(), "import")
	s.hooks.diskFree = func(p string) (int64, error) {
		if strings.HasPrefix(p, dest) || strings.HasPrefix(p, importDir) {
			return 1 << 20, nil
		}
		return 100 << 30, nil
	}
	for _, form := range []string{"zip", "folder"} {
		if _, err := s.SaveServerPack(ctx, SPSaveReq{Session: id, DestDir: dest, Form: form}); errCode(err) != 507 {
			t.Errorf("目标盘不够时存成 %s 应 507：%v", form, err)
		}
	}
	if _, _, err := s.ImportCopy(ctx, id, importDir); errCode(err) != 507 {
		t.Errorf("缓存盘不够时直接导入应 507：%v", err)
	}
	for _, d := range []string{dest, importDir} {
		if ents, _ := os.ReadDir(d); len(ents) != 0 {
			t.Errorf("空间不够时不该留下东西：%s 里有 %d 个", d, len(ents))
		}
	}
	s.hooks.diskFree = func(string) (int64, error) { return 100 << 30, nil }

	v, _ := s.GetServerPack(id)
	target := filepath.Join(dest, v.Build.FileName)
	atomicfile.Hook = func(p string) {
		if p == target {
			os.WriteFile(p, []byte("别人的"), 0o644)
		}
	}
	t.Cleanup(func() { atomicfile.Hook = nil })
	if _, err := s.SaveServerPack(ctx, SPSaveReq{Session: id, DestDir: dest}); errCode(err) != 409 {
		t.Errorf("复制途中冒出同名文件应 409：%v", err)
	}
	atomicfile.Hook = nil
	if b, _ := os.ReadFile(target); string(b) != "别人的" {
		t.Errorf("冒出来的同名文件不该被盖掉：现在是 %d 字节", len(b))
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 1 {
		t.Errorf("没放上去的临时文件应删掉：%d 个", len(ents))
	}

	s.spMu.Lock()
	s.spSessions[id].Build.FileName = "CON.zip"
	s.spMu.Unlock()
	if _, err := s.SaveServerPack(ctx, SPSaveReq{Session: id, DestDir: dest, Form: "folder"}); errCode(err) != 400 {
		t.Errorf("文件夹形式的名字不合规应 400：%v", err)
	}
}

// 余量前后一个口径：界面拿 cacheFree 和 verifyNeed 比着标红，后端按同一个数回 507（diskguard 另留的 256 MiB 算在 verifyNeed 里），
// 报错里说的「要占」也是这个数。
func TestServerPackVerifyNeedMatchesCheck(t *testing.T) {
	s, upload, tm := spEnv(t)
	id := spReady(t, s, tm, upload)
	v, _ := s.GetServerPack(id)
	need := v.VerifyNeed
	free := need - 1
	s.hooks.diskFree = func(string) (int64, error) { return free, nil }
	if _, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: id}, EULA: true}); errCode(err) != 507 || !strings.Contains(err.Error(), serverpack.FmtSize(need)) {
		t.Fatalf("剩余比 verifyNeed 少时应 507、说的是同一个数（%s）：%v", serverpack.FmtSize(need), err)
	}
	free = need
	s.hooks.installCore = func(context.Context, *tasks.Task, inst.CoreSpec, string) (inst.CoreInstall, error) {
		return inst.CoreInstall{}, errors.New("不装")
	}
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: id}, EULA: true})
	if err != nil {
		t.Fatalf("剩余正好是 verifyNeed 时界面不标红，后端也该开始：%v", err)
	}
	waitTask(t, tm, vs.TaskID)
}

// 开服验证没跑完（找端口、装核心、放文件、改配置、起进程时出错）也记一条结果：不算通过，带当时的处置和原始报错（error，界面只给
// 「复制报错信息」，标题里不带原文），任务失败。新一次验证一开始，上一次的结果就作废：跑着的时候、取消以后都不再给旧的。
func TestServerPackVerifyFailedToRun(t *testing.T) {
	s, upload, tm := spEnv(t)
	id := spReady(t, s, tm, upload)
	install := func(_ context.Context, _ *tasks.Task, _ inst.CoreSpec, dir string) (inst.CoreInstall, error) {
		os.MkdirAll(dir, 0o755)
		return inst.CoreInstall{JavaPath: "java"}, nil
	}
	s.hooks.installCore = install
	s.hooks.boot = func(context.Context, serverpack.BootOptions) (serverpack.BootResult, error) {
		return serverpack.BootResult{Ready: true, Lines: []string{"Done"}, LineCount: 1}, nil
	}
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: id}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, vs.TaskID); sn.Err != "" {
		t.Fatalf("第一次验证：%+v", sn)
	}

	raw := `下载 Forge 安装器失败：C:\cache\forge-installer.jar: 连接被重置`
	s.hooks.installCore = func(context.Context, *tasks.Task, inst.CoreSpec, string) (inst.CoreInstall, error) {
		return inst.CoreInstall{}, errors.New(raw)
	}
	vs, err = s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: id, Choices: map[string]bool{"zoom.jar": false}}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, vs.TaskID); sn.Err == "" || sn.Cancelled {
		t.Fatalf("装核心失败时任务应失败：%+v", sn)
	}
	v, _ := s.GetServerPack(id)
	if r := v.Verify; r == nil || r.Passed || r.Error != raw || r.Title == "" || strings.Contains(r.Title+r.Reason, `C:\`) || len(r.DisabledFiles) != 0 {
		t.Fatalf("没跑完的验证应记成带原始报错、不通过的一条，处置是这次的（zoom.jar 留着）：%+v", r)
	}

	s.hooks.installCore = install
	s.hooks.boot = func(ctx context.Context, _ serverpack.BootOptions) (serverpack.BootResult, error) {
		<-ctx.Done()
		return serverpack.BootResult{Cancelled: true}, nil
	}
	vs, err = s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: id}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetServerPack(id); v.Verify != nil {
		t.Errorf("新一次验证开始后不该再给上一次的结果：%+v", v.Verify)
	}
	tm.Cancel(vs.TaskID)
	if sn := waitTask(t, tm, vs.TaskID); !sn.Cancelled {
		t.Fatalf("取消：%+v", sn)
	}
	if v, _ := s.GetServerPack(id); v.Verify != nil {
		t.Errorf("取消了的验证不记结果，也不回到上一次的：%+v", v.Verify)
	}
}

func TestSupplementServerPackAcrossFolders(t *testing.T) {
	s, file, tm := spEnv(t)
	a, b := validMinimalJar("first", "fabric"), validMinimalJar("second", "fabric")
	index := fmt.Sprintf(`{"formatVersion":1,"name":"补齐","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.9"},"files":[
{"path":"mods/a.jar","hashes":{"sha1":"%s"},"downloads":["https://mods.example.org/a.jar"]},
{"path":"mods/b.jar","hashes":{"sha1":"%s"},"downloads":["https://mods.example.org/b.jar"]}]}`, spSHA(a), spSHA(b))
	if err := os.WriteFile(file, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644); err != nil {
		t.Fatal(err)
	}
	id := spReady(t, s, tm, file)
	check := func(want []string, missing int) {
		t.Helper()
		v, err := s.GetServerPack(id)
		if err != nil {
			t.Fatal(err)
		}
		if v.State != "ready" || len(v.Missing) != missing || len(v.Mods) != len(want) {
			t.Fatalf("应有 %d 个模组、缺 %d 个，实际有 %d 个、缺 %d 个", len(want), missing, len(v.Mods), len(v.Missing))
		}
		for _, name := range want {
			if !slices.ContainsFunc(v.Mods, func(m SPMod) bool { return m.File == name }) {
				t.Errorf("缺少上次补入的 %s", name)
			}
		}
	}
	add := func(dir, name string, data []byte, wantErr string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		task, err := s.SupplementServerPack(id, dir)
		if err != nil {
			t.Fatal(err)
		}
		sn := waitTask(t, tm, task.TaskID)
		if (wantErr == "" && sn.Err != "") || !strings.Contains(sn.Err, wantErr) {
			t.Fatalf("补入 %s 的结果：%q，预期 %q", name, sn.Err, wantErr)
		}
	}
	first, second := t.TempDir(), t.TempDir()
	check(nil, 2)
	add(first, "a.jar", a, "")
	check([]string{"a.jar"}, 1)
	// 再次分析应从已有工作区读取，不应重新打开用户上一次选择的文件夹。
	if err := os.WriteFile(filepath.Join(first, "a.jar"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	add(second, "other.jar", b, "未找到可按清单校验的同名模组")
	check([]string{"a.jar"}, 1)
	add(second, "b.jar", a, "校验值不符")
	check([]string{"a.jar"}, 1)
	add(second, "b.jar", b, "")
	check([]string{"a.jar", "b.jar"}, 0)
}

func spIsolateTrust(t *testing.T) {
	t.Helper()
	oldBase := app.Base
	app.Base = t.TempDir() // 下载成功会把信任站点写进配置。
	resetTrust := func() { app.UpdateConfig(func(c *app.Config) error { c.TrustedHosts = nil; return nil }) }
	resetTrust()
	t.Cleanup(func() { resetTrust(); app.Base = oldBase })
}

func TestServerPackTrustKeepsSupplement(t *testing.T) {
	spIsolateTrust(t)
	s, file, tm := spEnv(t)
	local, remote := validMinimalJar("local", "fabric"), validMinimalJar("remote", "fabric")
	// 两个文件来自不同站点。只信任第二个站点，才能确定第一个文件沿用了本地副本。
	index := fmt.Sprintf(`{"formatVersion":1,"name":"补齐","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.9"},"files":[
{"path":"mods/local.jar","hashes":{"sha1":"%s"},"downloads":["https://mods.example.org/local.jar"]},
{"path":"mods/remote.jar","hashes":{"sha1":"%s"},"downloads":["https://files.example.org/remote.jar"]}]}`, spSHA(local), spSHA(remote))
	if err := os.WriteFile(file, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644); err != nil {
		t.Fatal(err)
	}
	s.hooks.hostPublic = func(string) bool { return true }
	s.hooks.fetch = func(_ context.Context, f modpack.File, dest string) error {
		if f.Path != "mods/remote.jar" {
			return fmt.Errorf("不应下载 %s", f.Path)
		}
		return os.WriteFile(dest, remote, 0o644)
	}
	id := spReady(t, s, tm, file)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.jar"), local, 0o644); err != nil {
		t.Fatal(err)
	}
	add, err := s.SupplementServerPack(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, add.TaskID); sn.Err != "" {
		t.Fatal(sn.Err)
	}
	v, err := s.GetServerPack(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Mods) != 1 || v.Mods[0].File != "local.jar" || !slices.Equal(v.PendingHosts, []string{"files.example.org"}) {
		t.Fatalf("本地补齐后：模组 %v，待信任 %v", v.Mods, v.PendingHosts)
	}
	tr, err := s.TrustServerPackHosts(id, v.PendingHosts)
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, tr.TaskID); sn.Err != "" {
		t.Fatal(sn.Err)
	}
	v, err = s.GetServerPack(id)
	if err != nil {
		t.Fatal(err)
	}
	if v.State != "ready" || len(v.Mods) != 2 || len(v.Missing) != 0 {
		t.Errorf("重新下载后应有两个模组，实际有 %d 个，缺 %d 个", len(v.Mods), len(v.Missing))
	}
	for name, want := range map[string][]byte{"local.jar": local, "remote.jar": remote} {
		got, err := os.ReadFile(filepath.Join(s.spWork(), id, spStage, "mods", name))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("重新下载后 %s 缺失或内容不符", name)
		}
	}
}

// 「信任并重新下载」没做完（下载出错、取消）时退回第一轮的结果：会话、整合包原件、工作区、生成的记录和产物原样在，还能再点一次。
// 新一轮先摆在旁边的文件夹里，做完才换上：做到一半时磁盘上的会话记录还是第一轮的，这时关掉程序，下次启动第一轮的结果照旧在、旁边那份扫掉。
func TestServerPackTrustFailKeepsSession(t *testing.T) {
	spIsolateTrust(t)
	s, _, tm := spEnv(t)
	extra := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"extra\"\nversion=\"1\"\n"), "data/extra/recipes/a.json": []byte("{}")})
	srv := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"srv\"\nversion=\"1\"\n"), "data/srv/recipes/a.json": []byte("{}")})
	var mu sync.Mutex
	mode := "fail" // files.example.org 上的文件：fail 下载出错、block 一直等到取消、ok 下好
	blocked := make(chan struct{}, 8)
	s.hooks.fetch = func(ctx context.Context, f modpack.File, dest string) error {
		body := srv
		if strings.Contains(f.URLs[0], "files.example.org") {
			mu.Lock()
			m := mode
			mu.Unlock()
			switch m {
			case "fail":
				return errors.New("连接被重置")
			case "block":
				blocked <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			}
			body = extra
		}
		os.MkdirAll(filepath.Dir(dest), 0o755)
		return os.WriteFile(dest, body, 0o644)
	}
	s.hooks.hostPublic = func(string) bool { return true }
	index := fmt.Sprintf(`{"formatVersion":1,"name":"退回测试","versionId":"1","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.9"},"files":[
{"path":"mods/srv.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/a/srv.jar"]},
{"path":"mods/extra.jar","hashes":{"sha1":"%s"},"downloads":["https://files.example.org/extra.jar"]}]}`, spSHA(srv), spSHA(extra))
	p := filepath.Join(s.ServerPackUploadDir(), "r.mrpack")
	os.WriteFile(p, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644)
	id := spReady(t, s, tm, p)
	bs, err := s.BuildServerPack(SPPlanReq{Session: id})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, tm, bs.TaskID)
	dir := filepath.Join(s.spWork(), id)
	kept := func(when string) {
		t.Helper()
		v, err := s.GetServerPack(id)
		if err != nil {
			t.Fatalf("%s：会话应留着：%v", when, err)
		}
		if v.State != "ready" || v.Busy != "" || len(v.Mods) != 1 || v.Build == nil || len(v.PendingHosts) != 1 || len(v.TrustHosts) != 0 {
			t.Fatalf("%s：应退回第一轮的结果：%s %q 模组 %d 个，生成 %v，待信任 %v，已信任 %v", when, v.State, v.Busy, len(v.Mods), v.Build != nil, v.PendingHosts, v.TrustHosts)
		}
		for _, f := range []string{"source.zip", "stage", spZipName} {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Errorf("%s：%s 应留着：%v", when, f, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "stage.new")); !os.IsNotExist(err) {
			t.Errorf("%s：没做完的那一份应删掉：%v", when, err)
		}
	}

	tr, err := s.TrustServerPackHosts(id, []string{"files.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, tr.TaskID); sn.Err == "" || sn.Cancelled {
		t.Fatalf("下载出错时任务应失败：%+v", sn)
	}
	kept("下载出错")

	mu.Lock()
	mode = "block"
	mu.Unlock()
	tr, err = s.TrustServerPackHosts(id, []string{"files.example.org"})
	if err != nil {
		t.Fatalf("没做完以后应能再点一次：%v", err)
	}
	<-blocked
	var onDisk spSession
	b, _ := os.ReadFile(filepath.Join(dir, spSessionFile))
	if json.Unmarshal(b, &onDisk); onDisk.State != "ready" || onDisk.Build == nil || len(onDisk.Mods) != 1 {
		t.Errorf("重新分析做到一半时磁盘上的会话记录应还是第一轮的：%s 生成 %v 模组 %d", onDisk.State, onDisk.Build != nil, len(onDisk.Mods))
	}
	tm.Cancel(tr.TaskID)
	if sn := waitTask(t, tm, tr.TaskID); !sn.Cancelled {
		t.Fatalf("取消：%+v", sn)
	}
	kept("取消")

	os.MkdirAll(filepath.Join(dir, "stage.new", "mods"), 0o755) // 做到一半关了程序留下的
	s2 := New(Options{CacheDir: s.cacheDir, Tasks: tasks.NewManager()})
	if v, err := s2.GetServerPack(id); err != nil || v.State != "ready" || v.Build == nil || len(v.Mods) != 1 {
		t.Fatalf("重启以后第一轮的结果应照旧在：%+v %v", v.spSession, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stage.new")); !os.IsNotExist(err) {
		t.Errorf("启动时应扫掉没做完的那一份：%v", err)
	}

	mu.Lock()
	mode = "ok"
	mu.Unlock()
	tr, err = s.TrustServerPackHosts(id, []string{"files.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, tr.TaskID); sn.Err != "" {
		t.Fatalf("重新分析：%+v", sn)
	}
	v, _ := s.GetServerPack(id)
	if len(v.Mods) != 2 || v.Build != nil || v.Verify != nil || len(v.PendingHosts) != 0 || len(v.TrustHosts) != 1 {
		t.Fatalf("做完以后换成新一轮的结果、之前的生成作废：模组 %d，生成 %v，待信任 %v，已信任 %v", len(v.Mods), v.Build != nil, v.PendingHosts, v.TrustHosts)
	}
	for _, f := range []string{spZipName, "stage.new", "stage.old"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("做完以后 %s 应删掉：%v", f, err)
		}
	}
}

// 整合包自带的 server.properties 写了 level-name=../../x（还用续行藏了一行 server-ip）：开服验证时服务端读到的世界名
// 是 world、只在本机听，任务日志里说一句；生成的服务端包 MineDeck 自己的导入收得下。
func TestServerPackUnsafeLevelName(t *testing.T) {
	s, upload, tm := spEnv(t)
	zr, err := zip.OpenReader(upload)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"overrides/server.properties": []byte("level-name=../../x\nmotd=a\\\nserver-ip:0.0.0.0\n")}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = b
	}
	zr.Close()
	os.WriteFile(upload, spZip(t, files), 0o644)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload, FileName: "a.mrpack"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, start.TaskID); sn.Err != "" {
		t.Fatalf("分析失败：%+v", sn)
	}
	s.hooks.installCore = func(_ context.Context, _ *tasks.Task, spec inst.CoreSpec, dir string) (inst.CoreInstall, error) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", spec.Port)), 0o644)
		return inst.CoreInstall{JavaPath: "java"}, nil
	}
	var seen map[string]string
	s.hooks.boot = func(_ context.Context, opt serverpack.BootOptions) (serverpack.BootResult, error) {
		b, _ := os.ReadFile(filepath.Join(opt.Dir, "server.properties"))
		seen = serverprops.JavaProps(b)
		return serverpack.BootResult{Ready: true, Lines: []string{"Done"}, LineCount: 1}, nil
	}
	noWorld := &serverpack.Options{StripResourcePacks: true, StripShaders: true}
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session, Options: noWorld}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	sn := waitTask(t, tm, vs.TaskID)
	if sn.Err != "" || seen["level-name"] != "world" || seen["server-ip"] != "127.0.0.1" {
		t.Fatalf("验证用的 server.properties：%v（%+v）", seen, sn)
	}
	if !slices.ContainsFunc(sn.Log, func(l string) bool { return strings.Contains(l, "level-name") && strings.Contains(l, "world") }) {
		t.Errorf("任务日志里应说 level-name 换了：%q", sn.Log)
	}
	bs, err := s.BuildServerPack(SPPlanReq{Session: start.Session, Options: noWorld})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, bs.TaskID); sn.Err != "" {
		t.Fatalf("生成：%+v", sn)
	}
	dest := t.TempDir()
	got, err := s.SaveServerPack(context.Background(), SPSaveReq{Session: start.Session, DestDir: dest, Form: "folder"})
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := inst.CheckLevelName(got); !ok {
		t.Errorf("生成的服务端包导入会拒收：%s", name)
	}
}

// 整合包自带的 server.properties 用续行藏了一行越界的 level-name（2026-12-06 Carbon 复核 R4-1）：分析、生成、存到本机，
// 存下来的服务端包里服务端读到的世界名是 world，MineDeck 自己的导入收得下，导入时改端口（serverprops.ForceProp）以后也还是 world。
func TestServerPackContinuedLevelName(t *testing.T) {
	for _, props := range []string{
		"server-port=25565\\\nlevel-name:../../x\n",
		"level-name=foo\nserver-port=25565\\\nlevel-name:../../x\n",
	} {
		s, upload, tm := spEnv(t)
		zr, err := zip.OpenReader(upload)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"overrides/server.properties": []byte(props)}
		for _, f := range zr.File {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			files[f.Name] = b
		}
		zr.Close()
		os.WriteFile(upload, spZip(t, files), 0o644)
		start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload, FileName: "a.mrpack"})
		if err != nil {
			t.Fatal(err)
		}
		if sn := waitTask(t, tm, start.TaskID); sn.Err != "" {
			t.Fatalf("分析失败：%+v", sn)
		}
		bs, err := s.BuildServerPack(SPPlanReq{Session: start.Session, Options: &serverpack.Options{}})
		if err != nil {
			t.Fatal(err)
		}
		sn := waitTask(t, tm, bs.TaskID)
		if sn.Err != "" {
			t.Fatalf("生成：%+v", sn)
		}
		if !slices.ContainsFunc(sn.Log, func(l string) bool { return strings.Contains(l, "反斜杠") && strings.Contains(l, "world") }) {
			t.Errorf("%q：任务日志里应说续行合成了一行、level-name 改成 world：%q", props, sn.Log)
		}
		got, err := s.SaveServerPack(context.Background(), SPSaveReq{Session: start.Session, DestDir: t.TempDir(), Form: "folder"})
		if err != nil {
			t.Fatal(err)
		}
		if name, ok := inst.CheckLevelName(got); !ok {
			t.Errorf("%q：生成的服务端包导入会拒收：%s", props, name)
		}
		path := filepath.Join(got, "server.properties")
		if err := serverprops.ForceProp(path, "server-port", "25570"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); serverprops.JavaProps(b)["level-name"] != "world" {
			t.Errorf("%q：改了端口以后服务端读到的世界名应是 world：%q", props, b)
		}
	}
}

// 开服验证不只靠产物清单把 level-name 改干净：验证文件夹里最后的 server.properties 不管是谁写的（这里是装核心那一步），
// 服务端读到的世界名都要落在验证文件夹里。
func TestServerPackVerifyForcesLevelName(t *testing.T) {
	s, upload, tm := spEnv(t)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload, FileName: "a.mrpack"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, start.TaskID); sn.Err != "" {
		t.Fatalf("分析失败：%+v", sn)
	}
	s.hooks.installCore = func(_ context.Context, _ *tasks.Task, spec inst.CoreSpec, dir string) (inst.CoreInstall, error) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\nlevel-name=../../x\n", spec.Port)), 0o644)
		return inst.CoreInstall{JavaPath: "java"}, nil
	}
	var seen map[string]string
	s.hooks.boot = func(_ context.Context, opt serverpack.BootOptions) (serverpack.BootResult, error) {
		b, _ := os.ReadFile(filepath.Join(opt.Dir, "server.properties"))
		seen = serverprops.JavaProps(b)
		return serverpack.BootResult{Ready: true, Lines: []string{"Done"}, LineCount: 1}, nil
	}
	// 不提世界、整合包也没带 server.properties：产物里没有这个文件，验证文件夹里用的是装核心时写的那份
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session, Options: &serverpack.Options{}}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, vs.TaskID); sn.Err != "" || seen["level-name"] != "world" {
		t.Fatalf("验证用的世界名：%v（%+v）", seen, sn)
	}
}

// 同一时间只做一件：验证还在跑时，再分析、再验证都回 409。验证超时的那条由 serverpack 的测试管，这里只看取消。
func TestServerPackBusyAndCancel(t *testing.T) {
	s, upload, tm := spEnv(t)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: upload})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, tm, start.TaskID)
	s.hooks.installCore = func(_ context.Context, _ *tasks.Task, _ inst.CoreSpec, dir string) (inst.CoreInstall, error) {
		os.MkdirAll(dir, 0o755)
		return inst.CoreInstall{}, nil
	}
	release := make(chan struct{})
	s.hooks.boot = func(ctx context.Context, _ serverpack.BootOptions) (serverpack.BootResult, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return serverpack.BootResult{Cancelled: true}, nil
		}
		return serverpack.BootResult{Ready: true}, nil
	}
	vs, err := s.VerifyServerPack(SPVerifyReq{SPPlanReq: SPPlanReq{Session: start.Session}, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuildServerPack(SPPlanReq{Session: start.Session}); errCode(err) != 409 {
		t.Errorf("正在验证时生成应 409：%v", err)
	}
	if err := s.DiscardServerPack(start.Session); errCode(err) != 409 {
		t.Errorf("正在验证时不能放弃：%v", err)
	}
	tm.Cancel(vs.TaskID)
	if sn := waitTask(t, tm, vs.TaskID); !sn.Cancelled {
		t.Fatalf("取消：%+v", sn)
	}
	close(release)
	if ents, _ := os.ReadDir(s.spVerifyDir()); len(ents) != 0 {
		t.Errorf("取消以后验证文件夹应删掉：%d", len(ents))
	}
}

// 程序启动时：残留的验证文件夹、过期和没写完的会话删掉，还在的接上。
func TestServerPackSweepOnStart(t *testing.T) {
	cache := t.TempDir()
	s := New(Options{CacheDir: cache, Tasks: tasks.NewManager()})
	os.MkdirAll(filepath.Join(s.spVerifyDir(), "x-1", "mods"), 0o755)
	half := filepath.Join(s.spWork(), strings.Repeat("a", 24))
	os.MkdirAll(half, 0o755)
	old := strings.Repeat("b", 24)
	keep := strings.Repeat("c", 24)
	for id, at := range map[string]time.Time{old: time.Now().Add(-48 * time.Hour), keep: time.Now()} {
		ss := &spSession{ID: id, Created: at, State: "ready", Busy: "verify"}
		os.MkdirAll(filepath.Join(s.spWork(), id), 0o755)
		if err := s.spSave(ss); err != nil {
			t.Fatal(err)
		}
	}
	s2 := New(Options{CacheDir: cache, Tasks: tasks.NewManager()})
	if _, err := os.Stat(s2.spVerifyDir()); !os.IsNotExist(err) {
		t.Errorf("验证文件夹应清掉")
	}
	for _, id := range []string{strings.Repeat("a", 24), old} {
		if _, err := os.Stat(filepath.Join(s2.spWork(), id)); !os.IsNotExist(err) {
			t.Errorf("%s 应删掉", id)
		}
	}
	got, err := s2.spGet(keep)
	if err != nil || got.Busy != "" {
		t.Errorf("还在的会话接上、不算正在做：%+v %v", got, err)
	}
}

// 下载地址不在内置名单里的文件：列出站点；只信任这次转换里出现过的、公网的站点；信任以后重新下载、重新分析。
// 真的下好了文件的站点记进全局的信任站点（和导入整合包共用，作者 12-05 定的第 6 条）；点了信任却一个都没下成的不记。
func TestServerPackTrustHosts(t *testing.T) {
	spIsolateTrust(t)
	s, _, tm := spEnv(t)
	extra := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"extra\"\nversion=\"1\"\n"), "data/extra/recipes/a.json": []byte("{}")})
	srv := spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"srv\"\nversion=\"1\"\n"), "data/srv/recipes/a.json": []byte("{}")})
	blobs := map[string][]byte{"https://files.example.org/extra.jar": extra, "https://cdn.modrinth.com/data/a/srv.jar": srv}
	var mu sync.Mutex // 下载是 6 路并发的
	var fetched []string
	badHash := false // 为真时 files.example.org 上的文件下载下来对不上校验值
	s.hooks.fetch = func(_ context.Context, f modpack.File, dest string) error {
		mu.Lock()
		fetched = append(fetched, f.URLs[0])
		bad := badHash
		mu.Unlock()
		if bad && strings.Contains(f.URLs[0], "files.example.org") {
			return fmt.Errorf("%w：SHA-1 校验失败", dl.ErrVerify)
		}
		os.MkdirAll(filepath.Dir(dest), 0o755)
		return os.WriteFile(dest, blobs[f.URLs[0]], 0o644)
	}
	public := true
	s.hooks.hostPublic = func(string) bool { return public }
	index := fmt.Sprintf(`{"formatVersion":1,"name":"信任测试","versionId":"1","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.9"},"files":[
{"path":"mods/srv.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/a/srv.jar"]},
{"path":"mods/extra.jar","hashes":{"sha1":"%s"},"downloads":["https://files.example.org/extra.jar"]}]}`, spSHA(srv), spSHA(extra))
	p := filepath.Join(s.ServerPackUploadDir(), "b.mrpack")
	os.WriteFile(p, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: p})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, tm, start.TaskID)
	v, _ := s.GetServerPack(start.Session)
	if len(v.PendingHosts) != 1 || v.PendingHosts[0] != "files.example.org" || len(v.Mods) != 1 || v.SourcePath != "" {
		t.Fatalf("没下载的站点：%v，模组 %d 个，本机路径不该给出去：%q", v.PendingHosts, len(v.Mods), v.SourcePath)
	}
	if _, err := s.TrustServerPackHosts(start.Session, []string{"evil.example.com"}); errCode(err) != 400 {
		t.Errorf("没出现过的站点不能信任：%v", err)
	}
	public = false
	if _, err := s.TrustServerPackHosts(start.Session, []string{"files.example.org"}); errCode(err) != 400 {
		t.Errorf("不是公网的站点不能信任：%v", err)
	}
	public = true
	trusted := app.TrustedHostFunc(app.TrustScopeModpack)

	// 第一回：信任了，但那个文件下载下来对不上校验值 —— 分析照常做完，文件列进没下载的，站点不记
	mu.Lock()
	badHash = true
	mu.Unlock()
	tr, err := s.TrustServerPackHosts(start.Session, []string{"files.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, tr.TaskID); sn.Err != "" {
		t.Fatalf("重新分析：%+v", sn)
	}
	v, _ = s.GetServerPack(start.Session)
	if len(v.Mods) != 1 || len(v.Missing) != 1 || !strings.Contains(v.Missing[0].Reason, "校验值") {
		t.Fatalf("校验不符的文件应列进没下载的：%d %+v", len(v.Mods), v.Missing)
	}
	if trusted("files.example.org") {
		t.Fatal("一个文件都没下成的站点不该记进全局")
	}

	// 第二回：新开一次转换，站点照样要确认；这回下好了，分析做完记进全局
	mu.Lock()
	badHash = false
	mu.Unlock()
	p2 := filepath.Join(s.ServerPackUploadDir(), "c.mrpack")
	os.WriteFile(p2, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644)
	start2, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: p2})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, tm, start2.TaskID)
	if v2, _ := s.GetServerPack(start2.Session); len(v2.PendingHosts) != 1 {
		t.Fatalf("没记进全局的站点下次照样要确认：%v", v2.PendingHosts)
	}
	tr, err = s.TrustServerPackHosts(start2.Session, []string{"files.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, tr.TaskID); sn.Err != "" {
		t.Fatalf("重新分析：%+v", sn)
	}
	v, _ = s.GetServerPack(start2.Session)
	mu.Lock()
	got := slices.Clone(fetched)
	mu.Unlock()
	if len(v.PendingHosts) != 0 || len(v.Mods) != 2 || len(v.Missing) != 0 || !slices.Contains(got, "https://files.example.org/extra.jar") {
		t.Fatalf("信任以后应下载并分析：%v %d %+v %v", v.PendingHosts, len(v.Mods), v.Missing, got)
	}
	if !trusted("files.example.org") {
		t.Fatal("下好了文件的站点应记进全局的信任站点（和导入整合包共用）")
	}

	// 记过以后：再转同一个包，直接下载，不再列成待信任
	p3 := filepath.Join(s.ServerPackUploadDir(), "d.mrpack")
	os.WriteFile(p3, spZip(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644)
	start3, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: p3})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, tm, start3.TaskID)
	if v3, _ := s.GetServerPack(start3.Session); len(v3.PendingHosts) != 0 || len(v3.Mods) != 2 {
		t.Fatalf("记进全局以后不该再问：%v %d", v3.PendingHosts, len(v3.Mods))
	}
}

func TestServerPackSaveRemovesOldCopiesOnly(t *testing.T) {
	for _, form := range []string{"zip", "folder"} {
		t.Run(form, func(t *testing.T) { testServerPackCopyCleanup(t, form) })
	}
}

func testServerPackCopyCleanup(t *testing.T, form string) {
	s, upload, tm := spEnv(t)
	id := spReady(t, s, tm, upload)
	built, err := s.BuildServerPack(SPPlanReq{Session: id})
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitTask(t, tm, built.TaskID); snap.Err != "" {
		t.Fatal(snap.Err)
	}
	dir := t.TempDir()
	// 让本次启动落在两小时前。即使文件系统只保留到秒，也不能清掉
	// 与启动同刻或稍后才开始的复制。第二次另存时这份文件仍在写入。
	before := copySessionStart
	copySessionStart = time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	t.Cleanup(func() { copySessionStart = before })
	old := copySessionStart.Add(-time.Hour)
	activePath := filepath.Join(dir, ".minedeck-copy-121.tmp")
	if err := os.WriteFile(activePath, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	stamp := copySessionStart.Add(5 * time.Minute)
	if err := os.Chtimes(activePath, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	active, err := os.OpenFile(activePath, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer active.Close()
	boundary := ".minedeck-copy-129.tmp"
	stale := ".minedeck-copy-123.tmp"
	fresh := ".minedeck-copy-125.tmp"
	keep := []string{boundary, fresh, ".minedeck-copy-009.tmp", ".minedeck-write-127.tmp", ".minedeck-copy-128.copy", "server.zip", "child/.minedeck-copy-124.tmp"}
	for _, name := range append(slices.Clone(keep), stale) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test"), 0644); err != nil {
			t.Fatal(err)
		}
		if name != fresh {
			modified := old
			if name == boundary {
				modified = copySessionStart
			}
			if err := os.Chtimes(p, modified, modified); err != nil {
				t.Fatal(err)
			}
		}
	}
	sub := filepath.Join(dir, ".minedeck-copy-222.tmp")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(sub, old, old); err != nil {
		t.Fatal(err)
	}
	s.hooks.diskFree = func(string) (int64, error) {
		if _, err := os.Lstat(filepath.Join(dir, stale)); !os.IsNotExist(err) {
			t.Error("检查空间前应已释放旧副本")
		}
		return 100 << 30, nil
	}
	if _, err := s.SaveServerPack(t.Context(), SPSaveReq{Session: id, DestDir: dir, Form: form}); err != nil {
		t.Fatal(err)
	}
	if _, err := active.WriteString("second"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(activePath); err != nil || string(got) != "firstsecond" {
		t.Errorf("不应移除仍在写入的副本：%q %v", got, err)
	}
	for _, name := range keep {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "test" {
			t.Errorf("误改 %q：%v", name, err)
		}
	}
	if info, err := os.Lstat(sub); err != nil || !info.IsDir() {
		t.Error("同名文件夹不应被删除")
	}
}
