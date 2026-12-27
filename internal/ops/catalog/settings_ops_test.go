package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/java"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

func TestGlobalFrpsConfigOps(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("需要已接入凭据存储的平台")
	}
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 初始状态：config 里带 frpsAddr="", frpsPort=0, frpsTokenSet=false
	v, err := reg.Do(ctx, local, "app.info", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(v)
	if !strings.Contains(string(raw), `"frpsAddr":""`) || !strings.Contains(string(raw), `"frpsPort":0`) || !strings.Contains(string(raw), `"frpsTokenSet":false`) {
		t.Fatalf("app.info 缺少初始 frps 字段：%s", raw)
	}

	// 局域网不得修改自建 frps 设置
	for _, body := range []string{
		`{"frpsAddr":"frp.example.com","frpsPort":7000}`,
		`{"frpsToken":"secret"}`,
		`{"frpsTokenClear":true}`,
	} {
		if _, err := reg.Do(ctx, lan, "app.config.set", ops.Args(body)); err == nil || ops.CodeOf(err) != 403 {
			t.Fatalf("局域网调用 %s 应回 403，实际：%v", body, err)
		}
	}

	// 本机设置地址、端口与认证令牌
	res, err := reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":"[frp.example.com]","frpsPort":7000,"frpsToken":"my-secret-tok"}`))
	if err != nil {
		t.Fatalf("设置全局 frps 失败：%v", err)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"frpsAddr":"frp.example.com"`) || !strings.Contains(string(b), `"frpsPort":7000`) || !strings.Contains(string(b), `"frpsTokenSet":true`) {
		t.Fatalf("设置后回包不对：%s", b)
	}
	if strings.Contains(string(b), "my-secret-tok") {
		t.Fatalf("响应里不得出现令牌明文：%s", b)
	}
	if app.FrpsToken() != "my-secret-tok" {
		t.Fatalf("secrets.json 未保存令牌：%q", app.FrpsToken())
	}

	// frpsToken 传空串表示不修改令牌（与 cfApiKey 不同）
	if _, err := reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":"frp2.example.com","frpsPort":7001,"frpsToken":""}`)); err != nil {
		t.Fatalf("传空 frpsToken 修改地址失败：%v", err)
	}
	if app.FrpsToken() != "my-secret-tok" {
		t.Fatalf("frpsToken 传空串不应清除已保存令牌：%q", app.FrpsToken())
	}

	// frpsTokenClear=true 清除令牌
	res, err = reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsTokenClear":true}`))
	if err != nil {
		t.Fatalf("清除 frpsToken 失败：%v", err)
	}
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), `"frpsTokenSet":false`) || app.FrpsToken() != "" {
		t.Fatalf("清除后令牌应为空：%s token=%q", b, app.FrpsToken())
	}

	// 校验非法地址、端口、同时传清除与新令牌
	for _, bad := range []string{
		`{"frpsAddr":"https://frp.example.com","frpsPort":7000}`,
		`{"frpsAddr":"frp.example.com","frpsPort":70000}`,
		`{"frpsAddr":"frp.example.com","frpsPort":0}`,
		`{"frpsToken":"new","frpsTokenClear":true}`,
	} {
		if _, err := reg.Do(ctx, local, "app.config.set", ops.Args(bad)); err == nil {
			t.Errorf("非法参数 %s 应报错", bad)
		}
	}

	// 清空地址顺带清零端口
	res, err = reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":""}`))
	if err != nil {
		t.Fatalf("清空 frpsAddr 失败：%v", err)
	}
	if c := app.GetConfig(); c.FrpsAddr != "" || c.FrpsPort != 0 {
		t.Fatalf("清空后应归零：%+v", c)
	}
}

