package java

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"minedeck/internal/dl/dltest"
)

// logLines 收任务日志。
type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// useAdoptium 换掉 Adoptium 的接口和整张镜像表，压缩包的大小下限改小；用例里不会去连真的站。
func useAdoptium(t *testing.T, api string, mirrors ...string) {
	t.Helper()
	oldAPI, oldMirrors, oldMin := adoptiumAPIBase, adoptiumMirrors, javaMinZipSize
	adoptiumAPIBase, adoptiumMirrors, javaMinZipSize = api, mirrors, 64
	t.Cleanup(func() { adoptiumAPIBase, adoptiumMirrors, javaMinZipSize = oldAPI, oldMirrors, oldMin })
}

// fileSite 一个放压缩包的假站：目录页列出 files，取文件时先等 delay。gets 是下载过的路径（测速只要前一段，不算）。
type fileSite struct {
	files map[string][]byte // 路径 → 内容
	delay time.Duration
	index func(w http.ResponseWriter, r *http.Request) // 目录页怎么回；nil 照常列出 files

	*httptest.Server
	mu     sync.Mutex
	gets   []string
	probes int
}

func newSite(t *testing.T, delay time.Duration, files map[string][]byte) *fileSite {
	t.Helper()
	s := &fileSite{files: files, delay: delay}
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	// 前面用例关掉的端口可能又被系统分到这里，而程序还记着它连不上。占住这个，再换一个
	for dl.HostDown(s.URL) {
		s.Server = httptest.NewServer(s)
		t.Cleanup(s.Close)
	}
	return s
}

// isProbe 这个请求是测速（只要前 64 KB），不是下载或者续传。
func isProbe(r *http.Request) bool { return strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") }

func (s *fileSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if dir, ok := strings.CutSuffix(r.URL.Path, "/"); ok {
		if s.index != nil {
			s.index(w, r)
			return
		}
		found := false
		for p := range s.files {
			if strings.HasPrefix(p, dir+"/") {
				found = true
				fmt.Fprintf(w, `<a href="%s">x</a>`, strings.TrimPrefix(p, dir+"/"))
			}
		}
		if !found {
			http.NotFound(w, r)
		}
		return
	}
	s.mu.Lock()
	if isProbe(r) {
		s.probes++
	} else {
		s.gets = append(s.gets, r.URL.Path)
	}
	s.mu.Unlock()
	body, ok := s.files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	time.Sleep(s.delay)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func (s *fileSite) host() string { return strings.TrimPrefix(s.URL, "http://") }

func (s *fileSite) downloads() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.gets)
}

// adoptiumAPI 假的 Adoptium 接口：latest、older 按 image_type 给清单。
func adoptiumAPI(latest, older map[string][]adoptiumPkg) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pack := func(p adoptiumPkg) map[string]any {
			return map[string]any{"package": map[string]any{"name": p.name, "checksum": p.sha256, "link": p.link}}
		}
		out := []map[string]any{}
		imageType := r.URL.Query().Get("image_type")
		if strings.HasPrefix(r.URL.Path, "/latest/") {
			for _, p := range latest[imageType] {
				out = append(out, map[string]any{"binary": pack(p)})
			}
		} else {
			for _, p := range older[imageType] {
				out = append(out, map[string]any{"binaries": []any{pack(p)}})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
}

func newAdoptiumAPI(t *testing.T, latest, older map[string][]adoptiumPkg) string {
	t.Helper()
	srv := httptest.NewServer(adoptiumAPI(latest, older))
	t.Cleanup(srv.Close)
	return srv.URL
}

const (
	zip17Old = "OpenJDK17U-jre_x64_windows_hotspot_17.0.9_9.zip"
	zip17New = "OpenJDK17U-jre_x64_windows_hotspot_17.0.14_7.zip"
	dir17    = "/17/jre/x64/windows/"
)

// cachedArchives 压缩包缓存文件夹里现有的文件名。
func cachedArchives(t *testing.T) []string {
	t.Helper()
	names := []string{}
	ents, _ := os.ReadDir(filepath.Join(app.CacheDir, "java"))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func installedMarker(t *testing.T, major int) string {
	t.Helper()
	b, err := os.ReadFile(Exe(major))
	if err != nil {
		t.Fatalf("没装上：%v", err)
	}
	return string(b)
}

// 线路选「自动」：几个地址先测速，从最快的那个下；「仅国内镜像」不测速，照镜像表的先后。
func TestAdoptiumDownloadsFromFastestSite(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	good, sha := makeJREZipBytes(t, "good")
	files := map[string][]byte{dir17 + zip17New: good}
	for _, tc := range []struct {
		source string
		want   int // 应当从第几个站下
	}{{"auto", 1}, {"mirror", 0}} {
		t.Run(tc.source, func(t *testing.T) {
			sourcesIn(t, tc.source)
			sites := []*fileSite{newSite(t, time.Second, files), newSite(t, 0, files), newSite(t, time.Second, files)}
			official := newSite(t, time.Second, files)
			api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {{zip17New, sha, official.URL + dir17 + zip17New}}}, nil)
			useAdoptium(t, api, sites[0].URL, sites[1].URL, sites[2].URL)

			if _, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if got := installedMarker(t, 17); got != "jvm-good" {
				t.Fatalf("装上的内容不对：%q", got)
			}
			for i, s := range append(sites, official) {
				want := 0
				if i == tc.want {
					want = 1
				}
				if got := s.downloads(); len(got) != want {
					t.Errorf("第 %d 个站完整下载了 %d 次，应为 %d 次：%v", i, len(got), want, got)
				}
				if tc.source == "mirror" && s.probes != 0 {
					t.Errorf("「仅国内镜像」不该测速，第 %d 个站被测了 %d 次", i, s.probes)
				}
			}
		})
	}
}

