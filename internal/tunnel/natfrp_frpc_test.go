package tunnel

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/procutil"
)

// 这一组测樱花的 frpc 自动下载：照官方 /system/clients 给的这台设备的地址和哈希下，对不上的拒收；
// 跟着樱花的版本换，换不成退回原来的；用户自己放过的、就是当前那一份的照用。

const sakuraV1, sakuraV2 = "0.51.0-sakura-15.1", "0.51.0-sakura-16"

// 文件夹里没有 frpc：下载樱花给这台设备的那一份，放成官方的文件名，记下版本；查询不带任何凭据。
func TestNatfrpDownloadsOfficialFrpc(t *testing.T) {
	f := newFrpcFake(t)
	body := append(fakeFrpcExe(), "樱花官方的"...)
	path := f.sakura(sakuraV1, body)
	con := procutil.NewConsole()
	got, err := (natfrpProvider{}).EnsureFrpc(con)
	want := filepath.Join(frpcDir("natfrp"), "frpc_windows_amd64.exe")
	if err != nil || got != want || readFile(t, got) != string(body) {
		t.Fatalf("应下载樱花官方的 frpc：%s %v", got, err)
	}
	if ver, ok := readFrpcStamp(got, natfrpVersionName); !ok || ver != sakuraV1 {
		t.Fatalf("版本记录：%q %v", ver, ok)
	}
	if f.hitCount("nya.test"+path) != 1 {
		t.Fatalf("应从接口给的地址下载一次：%v", f.hits)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "下载樱花穿透的 frpc（frpc_windows_amd64.exe，版本 "+sakuraV1+"）") {
		t.Fatalf("控制台：%v", con.Lines())
	}
	f.mu.Lock()
	auths := strings.Join(f.auths, "")
	f.mu.Unlock()
	if auths != "" {
		t.Fatalf("查下载信息不该带凭据：%q", auths)
	}
	// 再启动：版本对得上，不再下载
	if again, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || again != want || f.hitCount("nya.test"+path) != 1 {
		t.Fatalf("对得上的版本不该再下：%s %v", again, err)
	}
}

// 下回来的内容和接口给的哈希对不上（被换过、传坏了）：不收，frpc 文件夹里不放东西；报错说清下次会再试、手动放的确切文件名和文件夹。
func TestNatfrpHashMismatchRefused(t *testing.T) {
	f := newFrpcFake(t)
	path := f.sakura(sakuraV1, append(fakeFrpcExe(), "樱花官方的"...))
	f.set(func(f *frpcFake) { f.files[path] = append(fakeFrpcExe(), "被换过的！"...) }) // 一样长，内容不同
	dltest.FastRetry(t)
	dir := frpcDir("natfrp")
	_, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err == nil || !dl.AnyFailure(err, func(e error) bool { return errors.Is(e, dl.ErrVerify) }) ||
		!strings.Contains(err.Error(), "下载樱花穿透的 frpc 没成（下次启动隧道会自动再试") ||
		!strings.Contains(err.Error(), "在「软件下载」里下载 frpc_windows_amd64.exe，放入 "+dir+" 文件夹") {
		t.Fatalf("哈希对不上应拒收：%v", err)
	}
	if exe := findExe(dir); exe != "" {
		t.Fatalf("拒收的不该放进文件夹：%s", exe)
	}
}

