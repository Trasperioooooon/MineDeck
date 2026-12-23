package tunnel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/procutil"
)

// 这一组是 12-05 跨家族复审（Gemini 4 Carbon）以后补的：退出说明不盖掉 frpc 自己报的错、樱花换版本不删用户放的东西、
// 挪开旧文件放不回去时照实报、解压和认程序的几处加固、问版本那一步设限、等锁时说一句。

// frpc 意外退出时卡片和控制台上说什么（noteExitLocked）：
// frpc 自己报过具体的错就留着它；OpenFrp 拿不到配置的，这次连上过的不说「版本旧了」；两种说法都叫人核对用户密钥和隧道 ID。
func TestExitNoteKeepsSpecificError(t *testing.T) {
	tempBase(t)
	m := NewManager()
	outdated := func(online bool) *runState {
		return &runState{openfrpOutdated: true, openfrpNoConfig: true, online: online}
	}
	note := func(rs *runState, before, gone string) (card, line string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.lastErr["t"] = before
		line = m.noteExitLocked("t", rs, gone, "frpc 意外退出（退出码 1）")
		return m.lastErr["t"], line
	}

	// frpc 自己报过错（handleLine 记下的那一行）：留着，控制台说通用的那句，不拿版本的猜测盖掉
	card, line := note(outdated(false), "[E] 登录失败：用户密钥不对", "")
	if card != "[E] 登录失败：用户密钥不对" || strings.Contains(line, "版本") || !strings.Contains(line, "frpc 意外退出") {
		t.Fatalf("具体的错应留着：卡片 %q，控制台 %q", card, line)
	}
	// 没报过错、这次也没连上过：多半是版本旧了被拒，叫人核对用户密钥和隧道 ID
	card, line = note(outdated(false), "", "")
	if !strings.Contains(card, "多半是客户端版本旧了被拒") || !strings.HasSuffix(card, "换成新版以后还这样，再核对用户密钥和隧道 ID") || line != "frpc 意外退出："+card {
		t.Fatalf("版本旧了的说法：卡片 %q，控制台 %q", card, line)
	}
	// 这次连上过：不说版本旧了，说没有返回可用配置
	card, _ = note(outdated(true), "", "")
	if strings.Contains(card, "版本") || card != "OpenFrp 没有返回可用的隧道配置。请核对用户密钥和隧道 ID 是否还在，或点「日志」看 frpc 的输出" {
		t.Fatalf("连上过的说法：%q", card)
	}
	// 这次连上过、连上以后报过错、最后因为拿不到配置退出：说拿不到配置，不留着那句旧错
	card, line = note(outdated(true), "connect to local service [127.0.0.1:25565] error: refused", "")
	if !strings.HasPrefix(card, "OpenFrp 没有返回可用的隧道配置") || line != "frpc 意外退出："+card {
		t.Fatalf("连上以后的旧错不该留着：卡片 %q，控制台 %q", card, line)
	}
	// 连上过、报过错、退出时没说拿不到配置：那句错仍是最具体的说法
	if card, _ = note(&runState{online: true}, "[E] 隧道已被服务端关闭：error", ""); card != "[E] 隧道已被服务端关闭：error" {
		t.Fatalf("没说拿不到配置的，应留着 frpc 自己报的错：%q", card)
	}
	// exe 也没了：说被杀毒软件删了，盖过 frpc 自己报的错
	card, line = note(outdated(false), "[E] 登录失败", "frpc 不见了，多半是被杀毒软件删掉了")
	if card != "frpc 不见了，多半是被杀毒软件删掉了" || !strings.HasSuffix(line, card) {
		t.Fatalf("frpc 不见了：卡片 %q，控制台 %q", card, line)
	}
	// 别的退出、没报过错：记「意外退出」
	card, line = note(&runState{}, "", "")
	if card != "frpc 意外退出（退出码 1），检查凭据和隧道 ID，或者点「日志」看 frpc 的输出" || !strings.Contains(line, "frpc 意外退出") {
		t.Fatalf("别的退出：卡片 %q，控制台 %q", card, line)
	}
}

