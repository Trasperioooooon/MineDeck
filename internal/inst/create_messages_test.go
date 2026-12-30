package inst

import (
	"path/filepath"
	"testing"

	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
)

func TestCreateHybridPathMessage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "游戏")
	dir := filepath.Join(root, "demo")
	for _, core := range []mcsrc.Core{mcsrc.CoreMohist, mcsrc.CoreBanner} {
		_, err := new(Manager).reserveInstanceDir(&CreateReq{Name: "demo", Core: core, Root: root})
		m := msg.FromError(err)
		want := "Mohist / Taiyitist（原 Banner）与非英文路径不兼容，请把存放文件夹设为纯英文路径（当前将创建于：" + dir + "）"
		if m == nil || m.ID != "versions.hybridPath" || m.Args["path"] != dir || m.Text != want || err.Error() != want {
			t.Errorf("%s：错误 %v，消息 %#v", core, err, m)
		}
	}
}
