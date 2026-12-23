package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// packJSON 一份交接包清单：核心、版本、构建号、启动方式，瘦身还是完整。
func packJSON(t *testing.T, core mcsrc.Core, mc, build, launch string, full bool) string {
	t.Helper()
	b, err := json.Marshal(Manifest{FormatVersion: 1, Mode: ModeHandover, Full: full,
		Core:     CoreRef{Core: core, MC: mc, Build: build},
		Instance: inst.Settings{Name: "A 的服", Core: core, MC: mc, Build: build, JavaMajor: 17, XmxMB: 2048, LaunchTarget: launch}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 瘦身交接包没写构建号的 Paper、Velocity 这类：下的是当时最新的，记下实际是哪个，以后才能按原样重新安装。
func TestSlimImportRecordsActualBuild(t *testing.T) {
	newEnv(t)
	jar := bytes.Repeat([]byte("V"), 256*1024) // 太小会被当成没下全
	sum := sha256.Sum256(jar)
	const root = "https://fill.papermc.io/v3/projects/velocity/versions/3.4.0"
	replies := map[string][]byte{
		root + "/builds/latest": fmt.Appendf(nil, `{"id":566,"downloads":{"server:default":{"name":"v-566.jar","url":"https://fill-data.example/v-566.jar","checksums":{"sha256":%q}}}}`,
			hex.EncodeToString(sum[:])),
		"https://fill-data.example/v-566.jar": jar,
	}
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, ok := replies[r.URL.String()]
		if !ok {
			return nil, fmt.Errorf("测试不应联网请求：%s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	m, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	pack := rawPack(t, packJSON(t, mcsrc.CoreVelocity, "3.4.0", "", "jar:server.jar", false), [][2]string{{"instance/velocity.toml", "x"}})
	id, err := ImportAsync(m, pack, ImportReq{Name: "代理"})
	if err != nil {
		t.Fatal(err)
	}
	snap, _, _, _ := waitTask(t, m, id)
	if snap.Err != "" {
		t.Fatalf("导入失败：%s\n%s", snap.Err, strings.Join(snap.Log, "\n"))
	}
	i, err := m.Get("代理")
	if err != nil {
		t.Fatal(err)
	}
	if s := i.SettingsSnapshot(); s.Build != "566" || inst.ReinstallBlock(s) != "" {
		t.Errorf("应记下实际装的构建 566：%q，%s", s.Build, inst.ReinstallBlock(s))
	}
	if log := strings.Join(snap.Log, "\n"); !strings.Contains(log, "交接包没有记录构建号，用最新的 566") {
		t.Errorf("任务日志应说明用的是哪个构建：%s", log)
	}
}

// 完整交接包里并排带着几个版本（换过构建的服务器）：导入以后启动的是清单里记的那个构建，不是按名字排的第一个；
// 清单里没有构建号、或者哪个都对不上时，照原来那台的启动方式指着的版本；还对不上就失败，不猜。
func TestFullImportPicksRecordedBuild(t *testing.T) {
	const forgeDir, neoDir = "libraries/net/minecraftforge/forge/", "libraries/net/neoforged/neoforge/"
	argsName, otherOS := "win_args.txt", "unix_args.txt"
	if runtime.GOOS != "windows" {
		argsName, otherOS = otherOS, argsName
	}
	for _, c := range []struct {
		name     string
		core     mcsrc.Core
		mc       string
		build    string
		launch   string   // 清单里原来那台的启动方式指着的版本文件夹（不带文件名）
		versions []string // 包里带着的版本文件夹
		want     string   // 应启动哪个；空串是应当失败
	}{
		{"换过构建，要的排在后面（以前取错）", mcsrc.CoreForge, "1.20.1", "47.4.29", forgeDir + "1.20.1-47.4.29",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, forgeDir + "1.20.1-47.4.29"},
		{"换过构建，要的排在前面", mcsrc.CoreForge, "1.20.1", "47.4.20", forgeDir + "1.20.1-47.4.20",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, forgeDir + "1.20.1-47.4.20"},
		{"NeoForge（以前取错）", mcsrc.CoreNeoForge, "1.21.1", "21.1.90", neoDir + "21.1.90",
			[]string{neoDir + "21.1.77", neoDir + "21.1.90"}, neoDir + "21.1.90"},
		{"清单里没有构建号：照原来的启动方式（以前取错）", mcsrc.CoreForge, "1.20.1", "", forgeDir + "1.20.1-47.4.29",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, forgeDir + "1.20.1-47.4.29"},
		{"构建号哪个都对不上：照原来的启动方式（以前取错）", mcsrc.CoreForge, "1.20.1", "47.4.9", forgeDir + "1.20.1-47.4.29",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, forgeDir + "1.20.1-47.4.29"},
		{"两样都对不上：失败，不猜", mcsrc.CoreForge, "1.20.1", "47.4.9", forgeDir + "1.20.1-47.4.9",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, ""},
		{"清单里两样都没有：失败，不猜", mcsrc.CoreForge, "1.20.1", "", "",
			[]string{forgeDir + "1.20.1-47.4.20", forgeDir + "1.20.1-47.4.29"}, ""},
		{"只有一个版本：就用它", mcsrc.CoreForge, "1.20.1", "47.4.9", forgeDir + "1.20.1-47.4.9",
			[]string{forgeDir + "1.20.1-47.4.29"}, forgeDir + "1.20.1-47.4.29"},
	} {
		t.Run(c.name, func(t *testing.T) {
			newEnv(t)
			m, err := inst.NewManager()
			if err != nil {
				t.Fatal(err)
			}
			files := [][2]string{{"instance/eula.txt", "eula=true\n"}, {"instance/server.properties", "server-port=25570\n"}}
			for _, v := range c.versions {
				files = append(files, [2]string{"instance/" + v + "/win_args.txt", "x"}, [2]string{"instance/" + v + "/unix_args.txt", "x"})
			}
			// 原来那台是另一种系统：启动方式里写的是那边的文件名，这边用这边的
			pack := rawPack(t, packJSON(t, c.core, c.mc, c.build, "args:"+c.launch+"/"+otherOS, true), files)
			id, err := ImportAsync(m, pack, ImportReq{Name: "接手服", EULA: true})
			if err != nil {
				t.Fatal(err)
			}
			snap, _, _, _ := waitTask(t, m, id)
			if c.want == "" {
				if !strings.Contains(snap.Err, "不确定该用哪一个") {
					t.Errorf("应失败并说明不确定用哪一个：%q", snap.Err)
				}
				if left := treeOf(t, app.ServersDir); len(left) != 0 {
					t.Errorf("失败后半成品应清干净：%v", left)
				}
				return
			}
			if snap.Err != "" {
				t.Fatalf("导入失败：%s", snap.Err)
			}
			i, err := m.Get("接手服")
			if err != nil {
				t.Fatal(err)
			}
			if want := "args:" + c.want + "/" + argsName; i.LaunchTarget != want {
				t.Errorf("启动方式应是 %s，实际 %s", want, i.LaunchTarget)
			}
			script, err := os.ReadFile(filepath.Join(i.Dir, transferRunScriptName()))
			if err != nil || !strings.Contains(string(script), filepath.FromSlash(c.want+"/"+argsName)) {
				t.Errorf("启动脚本应启动 %s：%v %s", c.want, err, script)
			}
		})
	}
}

// Forge / NeoForge 没有记下构建号时，瘦身模式的交接包下不了核心：导入前就拒绝，导出时也不让用瘦身模式，都指到完整模式。
func TestSlimPackNeedsLoaderBuild(t *testing.T) {
	e := newEnv(t)
	for name, c := range map[string]struct {
		core   mcsrc.Core
		mc     string
		launch string
	}{
		"Forge":    {mcsrc.CoreForge, "1.20.1", "args:libraries/net/minecraftforge/forge/1.20.1-47.4.29/win_args.txt"},
		"NeoForge": {mcsrc.CoreNeoForge, "1.21.1", "args:libraries/net/neoforged/neoforge/21.1.90/win_args.txt"},
	} {
		dir := filepath.Join(e.servers, strings.ToLower(name))
		s, _ := json.Marshal(inst.Settings{Name: name, Core: c.core, MC: c.mc, JavaMajor: 17, JavaPath: testJava17, XmxMB: 2048, LaunchTarget: c.launch})
		writeFile(t, filepath.Join(dir, "instance.json"), string(s))
	}
	m, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	before := treeOf(t, app.ServersDir)
	for _, i := range m.List() {
		if _, err := ExportAsync(m, ExportReq{Inst: i.Name}); err == nil || !strings.Contains(err.Error(), i.Name+" 构建号") || !strings.Contains(err.Error(), "完整模式") {
			t.Errorf("%s 没有构建号，瘦身导出应拒绝并指到完整模式：%v", i.Name, err)
		}
		for _, build := range []string{"", "latest"} {
			pack := rawPack(t, packJSON(t, i.Core, i.MC, build, i.LaunchTarget, false), [][2]string{{"instance/eula.txt", "eula=true\n"}})
			if _, err := ImportAsync(m, pack, ImportReq{Name: "接手服", EULA: true}); err == nil || !strings.Contains(err.Error(), i.Name+" 的构建号") || !strings.Contains(err.Error(), "完整模式") {
				t.Errorf("%s 构建号 %q，瘦身导入应拒绝并指到完整模式：%v", i.Name, build, err)
			}
		}
	}
	if len(m.List()) != 2 {
		t.Fatalf("前提：两台没有构建号的服务器都应加载出来：%v", m.List())
	}
	if got := treeOf(t, app.ServersDir); !slices.Equal(got, before) {
		t.Errorf("被拒绝时不该动文件夹：%v", got)
	}
}