// 最快的镜像给了一个结构完好、但不是官方那一份的压缩包：对不上官方校验值，换下一个地址，装上的是官方那一份，不留坏文件。
func TestAdoptiumSkipsMirrorWithWrongContent(t *testing.T) {
	dltest.FastRetry(t)
	useJavaPlatform(t, "windows", "amd64")
	sourcesIn(t, "auto")
	good, sha := makeJREZipBytes(t, "good")
	bad, badSHA := makeJREZipBytes(t, "tampered")
	evil := newSite(t, 0, map[string][]byte{
		dir17 + zip17New:                 bad,
		dir17 + zip17New + ".sha256.txt": []byte(badSHA + "  " + zip17New + "\n"), // 镜像站自证的校验值不作数
	})
	honest := newSite(t, time.Second, map[string][]byte{dir17 + zip17New: good})
	official := newSite(t, 2*time.Second, map[string][]byte{dir17 + zip17New: good})
	api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {{zip17New, sha, official.URL + dir17 + zip17New}}}, nil)
	useAdoptium(t, api, evil.URL, honest.URL)

	var logs logLines
	if _, err := Ensure(context.Background(), 17, logs.logf, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(evil.downloads()) != 1 || len(honest.downloads()) != 1 || len(official.downloads()) != 0 {
		t.Fatalf("应先从最快的坏镜像下、再换到下一家：坏 %v 好 %v 官方 %v", evil.downloads(), honest.downloads(), official.downloads())
	}
	if got := installedMarker(t, 17); got != "jvm-good" {
		t.Fatalf("装上的必须是对得上官方校验值的那一份：%q", got)
	}
	if got := cachedArchives(t); !slices.Equal(got, []string{zip17New}) {
		t.Fatalf("缓存里只该有官方那一份，没有残片：%v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(app.CacheDir, "java", zip17New)); string(b) != string(good) {
		t.Fatal("缓存里留的是坏文件")
	}
	if all := logs.String(); !strings.Contains(all, "从 "+evil.host()+" 下载 "+zip17New+" 没成功") {
		t.Fatalf("任务日志里应说明哪个地址没成：\n%s", all)
	}
}

// 每个地址给的都对不上官方校验值：报错列出每个地址，什么都不装，也不留文件。
func TestAdoptiumAllSitesFail(t *testing.T) {
	dltest.FastRetry(t)
	useJavaPlatform(t, "windows", "amd64")
	sourcesIn(t, "auto")
	offlineNet(t) // Mojang 那条路连不上
	_, sha := makeJREZipBytes(t, "good")
	bad, _ := makeJREZipBytes(t, "tampered")
	files := map[string][]byte{dir17 + zip17New: bad}
	a, b, official := newSite(t, 0, files), newSite(t, 0, files), newSite(t, 0, files)
	api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {{zip17New, sha, official.URL + dir17 + zip17New}}}, nil)
	useAdoptium(t, api, a.URL, b.URL)

	_, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil)
	if err == nil {
		t.Fatal("没有一份对得上官方校验值，不该装成")
	}
	for _, want := range []string{a.host(), b.host(), official.host(), "SHA-256 校验失败", "Mojang 运行时", "全部下载源均失败"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("报错里应有 %q：%v", want, err)
		}
	}
	if !dl.AnyFailure(err, func(e error) bool { return errors.Is(e, dl.ErrVerify) }) {
		t.Errorf("报错里应认得出是校验没通过：%v", err)
	}
	if _, serr := os.Stat(Dir(17)); !os.IsNotExist(serr) || IsInstalled(17) {
		t.Errorf("不该留下运行时文件夹：%v", serr)
	}
	if got := cachedArchives(t); len(got) != 0 {
		t.Errorf("不该留下压缩包：%v", got)
	}
}