// 接口给的这一项不像样：地址不是 https、哈希认不出来、大小不对、版本号有怪字符、没有这台设备的：都不下载。
func TestNatfrpRequestValidation(t *testing.T) {
	good := natfrpBuild{URL: "https://nya.test/frpc_windows_amd64.exe", Hash: strings.Repeat("ab", 16), Size: 100}
	if req, err := natfrpRequest(sakuraV1, good); err != nil || req.MD5 != good.Hash || req.SHA256 != "" || req.MinSize != 100 ||
		filepath.Base(req.Dest) != "frpc_windows_amd64.exe" || filepath.Base(filepath.Dir(req.Dest)) != "natfrp-"+sakuraV1 {
		t.Fatalf("32 位的哈希按 MD5：%+v %v", req, err)
	}
	sha := good
	sha.Hash = strings.Repeat("CD", 32)
	if req, err := natfrpRequest(sakuraV1, sha); err != nil || req.SHA256 != strings.ToLower(sha.Hash) || req.MD5 != "" {
		t.Fatalf("64 位的哈希按 SHA-256：%+v %v", req, err)
	}
	for _, c := range []struct {
		name string
		ver  string
		edit func(b *natfrpBuild)
		want string
	}{
		{"http 的地址", sakuraV1, func(b *natfrpBuild) { b.URL = "http://nya.test/frpc.exe" }, "不是 https"},
		{"带账号的地址", sakuraV1, func(b *natfrpBuild) { b.URL = "https://u:p@nya.test/frpc.exe" }, "不是 https"},
		{"没有主机名", sakuraV1, func(b *natfrpBuild) { b.URL = "https:///frpc.exe" }, "不是 https"},
		{"没有哈希", sakuraV1, func(b *natfrpBuild) { b.Hash = "" }, "校验值认不出来"},
		{"哈希长度不对", sakuraV1, func(b *natfrpBuild) { b.Hash = strings.Repeat("a", 40) }, "校验值认不出来"},
		{"哈希不是十六进制", sakuraV1, func(b *natfrpBuild) { b.Hash = strings.Repeat("zz", 16) }, "校验值认不出来"},
		{"没有大小", sakuraV1, func(b *natfrpBuild) { b.Size = 0 }, "大小不对"},
		{"太大", sakuraV1, func(b *natfrpBuild) { b.Size = natfrpMaxSize + 1 }, "大小不对"},
		{"版本号带路径", "../x", func(*natfrpBuild) {}, "不认识的字符"},
	} {
		b := good
		c.edit(&b)
		if _, err := natfrpRequest(c.ver, b); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s：应拒绝（%s）：%v", c.name, c.want, err)
		}
	}

	// 接口里没有这台设备的：说清楚，不下载
	f := newFrpcFake(t)
	f.sakura(sakuraV1, fakeFrpcExe())
	useFrpcPlatform(t, "linux", "arm64")
	if _, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err == nil || !strings.Contains(err.Error(), "没有这台设备（linux_arm64）的 frpc") {
		t.Fatalf("没有这台设备的应说清楚：%v", err)
	}
}

