package diag

import (
	"slices"
	"testing"

	"minedeck/internal/modinfo"
)

func TestFabricNestedRequirementOrder(t *testing.T) {
	const host = " - Mod 'Sub' (sub) 1.0 requires version 1.21.6 or later of minecraft, but only the wrong version is present: 1.21.1!"
	const java = " - Mod 'Main' (main) 1.0 requires version 21 or later of java, but only the wrong version is present: 17!"
	const nestedJava = " - Mod 'Accel' (accel) 1.0 requires version 22 or later of java, but only the wrong version is present: 21!"
	const dep = " - Mod 'Sub' (sub) 1.0 requires version 1.2 of api, which is missing!"
	const conflict = " - Mod 'Main' (main) 1.0 is incompatible with version 1.21.1 of minecraft, but a matching version is present: 1.21.1!"
	main := modinfo.Mod{ID: "main", File: "main.jar"}
	sub := modinfo.Mod{ID: "sub", File: "sub.jar"}
	for _, tc := range []struct {
		name  string
		lines []string
		mods  []modinfo.Mod
		want  []string
	}{
		{"内嵌子模组", []string{host, java}, []modinfo.Mod{main}, []string{"java-version", "missing-deps"}},
		{"已禁用的独立副本", []string{host, java}, []modinfo.Mod{main, {ID: "sub", Disabled: true}}, []string{"java-version", "missing-deps"}},
		{"双加载器的 Fabric ID", []string{host, java}, []modinfo.Mod{{ID: "forge_id", ExtraAlso: []string{"sub"}}}, []string{"missing-deps", "java-version"}},
		{"独立模组冲突保留优先级", []string{host, conflict, java}, []modinfo.Mod{main}, []string{"incompatible-mods", "java-version", "missing-deps"}},
		{"仅日志", []string{host, java}, nil, []string{"java-version", "missing-deps"}},
		{"保留独立模组顺序", []string{host, java}, []modinfo.Mod{sub, main}, []string{"missing-deps", "java-version"}},
		{"要求 Java 的也是内嵌子模组", []string{host, nestedJava}, []modinfo.Mod{main}, []string{"missing-deps", "java-version"}},
		{"不隐藏子模组", []string{host}, []modinfo.Mod{main}, []string{"missing-deps"}},
		{"缺少前置仍优先", []string{host, dep, java}, []modinfo.Mod{main}, []string{"missing-deps", "java-version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Analyze(Input{Core: "fabric", Lines: tc.lines, Mods: tc.mods})
			if !slices.Equal(rulesOf(r), tc.want) || find(r, "missing-deps").Evidence[0] == "" {
				t.Fatalf("诊断顺序应为 %v，得到 %+v", tc.want, r)
			}
		})
	}
}
