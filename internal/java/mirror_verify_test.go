package java

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/msg"
)

func useJavaPlatform(t *testing.T, goos, goarch string) {
	t.Helper()
	old := javaPlat
	javaPlat = javaPlatform{goos, goarch}
	t.Cleanup(func() { javaPlat = old })
}

func makeJREZipBytes(t *testing.T, marker string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range []struct{ name, body string }{
		{"jdk-17.0.14+7-jre/bin/" + javaPlat.exeName(), "jvm-" + marker},
		{"jdk-17.0.14+7-jre/lib/modules", strings.Repeat(marker, 1024)},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestJavaZipLessComparesVersionThenBuild(t *testing.T) {
	const p = "OpenJDK17U-jre_x64_windows_hotspot_"
	const lp = "OpenJDK17U-jre_x64_linux_hotspot_"
	cases := []struct{ older, newer string }{
		{p + "17.0.9_9.zip", p + "17.0.14_7.zip"},
		{p + "17.0.21_9.zip", p + "17.0.21.1_2.zip"}, // 第四段的 .1 比构建号 9 要紧
		{"OpenJDK21U-jre_x64_windows_hotspot_21_35.zip", "OpenJDK21U-jre_x64_windows_hotspot_21.0.5_11.zip"},
		{p + "17.0.14_7.zip", p + "17.0.14_9.zip"},
		{"OpenJDK8U-jre_x64_windows_hotspot_8u92b14.zip", "OpenJDK8U-jre_x64_windows_hotspot_8u442b06.zip"},
		{"OpenJDK8U-jre_x64_windows_hotspot_8u442b06.zip", "OpenJDK8U-jre_x64_windows_hotspot_8u442b07.zip"},
		{"bellsoft-jre17.0.2.zip", "bellsoft-jre17.0.14.zip"}, // 没有 hotspot_ 的名字不能切在前缀的 b 上
		{lp + "17.0.9_9.tar.gz", lp + "17.0.21.1_2.tar.gz"},
		{lp + "17.0.21_9.tar.gz", lp + "17.0.21.1_2.tar.gz"},
		{"OpenJDK8U-jre_aarch64_linux_hotspot_8u442b06.tar.gz", "OpenJDK8U-jre_aarch64_linux_hotspot_8u514b01.tar.gz"},
		{"OpenJDK21U-jre_aarch64_linux_hotspot_21_35.tgz", "OpenJDK21U-jre_aarch64_linux_hotspot_21.0.5_11.tgz"},
	}
	for _, c := range cases {
		if !javaZipLess(c.older, c.newer) || javaZipLess(c.newer, c.older) {
			t.Errorf("应判 %s 比 %s 旧", c.older, c.newer)
		}
	}
	if !safeJavaArchiveName("OpenJDK21U-jre_aarch64_linux_hotspot_21.0.13.1_2.tar.gz", ".tar.gz") {
		t.Error("合法 tar.gz 文件名应通过校验")
	}
	for _, bad := range []string{".tar.gz", "a/b.tar.gz", `a\b.tar.gz`, "evil.zip", "COM1.tar.gz"} {
		if safeJavaArchiveName(bad, ".tar.gz") {
			t.Errorf("非法 tar.gz 文件名不应通过：%q", bad)
		}
	}
}

// dialLog offlineNet 记下的拨号：拨过哪些主机（本机的 httptest 服务不算）。
type dialLog struct {
	mu    sync.Mutex
	hosts []string
}

func (d *dialLog) add(host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hosts = append(d.hosts, host)
}

func (d *dialLog) count(host string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, h := range d.hosts {
		if h == host {
			n++
		}
	}
	return n
}

// offlineNet 把 dl.Client 换成拨号可控的客户端：本机的 httptest 服务照常连；hang 里的主机像被墙的地址一样挂住，
// 等到这一问的时限；别的主机一律当连接被拒。测试里不会连到外面去。
func offlineNet(t *testing.T, hang ...string) *dialLog {
	t.Helper()
	log := &dialLog{}
	stop := make(chan struct{})
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		if host == "127.0.0.1" {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		log.add(host)
		if slices.Contains(hang, host) {
			select {
			case <-ctx.Done():
			case <-stop:
			}
			return nil, &net.OpError{Op: "dial", Net: network, Err: os.ErrDeadlineExceeded}
		}
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
	}
	old := dl.Client
	dl.Client = &http.Client{Transport: &http.Transport{DialContext: dial}}
	t.Cleanup(func() { close(stop); dl.Client = old })
	return log
}

// sourcesIn 下载源设成 source（auto / official），缓存放进临时目录；用完改回 auto。
func sourcesIn(t *testing.T, source string) {
	t.Helper()
	runtimesIn(t)
	oldCache, oldBase := app.CacheDir, app.Base
	app.CacheDir = filepath.Join(t.TempDir(), "cache")
	app.Base = t.TempDir() // 改下载源会存配置：存进临时目录
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.Source = source; return nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
		app.CacheDir, app.Base = oldCache, oldBase
	})
}