// 用户以前自己放的 frpc.exe：和樱花当前给的大小、哈希对得上就照用、记下版本，不下载；对不上（旧版本、下错了）就换成官方的，
// 原来的 frpc.exe 挪走（不然排在前面还会先被挑中）。
func TestNatfrpUserPlacedFrpc(t *testing.T) {
	f := newFrpcFake(t)
	official := append(fakeFrpcExe(), "樱花官方的"...)
	path := f.sakura(sakuraV1, official)
	dir := frpcDir("natfrp")
	mine := filepath.Join(dir, "frpc.exe")
	writeFile(t, mine, official)
	if got, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != mine || f.hitCount(path) != 0 {
		t.Fatalf("就是当前那一份的应照用：%s %v", got, err)
	}
	if ver, ok := readFrpcStamp(mine, natfrpVersionName); !ok || ver != sakuraV1 {
		t.Fatalf("对上了应记下版本：%q %v", ver, ok)
	}

	// 换成一份旧的（自己从别处下的）：换成官方的
	writeFile(t, mine, append(fakeFrpcExe(), "以前自己下的旧版"...))
	con := procutil.NewConsole()
	got, err := (natfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != filepath.Join(dir, "frpc_windows_amd64.exe") || readFile(t, got) != string(official) {
		t.Fatalf("对不上的应换成官方的：%s %v", got, err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatal("旧的 frpc.exe 应挪走，免得还被先挑中")
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "已有的 frpc 读不出版本，不是樱花穿透当前的版本 "+sakuraV1+"，正在更换") {
		t.Fatalf("控制台：%v", con.Lines())
	}
	noBak(t, dir)
}

// 樱花发了新版本：换成新的；新版下不下来时照用原来的、日志里说没换成，过后再试。
func TestNatfrpNewVersionReplacedOrFallsBack(t *testing.T) {
	f := newFrpcFake(t)
	v1 := append(fakeFrpcExe(), "第一版"...)
	f.sakura(sakuraV1, v1)
	exe, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, exe) != string(v1) {
		t.Fatalf("先装上第一版：%s %v", exe, err)
	}
	v2 := append(fakeFrpcExe(), "第二版"...)
	path := f.sakura(sakuraV2, v2)
	f.set(func(f *frpcFake) { delete(f.files, path) }) // 新版的地址先 404
	old := frpcReplaceTimeout
	frpcReplaceTimeout = 500 * time.Millisecond
	t.Cleanup(func() { frpcReplaceTimeout = old })
	con := procutil.NewConsole()
	if got, err := (natfrpProvider{}).EnsureFrpc(con); err != nil || got != exe || readFile(t, got) != string(v1) {
		t.Fatalf("新版下不下来应照用原来的：%s %v", got, err)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "frpc 没换成，先用原来的启动") {
		t.Fatalf("日志：%v", con.Lines())
	}
	f.set(func(f *frpcFake) { f.files[path] = v2 })
	frpcReplaceTimeout = old // 这一次要换成：总时限换回默认的，机器忙时半秒不够（12-06 起）
	if got, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != exe || readFile(t, got) != string(v2) {
		t.Fatalf("新版下得到以后应换上：%s %v", got, err)
	}
	if ver, _ := readFrpcStamp(exe, natfrpVersionName); ver != sakuraV2 {
		t.Fatalf("版本记录：%q", ver)
	}
	noBak(t, frpcDir("natfrp"))
}

// 文件夹里没有 frpc 时，没查到的结果不记着用：报错说「下次启动会自动再试」，马上再启动一次就真的再查一次。
// 已经有 frpc 的照旧共用半分钟内没查到的结果（照用已有的，不必每次都等一遍超时）。
func TestNatfrpFreshRetriesFailedQuery(t *testing.T) {
	f := newFrpcFake(t)
	useFrpcMemo(t, 5*time.Minute, 30*time.Second, 0)
	f.set(func(f *frpcFake) { f.sakuraVer, f.sakuraArchs = sakuraV1, nil }) // 下载列表里没有这台设备的
	if _, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err == nil || !strings.Contains(err.Error(), "没能向樱花穿透查到 frpc 的版本和下载地址") {
		t.Fatalf("第一次应查不到：%v", err)
	}
	body := append(fakeFrpcExe(), "樱花官方的"...)
	f.sakura(sakuraV1, body)
	got, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, got) != string(body) || f.hitCount(sakuraQuery) != 2 {
		t.Fatalf("马上再启动应重新查、下载：%s %v（查了 %d 次）", got, err, f.hitCount(sakuraQuery))
	}

	// 已经有 frpc：接口坏了，记着没查到的结果，连着两次启动只查一次，都照用已有的
	resetFrpcMemo(t)
	f.set(func(f *frpcFake) { f.sakuraArchs = nil })
	before := f.hitCount(sakuraQuery)
	for range 2 {
		if again, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || again != got {
			t.Fatalf("已有的照用：%s %v", again, err)
		}
	}
	if n := f.hitCount(sakuraQuery) - before; n != 1 {
		t.Fatalf("已有 frpc 时没查到的结果应共用：查了 %d 次", n)
	}
}

// 按 Linux amd64 / arm64 走一遍：下的是 frpc_linux_<arch>（单文件 ELF），放进去可执行；MD5 与 SHA-256 均认。
func TestNatfrpLinuxDownload(t *testing.T) {
	for _, tc := range []struct {
		arch    string
		machine uint16
		sha256  bool
	}{
		{"amd64", uint16(elf.EM_X86_64), false},
		{"arm64", uint16(elf.EM_AARCH64), true},
	} {
		t.Run("linux_"+tc.arch, func(t *testing.T) {
			useFrpcPlatform(t, "linux", tc.arch)
			f := newFrpcFake(t)
			body := fakeELFArch(4096, tc.machine)
			path := f.sakura(sakuraV1, body)
			key := "linux_" + tc.arch
			wantName := "frpc_" + key
			if tc.sha256 {
				sum := sha256.Sum256(body)
				f.set(func(f *frpcFake) { f.sakuraArchs[key]["hash"] = hex.EncodeToString(sum[:]) })
			}
			got, err := (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
			if err != nil || got != filepath.Join(frpcDir("natfrp"), wantName) || readFile(t, got) != string(body) || !isExecutable(t, got) {
				t.Fatalf("应下 Linux %s 的 frpc、可执行：%s %v", tc.arch, got, err)
			}
			if !strings.HasSuffix(path, "/"+wantName) {
				t.Fatalf("下载地址：%s", path)
			}
			if gotManual := natfrpManual(frpcDir("natfrp")); !strings.Contains(gotManual, wantName) {
				t.Fatalf("natfrpManual 应包含 %s：%s", wantName, gotManual)
			}
		})
	}
}
