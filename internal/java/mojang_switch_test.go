package java

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"

	"minedeck/internal/mcsrc"
)

func TestMojangFileSwitch(t *testing.T) {
	useJavaPlatform(t, "linux", "amd64")
	sourcesIn(t, "auto")
	n := useMemNet(t)
	old := mojangRuntimeAll
	t.Cleanup(func() { mojangRuntimeAll = old })
	mojangRuntimeAll = "https://metadata.example/all.json"
	file := fmt.Sprintf("https://piston-data.mojang.com:%d/java", 10000+memNetSeq.Add(1))
	pair := mcsrc.URLPair(file)
	if len(pair) != 2 {
		t.Fatalf("应有两条线路：%v", pair)
	}
	mirror, _ := url.Parse(pair[0])
	official, _ := url.Parse(pair[1])
	data := bytes.Repeat([]byte("j"), 2<<20)
	n.hosts["metadata.example"] = &fileSite{files: map[string][]byte{
		"/all.json":      []byte(`{"linux":{"delta":[{"version":{"name":"21.0.3"},"manifest":{"url":"https://metadata.example/manifest.json"}}]}}`),
		"/manifest.json": []byte(fmt.Sprintf(`{"files":{"bin/java":{"type":"file","downloads":{"raw":{"url":%q,"sha1":"%x","size":%d}}}}}`, file, sha1.Sum(data), len(data))),
	}}
	for _, host := range []string{mirror.Host, official.Host} {
		n.hosts[host] = &fileSite{files: map[string][]byte{"/java": data}}
	}
	n.rate[mirror.Host], n.rate[official.Host] = 10<<10, 10<<20
	dest := t.TempDir()
	var logs logLines
	var switched string
	synctest.Test(t, func(t *testing.T) {
		err := fromMojangTo(t.Context(), 21, dest, logs.logf, nil, func(from, to string) { switched = from + " " + to })
		if err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(switched, official.Hostname()) || !strings.Contains(logs.String(), "下载 java 速度过慢") {
		t.Fatalf("应同时通知任务和日志：%q %s", switched, logs.String())
	}
}
