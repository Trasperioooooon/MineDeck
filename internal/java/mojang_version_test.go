package java

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"testing"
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
	n.hosts["java.example"] = &fileSite{files: map[string][]byte{
		"/all.json":      []byte(fmt.Sprintf(`{"linux":{"jre":[%s]}}`, entries)),
		"/selected.json": []byte(fmt.Sprintf(`{"files":{"bin/java":{"type":"file","executable":true,"downloads":{"raw":{"url":"https://java.example/java","sha1":"%x","size":%d}}}}}`, sha1.Sum(body), len(body))),
		"/java":          body,
	}}
	dest := t.TempDir()
	if err := fetchMojang(t.Context(), major, dest, t.Logf, nil, nil, []string{"https://java.example/all.json"}); err != nil {
		t.Fatalf("应下载 %s：%v", want, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != string(body) {
		t.Fatalf("应完整取到 %s：%q %v", want, b, err)
	}
}
