package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/frpacct"
	"minedeck/internal/ops"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

type r3MemKeys struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *r3MemKeys) Get(name string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[name], nil
}

func (k *r3MemKeys) Set(name, plain string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[name] = plain
	return nil
}

func (k *r3MemKeys) State(name string) (bool, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[name] != "", false
}

// TestPR43R3_M1_AIViewCanManageOnAllOps 验证 M1：
// 所有返回 ai.View 的操作（含 ai.readfiles.set）本机调用时均返回 local=true 且 canManage=true，
// 同时 ai.readfiles.set 仍严格保持 LocalOnly 且不开放给远程管理员。
func TestPR43R3_M1_AIViewCanManageOnAllOps(t *testing.T) {
	newCatalog(t)
	mgr := newTestMgrOnly(t)
	aiSvc := ai.NewService(ai.Options{
		Dir:     filepath.Join(app.Base, "data", "ai"),
		Keys:    &r3MemKeys{},
		HTTP:    profileOfflineHTTP(),
		Mirrors: dl.PriceMirrors,
	})
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), AI: aiSvc, Port: 27333})
	ctx := context.Background()

	cases := []struct {
		op   string
		args string
	}{
		{"ai.settings.get", `{}`},
		{"ai.profile.save", `{"preset":"deepseek","activate":true}`},
		{"ai.profile.use", ""}, {"ai.profile.remove", ""},
		{"ai.quota.set", `{"assistant":0}`},
		{"ai.assistant.set", `{"lan":true}`},
		{"ai.prices.set", `{"prices":[]}`},
		{"ai.readfiles.set", `{"mode":"always"}`},
		{"ai.readfiles.set", `{"mode":"ask"}`},
	}
	for _, tc := range cases {
		if tc.args == "" {
			tc.args = `{"id":"` + aiSvc.View().Active + `"}`
		}
		res, err := reg.Do(ctx, localUI, tc.op, ops.Args(tc.args))
		if err != nil {
			t.Fatalf("%s(%s) local failed: %v", tc.op, tc.args, err)
		}
		v, ok := res.(ai.View)
		if !ok {
			t.Fatalf("%s did not return ai.View, got %T", tc.op, res)
		}
		if !v.Local || !v.CanManage {
			t.Fatalf("%s local call must return local=true and canManage=true, got local=%v canManage=%v", tc.op, v.Local, v.CanManage)
		}
	}

	// ai.readfiles.set 必须继续保持严格仅本机（不得误加 AllowRemoteAdmin）
	op := reg.Op("ai.readfiles.set")
	if op == nil || !op.LocalOnly || op.AllowRemoteAdmin {
		t.Fatalf("ai.readfiles.set must stay LocalOnly=true && AllowRemoteAdmin=false, got %+v", op)
	}
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.10", SessionID: "s-rem", RemoteAdmin: true}
	if _, err := reg.Do(ctx, remoteAdmin, "ai.readfiles.set", ops.Args(`{"mode":"always"}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("remoteAdmin ai.readfiles.set expected 403, got %v", err)
	}
	// 允许远程管理员的 AI 视图接口返回 local=false, canManage=true
	for _, tc := range []struct{ op, args string }{
		{"ai.settings.get", `{}`},
		{"ai.quota.set", `{"assistant":0}`},
		{"ai.assistant.set", `{"lan":true}`},
	} {
		res, err := reg.Do(ctx, remoteAdmin, tc.op, ops.Args(tc.args))
		if err != nil {
			t.Fatalf("remoteAdmin %s failed: %v", tc.op, err)
		}
		v := res.(ai.View)
		if v.Local || !v.CanManage {
			t.Fatalf("remoteAdmin %s expected local=false canManage=true, got local=%v canManage=%v", tc.op, v.Local, v.CanManage)
		}
	}
}

// TestPR43R3_M4_RemoteAdoptRelativeImportsDir 验证 M4(Go)：
// 非本机远程管理员接受精确相对写法 imports/<一级子文件夹> 与绝对路径 <app.Base>/imports/<一级子文件夹>，
// 拒绝其他相对路径、多级目录、..、.、任意前缀及符号链接逃逸。
func TestPR43R3_M4_RemoteAdoptRelativeImportsDir(t *testing.T) {
	forceLinuxPlatform(t)
	reg, mgr := newCatalogMgr(t)
	seedPortableJavaStub(t, 21)
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.11", SessionID: "s-m4", RemoteAdmin: true}

	importsDir := filepath.Join(app.Base, "imports")
	srvSub := filepath.Join(importsDir, "realsrv")
	writeTestJar(t, filepath.Join(srvSub, "server.jar"), map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
		"version.json":         `{"id":"1.21.1","java_version":21}`,
	})
	if err := os.WriteFile(filepath.Join(srvSub, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideDir := filepath.Join(t.TempDir(), "outside-srv")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(importsDir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 合法相对路径与绝对路径均应通过 scan 与 adopt
	for _, okDir := range []string{"imports/realsrv", "imports/realsrv/", srvSub} {
		got, err := validateRemoteAdoptDir(okDir)
		if err != nil {
			t.Fatalf("validateRemoteAdoptDir(%q) expected nil, got %v", okDir, err)
		}
		if got != filepath.Clean(srvSub) {
			t.Fatalf("validateRemoteAdoptDir(%q) = %q, want %q", okDir, got, filepath.Clean(srvSub))
		}
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": "imports/realsrv"})); err != nil {
		t.Fatalf("remoteAdmin instance.adopt.scan(imports/realsrv) failed: %v", err)
	}
	adoptRes, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": "imports/realsrv", "name": "rel-adopt-ok", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar", "port": 25568,
	}))
	if err != nil {
		t.Fatalf("remoteAdmin instance.adopt(imports/realsrv) failed: %v", err)
	}
	waitSecTaskDone(t, mgr, adoptRes.(map[string]string)["taskId"])

	// 2. 非法路径一律回 403
	badDirs := []string{
		"",
		"imports",
		"imports/",
		"imports/.",
		"imports/..",
		"imports/a/b",
		"imports/a/../realsrv",
		"imports/realsrv//",
		"./imports/realsrv",
		"../imports/realsrv",
		"a/imports/realsrv",
		"a/b/imports/realsrv",
		"/tmp/imports/realsrv",
		"Imports/realsrv",
		"realsrv",
		outsideDir,
	}
	for _, bad := range badDirs {
		if _, err := validateRemoteAdoptDir(bad); ops.CodeOf(err) != 403 {
			t.Errorf("validateRemoteAdoptDir(%q) expected 403, got %v", bad, err)
		}
	}

	// 3. 相对路径形式指向符号链接目录或内部含外指符号链接同样必须被全套真实路径检查拒绝
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outsideDir, filepath.Join(importsDir, "sym-rel")); err == nil {
			if _, err := validateRemoteAdoptDir("imports/sym-rel"); ops.CodeOf(err) != 403 {
				t.Errorf("validateRemoteAdoptDir(imports/sym-rel) expected 403, got %v", err)
			}
		}
		escapeSub := filepath.Join(importsDir, "sub-escape")
		if err := os.MkdirAll(escapeSub, 0o755); err == nil {
			if err := os.Symlink(outsideDir, filepath.Join(escapeSub, "out")); err == nil {
				if _, err := validateRemoteAdoptDir("imports/sub-escape"); ops.CodeOf(err) != 403 {
					t.Errorf("validateRemoteAdoptDir(imports/sub-escape) expected 403, got %v", err)
				}
			}
		}
	}
}

// TestPR43R3_W2_AIJVMProposalDesktopVsLinux 验证 W2：
// Windows（非 Linux 无界面版）下本机 AI 提议自定义 JVM 参数恢复生成待确认卡片（*ops.Proposal）；
// Linux 无界面版下 AI 提议受限 JVM 参数仍直接拒绝回 400 且不生成提案。
func TestPR43R3_W2_AIJVMProposalDesktopVsLinux(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	flags := []string{
		"-javaagent:authlib-injector.jar=https://example.com/yggdrasil",
		"--add-opens=java.base/java.lang=ALL-UNNAMED",
		"-Dfile.encoding=UTF-8",
		"-Djava.net.preferIPv4Stack=true",
	}

	// Desktop (!headless): AI 提议应弹出确认卡片
	restoreDesktop := app.SetLinuxHeadlessForTest(false)
	aiLocal := ops.Caller{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "s-win", Local: true}
	for _, f := range flags {
		for _, p := range reg.Pending("") {
			_ = reg.Reject(localUI, p.ID, "")
		}
		res, err := reg.Do(ctx, aiLocal, "instance.settings.set", ops.ArgsOf(map[string]any{
			"inst":     "生存服",
			"extraJvm": []string{f},
		}))
		if err != nil {
			t.Fatalf("desktop AI proposing %q failed: %v", f, err)
		}
		if _, isProp := res.(*ops.Proposal); !isProp || len(reg.Pending("")) != 1 {
			t.Fatalf("desktop AI proposing %q expected proposal card, got %T pending=%d", f, res, len(reg.Pending("")))
		}
	}
	restoreDesktop()

	// Linux (headless): AI 提议继续被拦回 400 且不产生确认卡片
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	defer restoreLinux()
	aiLinux := ops.Caller{Source: ops.SrcAssistant, Actor: "AI 助手", Session: "s-linux", RemoteAdmin: true}
	for _, f := range flags {
		for _, p := range reg.Pending("") {
			_ = reg.Reject(localUI, p.ID, "")
		}
		res, err := reg.Do(ctx, aiLinux, "instance.settings.set", ops.ArgsOf(map[string]any{
			"inst":     "生存服",
			"extraJvm": []string{f},
		}))
		if ops.CodeOf(err) != 400 {
			t.Fatalf("linux AI proposing %q expected 400, got res=%T err=%v", f, res, err)
		}
		if len(reg.Pending("")) != 0 {
			t.Fatalf("linux AI proposing %q must not create pending proposal", f)
		}
	}
}

// TestPR43R3_S5_And_N5_TunnelUpdateAutoStartAndConcurrentBind 验证 S5 与 N5：
// 1. S5：tunnel.update 把 autoStart 从关改成开时同样对平台隧道实时核验目标端口与账户连接
// （autoStart 已经开着、只改名字等不核验，见 TestPR43R3Fix_TunnelUpdateVerifiesOnlyOnTargetChange）；
// 2. N5：tunnel.autostart.set 在联网核验期间若另一窗口并发修改了隧道绑定实例，保存 autoStart 不得覆盖新绑定。
func TestPR43R3_S5_And_N5_TunnelUpdateAutoStartAndConcurrentBind(t *testing.T) {
	forceLinuxPlatform(t)
	newCatalog(t)
	mgr := newTestMgrOnly(t)
	tun := tunnel.NewManager()
	if _, serr := secret.Seal("probe"); serr != nil {
		tun.SetSealer(func(s string) (string, error) {
			if s == "" {
				return "", nil
			}
			return "test-sealed:" + s, nil
		})
	}

	var mu sync.Mutex
	curIP, curPort := "127.0.0.1", 25565
	var onTunnelsFetch func()

	httpCli := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			var payload string
			switch {
			case strings.HasSuffix(r.URL.Path, "/user/info"):
				payload = `{"id":1,"name":"tester","group":{"id":1,"name":"普通","tunnels":5},"tunnels":1}`
			case strings.HasSuffix(r.URL.Path, "/nodes"):
				payload = `{"1":{"id":1,"name":"测试节点","host":"node1.example.test","flag":0,"vip":0}}`
			case strings.HasSuffix(r.URL.Path, "/tunnels"):
				mu.Lock()
				ip, port, hook := curIP, curPort, onTunnelsFetch
				onTunnelsFetch = nil
				mu.Unlock()
				if hook != nil {
					hook()
				}
				payload = fmt.Sprintf(`[{"id":9002,"name":"mc-r3","type":"tcp","node":1,"local_ip":%q,"local_port":%d,"remote":"30002"}]`, ip, port)
			default:
				return &http.Response{
					StatusCode: 404,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"code":404,"msg":"not found"}`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(payload)),
				Request:    r,
			}, nil
		}),
	}
	acct := frpacct.New(frpacct.Options{
		Keys:    &acctKeys{m: map[string]string{}},
		Tun:     tun,
		HTTP:    httpCli,
		WebPort: 27333,
	})
	t.Cleanup(acct.Close)

	reg := New(Env{Mgr: mgr, Tun: tun, Accounts: acct, Port: 27333})
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.78", SessionID: "s-s5", RemoteAdmin: true}

	if _, err := acct.ConnectNatFrp(ctx, "test-natfrp-key-r3", false); err != nil {
		t.Fatalf("ConnectNatFrp: %v", err)
	}
	imported, err := acct.ImportTunnel(ctx, frpacct.ImportRequest{
		Provider: frpacct.NatFrp,
		ProxyID:  "9002",
		Purpose:  tunnel.PurposeGame,
		Bound:    "生存服",
		NonLocal: true,
	})
	if err != nil {
		t.Fatalf("ImportTunnel: %v", err)
	}

	// N5：在 tunnel.autostart.set 联网核验期间，另一窗口并发把 Bound 改为「创造服」，开启 autoStart 后 Bound 必须保留为「创造服」
	mu.Lock()
	onTunnelsFetch = func() {
		if berr := tun.BindActive(imported.ID, "创造服", nil); berr != nil {
			t.Errorf("concurrent BindActive failed: %v", berr)
		}
	}
	mu.Unlock()
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": true,
	})); err != nil {
		t.Fatalf("tunnel.autostart.set failed: %v", err)
	}
	st, ok := findTunnelStatus(tun.List(), imported.ID)
	if !ok || !st.AutoStart || st.Bound != "创造服" {
		t.Fatalf("N5 failed: expected autoStart=true bound=创造服, got autoStart=%v bound=%q", st.AutoStart, st.Bound)
	}

	// 先关闭 autoStart 准备测试 S5
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": false,
	})); err != nil {
		t.Fatalf("reset autoStart=false failed: %v", err)
	}

	// S5-1：平台后台指向未登记敏感端口 3306 -> tunnel.update(autoStart=true) 必须回 403 且不保存
	mu.Lock()
	curPort = 3306
	mu.Unlock()
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": true,
	})); ops.CodeOf(err) != 403 {
		t.Fatalf("S5: tunnel.update(autoStart=true) with bad port expected 403, got %v", err)
	}
	if got, _ := findTunnelStatus(tun.List(), imported.ID); got.AutoStart {
		t.Fatalf("S5: rejected tunnel.update must not persist autoStart=true")
	}

	// S5-2：恢复合规端口 25565 -> tunnel.update(autoStart=true) 通过
	mu.Lock()
	curPort = 25565
	mu.Unlock()
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": true,
	})); err != nil {
		t.Fatalf("S5: valid tunnel.update(autoStart=true) failed: %v", err)
	}

	// S5-3：断开平台账户后，先关闭 autoStart，再经 tunnel.update(autoStart=true) 必须 fail-closed 回 403
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.autostart.set", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": false,
	})); err != nil {
		t.Fatal(err)
	}
	if err := acct.Disconnect(frpacct.NatFrp); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": true,
	})); ops.CodeOf(err) != 403 {
		t.Fatalf("S5: disconnected platform account tunnel.update(autoStart=true) expected 403, got %v", err)
	}
	if got, _ := findTunnelStatus(tun.List(), imported.ID); got.AutoStart {
		t.Fatalf("S5: disconnected account must not persist autoStart=true")
	}
}