// 没有官方校验值的文件，镜像上有也不下：官方清单里没有这个文件名、清单给的校验值不像 SHA-256。
func TestAdoptiumNeverUsesFileWithoutOfficialChecksum(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	body, sha := makeJREZipBytes(t, "good")
	for name, pkgs := range map[string][]adoptiumPkg{
		"官方清单是空的":   nil,
		"官方没给校验值":   {{zip17New, "", "http://127.0.0.1:1/x.zip"}},
		"校验值不像样":    {{zip17New, "<html>404</html>", "http://127.0.0.1:1/x.zip"}},
		"官方只有另一个版本": {{zip17Old, sha, "https://official.example/x.zip"}}, // 条目本身是好的，只是和镜像上的不是同一个文件
	} {
		t.Run(name, func(t *testing.T) {
			dltest.FastRetry(t)
			sourcesIn(t, "auto")
			offlineNet(t)
			mirror := newSite(t, 0, map[string][]byte{
				dir17 + zip17New:                 body,
				dir17 + zip17New + ".sha256.txt": []byte(sha + "  " + zip17New + "\n"),
			})
			useAdoptium(t, newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": pkgs}, nil), mirror.URL)
			if _, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil); err == nil {
				t.Fatal("没有官方校验值，不该装成")
			}
			if got := mirror.downloads(); len(got) != 0 {
				t.Fatalf("没有官方校验值时不该去下镜像上的文件：%v", got)
			}
		})
	}
	if _, err := fetchAdoptium(context.Background(), adoptiumPkg{name: zip17New}, []string{"http://127.0.0.1:1/x.zip"}, func(string, ...any) {}, nil, nil); err == nil || !strings.Contains(err.Error(), "没有官方 SHA-256") {
		t.Fatalf("没有校验值的包应当直接拒绝：%v", err)
	}
}

