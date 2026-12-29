package java

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
	"minedeck/internal/tasks"
)

func TestFallbackMessageUsesFirstURL(t *testing.T) {
	why := msg.New("runtime.unreachable", nil, "Adoptium 的接口连不上")
	for _, tc := range []struct{ first, id string }{{mojangRuntimeAll, "runtime.fallback"}, {"mirror", "runtime.fallbackMirror"}} {
		m := mojangFallback(why, tc.first)
		tk, _ := tasks.NewManager().New("test", nil)
		tk.Logf("%s", m)
		sn := tk.WebSnapshot()
		if sn.LogMeta[0].Msg.ID != tc.id || sn.Log[0] != m.Text || tk.Snapshot().Log[0] != "Adoptium 的接口连不上，改用 Mojang 官方运行时（BMCLAPI 镜像）" {
			t.Fatal(sn)
		}
	}
}
func TestRuntimeFailureMessages(t *testing.T) {
	runtimesIn(t)
	touch(t, Exe(21))
	touch(t, filepath.Join(incompleteMark(21), "keep"))
	_, err := finalize(21)
	var pe *os.PathError
	if !errors.As(err, &pe) || IsInstalled(21) {
		t.Fatal(err)
	}
	hint := errhint.FromError(err)
	m := msg.Hint(err, hint)
	if m == nil || m.ID != "runtime.markerHint" || !strings.Contains(m.Text, "重新安装") || !strings.Contains(msg.Text(err), "重新安装") || hint != javaMarkCleanHint {
		t.Fatal(hint, m)
	}
	tk, _ := tasks.NewManager().New("test", nil)
	tk.Fail(err)
	if tk.WebSnapshot().ErrHint != m.Text || tk.Snapshot().ErrHint != hint {
		t.Fatal("任务提示不符")
	}
	_, err = sanitizeTarPath("a/../b")
	if err == nil || err.Error() != "tar.gz 内含越界路径: a/../b" || msg.FromError(err).ID != "runtime.tar.traversal" || !strings.Contains(msg.Text(err), "..") {
		t.Fatal(err)
	}
}
