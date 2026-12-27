package mcsrc

import (
	"context"
	"runtime"
	"testing"
)

func TestCoreOtherRegistered(t *testing.T) {
	if !ValidCore(CoreOther) {
		t.Fatalf("CoreOther 未注册")
	}
	if KindOf(CoreOther) != KindGame {
		t.Fatalf("CoreOther 类别应为 game，实际 %q", KindOf(CoreOther))
	}
	var found *CoreInfo
	for _, c := range Cores() {
		if c.ID == CoreOther {
			cc := c
			found = &cc
			break
		}
	}
	if found == nil {
		t.Fatalf("Cores() 未列出 other")
	}
	if found.Name != "其他（按原样启动）" {
		t.Fatalf("CoreOther 显示名不符：%q", found.Name)
	}
	builds, err := ListBuilds(context.Background(), CoreOther, "1.20.1")
	if err != nil || len(builds) != 0 {
		t.Fatalf("CoreOther ListBuilds 应为空且无错，got=%v err=%v", builds, err)
	}
	if _, err := GenericArtifact(context.Background(), CoreOther, "1.20.1", ""); err == nil {
		t.Fatalf("CoreOther 不应支持 GenericArtifact")
	}
}

func TestVersionOrderAndMinJavaCached(t *testing.T) {
	// 注入内存清单快照，验证 1-based 顺序号与 MinJavaCached 离线推算
	old := maniSnap.Load()
	defer func() { maniSnap.Store(old) }()

	m := &manifest{
		Versions: []ManifestVersion{
			{ID: "26.1", Type: "release"},
			{ID: "1.21.4", Type: "release"},
			{ID: "1.20.5", Type: "release"},
			{ID: "1.20.4", Type: "release"},
			{ID: "1.18", Type: "release"},
			{ID: "1.17", Type: "release"},
			{ID: "1.16.5", Type: "release"},
		},
	}
	idx := indexVersions(m)
	maniSnap.Store(&idx)

	if got := VersionOrderCached("26.1"); got != 1 {
		t.Fatalf("26.1 order = %d, want 1", got)
	}
	if got := VersionOrderCached("1.21.4"); got != 2 {
		t.Fatalf("1.21.4 order = %d, want 2", got)
	}
	if got := VersionOrderCached("1.16.5"); got != 7 {
		t.Fatalf("1.16.5 order = %d, want 7", got)
	}
	if got := VersionOrderCached("not-in-manifest"); got != 0 {
		t.Fatalf("未知版本 order = %d, want 0", got)
	}

	java117 := 16
	if runtime.GOOS == "darwin" {
		java117 = 17
	}
	cases := []struct {
		core Core
		mc   string
		want int
	}{
		{CoreVelocity, "3.3.0", 21},
		{CoreVelocity, "4.0.0", 25},
		{CoreVelocity, "4.3.2-SNAPSHOT", 25},
		{CoreWaterfall, "1.20", 17},
		{CorePaper, "26.1", 25},
		{CorePaper, "1.21.4", 21},
		{CorePaper, "1.20.5", 21},
		{CorePaper, "1.20.4", 17},
		{CorePaper, "1.17", java117},
		{CoreForge, "1.16.5", 8},
		{CoreOther, "1.21.4", 21},
		// 不在清单里时走版本号兜底
		{CoreOther, "26.2", 25},
		{CoreOther, "1.21.1", 21},
		{CoreOther, "1.19.4", 17},
		{CoreOther, "1.12.2", 8},
	}
	for _, tc := range cases {
		if got := MinJavaCached(tc.core, tc.mc); got != tc.want {
			t.Errorf("MinJavaCached(%q, %q) = %d, want %d", tc.core, tc.mc, got, tc.want)
		}
	}
}
