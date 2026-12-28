package inst

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
)

func TestReinstallMissingProxyBuild(t *testing.T) {
	for _, tc := range []struct {
		name           string
		core           mcsrc.Core
		version, build string
		changed        bool
	}{
		{"Velocity 空记录", mcsrc.CoreVelocity, "3.4.0", "", false},
		{"Waterfall 仅有 latest", mcsrc.CoreWaterfall, "1.21", "latest", false},
		{"不是官方构建", mcsrc.CoreWaterfall, "1.21", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adoptEnv(t)
			asked := stubProxyFill(t, string(tc.core), tc.version, 17)
			java := putPortable(t, 21)
			jar := proxyFillJar(t)
			if tc.changed {
				jar = append(jar, 1)
			}
			m, i := reinstallManager(t, Settings{Name: "proxy", Core: tc.core, MC: tc.version, Build: tc.build, LaunchTarget: "jar:renamed.jar", JavaMajor: 21, JavaPath: java, XmxMB: 1024}, map[string]string{
				"renamed.jar": string(jar), "config.yml": "keep", "plugins/a.jar": "keep",
			})
			if err := m.saveInstance(i); err != nil {
				t.Fatal(err)
			}
			id, err := m.ReinstallCoreAsync(i.Name)
			if err != nil {
				t.Fatal(err)
			}
			sn := waitReinstall(t, m, id)
			saved, err := readSettings(i.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.changed {
				if sn.Err == "" || saved.Build != "" || i.Build != "" {
					t.Fatalf("不匹配时不应更换构建：%s %+v", sn.Err, saved)
				}
			} else if sn.Err != "" || saved.Build != "59" || i.Build != "59" || saved.LaunchTarget != "jar:renamed.jar" {
				t.Fatalf("没有按原构建重装并补齐记录：%s %+v", sn.Err, saved)
			}
			downloaded := false
			for _, u := range asked() {
				if strings.HasSuffix(u, ".jar") {
					downloaded = true
				}
				if strings.HasSuffix(u, "/latest") || (tc.changed && strings.HasSuffix(u, ".jar")) {
					t.Errorf("不应请求 %s", u)
				}
			}
			if !tc.changed && !downloaded {
				t.Fatalf("匹配原构建后应重新下载核心：%v", asked())
			}
			for file, want := range map[string]string{"renamed.jar": string(jar), "config.yml": "keep", "plugins/a.jar": "keep"} {
				if got, err := os.ReadFile(filepath.Join(i.Dir, file)); err != nil || string(got) != want {
					t.Fatalf("%s 意外改变：%v", file, err)
				}
			}
		})
	}
}

func TestReinstallProxyWithoutBuildOrJar(t *testing.T) {
	adoptEnv(t)
	asked := stubProxyFill(t, "velocity", "3.4.0", 17)
	m, i := reinstallManager(t, Settings{Name: "proxy", Core: mcsrc.CoreVelocity, MC: "3.4.0", Build: "latest", LaunchTarget: "jar:lost.jar", JavaMajor: 21, JavaPath: putPortable(t, 21)}, map[string]string{"velocity.toml": "keep"})
	if err := m.saveInstance(i); err != nil {
		t.Fatal(err)
	}
	before := serverTree(t, i.Dir)
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitReinstall(t, m, id); !strings.Contains(sn.Err, "构建号") || i.Build != "latest" {
		t.Fatalf("文件缺失时不能猜测构建：%+v", sn)
	}
	if got := serverTree(t, i.Dir); !maps.Equal(got, before) || len(asked()) != 0 {
		t.Fatalf("不应下载或修改服务器文件：%v，%v", asked(), got)
	}
}
