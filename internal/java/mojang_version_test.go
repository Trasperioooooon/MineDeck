package java

import (
	"crypto/sha1"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/dl/dltest"
	"minedeck/internal/tasks"
)

func TestMojangLegacyRuntimeMajor(t *testing.T) {
	for name, want := range map[string]int{
		"8u51-cacert462b08": 8, "8u202": 8, "8u51": 8, "1.8.0_412": 8, "16.0.1.9.1": 16, "21.0.3": 21,
		"8u202b08": 8, "8u51-b16": 8, "8u51b": 0, "8u51b3x": 0, "8ub09": 0,
		"8u": 0, "8u-1": 0, "8ufoo": 0, "8u51x": 0, "18u51": 0,
	} {
		if got := runtimeMajor(name); got != want {
			t.Errorf("%q 得到 %d，应为 %d", name, got, want)
		}
	}
}

func TestMojangJava8Manifest(t *testing.T) {
	for _, tc := range []struct {
		major        int
		older, newer string
		noURL        bool
	}{
		{8, "8u51-cacert462b08", "8u202", false},
		{8, "8u202", "1.8.0_412", false},
		{8, "1.8.0_51-b16", "1.8.0_412", false},
		{8, "8u51-cacert462b08", "8u51b16", false},
		{8, "8u51-cacert462b08", "8u51.1", false},
		{8, "8u202-b06", "8u202b08", false},
		{8, "8u51-cacert462b08", "8u202", true},
		{17, "17.0.21+9", "17.0.21.1+2", false},
		{21, "21+35", "21.0.5+11", false},
	} {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_%s/无地址=%t/倒序=%t", tc.older, tc.newer, tc.noURL, reversed), func(t *testing.T) {
				const selected = "https://java.example/selected.json"
				olderURL, newerURL, want := "https://java.example/old.json", selected, tc.newer
				if tc.noURL {
					olderURL, newerURL, want = selected, "", tc.older
				}
				const entry = `{"version":{"name":%q},"manifest":{"url":%q}}`
				a, b := fmt.Sprintf(entry, tc.older, olderURL), fmt.Sprintf(entry, tc.newer, newerURL)
				if reversed {
					a, b = b, a
				}
				entries := a + "," + b
				fetchManifestRuntime(t, tc.major, entries, want)
			})
		}
	}
}

func fetchManifestRuntime(t *testing.T, major int, entries, want string) {
	t.Helper()
	useJavaPlatform(t, "linux", "amd64")
	sourcesIn(t, "official")
	n := useMemNet(t)
	body := []byte("runtime file")
	n.hosts["java.example"] = mojangRuntimeSite("linux", entries, body)
	dest := t.TempDir()
	if err := fetchMojang(t.Context(), major, dest, t.Logf, nil, nil, []string{"https://java.example/all.json"}); err != nil {
		t.Fatalf("应下载 %s：%v", want, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != string(body) {
		t.Fatalf("应完整取到 %s：%q %v", want, b, err)
	}
}

func mojangRuntimeSite(platform, entries string, body []byte) *fileSite {
	return &fileSite{files: map[string][]byte{
		"/all.json":      []byte(fmt.Sprintf(`{%q:{"jre":[%s]}}`, platform, entries)),
		"/selected.json": []byte(fmt.Sprintf(`{"files":{"bin/%s":{"type":"file","executable":true,"downloads":{"raw":{"url":"https://java.example/java","sha1":"%x","size":%d}}}}}`, javaPlat.exeName(), sha1.Sum(body), len(body))),
		"/java":          body,
	}}
}

func TestEnsureJava8Notice(t *testing.T) {
	old := mojangRuntimeAll
	t.Cleanup(func() { mojangRuntimeAll = old })
	mojangRuntimeAll = "https://java.example/all.json"
	useAdoptium(t, "https://api.example")

	for _, tc := range []struct {
		name, os, platform string
		major              int
		mojangVersion      string // 空表示 Adoptium 下载成功
		wantErr            bool
		wantNotices        int
	}{
		{"MojangWindows8", "windows", "windows-x64", 8, "8u51-cacert462b08", false, 1},
		{"MojangLinux8", "linux", "linux", 8, "8u202", false, 1},
		{"Adoptium8", "windows", "", 8, "", false, 0},
		{"Mojang17", "linux", "linux", 17, "17.0.21", false, 0},
		{"Mojang8DownloadFailed", "linux", "linux", 8, "8u202", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useJavaPlatform(t, tc.os, "amd64")
			sourcesIn(t, "official")
			n := useMemNet(t)
			if tc.mojangVersion == "" {
				const name = "OpenJDK8U-jre_x64_windows_hotspot_8u442b06.zip"
				zip, sha := makeJREZipBytes(t, "adoptium")
				n.hosts["api.example"] = adoptiumAPI(map[string][]adoptiumPkg{"jre": {{name, sha, "https://adoptium.example/" + name}}}, nil)
				n.hosts["adoptium.example"] = &fileSite{files: map[string][]byte{"/" + name: zip}}
			} else {
				n.hosts["api.example"] = http.NotFoundHandler()
				entry := fmt.Sprintf(`{"version":{"name":%q},"manifest":{"url":"https://java.example/selected.json"}}`, tc.mojangVersion)
				site := mojangRuntimeSite(tc.platform, entry, []byte("mojang"))
				if tc.wantErr {
					dltest.FastRetry(t)
					delete(site.files, "/java")
				}
				n.hosts["java.example"] = site
			}

			task, _ := tasks.NewManager().New("test", nil)
			_, err := Ensure(t.Context(), tc.major, task.Logf, nil, nil)
			s := task.WebSnapshot()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Ensure: %v，日志 %q", err, s.Log)
			}
			var notices int
			official := -1
			for _, meta := range s.LogMeta {
				if meta.Msg == nil {
					continue
				}
				switch meta.Msg.ID {
				case "runtime.official":
					official = meta.Index
				case "runtime.mojangOldJava8":
					notices++
					if official < 0 || meta.Index <= official || !strings.Contains(s.Log[meta.Index], "较旧") {
						t.Errorf("版本提示应在 Mojang 版本之后写入：%q", s.Log)
					}
				}
			}
			if (official >= 0) != (tc.mojangVersion != "") {
				t.Fatalf("运行时来源不符：%q", s.Log)
			}
			if notices != tc.wantNotices || strings.Count(strings.Join(s.Log, "\n"), "较旧") != tc.wantNotices {
				t.Errorf("版本较旧提示 %d 条，期望 %d 条，日志 %q", notices, tc.wantNotices, s.Log)
			}
		})
	}
}
