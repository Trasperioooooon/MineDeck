package toolbox

import (
	"testing"

	"minedeck/internal/mcsrc"
)

// 写进 .mrpack 的 Forge 版本只留数字的那一段：老版本构建号后面的分支后缀，Modrinth 和别的启动器不认。
func TestCleanLoaderBuild(t *testing.T) {
	for _, c := range []struct {
		core            mcsrc.Core
		mc, build, want string
	}{
		{mcsrc.CoreForge, "1.7.10", "10.13.4.1614-1.7.10", "10.13.4.1614"},
		{mcsrc.CoreForge, "1.7.10", "1.7.10-10.13.4.1614-1.7.10", "10.13.4.1614"},
		{mcsrc.CoreForge, "1.10", "12.18.0.2000-1.10.0", "12.18.0.2000"},
		{mcsrc.CoreForge, "1.20.1", " 1.20.1-47.4.20 ", "47.4.20"},
		{mcsrc.CoreNeoForge, "1.21.4", "21.4.10-beta", "21.4.10-beta"}, // NeoForge 的 -beta 是版本号的一部分，不能去
		{mcsrc.CoreFabric, "1.21.1", "0.16.9", "0.16.9"},
	} {
		if got := cleanLoaderBuild(c.core, c.mc, c.build); got != c.want {
			t.Errorf("%s %s 的 %q 应是 %q，实际 %q", c.core, c.mc, c.build, c.want, got)
		}
	}
}
