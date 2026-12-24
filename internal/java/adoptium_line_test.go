package java

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/dl"
)

// memNet 不经过网络的 dl.Client：按主机名找处理函数，可以限速，按先后记下每个请求。
// 配合 synctest 用虚拟时间跑：下载中变慢要看满 15 秒才换线路，这里不用真等。没登记的主机一律连不上。
type memNet struct {
	hosts map[string]http.Handler
	rate  map[string]int // 回内容的速度，字节每秒；没写的不限
	mu    sync.Mutex
	reqs  []memReq
}

type memReq struct {
	host, path string
	probe      bool // 测速（只要前 64 KB）
}

var memNetSeq atomic.Int32

func useMemNet(t *testing.T) *memNet {
	t.Helper()
	n := &memNet{hosts: map[string]http.Handler{}, rate: map[string]int{}}
	old := dl.Client
	dl.Client = &http.Client{Transport: n}
	t.Cleanup(func() { dl.Client = old })
	return n
}

func (n *memNet) RoundTrip(r *http.Request) (*http.Response, error) {
	n.mu.Lock()
	n.reqs = append(n.reqs, memReq{r.URL.Host, r.URL.Path, isProbe(r)})
	n.mu.Unlock()
	h := n.hosts[r.URL.Host]
	if h == nil {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	resp := w.Result()
	resp.Request = r
	resp.ContentLength = int64(w.Body.Len())
	resp.Body = &memBody{ctx: r.Context(), data: w.Body.Bytes(), rate: n.rate[r.URL.Host]}
	return resp, nil
}

// archiveHosts 依次向哪些主机要过压缩包（测速也算），连着的同一个主机只记一次。
func (n *memNet) archiveHosts() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	hosts := []string{}
	for _, r := range n.reqs {
		if strings.HasSuffix(r.path, ".zip") {
			hosts = append(hosts, r.host)
		}
	}
	return slices.Compact(hosts)
}

type memBody struct {
	ctx  context.Context
	data []byte
	rate int
}

func (b *memBody) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	if b.rate > 0 { // 每 100 毫秒给一段
		time.Sleep(100 * time.Millisecond)
		p = p[:min(len(p), max(b.rate/10, 1))]
	}
	k := copy(p, b.data)
	b.data = b.data[k:]
	return k, nil
}

func (b *memBody) Close() error { return nil }

// bigJREZip 一个 2 MB 左右、压不小的运行时压缩包：限速以后能下很久。
func bigJREZip(t *testing.T, marker string) ([]byte, string) {
	t.Helper()
	filler := make([]byte, 2<<20)
	_, _ = rand.NewChaCha8([32]byte{}).Read(filler)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string][]byte{"jdk-17/bin/" + javaPlat.exeName(): []byte("jvm-" + marker), "jdk-17/lib/modules": filler} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

// 线路选「仅国内镜像」：
//   - 下载中变慢，只在国内镜像之间换，官方地址再快也不测、不换过去；
//   - 国内镜像全都没成，才从官方地址下，任务日志里说明。
func TestMirrorOnlyKeepsToMirrorsWhileDownloading(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	good, sha := bigJREZip(t, "good")
	bad, _ := bigJREZip(t, "tampered")
	const slowRate, okRate, fastRate = 20 << 10, 1 << 20, 50 << 20
	for _, tc := range []struct {
		name         string
		body         [3][]byte // 三家镜像各给什么；nil 是目录里列着、取的时候 404
		rate         [3]int
		wantSwitch   int // 因为太慢应当换到第几家；-1 表示不看
		wantOfficial bool
	}{
		{"慢了换到另一家镜像", [3][]byte{good, good, good}, [3]int{slowRate, okRate, slowRate}, 1, false},
		{"镜像全都没成才用官方", [3][]byte{bad, nil, bad}, [3]int{okRate, okRate, slowRate}, -1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourcesIn(t, "mirror")
			// 主机名每次都用新的：太慢的、连不上的记录按主机名留在 dl 包里，而虚拟时间每次都从头开始，旧记录会一直有效
			id := fmt.Sprintf("%d.example", memNetSeq.Add(1))
			hosts := [3]string{"a" + id, "b" + id, "c" + id}
			official, api := "official"+id, "api"+id
			net := useMemNet(t)
			bases := []string{}
			for i, h := range hosts {
				site := &fileSite{files: map[string][]byte{}}
				if tc.body[i] != nil {
					site.files[dir17+zip17New] = tc.body[i]
				} else {
					site.index = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `<a href="`+zip17New+`">x</a>`) }
				}
				net.hosts[h], net.rate[h] = site, tc.rate[i]
				bases = append(bases, "https://"+h)
			}
			net.hosts[official], net.rate[official] = &fileSite{files: map[string][]byte{"/" + zip17New: good}}, fastRate
			net.hosts[api] = adoptiumAPI(map[string][]adoptiumPkg{"jre": {{zip17New, sha, "https://" + official + "/" + zip17New}}}, nil)
			useAdoptium(t, "https://"+api, bases...)

			var logs logLines
			var switched []string
			synctest.Test(t, func(t *testing.T) {
				if _, err := Ensure(t.Context(), 17, logs.logf, nil, func(_, to string) { switched = append(switched, to) }); err != nil {
					t.Fatalf("应当装成：%v\n%s", err, logs.String())
				}
			})
			if got := installedMarker(t, 17); got != "jvm-good" {
				t.Fatalf("装上的内容不对：%q", got)
			}
			order := net.archiveHosts()
			first := slices.Index(order, official)
			if tc.wantSwitch >= 0 && !slices.Equal(switched, []string{hosts[tc.wantSwitch]}) {
				t.Errorf("应当因为太慢换到 %s 一次，实际 %v\n%s", hosts[tc.wantSwitch], switched, logs.String())
			}
			if tc.wantOfficial != (first >= 0) {
				t.Fatalf("向官方要压缩包（测速也算）：%v，应为 %v；先后 %v", first >= 0, tc.wantOfficial, order)
			}
			if !tc.wantOfficial {
				return
			}
			if first != len(order)-1 {
				t.Errorf("国内镜像全都没成以前不该碰官方地址：%v", order)
			}
			for _, h := range hosts {
				if !slices.Contains(order, h) {
					t.Errorf("用官方地址以前每家国内镜像都该试过，%s 没有：%v", h, order)
				}
			}
			if !strings.Contains(logs.String(), "国内镜像站都没有下载成功，最后改用 Adoptium 官方地址") {
				t.Errorf("任务日志里应说明改用了官方地址：\n%s", logs.String())
			}
		})
	}
}
