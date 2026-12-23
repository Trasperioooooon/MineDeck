package inst

import (
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
)

func TestCoreOtherGuards(t *testing.T) {
	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateAsync(CreateReq{
		Name: "other-new", Core: mcsrc.CoreOther, MC: "1.20.1", EULA: true,
	}); err == nil {
		t.Fatalf("从零新建不应允许 CoreOther")
	}

	pack := &modpack.Pack{Format: "mrpack", Core: mcsrc.CoreOther, MC: "1.20.1"}
	if _, err := m.ImportModpackAsync(pack, CreateReq{Name: "other-mp", EULA: true}, ""); err == nil {
		t.Fatalf("整合包导入不应允许 CoreOther")
	}

	// log4j 迁移应跳过 CoreOther
	fix, xml := log4jFixOf(Settings{Core: mcsrc.CoreOther, MC: "1.16.5"}, log4jJarView{quiet: true})
	if fix != log4jFixNone || xml != "" {
		t.Fatalf("CoreOther 不应注入 log4j 配置：fix=%v xml=%q", fix, xml)
	}
}
