package modcart

import (
	"encoding/json"
	"testing"
)

func TestHitIncludesClientSide(t *testing.T) {
	raw := `{"project_id":"abc","slug":"lithium","title":"Lithium","description":"opt","downloads":1000,"server_side":"required","client_side":"unsupported"}`
	var h Hit
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatal(err)
	}
	if h.ClientSide != "unsupported" || h.ServerSide != "required" {
		t.Fatalf("client_side/server_side 解析不对：got=%#v", h)
	}
	out, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["client_side"] != "unsupported" {
		t.Fatalf("序列化结果缺少 client_side：%s", string(out))
	}
}