// Adoptium 的接口和镜像站都连不上时：第一问就确认接口连不上，同一个主机的后几问（最近几版、jdk）不再问；镜像站的目录页也读不到，
// 不知道有哪些文件，就不去问 GitHub。很快走到 Mojang 运行时，任务日志里说明（A35）。
func TestEnsureSkipsAdoptiumWhenUnreachable(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	const mirrorHost, apiHost = "mirror.example", "api.adoptium.example"
	for name, source := range map[string]string{"自动": "auto", "下载源选官方": "official"} {
		t.Run(name, func(t *testing.T) {
			sourcesIn(t, source)
			dials := offlineNet(t, apiHost)
			useAdoptium(t, "https://"+apiHost+"/v3/assets", "https://"+mirrorHost+"/Adoptium")
			oldWait := adoptiumIndexWait
			adoptiumIndexWait = 300 * time.Millisecond
			t.Cleanup(func() { adoptiumIndexWait = oldWait })

			var logs logLines
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			start := time.Now()
			_, err := Ensure(ctx, 17, logs.logf, nil, nil)
			if err == nil {
				t.Fatal("哪个源都连不上，不该装成")
			}
			if m := msg.FromError(err); m == nil || len(chineseArgs(m)) > 0 {
				t.Errorf("断网时的每条原因都应带消息，参数里还有中文：%q", chineseArgs(m))
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Fatalf("Adoptium 接口连不上时等了 %v，应很快改用 Mojang 运行时", d)
			}
			if n := dials.count(apiHost); n != 1 {
				t.Fatalf("Adoptium 的接口应只问一次，实际拨了 %d 次", n)
			}
			if n := dials.count(mirrorHost); source == "official" && n != 0 {
				t.Fatalf("下载源选官方时不该去连镜像站，实际拨了 %d 次", n)
			}
			if n := dials.count("github.com"); n != 0 {
				t.Fatalf("不知道文件名时不该去问 GitHub，实际拨了 %d 次", n)
			}
			if dials.count("launchermeta.mojang.com") == 0 {
				t.Fatalf("应走到 Mojang 运行时那一步，拨过的主机：%v", dials.hosts)
			}
			if all := logs.String(); !strings.Contains(all, "Adoptium 的接口连不上，改用 Mojang 官方运行时") {
				t.Fatalf("任务日志里应说明改用 Mojang 运行时：\n%s", all)
			}
		})
	}
}

// Adoptium 的接口回了话、只是没有（404）：不算连不上，jre 的两问和 jdk 都照常问完（A35）。
func TestEnsureKeepsAdoptiumWhenItReplies(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	sourcesIn(t, "auto")
	offlineNet(t)
	var mu sync.Mutex
	var asked []string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer apiSrv.Close()
	useAdoptium(t, apiSrv.URL)

	if _, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil); err == nil {
		t.Fatal("哪个源都没有，不该装成")
	}
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(asked, "\n")
	if !strings.Contains(all, "feature_releases") || !strings.Contains(all, "image_type=jdk") {
		t.Fatalf("接口回了 404 不算连不上：jre 的两问和 jdk 都该问到，实际：\n%s", all)
	}
}