// TestPR43R3Fix_TunnelUpdateVerifiesOnlyOnTargetChange 远程管理员修改一条已经跟随启动的平台隧道：
// 只改名字、或者 autoStart 本来就开着又传一次 true，不去平台核验（平台后台这时指向不合规端口也改得了名字）；
// 改了用途这类目标项时照旧核验，平台核不过回 403、不保存。
func TestPR43R3Fix_TunnelUpdateVerifiesOnlyOnTargetChange(t *testing.T) {
	forceLinuxPlatform(t)
	newCatalog(t)
	mgr := newTestMgrOnly(t)
	tun := tunnel.NewManager()
	if _, serr := secret.Seal("probe"); serr != nil {
		tun.SetSealer(func(s string) (string, error) {
			if s == "" {
				return "", nil
			}
			return "test-sealed:" + s, nil
		})
	}

	var mu sync.Mutex
	curPort := 25565
	tunnelFetches := 0
	httpCli := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			var payload string
			switch {
			case strings.HasSuffix(r.URL.Path, "/user/info"):
				payload = `{"id":1,"name":"tester","group":{"id":1,"name":"普通","tunnels":5},"tunnels":1}`
			case strings.HasSuffix(r.URL.Path, "/nodes"):
				payload = `{"1":{"id":1,"name":"测试节点","host":"node1.example.test","flag":0,"vip":0}}`
			case strings.HasSuffix(r.URL.Path, "/tunnels"):
				mu.Lock()
				tunnelFetches++
				port := curPort
				mu.Unlock()
				payload = fmt.Sprintf(`[{"id":9003,"name":"mc-r3fix","type":"tcp","node":1,"local_ip":"127.0.0.1","local_port":%d,"remote":"30003"}]`, port)
			default:
				return &http.Response{
					StatusCode: 404,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"code":404,"msg":"not found"}`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(payload)),
				Request:    r,
			}, nil
		}),
	}
	fetches := func() int {
		mu.Lock()
		defer mu.Unlock()
		return tunnelFetches
	}
	acct := frpacct.New(frpacct.Options{
		Keys:    &acctKeys{m: map[string]string{}},
		Tun:     tun,
		HTTP:    httpCli,
		WebPort: 27333,
	})
	t.Cleanup(acct.Close)

	reg := New(Env{Mgr: mgr, Tun: tun, Accounts: acct, Port: 27333})
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.79", SessionID: "s-r3fix", RemoteAdmin: true}

	if _, err := acct.ConnectNatFrp(ctx, "test-natfrp-key-r3fix", false); err != nil {
		t.Fatalf("ConnectNatFrp: %v", err)
	}
	imported, err := acct.ImportTunnel(ctx, frpacct.ImportRequest{
		Provider: frpacct.NatFrp,
		ProxyID:  "9003",
		Purpose:  tunnel.PurposeGame,
		Bound:    "生存服",
		NonLocal: true,
	})
	if err != nil {
		t.Fatalf("ImportTunnel: %v", err)
	}
	// 合规端口时打开跟随启动（从关改成开，要核验）
	before := fetches()
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "autoStart": true,
	})); err != nil {
		t.Fatalf("turning autoStart on failed: %v", err)
	}
	if fetches() == before {
		t.Fatalf("turning autoStart on must verify the tunnel on the platform")
	}

	// 平台后台这时改指向了未登记的端口
	mu.Lock()
	curPort = 3306
	mu.Unlock()

	// 只改名字：不核验，照常保存
	before = fetches()
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "name": "改过名字的隧道",
	})); err != nil {
		t.Fatalf("renaming an autoStart tunnel must not need platform verification, got %v", err)
	}
	if fetches() != before {
		t.Fatalf("renaming an autoStart tunnel must not contact the platform")
	}
	if st, _ := findTunnelStatus(tun.List(), imported.ID); st.Name != "改过名字的隧道" || !st.AutoStart {
		t.Fatalf("rename not saved: name=%q autoStart=%v", st.Name, st.AutoStart)
	}

	// autoStart 本来就开着，再传一次 true（界面编辑时会带上）：不核验
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "name": "再改一次", "autoStart": true,
	})); err != nil {
		t.Fatalf("autoStart already on, resending true must not need platform verification, got %v", err)
	}
	if fetches() != before {
		t.Fatalf("resending autoStart=true on an autoStart tunnel must not contact the platform")
	}

	// autoStart 开着、改了用途：照旧核验，核不过回 403、不保存
	if _, err := reg.Do(ctx, remoteAdmin, "tunnel.update", ops.ArgsOf(map[string]any{
		"id": imported.ID, "purpose": tunnel.PurposeVoice,
	})); ops.CodeOf(err) != 403 {
		t.Fatalf("changing purpose of an autoStart tunnel must verify and reject a bad platform port with 403, got %v", err)
	}
	if fetches() == before {
		t.Fatalf("changing purpose of an autoStart tunnel must contact the platform")
	}
	if st, _ := findTunnelStatus(tun.List(), imported.ID); st.Purpose == tunnel.PurposeVoice {
		t.Fatalf("rejected purpose change must not be saved")
	}
}
