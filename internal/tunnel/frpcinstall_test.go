package tunnel

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/procutil"
)

// 下载成了、解压或放进文件夹那一步没成时卡片上说什么：首次准备带手动放的办法，换版本时不带（还有原来的可用）。

var errPlaced = errors.New("改名被拦下了")

// failRename 这个用例里，把临时文件改成正式名字的那一步总是失败；挪开、放回旧文件（换版本）不受影响。
func failRename(t *testing.T) {
	t.Helper()
	old := renameFile
	t.Cleanup(func() { renameFile = old })
	renameFile = func(from, to string) error {
		if strings.HasSuffix(from, ".part") {
			return errPlaced
		}
		return old(from, to)
	}
}

// 三家首次准备 frpc 时放不进文件夹：报错带手动放的确切文件名和文件夹，原因在最后、错误链认得出；
// 那个文件夹已经建好，里面没有留下东西。
func TestFirstInstallFailureTellsManualWay(t *testing.T) {
	for _, tc := range []struct {
		id, step, manual string
		setup            func(f *frpcFake)
	}{
		{"openfrp", "安装 OpenFrp 的 frpc 没成（下次启动隧道会自动再试", "把里面的 frpc_windows_amd64.exe 放入 ", func(f *frpcFake) {
			body := openfrpZip(t, string(fakeFrpcExe()))
			f.set(func(f *frpcFake) { f.files["/client/OF_t1/"+openfrpArchive()] = body })
		}},
		{"natfrp", "安装樱花穿透的 frpc 没成（下次启动隧道会自动再试", "在「软件下载」里下载 frpc_windows_amd64.exe，放入 ", func(f *frpcFake) {
			f.sakura(sakuraV1, append(fakeFrpcExe(), "樱花官方的"...))
		}},
		{"custom", "安装 frp 官方的 frpc 没成（下次启动隧道会自动再试", "把里面的 frpc.exe 放入 ", func(f *frpcFake) {
			body := frpZip(t, frpEntry{"frp/frpc.exe", string(fakeFrpcExe())}, frpEntry{"frp/pad.txt", frpPad})
			useFrpSHA256(t, sha256Hex(body))
			name, _, _ := frpPackage()
			f.set(func(f *frpcFake) {
				f.files["/fatedier/frp/releases/download/v"+frpVersion+"/"+name] = body
				f.files["/https://github.com/fatedier/frp/releases/download/v"+frpVersion+"/"+name] = body
			})
		}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			f := newFrpcFake(t)
			tc.setup(f)
			failRename(t)
			dir := frpcDir(tc.id)
			got, err := providerOf(tc.id).EnsureFrpc(procutil.NewConsole())
			if got != "" || !errors.Is(err, errPlaced) {
				t.Fatalf("放不进去应报错、认得出原因：%q %v", got, err)
			}
			if msg := err.Error(); !strings.HasPrefix(msg, tc.step) || !strings.Contains(msg, tc.manual+dir+" 文件夹") || !strings.HasSuffix(msg, errPlaced.Error()) {
				t.Fatalf("应带手动放的办法，原因在最后：%s", msg)
			}
			if ents, rerr := os.ReadDir(dir); rerr != nil || len(ents) != 0 {
				t.Fatalf("文件夹应建好、是空的：%v %v", ents, rerr)
			}
		})
	}
}

// OpenFrp 的包里没有 frpc：同样带手动放的办法，说清里面没有；缓存的包删掉，下次重新下载。
func TestOpenfrpArchiveWithoutFrpcTellsManualWay(t *testing.T) {
	f := newFrpcFake(t)
	body := frpZip(t, frpEntry{"README.txt", frpPad})
	f.set(func(f *frpcFake) { f.files["/client/OF_t1/"+openfrpArchive()] = body })
	_, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err == nil || !strings.HasPrefix(err.Error(), "安装 OpenFrp 的 frpc 没成") || !strings.Contains(err.Error(), "可以自己从 OpenFrp 官网下载") ||
		!strings.HasSuffix(err.Error(), "解压后未找到可执行文件") {
		t.Fatalf("包里没有 frpc 的说法：%v", err)
	}
	if _, serr := os.Stat(openfrpArchiveCache("OF_t1")); !os.IsNotExist(serr) {
		t.Fatalf("没用的缓存应删掉：%v", serr)
	}
}

