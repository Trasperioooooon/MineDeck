package inst

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"minedeck/internal/mcsrc"
)

// 用真实的保存入口与列表排序并发运行。CreatedAt 的值虽然不变，整份 Settings
// 回写仍会覆盖排序比较器正在读取的内存，需在 -race 下检查。
func TestListDuringSettingsSave(t *testing.T) {
	for _, fail := range []bool{false, true} {
		label := "保存成功"
		if fail {
			label = "落盘失败"
		}
		t.Run(label, func(t *testing.T) {
			created := time.Unix(100, 0).UTC()
			current := &Instance{Dir: t.TempDir(), Settings: Settings{
				Name: "current", Core: mcsrc.CorePaper, MC: "1.21.1", CreatedAt: created,
				JavaPath: "java", LaunchTarget: "jar:server.jar", XmxMB: 1024, XmsMB: 512,
				ConsoleEncoding: "auto", ExtraJVM: []string{"-Xss1M"},
			}}
			before := current.SettingsSnapshot()
			newer := &Instance{Settings: Settings{Name: "newer", CreatedAt: created.Add(time.Second)}}
			older := &Instance{Settings: Settings{Name: "older", CreatedAt: created.Add(-time.Second)}}
			m := &Manager{insts: map[string]*Instance{"current": current, "newer": newer, "older": older}}
			if fail {
				if err := os.Mkdir(filepath.Join(current.Dir, "instance.json"), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			done := make(chan struct{})
			check := make(chan bool, 1)
			go func() {
				ok := true
				for {
					list := m.List()
					ok = ok && slices.Equal(list, []*Instance{newer, current, older})
					select {
					case <-done:
						check <- ok
						return
					default:
						runtime.Gosched()
					}
				}
			}()
			args := []string{"-Xss2M"}
			for n := 0; n < 10; n++ {
				_, err := m.UpdateSettingsWithResult("current", 2048+n, 1024, "utf-8", &args)
				if (err != nil) != fail {
					t.Errorf("保存结果与预期不符：%v", err)
					break
				}
			}
			close(done)
			if !<-check {
				t.Fatal("未按创建时间从新到旧返回原实例")
			}
			want := before
			if !fail {
				want.XmxMB, want.XmsMB = 2057, 1024
				want.ConsoleEncoding, want.ExtraJVM = "utf-8", args
			}
			if got := current.SettingsSnapshot(); !reflect.DeepEqual(got, want) {
				t.Fatalf("保存后的设置不符：%+v，预期 %+v", got, want)
			}
		})
	}
}