// 12-04 那次的原样：旧版 OpenFrp frpc 打出这三行就退出。三行都不该被当成「具体的错」记进卡片，
// 退出时卡片上是「版本旧了」那句（不然新规则会把版本提示整个吃掉）。
func TestExitNoteFromRealOpenfrpLines(t *testing.T) {
	tempBase(t)
	m := NewManager()
	tun := &Tunnel{ID: "t", Provider: "openfrp"}
	rs := &runState{}
	for _, line := range []string{
		"发现新版本: OF_0.72.1_e260f95c_261204",
		"您当前使用的版本不受支持, 请尽快更新您的客户端",
		"未能获取到任何可用配置, 程序退出",
	} {
		m.handleLineMasked(tun, rs, line, func(s string) string { return s })
	}
	m.mu.Lock()
	line := m.noteExitLocked("t", rs, "", "frpc 意外退出（退出码 1）")
	card := m.lastErr["t"]
	m.mu.Unlock()
	if !strings.Contains(card, "多半是客户端版本旧了被拒") || line != "frpc 意外退出："+card {
		t.Fatalf("卡片 %q，控制台 %q", card, line)
	}
}

// 同上，从 frpc 的原文走一遍：连上、本机的游戏没开报了一次错、最后拿不到配置退出。
func TestExitNoteAfterOnlineError(t *testing.T) {
	tempBase(t)
	m := NewManager()
	tun := &Tunnel{ID: "t", Provider: "openfrp"}
	m.tunnels = []*Tunnel{tun}
	rs := &runState{}
	for _, line := range []string{
		"[mc] start proxy success",
		"[E] [client/control.go:168] [mc] connect to local service [127.0.0.1:25565] error: refused",
	} {
		m.handleLine(tun, rs, line)
	}
	if e := m.lastError("t"); !strings.Contains(e, "connect to local service") {
		t.Fatalf("运行着的时候照常显示这次的错：%q", e)
	}
	m.handleLine(tun, rs, "未能获取到任何可用配置, 程序退出")
	m.mu.Lock()
	m.noteExitLocked("t", rs, "", "frpc 意外退出（退出码 1）")
	card := m.lastErr["t"]
	m.mu.Unlock()
	if !strings.HasPrefix(card, "OpenFrp 没有返回可用的隧道配置") {
		t.Fatalf("退出以后应说拿不到配置：%q", card)
	}
}

// 樱花换版本时，usableFrpc 碰到的第一个能用的（这里是用户以前放的旧版 frpc.exe）后面那个标准名文件它没查过。
// 那是用户放的不能运行的东西，又正好占着新版要用的名字：不挪、不删，这次不换（照用 frpc.exe），说清楚；
// 也不记成「换失败」，人删掉它以后下次启动就换（拿掉 spareUnsureFrpc 这条会挂，反向验证过）。
// 那个位置上是半截的程序时照旧挪开、换成以后删掉（樱花的规矩本来就删半截的）。
func TestNatfrpReplaceSparesUnsureUserFile(t *testing.T) {
	f := newFrpcFake(t)
	useFrpcMemo(t, 0, 0, 30*time.Minute)
	official := append(fakeFrpcExe(), "樱花官方的"...)
	path := f.sakura(sakuraV1, official)
	dir := frpcDir("natfrp")
	mine := filepath.Join(dir, "frpc.exe")
	old := append(fakeFrpcExe(), "以前自己下的旧版"...)
	writeFile(t, mine, old)
	taken := filepath.Join(dir, "frpc_windows_amd64.exe")
	junk := []byte("PK\x03\x04 用户自己留着的东西")
	writeFile(t, taken, junk)

	con := procutil.NewConsole()
	got, err := (natfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != mine || readFile(t, mine) != string(old) {
		t.Fatalf("应照用原来的 frpc.exe：%s %v", got, err)
	}
	if readFile(t, taken) != string(junk) {
		t.Fatal("用户放的东西不该挪、不该删")
	}
	lines := strings.Join(con.Lines(), "\n")
	if !strings.Contains(lines, "frpc_windows_amd64.exe 不能运行") || !strings.Contains(lines, "占着新版要用的名字") ||
		!strings.Contains(lines, "MineDeck 没有动它") || !strings.Contains(lines, "frpc 没换成，先用原来的启动") {
		t.Fatalf("日志里要说清楚：%s", lines)
	}
	if n := f.hitCount(path); n != 0 {
		t.Fatalf("新版放不进去，不该白下：%d 次", n)
	}
	noBak(t, dir)

	// 人删掉它（这里换成半截的程序）：下次启动就换，不等半小时的冷却；半截的照旧挪开、换成以后删掉
	writeFile(t, taken, fakeFrpcExe()[:700])
	got, err = (natfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || got != taken || readFile(t, got) != string(official) {
		t.Fatalf("应换成官方的：%s %v", got, err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatal("换下来的旧版 frpc.exe 应删掉")
	}
	noBak(t, dir)
}

// 挪开第二个旧文件时失败，第一个又放不回原处（原名被别的东西占了）：照实报 frpcRestoreError，隧道起不来，
// 不再把已经被改了名的路径当成「原来的」交出去启动（拿掉这条会挂，反向验证过）。
func TestParkRestoreFailureIsReported(t *testing.T) {
	f := newFrpcFake(t)
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/"+openfrpArchive()] = openfrpZip(t, string(fakeFrpcExe())+"新版")
	})
	dir := frpcDir("openfrp")
	first, second := filepath.Join(dir, "frpc.exe"), filepath.Join(dir, "frpc_windows_amd64.exe")
	writeFile(t, first, append(fakeFrpcExe(), "A"...))
	writeFile(t, second, append(fakeFrpcExe(), "B"...))
	openfrpReadVersion = func(string) (string, error) { return "OF_old", nil } // newFrpcFake 用例结束时改回去
	oldRename := renameFile
	t.Cleanup(func() { renameFile = oldRename })
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, ".bak") && filepath.Base(from) == "frpc_windows_amd64.exe" {
			writeFile(t, first, []byte("别的程序占了这个名字"))
			return errors.New("改名被拦下了")
		}
		return os.Rename(from, to)
	}
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	var re *frpcRestoreError
	if got != "" || !errors.As(err, &re) || !strings.Contains(err.Error(), "原来的也没能放回去") {
		t.Fatalf("放不回去应照实报错、不交出路径：%q %v", got, err)
	}
}