// 端口和令牌分两个文件保存。第二个文件写不进去时，重试前不能拿新服务端配旧令牌。
func TestGlobalFrpsSaveFailureKeepsPair(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("本用例使用本机密钥存储")
	}
	for _, tc := range []struct {
		name  string
		block string
		patch string
	}{
		{"更换令牌失败", "secrets.json.tmp", `"frpsToken":"next-test-value"`},
		{"清除令牌失败", "secrets.json.tmp", `"frpsTokenClear":true`},
		{"保存地址失败", "config.json", `"frpsToken":"next-test-value"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, _ := newCatalog(t)
			save := func(body string) error {
				_, err := reg.Do(t.Context(), ops.Caller{Source: ops.SrcUI, Local: true}, "app.config.set", ops.Args(body))
				return err
			}
			if err := save(`{"frpsAddr":"old.example.com","frpsPort":7000,"frpsToken":"previous-test-value"}`); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(app.Base, tc.block)
			if tc.block == "config.json" {
				if err := os.Rename(path, path+".previous"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := save(`{"frpsAddr":"new.example.com","frpsPort":7001,` + tc.patch + `}`); err == nil || ops.CodeOf(err) != 500 {
				t.Errorf("写入失败应返回 500：%v", err)
			}
			if c := app.GetConfig(); c.FrpsAddr != "old.example.com" || c.FrpsPort != 7000 || app.FrpsToken() != "previous-test-value" {
				t.Error("写入失败后服务端和令牌应保留原值")
			}
			if tc.block != "config.json" {
				raw, err := os.ReadFile(app.ConfigFile())
				var disk app.Config
				if err != nil || json.Unmarshal(raw, &disk) != nil || disk.FrpsAddr != "old.example.com" || disk.FrpsPort != 7000 {
					t.Error("令牌保存失败后磁盘上的配置仍应指向原服务端")
				}
			}
		})
	}
}

func TestStage5TaskRetryOpAndRestart(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Local: true}

	// 1. 不存在的任务 404
	if _, err := reg.Do(ctx, local, "task.retry", ops.Args(`{"id":"t999"}`)); ops.CodeOf(err) != 404 {
		t.Fatalf("不存在的任务应回 404，实际：%v", err)
	}

	// 2. 不可重试的换地图任务失败后 409
	wt, _ := mgr.Tasks.New("导入地图到 生存服", []string{"核对地图"})
	wt.SetKind("world")
	wt.Fail(errors.New("存档无效"))
	if _, err := reg.Do(ctx, local, "task.retry", ops.ArgsOf(map[string]string{"id": wt.ID()})); ops.CodeOf(err) != 409 {
		t.Fatalf("换地图失败任务不可重试应回 409，实际：%v", err)
	}

	// 3. instance.java.set 首次下载失败，重启后仍可一键重试并成功
	oldEnsure := ensureJava
	t.Cleanup(func() { ensureJava = oldEnsure })
	failFirst := true
	fakeExe := java.Exe(17)
	ensureJava = func(_ context.Context, major int, _ func(string, ...any), _ dl.Progress, _ java.SwitchFunc) (string, error) {
		if failFirst {
			return "", errors.New("模拟下载超时")
		}
		if err := os.MkdirAll(filepath.Dir(fakeExe), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(fakeExe, []byte("fake-java"), 0o644); err != nil {
			return "", err
		}
		return fakeExe, nil
	}

	v, err := reg.Do(ctx, local, "instance.java.set", ops.Args(`{"inst":"生存服","major":17}`))
	if err != nil {
		t.Fatalf("发起换 Java 失败：%v", err)
	}
	t1ID := v.(map[string]string)["taskId"]
	waitEnded := func(m *tasks.Manager, id string) tasks.Snapshot {
		t.Helper()
		// 这个文件里等任务结束的几处都最多等 30 秒：结束了马上往下走，机器很忙时 3 秒不够（12-06 本机压着 CPU 跑时挂过）
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if tk := m.Get(id); tk != nil {
				if sn := tk.Snapshot(); sn.Ended {
					return sn
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("等待任务 %s 结束超时", id)
		return tasks.Snapshot{}
	}
	sn1 := waitEnded(mgr.Tasks, t1ID)
	if sn1.Err == "" || !sn1.CanRetry {
		t.Fatalf("首次失败任务应可重试：%+v", sn1)
	}

	// 模拟程序重启：重新创建 inst.Manager 和 catalog
	mgr2, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	reg2 := New(Env{Mgr: mgr2, Tun: tunnel.NewManager(), Port: 27333})

	gotV, err := reg2.Do(ctx, local, "task.get", ops.ArgsOf(map[string]string{"id": t1ID}))
	if err != nil {
		t.Fatalf("重启后查不到失败任务：%v", err)
	}
	if sn := gotV.(tasks.Snapshot); !sn.CanRetry {
		t.Fatalf("重启后快照应仍带 canRetry=true：%+v", sn)
	}

	failFirst = false
	retryV, err := reg2.Do(ctx, local, "task.retry", ops.ArgsOf(map[string]string{"id": t1ID}))
	if err != nil {
		t.Fatalf("重启后重试失败：%v", err)
	}
	t2ID := retryV.(map[string]string)["taskId"]
	if t2ID == "" || t2ID == t1ID {
		t.Fatalf("重试应生成新任务编号：t1=%s t2=%s", t1ID, t2ID)
	}
	sn2 := waitEnded(mgr2.Tasks, t2ID)
	if sn2.Err != "" || sn2.CanRetry {
		t.Fatalf("重试任务应成功且不可再重试：%+v", sn2)
	}
	// 旧失败任务已消费，再次重试应 409
	if _, err := reg2.Do(ctx, local, "task.retry", ops.ArgsOf(map[string]string{"id": t1ID})); ops.CodeOf(err) != 409 {
		t.Fatalf("已重试过的旧任务再试应回 409，实际：%v", err)
	}
}

// 导入整合包失败以后的「重试」回放的是 instance.import，它和两步导入一样仅本机：局域网里重试回 403，
// 这条任务和存着的压缩包都还在，回到本机照样能重试。
func TestRetryImportLocalOnly(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := context.Background()
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}
	jar := makeStage3JarBytes(t, map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\nMain-Class: com.velocitypowered.proxy.Velocity\nImplementation-Version: 3.4.0\n"),
	})
	zip := writeNamedZip(t, filepath.Join(app.CacheDir, "import", "retry.zip"), map[string][]byte{
		"velocity.jar": jar, "velocity.toml": []byte("bind = \"0.0.0.0:25565\"\n"),
	})
	args := ops.ArgsOf(map[string]any{"file": zip, "fileName": "retry.zip", "name": "重试导入", "port": 25633})
	if _, err := reg.Do(ctx, lan, "instance.import", args); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网直接调用应回 403，实际：%v", err)
	}
	if _, err := os.Stat(zip); err != nil {
		t.Fatalf("被拒的调用不该动上传文件：%v", err)
	}

	failed, _ := mgr.Tasks.New("导入整合包 重试导入", []string{"解压"})
	stash, err := mgr.Tasks.StashUpload(zip)
	if err != nil {
		t.Fatal(err)
	}
	mgr.Tasks.SetRetry(failed.ID(), tasks.RetrySpec{Op: "instance.import", Args: json.RawMessage(args), StashFile: stash, RestoreRel: "import/retry.zip", Persist: true})
	failed.Fail(errors.New("下载失败"))
	id := ops.ArgsOf(map[string]string{"id": failed.ID()})
	if _, err := reg.Do(ctx, lan, "task.retry", id); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网重试应回 403，实际：%v", err)
	}
	if sn := failed.Snapshot(); !sn.CanRetry {
		t.Fatalf("被拒以后应还能重试：%+v", sn)
	}
	v, err := reg.Do(ctx, ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}, "task.retry", id)
	if err != nil {
		t.Fatalf("本机重试：%v", err)
	}
	again := mgr.Tasks.Get(v.(map[string]string)["taskId"])
	if again == nil || again.ID() == failed.ID() {
		t.Fatalf("本机重试应新建一条导入任务：%v", v)
	}
	// 测试里不连外网，任务会停在下载 Java；只要等它结束（临时文件夹才删得掉），成不成不在这里查
	for deadline := time.Now().Add(30 * time.Second); !again.Snapshot().Ended; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("等待导入任务结束超时")
		}
	}
}

func TestStage5JavaCheckAndRedownloadOps(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 局域网即使发空体也必须先被 403 拦下
	if _, err := reg.Do(ctx, lan, "java.check", ops.Args(`{}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网调用 java.check 应回 403，实际：%v", err)
	}
	if _, err := reg.Do(ctx, lan, "java.redownload", ops.Args(`{}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("局域网调用 java.redownload 应回 403，实际：%v", err)
	}

	// 本机缺参回 400
	if _, err := reg.Do(ctx, local, "java.check", ops.Args(`{}`)); ops.CodeOf(err) != 400 {
		t.Fatalf("缺少 path 应回 400，实际：%v", err)
	}
	if _, err := reg.Do(ctx, local, "java.redownload", ops.Args(`{"major":7}`)); ops.CodeOf(err) != 400 {
		t.Fatalf("越界 major 应回 400，实际：%v", err)
	}

	// java.check 调 checkKnownJava
	oldCheck := checkKnownJava
	t.Cleanup(func() { checkKnownJava = oldCheck })
	checkKnownJava = func(_ context.Context, p string) (java.CheckResponse, error) {
		return java.CheckResponse{OK: true, Major: 17}, nil
	}
	v, err := reg.Do(ctx, local, "java.check", ops.Args(`{"path":"D:\\MineDeck\\runtimes\\java-17\\bin\\java.exe"}`))
	if err != nil {
		t.Fatalf("java.check 失败：%v", err)
	}
	if r := v.(java.CheckResponse); !r.OK || r.Major != 17 {
		t.Fatalf("java.check 回包不对：%+v", r)
	}

	// java.redownload 走后台任务且支持 C2 重试
	oldRedl := redownloadJava
	t.Cleanup(func() { redownloadJava = oldRedl })
	failOnce := true
	redownloadJava = func(_ context.Context, major int, _ func(string) error, onCheck func(), _ func(string, ...any), _ dl.Progress, onSwitch java.SwitchFunc) error {
		if onSwitch == nil {
			return errors.New("没有接上换线路的提示")
		}
		if failOnce {
			return errors.New("网络超时")
		}
		if onCheck != nil {
			onCheck()
		}
		return nil
	}
	rv, err := reg.Do(ctx, local, "java.redownload", ops.Args(`{"major":17}`))
	if err != nil {
		t.Fatalf("java.redownload 失败：%v", err)
	}
	tid := rv.(map[string]string)["taskId"]
	deadline := time.Now().Add(30 * time.Second)
	var sn tasks.Snapshot
	for time.Now().Before(deadline) {
		if tk := mgr.Tasks.Get(tid); tk != nil {
			if sn = tk.Snapshot(); sn.Ended {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sn.Ended || sn.Kind != "java" || sn.Err == "" || !sn.CanRetry {
		t.Fatalf("首次重新下载失败应支持重试：%+v", sn)
	}
	failOnce = false
	rv2, err := reg.Do(ctx, local, "task.retry", ops.ArgsOf(map[string]string{"id": tid}))
	if err != nil {
		t.Fatalf("重试重新下载失败：%v", err)
	}
	tid2 := rv2.(map[string]string)["taskId"]
	deadline = time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if tk := mgr.Tasks.Get(tid2); tk != nil {
			if sn = tk.Snapshot(); sn.Ended {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sn.Ended || sn.Err != "" {
		t.Fatalf("重试重新下载应成功：%+v", sn)
	}
}
