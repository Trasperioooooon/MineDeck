package inst

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/tasks"
)

// libServer 假的 maven：files 里有的路径照给，别的 404；记下每个路径被要了几次。
type libServer struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	hits  map[string]int
}

func newLibServer(files map[string][]byte) *libServer {
	s := &libServer{files: files, hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		b, ok := s.files[r.URL.Path]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	return s
}

func (s *libServer) count(p string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[p]
}

func (s *libServer) total() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.hits {
		n += v
	}
	return
}

func sha1hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

func libEntry(rel, url, sum string) map[string]any {
	a := map[string]any{"path": rel}
	if url != "" {
		a["url"] = url
	}
	if sum != "" {
		a["sha1"] = sum
	}
	return map[string]any{"name": rel, "downloads": map[string]any{"artifact": a}}
}

// B5-32：跑安装器之前由 MineDeck 按清单把依赖库下进共享缓存，BMCLAPI 在前、官方在后；
// 安装器自带的、没有校验值的、没有下载地址的、原版服务端那一类不管；下不下来的只记一行、不算失败。
func TestPrefetchInstallerLibraries(t *testing.T) {
	dltest.FastRetry(t) // 下载失败以后三轮照走，轮与轮之间不等
	oldCache, oldBase := app.CacheDir, libMirrorBase
	app.CacheDir = filepath.Join(t.TempDir(), "cache")
	t.Cleanup(func() { app.CacheDir, libMirrorBase = oldCache, oldBase })

	a, b, c := []byte("library A from the mirror"), []byte("library B only on the official maven"), []byte("library C nowhere")
	relA, relB, relC := "com/example/a/1.0/a-1.0.jar", "net/neoforged/b/2.0/b-2.0.jar", "org/example/c/3.0/c-3.0.jar"
	relEmbedded, relNoSum, relServer, relNoURL := "net/neoforged/neoforge/21.1.77/neoforge-21.1.77-universal.jar",
		"org/example/nosum/1.0/nosum-1.0.jar", "net/minecraft/server/1.21.1/server-1.21.1.jar", "net/neoforged/gen/1.0/gen-1.0.jar"

	mirror := newLibServer(map[string][]byte{"/maven/" + relA: a})
	defer mirror.Close()
	official := newLibServer(map[string][]byte{"/releases/" + relA: a, "/releases/" + relB: b})
	defer official.Close()
	libMirrorBase = mirror.URL + "/maven/"
	off := func(rel string) string { return official.URL + "/releases/" + rel }

	prof, _ := json.Marshal(map[string]any{"libraries": []any{
		libEntry(relA, off(relA), sha1hex(a)),
		libEntry(relB, off(relB), sha1hex(b)),
		libEntry(relC, off(relC), sha1hex(c)),
		libEntry(relEmbedded, off(relEmbedded), strings.Repeat("1", 40)),
		libEntry(relNoSum, off(relNoSum), ""),
		libEntry(relServer, off(relServer), strings.Repeat("2", 40)),
		libEntry(relNoURL, "", strings.Repeat("3", 40)),
	}})
	ver, _ := json.Marshal(map[string]any{"libraries": []any{libEntry(relA, off(relA), sha1hex(a))}}) // 两份清单都有 A：只下一次

	dir := filepath.Join(t.TempDir(), "srv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	installer := filepath.Join(dir, "neoforge-21.1.77-installer.jar")
	makeFakeInstallerJar(t, installer, map[string][]byte{
		"install_profile.json": prof,
		"version.json":         ver,
		"maven/" + relEmbedded: []byte("embedded"),
	})

	tk, _ := tasks.NewManager().New("新建", []string{"安装服务端"})
	tk.StartStep(0)
	if err := prefetchInstallerLibraries(context.Background(), tk, dir, installer); err != nil {
		t.Fatal(err)
	}

	cacheOf := func(rel string) string { return filepath.Join(app.CacheDir, "libraries", filepath.FromSlash(rel)) }
	if got, err := os.ReadFile(cacheOf(relA)); err != nil || string(got) != string(a) {
		t.Fatalf("A 应从镜像下进共享缓存：%v %q", err, got)
	}
	if got, err := os.ReadFile(cacheOf(relB)); err != nil || string(got) != string(b) {
		t.Fatalf("B 镜像没有，应从官方下进共享缓存：%v %q", err, got)
	}
	if _, err := os.Stat(cacheOf(relC)); !os.IsNotExist(err) {
		t.Fatalf("C 哪里都没有，不该留下文件：%v", err)
	}
	// BMCLAPI 在前：A 只要了镜像一次，官方一次都没要
	if mirror.count("/maven/"+relA) != 1 || official.count("/releases/"+relA) != 0 {
		t.Fatalf("A 应只从镜像下：镜像 %d 次，官方 %d 次", mirror.count("/maven/"+relA), official.count("/releases/"+relA))
	}
	if official.count("/releases/"+relB) != 1 {
		t.Fatalf("B 应从官方下一次：%d", official.count("/releases/"+relB))
	}
	for _, rel := range []string{relEmbedded, relNoSum, relServer, relNoURL} {
		if mirror.count("/maven/"+rel)+official.count("/releases/"+rel) != 0 {
			t.Fatalf("%s 不该由 MineDeck 下（安装器自带、没有校验值、原版服务端或没有下载地址）", rel)
		}
	}
	if lbl := tk.Snapshot().Label; lbl != "" {
		t.Fatalf("下完以后进度那一格不该还停在「%s」（接下来是安装器在跑，不是在下载）", lbl)
	}
	log := strings.Join(tk.Snapshot().Log, "\n")
	for _, want := range []string{"按官方校验值预先下载依赖库：共 3 个，已有 0 个", "⚠ 1 个依赖库未能预先下载，将由安装器自行下载：c-3.0.jar"} {
		if !strings.Contains(log, want) {
			t.Fatalf("日志里应有「%s」：\n%s", want, log)
		}
	}

	// 下进缓存的由 restoreCachedLibraries 放进服务器文件夹，安装器看到文件在、校验对得上就不再下
	restoreCachedLibraries(context.Background(), tk, dir, installer)
	if got, err := os.ReadFile(filepath.Join(dir, "libraries", filepath.FromSlash(relB))); err != nil || string(got) != string(b) {
		t.Fatalf("B 应放进服务器文件夹：%v", err)
	}

	// 再来一次（重试、再建一台）：缓存里有的不再下，只有 C 还要试
	before := mirror.total() + official.total()
	dir2 := filepath.Join(t.TempDir(), "srv2")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	tk2, _ := tasks.NewManager().New("新建", []string{"安装服务端"})
	if err := prefetchInstallerLibraries(context.Background(), tk2, dir2, installer); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(tk2.Snapshot().Log, "\n"), "共 3 个，已有 2 个") {
		t.Fatalf("第二次应认出缓存里已有的两个：\n%s", strings.Join(tk2.Snapshot().Log, "\n"))
	}
	if got := mirror.total() + official.total() - before; got != 6 { // 只有 C：镜像、官方各 3 轮
		t.Fatalf("第二次只该再试 C（镜像、官方各 3 轮共 6 次），实际 %d 次", got)
	}
}