// 包里的文件名：末尾是点或空格的（Windows 改名时去掉，落盘成 frpc.exe）、控制字符、Windows 保留设备名都不收。
// 保留设备名按仓库共用的 winname 算（COM0、LPT0 也拦，和导入别的包一样）。
func TestFlatNameRejectsTrickyNames(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"frp_x/frpc", "frpc"},
		{"frp_x/frpc.exe", "frpc.exe"},
		{"frpc.exe.", ""},
		{"frpc.exe ", ""},
		{"frpc.exe. .", ""},
		{"fr\x01pc", ""},
		{"frpc\x00.exe", ""},
		{"CON", ""},
		{"con.txt", ""},
		{"Nul", ""},
		{"aux.exe", ""},
		{"PRN.tar.gz", ""},
		{"COM1", ""},
		{"com9.exe", ""},
		{"LPT1.txt", ""},
		{"COM0", ""},
		{"lpt0.exe", ""},
		{"COM10", "COM10"},
		{"console", "console"},
		{"frpc:stream", ""},
		{"..", ""},
		{"C:frpc.exe", ""},
		{"frp_x/C:frpc", ""},
		{"CONIN$", ""},
		{"conout$.txt", ""},
		{"COM¹", ""},
		{"lpt³.exe", ""},
		{"COM⁴", "COM⁴"},
	} {
		if got := flatName(c.in); got != c.want {
			t.Errorf("flatName(%q) = %q，应为 %q", c.in, got, c.want)
		}
	}
	for _, v := range []string{"OF_1.", "0.51.0.", "..", "OF/1", ""} {
		if frpcVerOK(v) {
			t.Errorf("版本号 %q 不该收", v)
		}
	}
	if !frpcVerOK("0.51.0-sakura-15.1") || !frpcVerOK("OF_0.72.1_e260f95c_261204") {
		t.Error("正常的版本号应收")
	}
}

// tar.gz 里带这类名字的项：一个都不放进文件夹（Windows 上「frpc.exe.」本会落成 frpc.exe）。
func TestExtractTarGzSkipsTrickyNames(t *testing.T) {
	useFrpcPlatform(t, "windows", "amd64")
	dir := filepath.Join(t.TempDir(), "frpc")
	names, err := extractFlat(writeTarGz(t, tarGz(t,
		tarEntry{name: "x/frpc.exe.", body: string(fakeFrpcExe())},
		tarEntry{name: "x/frpc.exe ", body: string(fakeFrpcExe())},
		tarEntry{name: "x/CON", body: "1"},
		tarEntry{name: "x/nul.txt", body: "2"},
		tarEntry{name: "x/com1.exe", body: "3"},
		tarEntry{name: "x/fr\x01pc.exe", body: "4"},
		tarEntry{name: "x/README", body: "留下的"},
	)), dir)
	if err != nil || len(names) != 1 || names[0] != "README" {
		t.Fatalf("只该放 README：%v %v", names, err)
	}
	if got := dirState(t, dir); len(got) != 1 || got["README"] != "留下的" {
		t.Fatalf("文件夹里：%v", got)
	}
}

