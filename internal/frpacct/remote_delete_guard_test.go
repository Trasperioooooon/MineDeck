package frpacct

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/tunnel"
)

// 请求已送达平台后，调用方取消也要等删除结束。这期间整条替换和只换平台都不能绕过编号占用。
func TestDeleteOnPlatformAfterSend(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	other, err := e.tun.Add(tunnel.Tunnel{Provider: NatFrp, ProxyID: "204518", Name: "另一家", Credential: fakeKey})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const path = "/frp/api/removeProxy"
	release := e.hold(path)
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.DeleteOnPlatform(ctx, OpenFrp, "204518", "")
		done <- err
	}()
	e.waitArrived(path)
	cancel()
	replacement := tunnel.Tunnel{Provider: OpenFrp, ProxyID: " 0204518 ", Name: other.Name, Credential: fakeToken}
	patch := tunnel.Patch{Provider: &replacement.Provider, Credential: &replacement.Credential}
	for _, err := range []error{
		e.tun.Update(other.ID, replacement),
		e.tun.PatchOpt(other.ID, patch, tunnel.UpdateOpts{}),
	} {
		if err == nil || !strings.Contains(err.Error(), "正在从平台删除") {
			t.Errorf("占用中的平台编号应拒绝写入：%v", err)
		}
	}
	release()
	if err := <-done; err != nil {
		t.Fatalf("发出后不应随调用方取消：%v", err)
	}
	if err := e.tun.Update(other.ID, replacement); err != nil {
		t.Fatalf("请求结束后应释放编号：%v", err)
	}
}

func TestDeleteOnPlatformDisconnectedMark(t *testing.T) {
	e := newEnv(t).connected()
	mark := e.platformList(t, NatFrp).Account
	if err := e.svc.Disconnect(NatFrp); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, del := e.svc.DeleteOnPlatform(ctx, NatFrp, "778899", mark)
	_, imp := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899", Account: mark})
	for _, err := range []error{del, imp} {
		if codeOf(err) != 409 || !strings.Contains(err.Error(), "被断开或更换") {
			t.Errorf("断开后仍需核对传入的账户标记：%v", err)
		}
	}
}

// 同一份持久化凭据在新服务中的标记也必须改变，重启前的页面不能复用旧标记。
func TestAccountMarkAfterRestart(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	old := e.platformList(t, NatFrp).Account
	next := New(Options{Keys: e.keys, Tun: e.tun, HTTP: e.client()})
	defer next.Close()
	if _, err := next.DeleteOnPlatform(ctx, NatFrp, "778899", old); codeOf(err) != 409 {
		t.Fatalf("重启后应拒绝旧标记：%v", err)
	}
	ov, err := next.Overview(ctx, NatFrp, false)
	if err != nil || ov.Account == "" || ov.Account == old {
		t.Fatalf("重启后未获得新标记：%v", err)
	}
}

type afterReserve struct {
	*tunnel.Manager
	after func()
}

func (m afterReserve) ReserveProxyDelete(provider string, id int) (func(), error) {
	release, err := m.Manager.ReserveProxyDelete(provider, id)
	if err == nil {
		m.after()
	}
	return release, err
}

// 即使在管理器检查并占用编号的过程中才断开或取消，也不能发出删除请求。
func TestDeleteOnPlatformRechecksAfterReservation(t *testing.T) {
	for _, action := range []string{"断开", "取消"} {
		t.Run(action, func(t *testing.T) {
			e := newEnv(t).connected()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.svc.tun = afterReserve{e.tun, func() {
				if action == "断开" {
					if err := e.svc.Disconnect(NatFrp); err != nil {
						t.Fatal(err)
					}
				} else {
					cancel()
				}
			}}
			if _, err := e.svc.DeleteOnPlatform(ctx, NatFrp, "778899", ""); err == nil || e.hit("/v4/tunnel/delete") != 0 {
				t.Fatalf("不得继续删除：%v", err)
			}
			if err := e.tun.CheckProxyDelete(NatFrp, 778899); err != nil {
				t.Fatalf("未释放编号：%v", err)
			}
		})
	}
}
