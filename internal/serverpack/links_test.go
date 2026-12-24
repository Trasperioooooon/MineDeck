package serverpack

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/clientpack"
)

// mkJunction 建一个目录联接（mklink /J，不要管理员）；只在明确缺权限、文件系统不支持时跳过。
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("目录联接是 Windows 上的东西")
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		low := strings.ToLower(string(out))
		if strings.Contains(low, "privilege") || strings.Contains(low, "not support") || strings.Contains(low, "权限") || strings.Contains(low, "不支持") {
			t.Skipf("建不了目录联接：%v %s", err, out)
		}
		t.Fatalf("建不了目录联接：%v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

func writeFiles(t testing.TB, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// 客户端文件夹里的链接：用户亲手选的文件夹本身是目录联接（.minecraft 挪到了别的盘）的，照常跟进去复制；
// 里面的联接一律不跟——游戏文件夹里指到外面的文件夹不复制，versions、.minecraft 是联接的不进去找游戏文件夹。
func TestFolderSourceLinks(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "otherdisk", ".minecraft")
	writeFiles(t, real, map[string]string{
		"mods/a.jar":    "jar",
		"config/a.toml": "a=1",
		"versions/1.20.1-forge/1.20.1-forge.json": `{"id":"1.20.1-forge","inheritsFrom":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`,
	})
	outside := filepath.Join(base, "outside")
	writeFiles(t, outside, map[string]string{"secret.txt": "s", "PackA/mods/b.jar": "jar"})
	mkJunction(t, filepath.Join(real, "extern"), outside)
	mkJunction(t, filepath.Join(real, "config", "extern"), outside)

	// 选的就是联接
	link := filepath.Join(base, "link")
	mkJunction(t, link, real)
	cs, err := clientpack.Discover(t.Context(), link, true)
	if err != nil || len(cs) != 1 || cs[0].Game != "." {
		t.Fatalf("选的文件夹本身是联接：%+v %v", cs, err)
	}
	if info, err := ClientInfo(cs[0], true); err != nil || info.Loader != "47.4.29" {
		t.Fatalf("认版本：%+v %v", info, err)
	}
	stage := filepath.Join(t.TempDir(), "stage")
	if _, err := StageClient(t.Context(), ClientSource{link, true, cs[0]}, stage, StageOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"mods/a.jar", "config/a.toml"} {
		if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(rel))); err != nil {
			t.Errorf("根是联接时也应复制 %s：%v", rel, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(stage, "extern")); err == nil {
		t.Error("游戏文件夹里指到外面的联接不该复制")
	}
	if _, err := os.Lstat(filepath.Join(stage, "config", "extern")); !os.IsNotExist(err) {
		t.Errorf("已读取的配置文件夹内的联接不该复制：%v", err)
	}

	// 外面那层里的 versions 是联接：不进去找
	pick := filepath.Join(base, "pick")
	os.MkdirAll(pick, 0o755)
	mkJunction(t, filepath.Join(pick, "versions"), outside)
	if got, err := clientpack.Discover(t.Context(), pick, true); err == nil {
		t.Errorf("versions 是联接时不该进去找游戏文件夹：%+v", got)
	}

	// 外面那层里的 .minecraft 是联接：不进去找，告诉用户直接选它
	pcl := filepath.Join(base, "pcl")
	os.MkdirAll(pcl, 0o755)
	mkJunction(t, filepath.Join(pcl, ".minecraft"), real)
	if got, err := clientpack.Discover(t.Context(), pcl, true); err == nil || !strings.Contains(err.Error(), ".minecraft") {
		t.Errorf(".minecraft 是联接时应让用户直接选它：%+v %v", got, err)
	}
}

func TestClientModJunction(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"mods/a.jar": "a", "data/file": "x"})
	mods := filepath.Join(root, "mods")
	mkJunction(t, filepath.Join(mods, "link.jar"), filepath.Join(root, "data"))
	got, err := clientpack.Discover(t.Context(), root, true)
	if err != nil || len(got) != 1 || got[0].ModCount != 1 {
		t.Fatalf("目录联接不能计作模组：%+v %v", got, err)
	}
	r, err := os.OpenRoot(mods)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if hasMod(r, "link.jar", 1024) || !hasMod(r, "a.jar", 1024) {
		t.Error("本地补齐应排除目录联接、保留普通文件")
	}
}

// OneDrive 这类云同步的文件在 Windows 上报 ModeIrregular，和目录联接分不开，测试里造不出来：只测判断本身。
func TestCloudFileModes(t *testing.T) {
	for _, c := range []struct {
		name          string
		typ, followed fs.FileMode
		want          bool
	}{
		{"云同步的文件：跟过去还是它自己", fs.ModeIrregular, fs.ModeIrregular, true},
		{"云同步的文件：跟过去是普通文件", fs.ModeIrregular, 0, true},
		{"目录联接：跟过去是文件夹", fs.ModeIrregular, fs.ModeDir, false},
		{"云同步目录", fs.ModeIrregular, fs.ModeDir | fs.ModeIrregular, false},
		{"带链接标志的重解析点", fs.ModeIrregular | fs.ModeSymlink, 0, false},
		{"符号链接", fs.ModeSymlink, 0, false},
		{"设备", fs.ModeIrregular, fs.ModeDevice, false},
		{"普通文件不走这一条", 0, 0, false},
	} {
		if got := clientpack.CloudFileModes(c.typ, c.followed); got != c.want {
			t.Errorf("%s：%v", c.name, got)
		}
	}
	if !clientpack.FileLike(fs.ModeIrregular|0o644) || !clientpack.FileLike(0o644) || clientpack.FileLike(fs.ModeDir) || clientpack.FileLike(fs.ModeSymlink) {
		t.Error("fileLike：普通文件和只带 ModeIrregular 的才算")
	}
}