// 依次试哪几次、每次的候选地址有哪些：各家镜像同步有先后，有的目录里新旧两份都在，有的目录页没读到。
func TestPlanAdoptium(t *testing.T) {
	const newest, prev, older = "OpenJDK21U-jre_x64_windows_hotspot_21.0.13.1_2.zip",
		"OpenJDK21U-jre_x64_windows_hotspot_21.0.13_9.zip", "OpenJDK21U-jre_x64_windows_hotspot_21.0.9_10.zip"
	useAdoptium(t, "", "https://a/Adoptium", "https://b/adoptium/", "https://c")
	pkgs := []adoptiumPkg{{newest, "s1", "https://gh/new"}, {prev, "s2", "https://gh/prev"}, {older, "s3", "https://gh/older"}}
	tgt := javaTarget{adoptiumOS: "windows", adoptiumArch: "x64", archiveExt: ".zip"}
	has := func(names ...string) map[string]bool {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m
	}
	const a, b, c = "https://a/Adoptium/21/jre/x64/windows/", "https://b/adoptium/21/jre/x64/windows/", "https://c/21/jre/x64/windows/"
	type urls = []string
	for name, tc := range map[string]struct {
		lists []map[string]bool // nil 的一项是目录页没读到
		want  []urls            // 依次试的几次，每次的候选
		// 线路选「仅国内镜像」时依次试的几次：官方地址单独放在最后，不和镜像站同一次
		mirrorOnly []urls
	}{
		"都同步到最新": {[]map[string]bool{has(newest), has(newest), has(newest, prev)},
			[]urls{{a + newest, b + newest, c + newest, "https://gh/new"}},
			[]urls{{a + newest, b + newest, c + newest}, {"https://gh/new"}}},
		"只有一家同步到最新：先下两家都有的，没成再下最新的": {[]map[string]bool{has(prev), has(prev), has(newest, prev)},
			[]urls{{a + prev, b + prev, c + prev, "https://gh/prev"}, {c + newest, "https://gh/new"}},
			[]urls{{a + prev, b + prev, c + prev}, {c + newest}, {"https://gh/new"}}},
		"一家没读到、一家落后很多：没读到的排在确认有的后面": {[]map[string]bool{nil, has(older), has(newest)},
			[]urls{{c + newest, a + newest, "https://gh/new"}},
			[]urls{{c + newest, a + newest}, {"https://gh/new"}}},
		"只读到一家，有新旧两份": {[]map[string]bool{nil, nil, has(older, prev)},
			[]urls{{c + prev, a + prev, b + prev, "https://gh/prev"}, {a + newest, b + newest, "https://gh/new"}},
			[]urls{{c + prev, a + prev, b + prev}, {a + newest, b + newest}, {"https://gh/new"}}},
		"镜像上的都不在官方清单里": {[]map[string]bool{has("OpenJDK21U-jre_x64_windows_hotspot_99.0.0_1.zip"), has(), has()},
			[]urls{{"https://gh/new"}}, []urls{{"https://gh/new"}}},
		"目录页都没读到": {[]map[string]bool{nil, nil, nil}, []urls{{a + newest, b + newest, c + newest, "https://gh/new"}},
			[]urls{{a + newest, b + newest, c + newest}, {"https://gh/new"}}},
		"线路选「仅官方源」，没去读": {nil, []urls{{"https://gh/new"}}, nil},
	} {
		for _, mirrorOnly := range []bool{false, true} {
			want := tc.want
			if mirrorOnly {
				if want = tc.mirrorOnly; want == nil {
					continue
				}
			}
			got := []urls{}
			for _, try := range planAdoptium(pkgs, tc.lists, 21, tgt, "jre", mirrorOnly) {
				got = append(got, try.urls)
				for _, u := range try.urls { // 每一次里只能是同一个文件：校验值只有一个
					if u != try.pkg.link && !strings.HasSuffix(u, "/"+try.pkg.name) {
						t.Errorf("%s：%s 的候选里混进了别的文件 %s", name, try.pkg.name, u)
					}
				}
			}
			if !slices.EqualFunc(got, want, slices.Equal[urls]) {
				t.Errorf("%s（仅国内镜像：%v）：\n%v\n应为\n%v", name, mirrorOnly, got, want)
			}
		}
	}
}

// 镜像比官方晚一版：按这个文件名找到它自己的官方校验值，从镜像下上一版，不去下国内很慢的官方最新版。
func TestAdoptiumUsesPreviousReleaseWhenMirrorsLag(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	sourcesIn(t, "auto")
	oldZip, oldSHA := makeJREZipBytes(t, "prev")
	newZip, newSHA := makeJREZipBytes(t, "latest")
	mirror := newSite(t, 0, map[string][]byte{dir17 + zip17Old: oldZip})
	official := newSite(t, 500*time.Millisecond, map[string][]byte{dir17 + zip17Old: oldZip, dir17 + zip17New: newZip})
	latest := adoptiumPkg{zip17New, newSHA, official.URL + dir17 + zip17New}
	api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {latest}},
		map[string][]adoptiumPkg{"jre": {latest, {zip17Old, strings.ToUpper(oldSHA), official.URL + dir17 + zip17Old}}})
	useAdoptium(t, api, mirror.URL)
	if _, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := installedMarker(t, 17); got != "jvm-prev" || len(mirror.downloads()) != 1 || len(official.downloads()) != 0 {
		t.Fatalf("应从镜像装上一版：%q 镜像 %v 官方 %v", got, mirror.downloads(), official.downloads())
	}
}

