package frpacct

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// readOnlyTunnels tunnels.json 读得出来、写不进去（只读），隧道管理重新读一遍。
// POSIX 上原子改名受父目录写权限控制（目标文件 0444 仍可被 rename 替换），因此非 Windows 上收紧 app.Base 为 0555。
func readOnlyTunnels(t *testing.T) {
	t.Helper()
	p := filepath.Join(app.Base, "tunnels.json")
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if err := os.WriteFile(p, []byte(`{"seq":0,"tunnels":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "windows" {
		if err := os.Chmod(p, 0o444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
		return
	}
	if os.Geteuid() == 0 {
		t.Skip("root 用户忽略目录只读权限")
	}
	// 先确保主密钥已建好，后续 CreateTunnel 才能走到写 tunnels.json 报 SaveError 的那一关。
	if _, err := secret.Seal("seed"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(app.Base, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(app.Base, 0o755) })
}

func hasProxy(ts []PlatformTunnel, id string) bool {
	for _, t := range ts {
		if t.ProxyID == id {
			return true
		}
	}
	return false
}

// 平台上建好了、本机没存上：这家平台的缓存照样作废，马上去「已有隧道」里就看得到刚建的那条。
func TestCreateDropsCacheWhenNotStored(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	if _, err := e.svc.PlatformTunnels(ctx, NatFrp, false); err != nil { // 先缓存一份旧的
		t.Fatal(err)
	}
	readOnlyTunnels(t)
	e.svc.tun = tunnel.NewManager()
	_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565})
	op := onPlatform(t, err)
	ts, err := e.svc.PlatformTunnels(ctx, NatFrp, false)
	if err != nil || !hasProxy(ts, op.ProxyID) {
		t.Fatalf("「已有隧道」里应看得到刚建的 %s：%+v %v", op.ProxyID, ts, err)
	}
}

// 平台上删了、本机没删掉：缓存照样作废，「已有隧道」里不再有那条。
func TestDeleteDropsCacheWhenLocalFails(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	if ts, err := e.svc.PlatformTunnels(ctx, OpenFrp, false); err != nil || !hasProxy(ts, "204518") {
		t.Fatalf("%+v %v", ts, err)
	}
	readOnlyTunnels(t)
	var pd *PartialDeleteError
	if _, err := e.svc.DeleteWithPlatform(ctx, a.ID); !errors.As(err, &pd) {
		t.Fatalf("应是平台删了、本机没删掉：%v", err)
	}
	if ts, err := e.svc.PlatformTunnels(ctx, OpenFrp, false); err != nil || hasProxy(ts, "204518") {
		t.Fatalf("「已有隧道」里不该再有 204518：%+v %v", ts, err)
	}
}

// 同一条隧道连点两次「连平台一起删」：第二次回 409，只有一个请求走到平台。
func TestDeleteWithPlatformOneAtATime(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	release := e.hold("/frp/api/removeProxy")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.DeleteWithPlatform(ctx, a.ID)
		errc <- err
	}()
	e.waitArrived("/frp/api/removeProxy")
	_, err2 := e.svc.DeleteWithPlatform(ctx, a.ID)
	release()
	if err := <-errc; err != nil {
		t.Fatalf("第一次：%v", err)
	}
	if codeOf(err2) != 409 || !strings.Contains(err2.Error(), "删除") {
		t.Fatalf("第二次应回 409：%v", err2)
	}
	if n := e.hit("/frp/api/removeProxy"); n != 1 {
		t.Fatalf("removeProxy 发了 %d 次", n)
	}
}

// 新建：还没向平台发出新建请求时（这里是在取用户信息）调用方取消了，就停下、什么都不建。
func TestCreateCanceledBeforeWrite(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx, cancel := context.WithCancel(context.Background())
	release := e.hold("/v4/user/info")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565})
		errc <- err
	}()
	e.waitArrived("/v4/user/info")
	cancel()
	err := <-errc
	release()
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "已取消") {
		t.Fatalf("应报已取消：%v", err)
	}
	e.mu.Lock()
	n := len(e.nfBodies)
	e.mu.Unlock()
	if n != 0 || len(e.tun.List()) != 0 {
		t.Fatalf("取消了还建了：平台 %d 条，本机 %d 条", n, len(e.tun.List()))
	}
}

// 新建：新建请求已经发出去以后调用方取消了，这个请求和后面的存进本机照样做完。
func TestCreateNotCanceledAfterWrite(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx, cancel := context.WithCancel(context.Background())
	release := e.hold("/v4/tunnels")
	type res struct {
		st  tunnel.Status
		err error
	}
	rc := make(chan res, 1)
	go func() {
		st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565})
		rc <- res{st, err}
	}()
	e.waitArrived("/v4/tunnels")
	cancel()
	release()
	r := <-rc
	if r.err != nil || r.st.ProxyID == "" || len(e.tun.List()) != 1 {
		t.Fatalf("发出去以后应做完：%+v %v", r.st, r.err)
	}
}

// 导入、连平台一起删：向平台发出写请求（导入是存进本机）之前取消了，就停下，什么都不动。
func TestImportAndDeleteCanceledBeforeWrite(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx, cancel := context.WithCancel(context.Background())
	release := e.hold("/frp/api/getUserProxies")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
		errc <- err
	}()
	e.waitArrived("/frp/api/getUserProxies")
	cancel()
	err := <-errc
	release()
	if !errors.Is(err, context.Canceled) || len(e.tun.List()) != 0 {
		t.Fatalf("导入取消以后：%v，本机 %d 条", err, len(e.tun.List()))
	}

	a, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	release2 := e.hold("/frp/api/getUserProxies")
	go func() {
		_, err := e.svc.DeleteWithPlatform(ctx2, a.ID)
		errc <- err
	}()
	e.waitArrived("/frp/api/getUserProxies")
	cancel2()
	err = <-errc
	release2()
	if !errors.Is(err, context.Canceled) || e.hit("/frp/api/removeProxy") != 0 || len(e.tun.List()) != 1 {
		t.Fatalf("删除取消以后：%v，removeProxy %d 次，本机 %d 条", err, e.hit("/frp/api/removeProxy"), len(e.tun.List()))
	}
}

// 导入给了本地端口的，照新建那样查：是 MineDeck 自己的网页端口就拒绝，不会让人去平台把端口改成网页端口。
func TestImportLocalPortChecked(t *testing.T) {
	e := newEnv(t).connected()
	_, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: OpenFrp, ProxyID: "204518", LocalPort: 27333})
	if codeOf(err) != 400 || !strings.Contains(err.Error(), "网页端口") || strings.Contains(err.Error(), "改成") {
		t.Fatalf("%v", err)
	}
}

// 导入 OpenFrp 的隧道时用户密钥现取：缓存里的旧密钥不用。
func TestImportUsesFreshUserToken(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	if _, err := e.svc.Overview(ctx, OpenFrp, false); err != nil { // 用户信息进了缓存
		t.Fatal(err)
	}
	const fresh = "fake-openfrp-user-token-fresh002"
	e.mu.Lock()
	e.ofUser["token"] = fresh
	e.mu.Unlock()
	st, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	if got := storedCred(t, st.ID); got != fresh {
		t.Fatalf("存的应是现取的用户密钥：%q", got)
	}
}

// 新建隧道的名字：总长不超过 20，以字母开头，只用小写字母、数字、下划线；带本地端口和 4 位随机字符，语音的看得出是语音。
func TestTunnelNameShort(t *testing.T) {
	re := regexp.MustCompile(`^[a-z][a-z0-9_]*_[a-z2-9]{4}$`)
	for _, hint := range []string{"", "Survival 服", "2b2t Server", "____", strings.Repeat("abc", 20), "中文名", "_x_", "9"} {
		for _, port := range []int{1, 25565, 65535} {
			for _, purpose := range []string{tunnel.PurposeGame, tunnel.PurposeVoice} {
				n := tunnelName(hint, port, purpose)
				if len(n) > maxTunnelName || len(n) > 20 || !re.MatchString(n) || !strings.Contains(n, "_"+strconv.Itoa(port)+"_") ||
					(purpose == tunnel.PurposeVoice) != strings.Contains(n, "_voice_") {
					t.Errorf("%q %d %s → %q", hint, port, purpose, n)
				}
			}
		}
	}
	if n := tunnelName("Survival 服", 25565, tunnel.PurposeGame); !strings.HasPrefix(n, "survival_25565_") {
		t.Errorf("放得下的提示照原样：%q", n)
	}
}
