package catalog

import (
	"testing"

	"minedeck/internal/inst"
)

func TestCleanPropAllowsMOTDNewlineOnly(t *testing.T) {
	k, v := cleanProp(inst.KV{Key: "motd", Value: "第一行\r\n第二行"})
	if k != "motd" || v != "第一行\n第二行" {
		t.Fatalf("motd 应保留规整后的换行，实际 k=%q v=%q", k, v)
	}
	k2, v2 := cleanProp(inst.KV{Key: "server-port", Value: "25565\nenable-rcon=true"})
	if k2 != "server-port" || v2 != "25565 enable-rcon=true" {
		t.Fatalf("非 motd 键应继续将换行替换为空格，实际 k=%q v=%q", k2, v2)
	}
}