// 没有 jre 时改用 jdk，镜像的路径跟着换成 jdk；线路选「仅官方源」时完全不碰镜像站。
func TestAdoptiumFallsBackToJDKAndHonorsOfficialOnly(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	const jdkName = "OpenJDK16U-jdk_x64_windows_hotspot_16.0.2_7.zip"
	jdkZip, jdkSHA := makeJREZipBytes(t, "jdk16")
	for _, source := range []string{"auto", "official"} {
		t.Run(source, func(t *testing.T) {
			sourcesIn(t, source)
			mirror := newSite(t, 0, map[string][]byte{"/16/jdk/x64/windows/" + jdkName: jdkZip})
			var mirrorHits []string
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mirror.mu.Lock()
				mirrorHits = append(mirrorHits, r.URL.Path)
				mirror.mu.Unlock()
				mirror.ServeHTTP(w, r)
			}))
			defer front.Close()
			official := newSite(t, time.Second, map[string][]byte{"/" + jdkName: jdkZip})
			api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jdk": {{jdkName, jdkSHA, official.URL + "/" + jdkName}}}, nil)
			useAdoptium(t, api, front.URL)
			if _, err := Ensure(context.Background(), 16, func(string, ...any) {}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if got := installedMarker(t, 16); got != "jvm-jdk16" {
				t.Fatalf("装上的内容不对：%q", got)
			}
			fromMirror, fromOfficial := len(mirror.downloads()), len(official.downloads())
			if source == "auto" && (fromMirror != 1 || fromOfficial != 0) {
				t.Fatalf("应从镜像的 jdk 目录下：镜像 %d 官方 %d（%v）", fromMirror, fromOfficial, mirrorHits)
			}
			if source == "official" && (len(mirrorHits) != 0 || fromOfficial != 1) {
				t.Fatalf("「仅官方源」不该访问镜像站：%v，官方 %d", mirrorHits, fromOfficial)
			}
		})
	}
}

// 有一家镜像站的目录页一直不回：最多等 mirrorIndexWait，用别家的照常下。
func TestAdoptiumDoesNotWaitForStuckMirror(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	sourcesIn(t, "auto")
	old := mirrorIndexWait
	mirrorIndexWait = 500 * time.Millisecond
	t.Cleanup(func() { mirrorIndexWait = old })
	release := make(chan struct{})
	stuck := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer stuck.Close()
	defer close(release)
	good, sha := makeJREZipBytes(t, "good")
	mirror := newSite(t, 0, map[string][]byte{dir17 + zip17New: good})
	api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {{zip17New, sha, "http://127.0.0.1:1/x.zip"}}}, nil)
	useAdoptium(t, api, stuck.URL, mirror.URL)
	start := time.Now()
	if _, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 6*time.Second || len(mirror.downloads()) != 1 {
		t.Fatalf("应从读得到目录页的那家下：用了 %v，下载 %v", d, mirror.downloads())
	}
}

// 换了线路：任务日志记一句，再告诉调用方（任务页那条提示）；调用方不要提示时传 nil。
// 这里看的是回调落到哪里；dl.Fetch 慢了会不会调 OnSwitch 由 dl 的 TestSlowSwitch* 管。
func TestSwitchNotice(t *testing.T) {
	var logs logLines
	var got []string
	noteSwitch(zip17New, logs.logf, func(from, to string) { got = append(got, from+"→"+to) })("a.example", "b.example", 38<<10)
	if want := dl.SwitchLine(zip17New, "a.example", "b.example", 38<<10); logs.String() != want {
		t.Errorf("任务日志应为 %q，实际 %q", want, logs.String())
	}
	if !slices.Equal(got, []string{"a.example→b.example"}) {
		t.Errorf("应告诉调用方一次：%v", got)
	}
	noteSwitch(zip17New, logs.logf, nil)("a.example", "b.example", 1)
}

