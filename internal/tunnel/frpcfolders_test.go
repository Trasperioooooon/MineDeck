package tunnel

import (
	"path/filepath"
	"strings"
	"testing"
)

// FrpcFolders 要把 frpc 落地的地方都包进去：解压、运行的各家文件夹，和下载缓存里的压缩包、樱花的 exe（下载残片 .part 跟在旁边）。
// 哪一处搬出了这两个文件夹，窗口版加进 Windows 安全中心排除项的就漏了它（cmd/minedeck/defender_windows.go），frpc 照样在那里被拦。
func TestFrpcFoldersCoverFrpcFiles(t *testing.T) {
	tempBase(t)
	dirs := FrpcFolders()
	if len(dirs) != 2 {
		t.Fatalf("应是两个文件夹：%q", dirs)
	}
	under := func(p string) bool {
		for _, d := range dirs {
			if rel, err := filepath.Rel(d, p); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return true
			}
		}
		return false
	}
	req, err := natfrpRequest("0.51.0-sakura-12", natfrpBuild{URL: "https://example.com/frpc.exe", Hash: strings.Repeat("a", 32), Size: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		frpcDir("openfrp"), frpcDir("natfrp"), frpcDir("custom"),
		openfrpArchiveCache("0.61.1-20250101"),
		req.Dest, req.Dest + ".part",
		filepath.Join(frpcCacheDir(), "frp_0.61.1_windows_amd64.zip"), // frp 官方的包（customProvider 拼在 frpcCacheDir 底下）
		filepath.Join(frpcDir("openfrp"), ".minedeck-unzip-1.part"),   // 解压的临时文件
	} {
		if !under(p) {
			t.Errorf("%s 不在 %q 里面", p, dirs)
		}
	}
}
