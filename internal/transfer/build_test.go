package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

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