// downAPI 一个连不上的 Adoptium 接口：这个端口没有人听。
func downAPI(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

func useGitHub(t *testing.T, base string) {
	t.Helper()
	old := adoptiumGitHub
	adoptiumGitHub = base
	t.Cleanup(func() { adoptiumGitHub = old })
}

// 接口连不上时，文件名从镜像站的目录页来，校验值从 GitHub 上的官方发布来；镜像上的文件照样要对上它。
func TestAdoptiumChecksumFromGitHubWhenAPIDown(t *testing.T) {
	dltest.FastRetry(t)
	useJavaPlatform(t, "windows", "amd64")
	good, sha := makeJREZipBytes(t, "good")
	bad, badSHA := makeJREZipBytes(t, "tampered")
	const release = "/temurin17-binaries/releases/download/jdk-17.0.14%2B7/"
	path := strings.ReplaceAll(release, "%2B", "+") + zip17New // 服务器那头看到的是解码以后的
	for name, tc := range map[string]struct {
		sum     string // GitHub 上的 .sha256.txt；空的表示没有
		mirror  []byte
		source  string
		want    string // 装上的内容；空的表示装不成
		wantErr string
	}{
		"镜像是官方那一份":       {sha + "  " + zip17New + "\n", good, "auto", "jvm-good", ""},
		"镜像被换过":          {sha + "  " + zip17New + "\n", bad, "auto", "jvm-good", ""}, // 换到 GitHub 上的官方文件
		"「仅国内镜像」":        {sha + "  " + zip17New + "\n", good, "mirror", "jvm-good", ""},
		"没有校验文件":         {"", good, "auto", "", "取不到 GitHub 官方发布里的校验值"},
		"校验文件写的是另一个文件":   {sha + "  " + zip17Old + "\n", good, "auto", "", "校验文件内容不对"},
		"回的是网页":          {"<html>" + sha + " " + zip17New + "</html>", good, "auto", "", "校验文件内容不对"},
		"线路选「仅官方源」不走这条路": {sha + "  " + zip17New + "\n", good, "official", "", "连不上 Adoptium 的接口"},
	} {
		t.Run(name, func(t *testing.T) {
			sourcesIn(t, tc.source)
			offlineNet(t)
			mirror := newSite(t, 0, map[string][]byte{
				dir17 + zip17New:                 tc.mirror,
				dir17 + zip17New + ".sha256.txt": []byte(badSHA + "  " + zip17New + "\n"), // 镜像站自证的不作数
			})
			files := map[string][]byte{path: good}
			if tc.sum != "" {
				files[path+".sha256.txt"] = []byte(tc.sum)
			}
			gh := newSite(t, 500*time.Millisecond, files) // 比镜像慢：先从镜像下
			useAdoptium(t, downAPI(t), mirror.URL)
			useGitHub(t, gh.URL)
			var logs logLines
			_, err := Ensure(context.Background(), 17, logs.logf, nil, nil)
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("应当装不成，报错含 %q：%v", tc.wantErr, err)
				}
				if got := mirror.downloads(); len(got) != 0 {
					t.Fatalf("没有官方校验值时不该去下镜像上的文件：%v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := installedMarker(t, 17); got != tc.want {
				t.Fatalf("装上的内容不对：%q", got)
			}
			if len(mirror.downloads()) != 1 {
				t.Errorf("应先从镜像下一次：%v", mirror.downloads())
			}
			if tc.source == "mirror" && !strings.Contains(logs.String(), "（下载源："+mirror.host()+"）") {
				t.Errorf("「仅国内镜像」时先只从镜像站下，GitHub 只给校验值：\n%s", logs.String())
			}
			ghZip := slices.DeleteFunc(gh.downloads(), func(p string) bool { return strings.HasSuffix(p, ".sha256.txt") })
			swapped := bytes.Equal(tc.mirror, bad)
			if swapped != (len(ghZip) == 1) {
				t.Errorf("只有镜像给的对不上时才从 GitHub 下：%v", ghZip)
			}
			if rejected := strings.Contains(logs.String(), "从 "+mirror.host()+" 下载 "+zip17New+" 没成功（哈希校验失败"); rejected != swapped {
				t.Errorf("镜像给的坏文件应当被校验拒掉（拒了：%v）：\n%s", rejected, logs.String())
			}
		})
	}
}

// 文件名推出来的地址要和接口给的下载地址一样（2026-12-23 逐条对过）；不是要的大版本、系统、架构，或者不是官方命名的，一律不认。
func TestGitHubLink(t *testing.T) {
	win := javaTarget{adoptiumOS: "windows", adoptiumArch: "x64", archiveExt: ".zip"}
	arm := javaTarget{adoptiumOS: "linux", adoptiumArch: "aarch64", archiveExt: ".tar.gz"}
	const root = "https://github.com/adoptium/"
	for _, tc := range []struct {
		name  string
		major int
		tgt   javaTarget
		want  string // 目录部分；空的表示不认
	}{
		{"OpenJDK8U-jre_x64_windows_hotspot_8u514b01.zip", 8, win, "temurin8-binaries/releases/download/jdk8u514-b01/"},
		{"OpenJDK17U-jre_x64_windows_hotspot_17.0.21.1_2.zip", 17, win, "temurin17-binaries/releases/download/jdk-17.0.21.1%2B2/"},
		{"OpenJDK21U-jre_x64_windows_hotspot_21_35.zip", 21, win, "temurin21-binaries/releases/download/jdk-21%2B35/"},
		{"OpenJDK25U-jre_aarch64_linux_hotspot_25.0.5.1_2.tar.gz", 25, arm, "temurin25-binaries/releases/download/jdk-25.0.5.1%2B2/"},
		{"OpenJDK21U-jre_x64_windows_hotspot_21.0.5_11.zip", 17, win, ""},
		{"OpenJDK17U-jre_x64_windows_hotspot_21.0.5_11.zip", 17, win, ""},
		{"OpenJDK17U-jre_x64_windows_hotspot_8u514b01.zip", 17, win, ""},
		{"OpenJDK17U-jre_x86-32_windows_hotspot_17.0.14_7.zip", 17, win, ""},
		{"OpenJDK17U-jre_x64_windows_hotspot_17.0.14_7.zip", 17, arm, ""},
		{"OpenJDK17U-jdk_x64_windows_hotspot_17.0.14_7.zip", 17, win, ""},
		{"OpenJDK17U-jre_x64_windows_hotspot_17.0.14_7%2F..%2Fx.zip", 17, win, ""},
		{"OpenJDK17U-jre_x64_windows_hotspot_17.0.14_7?a=b.zip", 17, win, ""},
	} {
		want := ""
		if tc.want != "" {
			want = root + tc.want + tc.name
		}
		if got, ok := gitHubLink(tc.name, tc.major, tc.tgt, "jre"); got != want || ok != (want != "") {
			t.Errorf("%s（Java %d）：%q %v，应为 %q", tc.name, tc.major, got, ok, want)
		}
	}
}

// 接口连上了却一直不回话、GitHub 也连不上或者不回话（国内最可能碰上的一种）：每一问各有时限，到点就改用 Mojang，
// 不无限等下去，也不去下没有官方校验值的镜像文件。
func TestAdoptiumGivesUpWhenOfficialSourcesHang(t *testing.T) {
	useJavaPlatform(t, "windows", "amd64")
	release := make(chan struct{})
	stuck := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer stuck.Close()
	defer close(release)
	const ghHost = "github.example"
	for name, github := range map[string]string{"GitHub 连上了不回话": stuck.URL, "GitHub 连不上": "https://" + ghHost + "/adoptium"} {
		t.Run(name, func(t *testing.T) {
			sourcesIn(t, "auto")
			dials := offlineNet(t, ghHost)
			body, _ := makeJREZipBytes(t, "good")
			mirror := newSite(t, 0, map[string][]byte{dir17 + zip17New: body})
			useAdoptium(t, stuck.URL, mirror.URL)
			useGitHub(t, github)
			old := adoptiumIndexWait
			adoptiumIndexWait = 300 * time.Millisecond
			t.Cleanup(func() { adoptiumIndexWait = old })

			start := time.Now()
			_, err := Ensure(context.Background(), 17, func(string, ...any) {}, nil, nil)
			if err == nil || !strings.Contains(err.Error(), "取不到 GitHub 官方发布里的校验值") {
				t.Fatalf("拿不到官方校验值，不该装成：%v", err)
			}
			if !errors.Is(err, errAdoptiumUnreachable) {
				t.Errorf("报错里应认得出是接口连不上：%v", err)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Fatalf("等了 %v，应在各自的时限内放弃", d)
			}
			if dials.count("launchermeta.mojang.com") == 0 {
				t.Fatalf("应走到 Mojang 运行时那一步，拨过的主机：%v", dials.hosts)
			}
			if got := mirror.downloads(); len(got) != 0 {
				t.Fatalf("没有官方校验值时不该去下镜像上的文件：%v", got)
			}
		})
	}
}

// 目录页没读到，不等于文件下不了：照官方给的文件名直接去试那家镜像。Linux ARM64 没有 Mojang 运行时可以兜底，
// GitHub 又连不上时，这是唯一的路。
func TestAdoptiumTriesMirrorWhoseListingWasNotRead(t *testing.T) {
	dltest.FastRetry(t)
	useJavaPlatform(t, "linux", "arm64")
	const name = "OpenJDK21U-jre_aarch64_linux_hotspot_21.0.13.1_2.tar.gz"
	const dir = "/21/jre/aarch64/linux/"
	good, sha := makeLinuxJRETargz(t, "good")
	bad, _ := makeLinuxJRETargz(t, "tampered")
	oldWait := mirrorIndexWait
	mirrorIndexWait = 500 * time.Millisecond
	t.Cleanup(func() { mirrorIndexWait = oldWait })
	for why, index := range map[string]func(http.ResponseWriter, *http.Request){
		"一直不回":        func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"回 500":       func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", http.StatusInternalServerError) },
		"回了一张没有清单的网页": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>维护中</html>")) },
	} {
		for _, source := range []string{"auto", "mirror"} {
			t.Run(why+"_"+source, func(t *testing.T) {
				sourcesIn(t, source)
				offlineNet(t)
				evil := newSite(t, 0, map[string][]byte{dir + name: bad}) // 直接去试的，内容照样要对上官方校验值
				honest := newSite(t, 300*time.Millisecond, map[string][]byte{dir + name: good})
				evil.index, honest.index = index, index
				none := newSite(t, 0, nil) // 目录回 404：这家明确没有，不去试
				api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {{name, sha, "https://official.example/x.tar.gz"}}}, nil)
				useAdoptium(t, api, none.URL, evil.URL, honest.URL)
				if _, err := Ensure(context.Background(), 21, func(string, ...any) {}, nil, nil); err != nil {
					t.Fatalf("镜像站的文件还下得了，应当装成：%v", err)
				}
				if got := installedMarker(t, 21); got != "elf-good" {
					t.Fatalf("装上的内容不对：%q", got)
				}
				if len(evil.downloads()) != 1 || len(honest.downloads()) != 1 {
					t.Errorf("应先下到坏的、被拒，再换下一家：%v %v", evil.downloads(), honest.downloads())
				}
				if none.probes != 0 || len(none.downloads()) != 0 {
					t.Errorf("目录回 404 的镜像不该再去试：测速 %d 次，下载 %v", none.probes, none.downloads())
				}
			})
		}
	}
}

