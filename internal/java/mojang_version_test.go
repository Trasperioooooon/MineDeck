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
		"8u": 0, "8u-1": 0, "8ufoo": 0, "8u51x": 0, "18u51": 0,
	} {
		if got := runtimeMajor(name); got != want {
			t.Errorf("%q 得到 %d，应为 %d", name, got, want)
		}
	}
}

func TestMojangJava8Manifest(t *testing.T) {
	useJavaPlatform(t, "linux", "amd64")
	sourcesIn(t, "official")
	n := useMemNet(t)
	body := []byte("runtime file")
	n.hosts["java.example"] = &fileSite{files: map[string][]byte{
		"/all.json": []byte(`{"linux":{"jre-legacy":[{"version":{"name":"8u51-cacert462b08"},"manifest":{"url":"https://java.example/old.json"}},{"version":{"name":"8u202"},"manifest":{"url":"https://java.example/new.json"}}]}}`),
		"/new.json": []byte(fmt.Sprintf(`{"files":{"bin/java":{"type":"file","executable":true,"downloads":{"raw":{"url":"https://java.example/java","sha1":"%x","size":%d}}}}}`, sha1.Sum(body), len(body))),
		"/java":     body,
	}}
	dest := t.TempDir()
	if err := fetchMojang(t.Context(), 8, dest, t.Logf, nil, nil, []string{"https://java.example/all.json"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "java")); err != nil || string(b) != string(body) {
		t.Fatalf("应完整取到 8u202：%q %v", b, err)
	}
}
