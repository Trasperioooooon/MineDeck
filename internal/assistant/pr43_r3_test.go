package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// TestPR43R3_M5c_StatusCanManageAndAllowed 验证 M5c(Go)：
// GET /api/assistant 对应的 Status 新增 canManage 字段（local || remoteAdmin），
// 同时严格保持 allowed = enabled && (local || lan) 与 allowView 的既有权限边界不变。
func TestPR43R3_M5c_StatusCanManageAndAllowed(t *testing.T) {
	f := newFixture(t)

	localCaller := ops.Caller{Source: ops.SrcUI, Local: true}
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.10", SessionID: "s-rem", RemoteAdmin: true}
	plainLAN := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.23"}

	// 关闭「局域网可用 AI 助手」开关
	if err := f.svc.SetLANAssistant(false); err != nil {
		t.Fatal(err)
	}

	stLocal := f.as.Status(localCaller)
	if !stLocal.Local || !stLocal.CanManage || !stLocal.Allowed || stLocal.LAN {
		t.Fatalf("local status unexpected: %+v", stLocal)
	}

	stRemOff := f.as.Status(remoteAdmin)
	if stRemOff.Local || !stRemOff.CanManage || stRemOff.Allowed || stRemOff.LAN {
		t.Fatalf("remoteAdmin with lan=false expected local=false canManage=true allowed=false lan=false, got %+v", stRemOff)
	}
	raw, err := json.Marshal(stRemOff)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"canManage":true`) {
		t.Fatalf("Status JSON missing canManage:true: %s", string(raw))
	}
	// allowView 规矩不变：lan=false 时远程管理员仍不能访问助手会话
	if _, err := f.as.List(remoteAdmin); ops.CodeOf(err) != 403 {
		t.Fatalf("remoteAdmin List with lan=false must stay 403, got %v", err)
	}

	stPlainOff := f.as.Status(plainLAN)
	if stPlainOff.Local || stPlainOff.CanManage || stPlainOff.Allowed {
		t.Fatalf("plainLAN with lan=false expected local=false canManage=false allowed=false, got %+v", stPlainOff)
	}

	// 开启「局域网可用 AI 助手」开关后：remoteAdmin 与 plainLAN 的 allowed 为 true，但仅 remoteAdmin 的 canManage 为 true
	if err := f.svc.SetLANAssistant(true); err != nil {
		t.Fatal(err)
	}
	stRemOn := f.as.Status(remoteAdmin)
	if stRemOn.Local || !stRemOn.CanManage || !stRemOn.Allowed || !stRemOn.LAN {
		t.Fatalf("remoteAdmin with lan=true unexpected: %+v", stRemOn)
	}
	stPlainOn := f.as.Status(plainLAN)
	if stPlainOn.Local || stPlainOn.CanManage || !stPlainOn.Allowed || !stPlainOn.LAN {
		t.Fatalf("plainLAN with lan=true unexpected: %+v", stPlainOn)
	}
}
