package inst

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/java"
	"minedeck/internal/mcsrc"
)

// stubVelocity 让 Fill v3 有一个 ver 版本的 Velocity，要 Java need（0 = 查不到这个版本要什么）；别的地址一律不通。
func stubVelocity(t *testing.T, ver string, need int) {
	t.Helper()
	jar := bytes.Repeat([]byte("V"), 256*1024)
	sum := sha256.Sum256(jar)
	root := "https://fill.papermc.io/v3/projects/velocity/versions/" + ver
	replies := map[string][]byte{
		root + "/builds/latest": fmt.Appendf(nil, `{"id":59,"channel":"BETA","downloads":{"server:default":{"name":"velocity.jar","url":"https://fill-data.example/velocity.jar","size":%d,"checksums":{"sha256":%q}}}}`,
			len(jar), hex.EncodeToString(sum[:])),
		"https://fill-data.example/velocity.jar": jar,
	}
	if need > 0 {
		replies[root] = fmt.Appendf(nil, `{"version":{"id":%q,"java":{"version":{"minimum":%d}}},"builds":[59]}`, ver, need)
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
}

// 新建、接管 Velocity 都按这个版本要的 Java 准备和登记：Fill 说了算，问不到时 4.0 起按 25；3.x 照旧 21。
func TestProxyUsesJavaItsVersionNeeds(t *testing.T) {
	for _, c := range []struct {
		ver        string
		need, want int
	}{
		{"4.3.2-SNAPSHOT", 25, 25},
		{"4.8.0", 0, 25},
		{"3.4.0", 17, 21},
	} {
		t.Run(c.ver, func(t *testing.T) {
			m, user := adoptEnv(t)
			for _, major := range []int{21, 25} { // 装好的便携 Java：直接用，不下载
				p := java.Exe(major)
				writeTree(t, filepath.Dir(p), map[string]string{filepath.Base(p): "java"})
			}
			stubVelocity(t, c.ver, c.need)

			id, err := m.CreateAsync(CreateReq{Name: "新建的", Core: mcsrc.CoreVelocity, MC: c.ver})
			if err != nil {
				t.Fatal(err)
			}
			if sn := waitTask(t, m, id); sn.Err != "" {
				t.Fatalf("新建失败：%s\n%s", sn.Err, strings.Join(sn.Log, "\n"))
			}

			dir := filepath.Join(user, "proxy")
			writeTree(t, dir, map[string]string{"velocity.jar": "zip:" + manifestOf("com.velocitypowered.proxy.Velocity")})
			if log, err := adopt(t, m, AdoptReq{Dir: dir, Name: "接管的", Core: mcsrc.CoreVelocity, MC: c.ver, LaunchTarget: "jar:velocity.jar"}); err != nil {
				t.Fatalf("接管失败：%v\n%s", err, log)
			}

			for _, name := range []string{"新建的", "接管的"} {
				i, err := m.Get(name)
				if err != nil {
					t.Fatal(err)
				}
				if major, p := i.JavaSnapshot(); major != c.want || p != java.Exe(c.want) {
					t.Errorf("%s：Java %d %s，应为 %d", name, major, p, c.want)
				}
			}
		})
	}
}
