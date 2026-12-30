package inst

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
)

// 安装器改写了脚本并报告成功，但没有生成新构建的启动文件。
func runIncompleteInstaller() int {
	if err := putTree(".", map[string]string{
		"run.sh": "installer", "run.bat": "installer", "user_jvm_args.txt": "installer",
	}); err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Println("The server installed successfully")
	return 0
}

func stubNeoBuildDownloads(t *testing.T) {
	t.Helper()
	var jar bytes.Buffer
	zw := zip.NewWriter(&jar)
	for name, data := range map[string][]byte{
		"install_profile.json": []byte(`{"libraries":[]}`),
		"pad":                  make([]byte, 512<<10), // 未压缩的安装器需要达到最小下载大小。
	} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	oldCache, oldClient := app.CacheDir, dl.Client
	t.Cleanup(func() { app.CacheDir, dl.Client = oldCache, oldClient })
	app.CacheDir = t.TempDir()
	dl.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch p := r.URL.Path; {
		case strings.Contains(p, "/neoforge/list/"):
			data = []byte(`[{"version":"21.1.268"}]`)
		case strings.HasSuffix(p, "/version_manifest_v2.json"):
			data = []byte(testManifest)
		case p == "/1.21.1.json":
			data = []byte(`{"javaVersion":{"majorVersion":21},"downloads":{"server":{"url":"https://metadata.example/server.jar"}}}`)
		case strings.HasSuffix(p, "-installer.jar.sha1"):
			data = fmt.Appendf(nil, "%x", sha1.Sum(jar.Bytes()))
		case strings.HasSuffix(p, "-installer.jar"):
			data = jar.Bytes()
		default:
			return nil, fmt.Errorf("未预期的请求 %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
	})}
}

// 保留 switchBuildInstall 和 forgeinstaller.Run，才能验证快照确实发生在安装器启动之前。
func TestSwitchBuildSnapshotsBeforeInstaller(t *testing.T) {
	stubNeoBuildDownloads(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINEDECK_TEST_NEO_INSTALLER", "1")
	const mc, from, to = "1.21.1", "21.1.255", "21.1.268"
	files := fakeInstallerFiles(mcsrc.CoreNeoForge, mc, from)
	files["run.sh"], files["run.bat"] = "old sh", "old bat"
	files["libraries/net/minecraft/server/1.21.1/server-1.21.1.jar"] = "vanilla"
	m, i := reinstallManager(t, Settings{
		Name: "换构建", Core: mcsrc.CoreNeoForge, MC: mc, Build: from,
		JavaMajor: 21, JavaPath: exe, LaunchTarget: fakeLaunchTarget(mcsrc.CoreNeoForge, mc, from),
	}, files)
	id, err := m.SwitchBuildAsync(i.Name, to)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitSwitch(t, m, id)
	if !strings.Contains(snap.Err, "没有装出构建 "+to) || !strings.Contains(strings.Join(snap.Log, "\n"), "The server installed successfully") {
		t.Fatalf("应在安装器运行后因缺少启动文件失败：%s %q", snap.Err, snap.Log)
	}
	for _, name := range []string{"run.sh", "run.bat"} {
		if body := mustRead(t, filepath.Join(i.Dir, name)); body != files[name] {
			t.Errorf("%s 未恢复：%q", name, body)
		}
	}
	if _, err := os.Stat(filepath.Join(i.Dir, "user_jvm_args.txt")); !os.IsNotExist(err) {
		t.Errorf("安装器新增的参数文件未清理：%v", err)
	}
}