// 刚下好就被杀毒软件拿走的：不套「安装没成、手动放」的说法，仍认成 frpc 不见了，卡片上走 blocked.go 的说明。
func TestFirstInstallGoneIsNotInstallFailure(t *testing.T) {
	f := newFrpcFake(t)
	f.sakura(sakuraV1, append(fakeFrpcExe(), "樱花官方的"...))
	old := renameFile
	t.Cleanup(func() { renameFile = old })
	renameFile = func(from, to string) error {
		_ = os.Remove(from)
		return old(from, to)
	}
	_, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if !errors.Is(err, errFrpcGone) || strings.Contains(err.Error(), "没成") {
		t.Fatalf("应认成 frpc 不见了：%v", err)
	}
	if _, ok := frpcBlockedHint(err, frpcDir("natfrp")); !ok {
		t.Fatalf("应给被拦下的说明：%v", err)
	}
}

// 换版本时放不进去：照用原来的，日志里只说原因。这时叫人手动下载、又说「下次启动会再试」，和「30 分钟之内不重试」对不上。
func TestReplaceFailureOmitsManualWay(t *testing.T) {
	f := newFrpcFake(t)
	useFrpcMemo(t, 0, 0, 30*time.Minute)
	f.sakura(sakuraV2, append(fakeFrpcExe(), "樱花新版"...))
	exe := filepath.Join(frpcDir("natfrp"), "frpc_windows_amd64.exe")
	mine := append(fakeFrpcExe(), "原来的"...)
	writeFile(t, exe, mine)
	failRename(t)
	con := procutil.NewConsole()
	got, err := (natfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, exe) != string(mine) {
		t.Fatalf("换不成应照用原来的：%s %v", got, err)
	}
	lines := strings.Join(con.Lines(), "\n")
	if !strings.Contains(lines, "没换成的原因："+errPlaced.Error()) || strings.Contains(lines, "软件下载") {
		t.Fatalf("控制台：%s", lines)
	}
}

// 文件夹里的 frpc 不能运行时叫人怎么办：会自动下载的设备上说删掉就行；不下载的（系统没接入，或三家都没有这个平台的）不说会下载。
func TestKeptFrpcAdviceFollowsPlatform(t *testing.T) {
	e := &frpcKeptError{kept: []keptFrpc{{"frpc.exe", "不是 Windows 程序"}}, dir: "某文件夹"}
	old := frpcDownloadable
	t.Cleanup(func() { frpcDownloadable = old })
	for _, tc := range []struct {
		name         string
		downloadable bool
		arch         string
		auto         bool
	}{
		{"会下载", true, "amd64", true},
		{"系统没接入", false, "amd64", false},
		{"没有这个平台的", true, "386", false},
	} {
		useFrpcPlatform(t, "windows", tc.arch)
		frpcDownloadable = tc.downloadable
		msg := e.Error()
		if strings.Contains(msg, "MineDeck 会自动下载") != tc.auto || !strings.Contains(msg, "换成能用的 frpc") || !strings.HasSuffix(msg, "它在这个文件夹：某文件夹") {
			t.Errorf("%s：%s", tc.name, msg)
		}
	}
}

// 樱花换版本时，占着新版名字的文件判断不了能不能运行（正被占着）：不叫人马上删掉它，说下次会再检查。
func TestNatfrpUnsureFileIsNotToldToDelete(t *testing.T) {
	useFrpcPlatform(t, "windows", "amd64")
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, frpcPlat.installName()), fakeFrpcExe())
	old := inspectFrpc
	t.Cleanup(func() { inspectFrpc = old })
	for _, tc := range []struct {
		state   exeState
		has, no string
	}{
		{exeUnknown, "下次启动隧道会再检查", "删掉它以后再启动隧道"},
		{exeNotProgram, "删掉它以后再启动隧道，就会换成新版", "下次启动隧道会再检查"},
	} {
		inspectFrpc = func(string) (exeState, string, os.FileInfo) { return tc.state, "原因", nil }
		_, err := spareUnsureFrpc(dir, nil)
		if err == nil || !strings.Contains(err.Error(), tc.has) || strings.Contains(err.Error(), tc.no) {
			t.Errorf("状态 %d：%v", tc.state, err)
		}
	}
}
