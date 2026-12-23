package inst

import (
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
)

// 网很差（连得上、一直不回话）时接管不在第一步干等。版本在本地清单里：选好了 Java 的一次都不联网，log4shell 防护照样按版本判断；
// 没选 Java 的问官方最多等 adoptMetaWait，到点用服务端自己写的，再没有就按本地清单推。两种接管（原位置、复制一份）都是。
func TestAdoptDoesNotWaitForSlowNetwork(t *testing.T) {
	var asked atomic.Int32
	old, oldWait := dl.Client.Transport, adoptMetaWait
	adoptMetaWait = 100 * time.Millisecond
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		asked.Add(1)
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(30 * time.Second): // 没有设时限的话，用例在这里露馅
			t.Errorf("一直等着没有回话的网络：%s", r.URL)
			return nil, http.ErrHandlerTimeout
		}
	})
	t.Cleanup(func() { dl.Client.Transport, adoptMetaWait = old, oldWait })

	for _, c := range []struct {
		name      string
		jar       string
		mc        string
		javaMajor int
		log       string
		offline   bool // 一次都不该联网
		log4j     bool
	}{
		{"选好了 Java", manifestOf("net.minecraft.bundler.Main") + `|version.json={"id":"1.18"}`, "1.18", 17, "按你选的用 Java 17", true, true},
		{"服务端自己写着", manifestOf("net.minecraft.bundler.Main") + `|version.json={"id":"1.20.1","java_version":17}`, "1.20.1", 0, "服务端自己写明需要 Java 17", false, false},
		{"服务端没写，按本地清单", manifestOf("net.minecraft.bundler.Main") + `|version.json={"id":"1.20.1"}`, "1.20.1", 0, "按本地的版本清单，MC 1.20.1 使用 Java 17", false, false},
	} {
		for _, place := range []string{"inplace", "copy"} {
			t.Run(c.name+"/"+place, func(t *testing.T) {
				m, user := adoptEnv(t)
				dir := filepath.Join(user, "srv")
				writeTree(t, dir, map[string]string{"server.jar": "zip:" + c.jar, "eula.txt": "eula=true\n"})
				asked.Store(0)
				began := time.Now()
				id, err := m.AdoptAsync(AdoptReq{Dir: dir, Name: "慢网", Core: mcsrc.CoreVanilla, MC: c.mc, LaunchTarget: "jar:server.jar", JavaMajor: c.javaMajor, Place: place, Root: app.ServersDir})
				if err != nil {
					t.Fatal(err)
				}
				sn := waitTask(t, m, id)
				if sn.Err != "" {
					t.Fatalf("接管失败：%s\n%s", sn.Err, strings.Join(sn.Log, "\n"))
				}
				if d := time.Since(began); d > 15*time.Second {
					t.Errorf("接管用了 %s", d)
				}
				if log := strings.Join(sn.Log, "\n"); !strings.Contains(log, c.log) {
					t.Errorf("日志应有 %q：%s", c.log, log)
				}
				if n := asked.Load(); c.offline && n != 0 {
					t.Errorf("本地清单认得这个版本，选好了 Java 就不该联网：问了 %d 次", n)
				}
				i, err := m.Get("慢网")
				if err != nil {
					t.Fatal(err)
				}
				has := strings.Contains(strings.Join(i.ExtraJVM, " "), log4jNoLookups)
				if i.JavaMajor != 17 || has != c.log4j {
					t.Errorf("Java %d，log4shell 防护 %v，应为 17、%v：%q", i.JavaMajor, has, c.log4j, i.ExtraJVM)
				}
			})
		}
	}
}
