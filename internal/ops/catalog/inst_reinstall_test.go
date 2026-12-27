package catalog

import (
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

func TestProxyReinstallPreviewRequiresRecordedBuildLabel(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	i, err := mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	i.Core, i.MC, i.JavaMajor, i.LaunchTarget = mcsrc.CoreVelocity, "3.4.0", 21, "jar:proxy.jar"
	ui := ops.Caller{Source: ops.SrcUI, Local: true}
	args := ops.ArgsOf(map[string]any{"inst": i.Name})
	for _, tc := range []struct{ build, target string }{
		{"", "velocity 3.4.0）"},
		{" LATEST ", "velocity 3.4.0）"},
		{"59", "velocity 3.4.0，构建 59）"},
	} {
		i.Build = tc.build
		plan, err := reg.Op("instance.core.reinstall").Preview(t.Context(), ui, args)
		if err != nil || !strings.Contains(plan.Summary, tc.target) {
			t.Errorf("记录为 %q 时预览应包含 %q：%+v，%v", tc.build, tc.target, plan, err)
		}
	}
}
