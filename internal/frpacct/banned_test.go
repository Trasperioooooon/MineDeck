package frpacct

import (
	"context"
	"strings"
	"testing"
)

func TestBannedReason(t *testing.T) {
	for _, reason := range []string{"", "提示 " + fakeKey} {
		e := newEnv(t).connected()
		e.mu.Lock()
		e.nfTunnels[0]["status"] = 2
		e.nfTunnels[0]["status_reason"] = reason
		e.mu.Unlock()
		ctx := context.Background()
		rows, err := e.svc.PlatformTunnels(ctx, NatFrp, true)
		if err != nil || len(rows) == 0 {
			t.Fatal(err)
		}
		row := rows[0]
		if row.Banned == "" || (row.BannedReason == "") != (reason == "") || strings.Contains(row.BannedReason, fakeKey) {
			t.Fatal("封禁原因与状态不符")
		}
		_, err = e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: row.ProxyID})
		remote := e.svc.VerifyPlatformTunnelNonLocal(ctx, NatFrp, row.ProxyID, nil)
		if StatusCode(err) != 400 || StatusCode(remote) != 403 {
			t.Fatal(err, remote)
		}
		for _, failure := range []error{err, remote} {
			if strings.Count(failure.Error(), "封禁") != 1 || strings.HasSuffix(failure.Error(), "：") || !strings.Contains(failure.Error(), row.BannedReason) {
				t.Fatal(failure)
			}
		}
	}
}
