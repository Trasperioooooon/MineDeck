package mcsrc

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

const goodManifest = `{"latest":{"release":"1.21.10","snapshot":"1.21.10"},"versions":[{"id":"1.21.10","type":"release"},{"id":"1.12.2","type":"release"}]}`

// 镜像节点给的是截断的清单：状态码 200、正常收尾、不带长度，只有内容不完整（2026-12-22 发 beta.5 前走查时碰上的）。
var cutManifest = goodManifest[:len(goodManifest)-20]

// manifestSites 镜像和官方依次回给定的内容（用完了接着回最后一份），返回问过的主机。不留内存和磁盘上的旧清单。
func manifestSites(t *testing.T, source string, mirror, official []string) *[]string {
	t.Helper()
	asked := &[]string{}
	oldTr, oldBase, oldCache := dl.Client.Transport, app.Base, app.CacheDir
	oldData, oldIdx, oldAt, oldSnap := maniData, maniIdx, maniAt, maniSnap.Load()
	next := map[string]int{}
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		h := r.URL.Host
		*asked = append(*asked, h)
		list := official
		if h == bmclapiHost {
			list = mirror
		}
		body := list[min(next[h], len(list)-1)]
		next[h]++
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)),
			ContentLength: -1, Request: r}, nil
	})
	app.Base, app.CacheDir = t.TempDir(), t.TempDir()
	maniData, maniIdx, maniAt = nil, nil, time.Time{}
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
		dl.Client.Transport, app.Base, app.CacheDir = oldTr, oldBase, oldCache
		maniData, maniIdx, maniAt = oldData, oldIdx, oldAt
		maniSnap.Store(oldSnap)
	})
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.Source = source; return nil }); err != nil {
		t.Fatal(err)
	}
	return asked
}

// 镜像回 200、清单却是截断的：要接着试官方源，新安装（没有旧缓存）也取得到，存下来的是完整的那份。
// 以前见了 200 就不再试别的源，解析不了直接报错，一台服务器都建不了。
func TestManifestTruncatedMirrorFallsBackToOfficial(t *testing.T) {
	asked := manifestSites(t, "auto", []string{cutManifest}, []string{goodManifest})
	m, idx, err := getManifest(context.Background())
	if err != nil {
		t.Fatalf("应改用官方源：%v（问过 %v）", err, *asked)
	}
	if len(m.Versions) != 2 || idx["1.12.2"] != 1 || m.Latest.Release != "1.21.10" {
		t.Fatalf("清单不对：%+v", m)
	}
	if b, _ := os.ReadFile(manifestCachePath()); string(b) != goodManifest {
		t.Fatalf("存下来的应是完整的那份：%q", b)
	}
	if len(*asked) != 2 || (*asked)[0] != bmclapiHost {
		t.Fatalf("应先问镜像、再问官方各一次：%v", *asked)
	}
}

// 只用国内镜像时没有别的源可换：同一个地址再取一次，多半会转到别的节点。
func TestManifestMirrorOnlyAsksAgain(t *testing.T) {
	asked := manifestSites(t, "mirror", []string{cutManifest, goodManifest}, []string{goodManifest})
	if _, idx, err := getManifest(context.Background()); err != nil || len(idx) != 2 {
		t.Fatalf("第二次取到好的就该成功：%v", err)
	}
	for _, h := range *asked {
		if h != bmclapiHost {
			t.Fatalf("只用国内镜像时不该问别处：%v", *asked)
		}
	}
}

// 哪个源都给不出完整的清单：有旧缓存就用旧的，不拿坏的去盖；没有才报错。
func TestManifestAllTruncated(t *testing.T) {
	manifestSites(t, "auto", []string{cutManifest}, []string{cutManifest})
	if _, _, err := getManifest(context.Background()); err == nil || !strings.Contains(err.Error(), "清单解析失败") {
		t.Fatalf("应说明清单解析失败：%v", err)
	}
	if _, err := os.Stat(manifestCachePath()); err == nil {
		t.Fatal("坏的清单不该存进缓存")
	}
	if err := os.WriteFile(manifestCachePath(), []byte(goodManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, idx, err := getManifest(context.Background()); err != nil || len(idx) != 2 {
		t.Fatalf("有旧缓存时应接着用：%v", err)
	}
	if b, _ := os.ReadFile(manifestCachePath()); string(b) != goodManifest {
		t.Fatalf("旧缓存不该被坏的盖掉：%q", b)
	}
}

// 问一个版本在不在官方清单里：本地存着的清单认得就不联网；不认得的可能是新出的，仍去问官方的。
func TestKnownVersionAsksLocalManifestFirst(t *testing.T) {
	asked := manifestSites(t, "auto", []string{goodManifest}, []string{goodManifest})
	maniSnap.Store(nil) // 刚打开程序：内存里还没有，只有磁盘上那份（只认得 1.12.2）
	const local = `{"latest":{"release":"1.12.2"},"versions":[{"id":"1.12.2","type":"release"}]}`
	if err := os.WriteFile(manifestCachePath(), []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if ok, err := KnownVersion(ctx, "1.12.2"); !ok || err != nil || len(*asked) != 0 {
		t.Errorf("本地清单认得，不该联网：%v %v，问过 %v", ok, err, *asked)
	}
	if ok, err := KnownVersion(ctx, "1.21.10"); !ok || err != nil || len(*asked) == 0 {
		t.Errorf("本地清单不认得，应去问官方的：%v %v，问过 %v", ok, err, *asked)
	}
	if ok, err := KnownVersion(ctx, "9.9"); ok || err != nil {
		t.Errorf("官方也没有的应是 false：%v %v", ok, err)
	}
}