// 「仅官方源」：依赖库只从官方下，不碰镜像。
func TestPrefetchInstallerLibrariesOfficialOnly(t *testing.T) {
	oldCache, oldBase, oldAppBase := app.CacheDir, libMirrorBase, app.Base
	app.CacheDir = filepath.Join(t.TempDir(), "cache")
	app.Base = t.TempDir() // 改设置会落盘：别写进包目录
	t.Cleanup(func() { app.CacheDir, libMirrorBase, app.Base = oldCache, oldBase, oldAppBase })
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.Source = "official"; return nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil }) })

	a := []byte("library A")
	rel := "com/example/a/1.0/a-1.0.jar"
	mirror := newLibServer(map[string][]byte{"/maven/" + rel: a})
	defer mirror.Close()
	official := newLibServer(map[string][]byte{"/releases/" + rel: a})
	defer official.Close()
	libMirrorBase = mirror.URL + "/maven/"
	prof, _ := json.Marshal(map[string]any{"libraries": []any{libEntry(rel, official.URL+"/releases/"+rel, sha1hex(a))}})
	dir := t.TempDir()
	installer := filepath.Join(dir, "forge-installer.jar")
	makeFakeInstallerJar(t, installer, map[string][]byte{"install_profile.json": prof})

	tk, _ := tasks.NewManager().New("新建", []string{"安装服务端"})
	if err := prefetchInstallerLibraries(context.Background(), tk, dir, installer); err != nil {
		t.Fatal(err)
	}
	if mirror.total() != 0 || official.count("/releases/"+rel) != 1 {
		t.Fatalf("仅官方源时不该碰镜像：镜像 %d 次，官方 %d 次", mirror.total(), official.count("/releases/"+rel))
	}
}

// SwitchLogger（dl.Request.OnSwitch 用，安装、整合包、预下依赖库、待装清单、已装模组的在线更新都接它）：
// 任务日志记一行「从 A 下载 X 速度过慢（约 N/秒），已切换至 B」，快照里有 netSwitch，任务页据此出「已切换至 B（原线路速度过慢）」。
func TestSwitchLogger(t *testing.T) {
	tk, _ := tasks.NewManager().New("安装待装清单 测试服", []string{"下载"})
	tk.StartStep(0)
	SwitchLogger(tk, "sodium-0.5.8.jar")("mod.mcimirror.top", "cdn.modrinth.com", 38<<10)
	s := tk.Snapshot()
	if want := "从 mod.mcimirror.top 下载 sodium-0.5.8.jar 速度过慢（约 38 KB/秒），已切换至 cdn.modrinth.com"; !slices.Contains(s.Log, want) {
		t.Errorf("任务日志里应有「%s」：%v", want, s.Log)
	}
	if s.NetSwitch == nil || s.NetSwitch.Host != "cdn.modrinth.com" || s.NetSwitch.From != "mod.mcimirror.top" {
		t.Errorf("快照里应有 netSwitch：%+v", s.NetSwitch)
	}
}