// OpenFrp 的下载源带查询参数、# 片段、账号的跳过：地址是直接往后拼的，拼上去就坏了。
func TestOpenfrpFrpcURLsSkipQueryAndFragment(t *testing.T) {
	var m openfrpSoftwareMeta
	m.Data.LatestFull = "OF_1"
	for _, s := range []string{"https://a.test/client?x=1", "https://b.test/client#f", "https://c.test/client?", "https://u:p@d.test/client", "https://ok.test/client"} {
		m.Data.Source = append(m.Data.Source, struct {
			Label string `json:"label"`
			Value string `json:"value"`
		}{Value: s})
	}
	got, err := openfrpFrpcURLs(m)
	if err != nil || len(got) != 1 || got[0] != "https://ok.test/client/OF_1/"+openfrpArchive() {
		t.Fatalf("只该留下干净的那个：%v %v", got, err)
	}
	m.Data.Source = m.Data.Source[:4]
	if _, err := openfrpFrpcURLs(m); err == nil || !strings.Contains(err.Error(), "查询参数") {
		t.Fatalf("都不能用时应拒绝：%v", err)
	}
}

// tar.gz 里跳过的项（文件夹、链接）也算项数；gzip 解出来的全部字节（连头、跳过的项、结尾）有上限。
func TestExtractTarGzCountsAllEntriesAndCapsGunzip(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	pkg := writeTarGz(t, tarGz(t,
		tarEntry{name: "x/", typ: tar.TypeDir},
		tarEntry{name: "x/l1", typ: tar.TypeSymlink, link: "a"},
		tarEntry{name: "x/l2", typ: tar.TypeSymlink, link: "b"},
		tarEntry{name: "x/frpc", body: string(fakeELF(256))},
	))
	t.Run("跳过的项也算", func(t *testing.T) {
		dir, before := frpDir(t)
		old := frpcArchiveEntries
		frpcArchiveEntries = 3
		t.Cleanup(func() { frpcArchiveEntries = old })
		if _, err := extractFlat(pkg, dir); !errors.Is(err, errArchiveTooLarge) {
			t.Fatalf("四项超过三项应拒绝：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
	})
	limitGunzip := func(t *testing.T, max int64) {
		t.Helper()
		oldMax, oldSlack := frpcArchiveMax, frpcGunzipSlack
		frpcArchiveMax, frpcGunzipSlack = max, 0
		t.Cleanup(func() { frpcArchiveMax, frpcGunzipSlack = oldMax, oldSlack })
	}
	t.Run("头和跳过的项也算字节", func(t *testing.T) {
		dir, before := frpDir(t)
		limitGunzip(t, 1000) // 放进去的只有 256 字节，tar 的四个头就有 2 KB
		if _, err := extractFlat(pkg, dir); !errors.Is(err, errArchiveTooLarge) {
			t.Fatalf("gzip 解出来超过上限应拒绝：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
	})
	t.Run("结尾多出来的也算", func(t *testing.T) {
		raw := tarGz(t, tarEntry{name: "frpc", body: string(fakeELF(256))})
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var plain bytes.Buffer
		if _, err := plain.ReadFrom(zr); err != nil {
			t.Fatal(err)
		}
		tarLen := int64(plain.Len())
		plain.Write(make([]byte, 100_000)) // tar 结束以后又跟着一大段
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		if _, err := w.Write(plain.Bytes()); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		dir, before := frpDir(t)
		limitGunzip(t, tarLen+10)
		if _, err := extractFlat(writeTarGz(t, gz.Bytes()), dir); !errors.Is(err, errArchiveTooLarge) {
			t.Fatalf("结尾那一大段也该算进上限：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
		// 上限够的照常解
		limitGunzip(t, int64(plain.Len()))
		if names, err := extractFlat(writeTarGz(t, gz.Bytes()), dir); err != nil || len(names) != 1 {
			t.Fatalf("上限正好够时应照常解：%v %v", names, err)
		}
	})
}

// 段的位置大到「位置 + 大小」绕回一个小数：以前当成完整的，现在算半截。
func TestInspectRejectsWrappedSegments(t *testing.T) {
	huge := uint64(0xFFFFFFFFFFFFFF00)
	elfBad := fakeELF(512)
	binary.LittleEndian.PutUint64(elfBad[64+8:], huge) // 程序头的「文件里的位置」
	machoBad := fakeMachO(512)
	binary.LittleEndian.PutUint64(machoBad[32+40:], huge) // __TEXT 段的 fileoff
	for _, c := range []struct {
		os   string
		body []byte
	}{{"linux", elfBad}, {"darwin", machoBad}} {
		useFrpcPlatform(t, c.os, "amd64")
		p := filepath.Join(t.TempDir(), "frpc")
		writeFile(t, p, c.body)
		if got, why, _ := inspectExe(p); got == exeOK {
			t.Errorf("%s：段的位置绕回的不该当成完整的（%q）", c.os, why)
		}
	}
	if !rangeInFile(0, 512, 512) || rangeInFile(1, 512, 512) || rangeInFile(huge, 0x200, 512) || rangeInFile(0, 513, 512) {
		t.Error("rangeInFile 算错了")
	}
}

// 问 frpc -v 的输出只收前 64 KiB：多的丢掉，写的那一方照样当写成了。
func TestCappedBuffer(t *testing.T) {
	b := &cappedBuffer{max: 10}
	for _, s := range []string{"OF_1 ", "abcdefgh", "xyz"} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("写 %q：%d %v", s, n, err)
		}
	}
	if got := b.buf.String(); got != "OF_1 abcde" {
		t.Fatalf("只该留前 10 个字节：%q", got)
	}
}

// 真的跑一次「frpc -v」：用这个测试程序自己冒充（TestMain 里看 MINEDECK_FAKE_FRPC_V，见 fakeFrpcVersion），不是真的 frpc。
// 版本在前、后面跟着一大段输出：读得出版本；版本被前面一大段挤到 64 KiB 以外：读不出来（说明只收了前面那些）。
func TestReadOpenfrpVersionRunsWithLimits(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	t.Setenv("MINEDECK_FAKE_FRPC_V", "first")
	if v, err := readOpenfrpVersion(self); err != nil || v != "OF_0.72.1_e260f95c_261204" {
		t.Fatalf("版本在前应读得出：%q %v", v, err)
	}
	t.Setenv("MINEDECK_FAKE_FRPC_V", "late")
	if v, err := readOpenfrpVersion(self); err == nil || v != "" {
		t.Fatalf("版本在 64 KiB 以外不该读到：%q %v", v, err)
	}
}

// 准备 frpc 时另一条隧道正拿着锁：先在这条隧道的日志里说一句再等，锁放开以后照常准备好。
func TestFrpcLockSaysWhenWaiting(t *testing.T) {
	frpcTempDirs(t)
	exe := filepath.Join(frpcDir("custom"), "frpc.exe")
	writeFile(t, exe, fakeFrpcExe())
	unlock := lockFrpc("custom", procutil.NewConsole())
	con := procutil.NewConsole()
	type result struct {
		got string
		err error
	}
	done := make(chan result, 1)
	go func() {
		got, err := (customProvider{}).EnsureFrpc(con)
		done <- result{got, err}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(strings.Join(con.Lines(), "\n"), "另一条隧道正在准备 frpc，等它准备好") {
		if time.Now().After(deadline) {
			unlock()
			t.Fatalf("等锁时应先说一句：%v", con.Lines())
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case r := <-done:
		unlock()
		t.Fatalf("拿着锁的时候不该准备完：%v", r)
	default:
	}
	unlock()
	if r := <-done; r.err != nil || r.got != exe {
		t.Fatalf("锁放开以后应照常准备好：%v", r)
	}
	// 没人拿着锁时不说这句
	con2 := procutil.NewConsole()
	if _, err := (customProvider{}).EnsureFrpc(con2); err != nil || strings.Contains(strings.Join(con2.Lines(), "\n"), "另一条隧道") {
		t.Fatalf("没人等的时候不该说：%v %v", err, con2.Lines())
	}
}

// 樱花的哈希按长度认（natfrpRequest、natfrpSame 共用 natfrpHashKind）。
func TestNatfrpHashKind(t *testing.T) {
	for _, c := range []struct{ in, kind, sum string }{
		{" ABCDEF0123456789abcdef0123456789 ", "md5", "abcdef0123456789abcdef0123456789"},
		{strings.Repeat("ab", 32), "sha256", strings.Repeat("ab", 32)},
		{strings.Repeat("a", 40), "", strings.Repeat("a", 40)},
		{strings.Repeat("zz", 16), "", strings.Repeat("zz", 16)},
		{"", "", ""},
	} {
		if kind, sum := natfrpHashKind(c.in); kind != c.kind || sum != c.sum {
			t.Errorf("natfrpHashKind(%q) = %q %q", c.in, kind, sum)
		}
	}
}