// 先下的是镜像上落后的那一份，它的候选全都不成：再下官方最新的那一份，用最新那一份自己的校验值。
func TestAdoptiumTriesLatestWhenOlderReleaseFails(t *testing.T) {
	dltest.FastRetry(t)
	useJavaPlatform(t, "windows", "amd64")
	bad, _ := makeJREZipBytes(t, "tampered")
	_, prevSHA := makeJREZipBytes(t, "prev")
	newZip, newSHA := makeJREZipBytes(t, "latest")
	for name, tc := range map[string]struct {
		latestBody []byte
		ok         bool
	}{"最新的下得成": {newZip, true}, "最新的也对不上": {bad, false}} {
		t.Run(name, func(t *testing.T) {
			sourcesIn(t, "auto")
			offlineNet(t)
			mirrors := []*fileSite{newSite(t, 0, map[string][]byte{dir17 + zip17Old: bad}), newSite(t, 0, map[string][]byte{dir17 + zip17Old: bad})}
			official := newSite(t, 0, map[string][]byte{"/" + zip17New: tc.latestBody}) // 旧的那一份官方也下不成
			latest := adoptiumPkg{zip17New, newSHA, official.URL + "/" + zip17New}
			api := newAdoptiumAPI(t, map[string][]adoptiumPkg{"jre": {latest}},
				map[string][]adoptiumPkg{"jre": {latest, {zip17Old, prevSHA, official.URL + "/" + zip17Old}}})
			useAdoptium(t, api, mirrors[0].URL, mirrors[1].URL)
			var logs logLines
			_, err := Ensure(context.Background(), 17, logs.logf, nil, nil)
			for i, m := range mirrors {
				if len(m.downloads()) == 0 {
					t.Errorf("应先从第 %d 家镜像下旧的那一份", i)
				}
			}
			if !strings.Contains(logs.String(), zip17Old+" 没有下载成功，改为下载官方最新的 "+zip17New) {
				t.Errorf("任务日志里应说明换了一份：\n%s", logs.String())
			}
			if !tc.ok {
				if err == nil || IsInstalled(17) || len(cachedArchives(t)) != 0 {
					t.Fatalf("都对不上，不该装成，也不该留文件：%v %v", err, cachedArchives(t))
				}
				if !dl.AnyFailure(err, func(e error) bool { return errors.Is(e, dl.ErrVerify) }) {
					t.Errorf("报错里应认得出是校验没通过：%v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := installedMarker(t, 17); got != "jvm-latest" {
				t.Fatalf("应装上最新的那一份：%q", got)
			}
		})
	}
}
