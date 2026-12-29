package catalog

import (
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"testing"
)

func TestAccountAccessMessage(t *testing.T) {
	reg, _ := newAccountCatalog(t)
	for _, linux := range []bool{false, true} {
		restore := SetForceLinuxPlatformForTest(linux)
		want := "network.service.account"
		if linux {
			want = "network.service.accountAdmin"
		}
		c := ops.Caller{Source: ops.SrcLAN}
		err := reg.Check(c, "account.nodes")
		if ops.CodeOf(err) != 403 || msg.FromError(err) == nil || msg.FromError(err).ID != want {
			t.Fatalf("%t %v", linux, err)
		}
		c.RemoteAdmin = true
		if err := reg.Check(c, "account.nodes"); err != nil {
			t.Fatal(err)
		}
		for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcGameChat, ops.SrcMCP} {
			err := reg.Check(ops.Caller{Source: src}, "account.nodes")
			if ops.CodeOf(err) != 403 || err.Error() != accountLocalMsg || msg.FromError(err) != nil {
				t.Fatal(src, err)
			}
		}
		restore()
	}
}
