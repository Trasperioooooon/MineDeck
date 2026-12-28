package tunnel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/procutil"
)

// defaultFrpcDownloadable 在所有 init() 运行前捕获 frpcDownloadable 的生产默认值（用于验证各平台闸门初始状态）。
var defaultFrpcDownloadable = frpcDownloadable

// 这一组测「按设备选 frpc」：平台怎么定、各家的文件名、Linux 和 Mac 的程序怎么认、tar.gz 怎么解，以及按别的平台走一遍下载。

func TestFrpcSwitchLog(t *testing.T) {
	con := procutil.NewConsole()
	frpcSwitchLog(con, "frp.zip")("a.example", "b.example", 38000)
	if want := "[MineDeck] " + dl.SwitchLine("frp.zip", "a.example", "b.example", 38000); !slices.Equal(con.Lines(), []string{want}) {
		t.Fatal(con.Lines())
	}
}

// 平台和三家的文件名：六个支持的平台各一行，文件名照 2026-12-05 核对过的官方列表写死在这里，拼错了这条会挂。
func TestFrpcPlatformNames(t *testing.T) {
	for _, c := range []struct {
		os, arch                 string
		std                      []string
		openfrp, frp, sakuraName string
	}{
		{"windows", "amd64", []string{"frpc.exe", "frpc_windows_amd64.exe"}, "frpc_windows_amd64.zip", "frp_0.61.1_windows_amd64.zip", "frpc_windows_amd64.exe"},
		{"windows", "arm64", []string{"frpc.exe", "frpc_windows_arm64.exe"}, "frpc_windows_arm64.zip", "frp_0.61.1_windows_arm64.zip", "frpc_windows_arm64.exe"},
		{"linux", "amd64", []string{"frpc", "frpc_linux_amd64"}, "frpc_linux_amd64.tar.gz", "frp_0.61.1_linux_amd64.tar.gz", "frpc_linux_amd64"},
		{"linux", "arm64", []string{"frpc", "frpc_linux_arm64"}, "frpc_linux_arm64.tar.gz", "frp_0.61.1_linux_arm64.tar.gz", "frpc_linux_arm64"},
		{"darwin", "amd64", []string{"frpc", "frpc_darwin_amd64"}, "frpc_darwin_amd64.tar.gz", "frp_0.61.1_darwin_amd64.tar.gz", "frpc_darwin_amd64"},
		{"darwin", "arm64", []string{"frpc", "frpc_darwin_arm64"}, "frpc_darwin_arm64.tar.gz", "frp_0.61.1_darwin_arm64.tar.gz", "frpc_darwin_arm64"},
	} {
		t.Run(c.os+"_"+c.arch, func(t *testing.T) {
			useFrpcPlatform(t, c.os, c.arch)
			if !frpcPlat.supported() || !slices.Equal(stdFrpcNames(), c.std) || frpcPlat.installName() != c.sakuraName {
				t.Fatalf("标准名：%v，装进去的名字：%s", stdFrpcNames(), frpcPlat.installName())
			}
			if got := openfrpArchive(); got != c.openfrp {
				t.Errorf("OpenFrp 的包：%s，应为 %s", got, c.openfrp)
			}
			file, sum, ok := frpPackage()
			if file != c.frp || !ok || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(sum) {
				t.Errorf("frp 官方的包：%s %q %v", file, sum, ok)
			}
		})
	}
	if len(frpSHA256) != 6 {
		t.Errorf("frp 的哈希表应正好六个平台：%v", frpSHA256)
	}
	for _, p := range []frpcPlatform{{"linux", "386"}, {"windows", "386"}, {"freebsd", "amd64"}, {"linux", "arm"}} {
		if p.supported() {
			t.Errorf("%s 三家不是都有，不该算支持", p.key())
		}
	}
	// 平台跟 MineDeck 自己编译时的走（不认真实的处理器）：TestMain 里改过，这里照原样拼一个比
	if (frpcPlatform{runtime.GOOS, runtime.GOARCH}).key() != runtime.GOOS+"_"+runtime.GOARCH {
		t.Fatal("平台的写法应和 GOOS_GOARCH 一样")
	}
}

// 认 frpc 的文件名：Windows 上要 .exe；别的系统上不带扩展名（frp 包里的 frpc.toml、隧道的 .toml、挪开的 .bak、解压的临时文件都不算）。
func TestIsFrpcExeNamePerPlatform(t *testing.T) {
	for _, c := range []struct {
		os   string
		name string
		want bool
	}{
		{"windows", "frpc.exe", true},
		{"windows", "SakuraFrp_frpc_windows_amd64.exe", true},
		{"windows", "frpc", false},
		{"windows", "frpc.exe.bak", false},
		{"windows", "frpc_windows_amd64.exe.20261205-101010.000000000.bak", false},
		{"linux", "frpc", true},
		{"linux", "frpc_linux_amd64", true},
		{"linux", "frpc.exe", false},
		{"linux", "frpc.toml", false},
		{"linux", "frps", false},
		{"linux", "tun1.toml", false},
		{"linux", "frpc.bak", false},
		{"linux", "frpc.20261205-101010.000000000.bak", false},
		{"linux", ".minedeck-unzip-123.part", false},
		{"darwin", "frpc_darwin_arm64", true},
		{"darwin", "openfrp-version.txt", false},
	} {
		useFrpcPlatform(t, c.os, "amd64")
		if got := isFrpcExeName(c.name); got != c.want {
			t.Errorf("%s 上 %q：%v，应为 %v", c.os, c.name, got, c.want)
		}
	}
}

// fakeELF 一个结构完整的假 Linux 程序（64 位小端 ELF，默认 x86-64，一个装载段盖住整个文件）。不能真的运行，只为过结构检查。
func fakeELF(size int) []byte {
	return fakeELFArch(size, uint16(elf.EM_X86_64))
}

func fakeELFArch(size int, machine uint16) []byte {
	b := make([]byte, size)
	copy(b, "\x7fELF")
	b[4], b[5], b[6] = 2, 1, 1 // 64 位、小端、版本 1
	le := binary.LittleEndian
	le.PutUint16(b[16:], 2)       // 可执行文件
	le.PutUint16(b[18:], machine) // e_machine（62=x86-64, 183=aarch64）
	le.PutUint32(b[20:], 1)
	le.PutUint64(b[24:], 0x400000) // 入口
	le.PutUint64(b[32:], 64)       // 程序头表在哪
	le.PutUint16(b[52:], 64)       // ELF 头多大
	le.PutUint16(b[54:], 56)       // 程序头每项多大
	le.PutUint16(b[56:], 1)        // 一项
	le.PutUint16(b[58:], 64)       // 节头每项多大（没有节头表）
	ph := b[64:]
	le.PutUint32(ph[0:], 1) // 装载段
	le.PutUint32(ph[4:], 5) // 可读、可执行
	le.PutUint64(ph[16:], 0x400000)
	le.PutUint64(ph[24:], 0x400000)
	le.PutUint64(ph[32:], uint64(size)) // 文件里的大小
	le.PutUint64(ph[40:], uint64(size))
	le.PutUint64(ph[48:], 0x1000)
	for k := 120; k < size; k++ {
		b[k] = 0xCC
	}
	return b
}

// fakeMachO 一个结构完整的假 Mac 程序（64 位 Mach-O，一个 __TEXT 段盖住整个文件）。
func fakeMachO(size int) []byte {
	b := make([]byte, size)
	le := binary.LittleEndian
	le.PutUint32(b[0:], machoMagic64)
	le.PutUint32(b[4:], 0x01000007) // x86_64
	le.PutUint32(b[8:], 3)
	le.PutUint32(b[12:], 2)  // 可执行文件
	le.PutUint32(b[16:], 1)  // 一条加载命令
	le.PutUint32(b[20:], 72) // 加载命令一共多大
	lc := b[32:]
	le.PutUint32(lc[0:], 0x19) // LC_SEGMENT_64
	le.PutUint32(lc[4:], 72)
	copy(lc[8:24], "__TEXT")
	le.PutUint64(lc[24:], 0x100000000)
	le.PutUint64(lc[32:], uint64(size))
	le.PutUint64(lc[48:], uint64(size)) // 文件里的大小
	le.PutUint32(lc[56:], 5)
	le.PutUint32(lc[60:], 5)
	for k := 104; k < size; k++ {
		b[k] = 0xCC
	}
	return b
}

// fakeFatMachO 一个「通用」的胖 Mach-O，里面装着一份 fakeMachO。
func fakeFatMachO(thin int) []byte {
	b := make([]byte, 4096)
	be := binary.BigEndian
	be.PutUint32(b[0:], machoFatMagic)
	be.PutUint32(b[4:], 1)
	be.PutUint32(b[8:], 0x01000007)
	be.PutUint32(b[12:], 3)
	be.PutUint32(b[16:], 4096)
	be.PutUint32(b[20:], uint32(thin))
	be.PutUint32(b[24:], 12)
	return append(b, fakeMachO(thin)...)
}

// Linux、Mac 上认程序：完整的不误伤，半截的算半截，别的系统的程序、网页算「不是这个系统的程序」。
func TestInspectELFAndMachO(t *testing.T) {
	elfGood, machoGood, fatGood := fakeELF(512), fakeMachO(512), fakeFatMachO(512)
	elfArm := fakeELFArch(512, uint16(elf.EM_AARCH64))
	for _, c := range []struct {
		os, arch, name string
		body           []byte
		want           exeState
	}{
		{"linux", "amd64", "完整的 ELF", elfGood, exeOK},
		{"linux", "arm64", "完整的 ARM64 ELF", elfArm, exeOK},
		{"linux", "arm64", "ARM64 ELF 缺一段", elfArm[:300], exeTruncated},
		{"linux", "amd64", "ELF 后面还跟着别的", append(slices.Clone(elfGood), make([]byte, 100)...), exeOK},
		{"linux", "amd64", "ELF 的段缺了一半", elfGood[:300], exeTruncated},
		{"linux", "amd64", "ELF 头都不全", elfGood[:40], exeTruncated},
		{"linux", "amd64", "只有两个字节的 ELF 开头", elfGood[:2], exeTruncated},
		{"linux", "amd64", "空文件", nil, exeTruncated},
		{"linux", "amd64", "Windows 的程序", fakeFrpcExe(), exeNotProgram},
		{"linux", "amd64", "Mac 的程序", machoGood, exeNotProgram},
		{"linux", "amd64", "网页", []byte("<html>404</html>"), exeNotProgram},
		{"darwin", "amd64", "完整的 Mach-O", machoGood, exeOK},
		{"darwin", "amd64", "通用程序", fatGood, exeOK},
		{"darwin", "amd64", "Mach-O 的段缺了一半", machoGood[:300], exeTruncated},
		{"darwin", "amd64", "通用程序缺了后半", fatGood[:4096+300], exeTruncated},
		{"darwin", "amd64", "Mach-O 加载命令不全", machoGood[:60], exeTruncated},
		{"darwin", "amd64", "Linux 的程序", elfGood, exeNotProgram},
		{"darwin", "amd64", "Windows 的程序", fakeFrpcExe(), exeNotProgram},
		{"darwin", "amd64", "空文件", nil, exeTruncated},
		{"windows", "amd64", "Linux 的程序", elfGood, exeNotProgram},
	} {
		useFrpcPlatform(t, c.os, c.arch)
		p := filepath.Join(t.TempDir(), "frpc")
		writeFile(t, p, c.body)
		if got, why, _ := inspectExe(p); got != c.want || (got == exeOK) != (why == "") {
			t.Errorf("%s_%s 上%s：%d %q，应为 %d", c.os, c.arch, c.name, got, why, c.want)
		}
	}
}

type tarEntry struct {
	name, body string
	typ        byte   // 0 表示普通文件
	link       string // 链接指向哪儿
}

// tarGz 造一个 tar.gz。不压缩（gzip 的存储块）：大小和内容原样在包里，dl 的 1 MiB 下限算得准，改坏一个字节也找得到位置。
func tarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.typ != 0 {
			h.Typeflag, h.Linkname, h.Size = e.typ, e.link, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTarGz(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "frp.tar.gz")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// isExecutable 别的系统上解出来的 frpc 要能运行（Windows 上没有可执行位，不查）。
func isExecutable(t *testing.T, p string) bool {
	t.Helper()
	if runtime.GOOS == "windows" {
		return true
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().Perm()&0o111 == 0o111
}

// 正常解开 frp 官方那样的 tar.gz：抹平目录，frpc 可执行，frpc.toml 不算 frpc，解压前就在的 LICENSE 不覆盖，没有临时文件留下。
func TestExtractTarGzFlatPlacesFiles(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	dir, _ := frpDir(t)
	elf := string(fakeELF(512))
	names, err := extractFlat(writeTarGz(t, tarGz(t,
		tarEntry{name: "frp_0.61.1_linux_amd64/", typ: tar.TypeDir},
		tarEntry{name: "frp_0.61.1_linux_amd64/frpc", body: elf},
		tarEntry{name: "frp_0.61.1_linux_amd64/frps", body: "frps"},
		tarEntry{name: "frp_0.61.1_linux_amd64/frpc.toml", body: "配置"},
		tarEntry{name: "frp_0.61.1_linux_amd64/LICENSE", body: "新的 LICENSE"},
	)), dir)
	if err != nil || !slices.Equal(names, []string{"frpc", "frps", "frpc.toml"}) {
		t.Fatalf("解压：%v %v", names, err)
	}
	want := map[string]string{"my.toml": "用户自己的配置", "LICENSE": "旧的 LICENSE", "frpc": elf, "frps": "frps", "frpc.toml": "配置"}
	if got := dirState(t, dir); !sameDir(got, want) {
		t.Fatalf("解压后的文件夹里有 %d 个文件，和应有的对不上", len(got))
	}
	if !isExecutable(t, filepath.Join(dir, "frpc")) {
		t.Error("解出来的 frpc 应能运行")
	}
	if got := findExe(dir); got != filepath.Join(dir, "frpc") {
		t.Errorf("应找到 frpc：%s", got)
	}
}

// 包里的路径带 ..、绝对路径、链接、硬链接：一律写不到文件夹外面；链接不建，只收普通文件。
func TestExtractTarGzFlatStaysInFolder(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	root := t.TempDir()
	dir := filepath.Join(root, "frpc")
	names, err := extractFlat(writeTarGz(t, tarGz(t,
		tarEntry{name: "../../escape1", body: "1"},
		tarEntry{name: "/etc/escape2", body: "2"},
		tarEntry{name: "a/../../frpc_up", body: "3"},
		tarEntry{name: "..", body: "4"},
		tarEntry{name: "frpc", typ: tar.TypeSymlink, link: "/etc/passwd"},
		tarEntry{name: "frpc_hard", typ: tar.TypeLink, link: "../../escape1"},
		tarEntry{name: `C:\evil\frpc_win`, body: "5"},
		tarEntry{name: "frpc:stream", body: "6"},
	)), dir)
	if err != nil {
		t.Fatal(err)
	}
	got := dirState(t, dir)
	want := map[string]string{"escape1": "1", "escape2": "2", "frpc_up": "3", "frpc_win": "5"}
	if !sameDir(got, want) || len(names) != 4 {
		t.Fatalf("应只抹平成文件名放进文件夹：%v（%v）", got, names)
	}
	ents, _ := os.ReadDir(root)
	if len(ents) != 1 {
		t.Fatalf("文件夹外面不该多出东西：%v", ents)
	}
	if st, err := os.Lstat(filepath.Join(dir, "frpc")); err == nil {
		t.Fatalf("链接不该建出来：%v", st.Mode())
	}
}

// tar.gz 坏了（gzip 整个流的 CRC 对不上：存储块里改掉一个字节，读到流的结尾才发现）：什么都不留，文件夹回到解压前的样子。
func TestExtractTarGzFlatBadDataLeavesNothing(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	dir, before := frpDir(t)
	body := strings.Repeat("frps 的内容，这一份会被改坏", 50)
	good := tarGz(t, tarEntry{name: "frp_x/frpc", body: string(fakeELF(512))}, tarEntry{name: "frp_x/frps", body: body})
	names, err := extractFlat(writeTarGz(t, breakEntry(t, good, body)), dir)
	if err == nil || !errors.Is(err, gzip.ErrChecksum) {
		t.Fatalf("坏了的包应报 CRC 错：%v %v", names, err)
	}
	if after := dirState(t, dir); !sameDir(after, before) {
		t.Fatalf("解压失败后文件夹应和解压前一样：\n前：%v\n后：%v", before, after)
	}
	// 根本不是 gzip（下成了网页）：报错，不建文件夹
	nowhere := filepath.Join(t.TempDir(), "没建的")
	if _, err := extractFlat(writeTarGz(t, []byte("<html>404</html>")), nowhere); err == nil {
		t.Fatal("不是 tar.gz 应报错")
	}
	if _, err := os.Stat(nowhere); !os.IsNotExist(err) {
		t.Fatal("打不开的包不该先建文件夹")
	}
}

// 解开以后太大、文件太多（防压缩炸弹）、盘满：报错，什么都不留。
func TestExtractTarGzFlatLimits(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	pkg := writeTarGz(t, tarGz(t, tarEntry{name: "frp_x/frpc", body: string(fakeELF(512))}, tarEntry{name: "frp_x/frps", body: strings.Repeat("x", 2000)}))

	t.Run("太大", func(t *testing.T) {
		dir, before := frpDir(t)
		old := frpcArchiveMax
		frpcArchiveMax = 1000
		t.Cleanup(func() { frpcArchiveMax = old })
		if _, err := extractFlat(pkg, dir); !errors.Is(err, errArchiveTooLarge) {
			t.Fatalf("应报太大：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
	})
	t.Run("文件太多", func(t *testing.T) {
		dir, before := frpDir(t)
		old := frpcArchiveEntries
		frpcArchiveEntries = 1
		t.Cleanup(func() { frpcArchiveEntries = old })
		if _, err := extractFlat(pkg, dir); !errors.Is(err, errArchiveTooLarge) {
			t.Fatalf("应报文件太多：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
	})
	t.Run("盘满", func(t *testing.T) {
		dir, before := frpDir(t)
		old := unzipDisk
		t.Cleanup(func() { unzipDisk = old })
		unzipDisk.Query = func(string) (int64, error) { // 有一个临时文件写完了（不是空的）就没地方了
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				if st, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".part") && st.Size() > 0 {
					return 0, nil
				}
			}
			return 1 << 40, nil
		}
		var full *diskguard.NoSpace
		if _, err := extractFlat(pkg, dir); !errors.As(err, &full) {
			t.Fatalf("应报盘满：%v", err)
		}
		if after := dirState(t, dir); !sameDir(after, before) {
			t.Fatalf("文件夹应和解压前一样：%v", after)
		}
	})
}

// incompressible n 个看着随机的字节（每次一样）：gzip 压不小，凑 dl 对压缩包的 1 MiB 下限用。
func incompressible(n int) string {
	var b bytes.Buffer
	seed := sha256.Sum256([]byte("frpc"))
	for b.Len() < n {
		seed = sha256.Sum256(seed[:])
		b.Write(seed[:])
	}
	return b.String()[:n]
}

// 按 Linux amd64 / arm64 走一遍 OpenFrp：下的是 frpc_linux_<arch>.tar.gz，解出来的 frpc_linux_<arch> 可执行、记下版本；
// 包里的可执行文件换了名字也找得到。下载失败时手动放的那一句写的是这台设备的包名与包内可执行文件名。
func TestOpenfrpLinuxDownload(t *testing.T) {
	useFrpcPlatform(t, "linux", "amd64")
	f := newFrpcFake(t)
	elfAmd := string(fakeELFArch(4096, uint16(elf.EM_X86_64)))
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/frpc_linux_amd64.tar.gz"] = tarGz(t,
			tarEntry{name: "frpc_linux_amd64", body: elfAmd}, tarEntry{name: "README", body: incompressible(1 << 20)})
	})
	dir := frpcDir("openfrp")
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || got != filepath.Join(dir, "frpc_linux_amd64") || readFile(t, got) != elfAmd || !isExecutable(t, got) {
		t.Fatalf("应下 Linux amd64 的包、解出可执行的 frpc：%s %v", got, err)
	}
	if ver, ok := readFrpcStamp(got, openfrpVersionName); !ok || ver != "OF_t1" {
		t.Fatalf("版本记录：%q %v", ver, ok)
	}
	if n := f.hitCount("frpc_windows"); n != 0 {
		t.Fatalf("不该去下 Windows 的包：%d 次", n)
	}

	// Linux arm64 真实包名 frpc_linux_arm64
	useFrpcPlatform(t, "linux", "arm64")
	elfArm := string(fakeELFArch(4096, uint16(elf.EM_AARCH64)))
	f.set(func(f *frpcFake) {
		f.full = "OF_t1_arm"
		f.files["/client/OF_t1_arm/frpc_linux_arm64.tar.gz"] = tarGz(t,
			tarEntry{name: "frpc_linux_arm64", body: elfArm}, tarEntry{name: "README", body: incompressible(1 << 20)})
	})
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != filepath.Join(dir, "frpc_linux_arm64") || readFile(t, got) != elfArm || !isExecutable(t, got) {
		t.Fatalf("应下 Linux arm64 的包、解出可执行的 frpc_linux_arm64：%s %v", got, err)
	}

	// 包里的可执行文件换个名字：照样找得到
	f.set(func(f *frpcFake) {
		f.full = "OF_t2"
		f.files["/client/OF_t2/frpc_linux_arm64.tar.gz"] = tarGz(t,
			tarEntry{name: "OF_t2/frpc_other_name", body: elfArm}, tarEntry{name: "OF_t2/frpc.ini", body: "配置"}, tarEntry{name: "README", body: incompressible(1 << 20)})
	})
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != filepath.Join(dir, "frpc_other_name") {
		t.Fatalf("不是标准名的 frpc 也应找到：%s %v", got, err)
	}

	// 下载失败：说下次会再试，手动放的那一句是这台设备的包名与包内可执行文件名
	f.set(func(f *frpcFake) { f.full = "OF_t3" })
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	dltest.FastRetry(t) // 下不成的三轮照走，轮与轮之间不等
	_, err = (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err == nil || !strings.Contains(err.Error(), "下载 OpenFrp 的 frpc 没成（下次启动隧道会自动再试") ||
		!strings.Contains(err.Error(), "下载 frpc_linux_arm64.tar.gz，把里面的 frpc_linux_arm64 放入 "+dir+" 文件夹") {
		t.Fatalf("下载失败的说法：%v", err)
	}
}

func TestFrpcDownloadableDefaultAndOpenfrpManual(t *testing.T) {
	want := runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin"
	if defaultFrpcDownloadable != want {
		t.Fatalf("frpcDownloadable 默认值 = %v, want %v (GOOS=%s)", defaultFrpcDownloadable, want, runtime.GOOS)
	}
	if !strings.Contains(errFrpcNotWindows.Error(), "内网穿透目前只支持 Windows") ||
		!strings.Contains(errFrpcNotWindows.Error(), "Windows、Linux 和 macOS") {
		t.Fatalf("errFrpcNotWindows 文案不符合预期：%q", errFrpcNotWindows.Error())
	}

	dir := filepath.Join(t.TempDir(), "openfrp")
	for _, tc := range []struct {
		os, arch, archive, inside string
	}{
		{"windows", "amd64", "frpc_windows_amd64.zip", "frpc_windows_amd64.exe"},
		{"linux", "amd64", "frpc_linux_amd64.tar.gz", "frpc_linux_amd64"},
		{"linux", "arm64", "frpc_linux_arm64.tar.gz", "frpc_linux_arm64"},
		{"darwin", "arm64", "frpc_darwin_arm64.tar.gz", "frpc"},
		{"windows", "arm64", "frpc_windows_arm64.zip", "frpc"},
	} {
		useFrpcPlatform(t, tc.os, tc.arch)
		got := openfrpManual(dir)
		wantSub := "下载 " + tc.archive + "，把里面的 " + tc.inside + " 放入 " + dir
		if !strings.Contains(got, wantSub) {
			t.Errorf("%s/%s openfrpManual = %q, want substring %q", tc.os, tc.arch, got, wantSub)
		}
	}
}

func TestCustomLinuxDownload(t *testing.T) {
	for _, tc := range []struct {
		arch    string
		machine uint16
	}{
		{"amd64", uint16(elf.EM_X86_64)},
		{"arm64", uint16(elf.EM_AARCH64)},
	} {
		t.Run("linux_"+tc.arch, func(t *testing.T) {
			useFrpcPlatform(t, "linux", tc.arch)
			f := newFrpcFake(t)
			elfBin := string(fakeELFArch(4096, tc.machine))
			prefix := "frp_" + frpVersion + "_linux_" + tc.arch
			pkg := tarGz(t,
				tarEntry{name: prefix + "/frpc", body: elfBin},
				tarEntry{name: prefix + "/frps", body: incompressible(1 << 20)},
				tarEntry{name: prefix + "/frpc.toml", body: "配置"},
			)
			file := "/fatedier/frp/releases/download/v" + frpVersion + "/" + prefix + ".tar.gz"
			evil := tarGz(t, tarEntry{name: "frpc", body: elfBin + "tampered"}, tarEntry{name: "pad", body: incompressible(1 << 20)})
			f.set(func(f *frpcFake) {
				f.files[file] = evil
				f.files["/https://github.com"+file] = evil
			})
			useFrpSHA256(t, sha256Hex(pkg))
			dltest.FastRetry(t)
			dir := frpcDir("custom")
			_, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
			if err == nil || !dl.AnyFailure(err, func(e error) bool { return errors.Is(e, dl.ErrVerify) }) ||
				!strings.Contains(err.Error(), prefix+".tar.gz，把里面的 frpc 放入 "+dir) {
				t.Fatalf("哈希对不上应拒收并给出 Linux 包名提示：%v", err)
			}
			if exe := findExe(dir); exe != "" {
				t.Fatalf("拒收的包不该解出 frpc：%s", exe)
			}

			f.set(func(f *frpcFake) {
				f.files[file] = pkg
				f.files["/https://github.com"+file] = pkg
			})
			got, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
			if err != nil || got != filepath.Join(dir, "frpc") || readFile(t, got) != elfBin || !isExecutable(t, got) {
				t.Fatalf("应解出 Linux %s 的 frpc：%s %v", tc.arch, got, err)
			}
			if n := f.hitCount("windows"); n != 0 {
				t.Fatalf("不该去下 Windows 的包：%d 次", n)
			}
		})
	}
}

// 按 Mac Apple 芯片走一遍自建 frps：下 frp 官方的 darwin_arm64 包（tar.gz），对上钉死的 SHA-256 才收，解出 frpc。
// 哈希对不上（镜像被换了包）：不收、不解压，frpc 文件夹里什么都不放。
func TestCustomDarwinDownloadChecksHash(t *testing.T) {
	useFrpcPlatform(t, "darwin", "arm64")
	f := newFrpcFake(t)
	macho := string(fakeMachO(4096))
	pkg := tarGz(t, tarEntry{name: "frp_0.61.1_darwin_arm64/frpc", body: macho}, tarEntry{name: "frp_0.61.1_darwin_arm64/frps", body: incompressible(1 << 20)},
		tarEntry{name: "frp_0.61.1_darwin_arm64/frpc.toml", body: "配置"})
	file := "/fatedier/frp/releases/download/v0.61.1/frp_0.61.1_darwin_arm64.tar.gz"
	evil := tarGz(t, tarEntry{name: "frpc", body: string(fakeMachO(4096)) + "被换过"}, tarEntry{name: "pad", body: incompressible(1 << 20)})
	f.set(func(f *frpcFake) {
		f.files[file] = evil
		f.files["/https://github.com"+file] = evil // gh-proxy.com 是把 GitHub 地址整个接在后面
	})
	useFrpSHA256(t, sha256Hex(pkg))
	dltest.FastRetry(t) // 下不成的三轮照走，轮与轮之间不等
	dir := frpcDir("custom")
	_, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
	if err == nil || !dl.AnyFailure(err, func(e error) bool { return errors.Is(e, dl.ErrVerify) }) ||
		!strings.Contains(err.Error(), "frp_0.61.1_darwin_arm64.tar.gz，把里面的 frpc 放入") {
		t.Fatalf("哈希对不上应拒收：%v", err)
	}
	if exe := findExe(dir); exe != "" {
		t.Fatalf("拒收的包不该解出 frpc：%s", exe)
	}

	f.set(func(f *frpcFake) {
		f.files[file] = pkg
		f.files["/https://github.com"+file] = pkg
	})
	got, err := (customProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || got != filepath.Join(dir, "frpc") || readFile(t, got) != macho || !isExecutable(t, got) {
		t.Fatalf("应解出 Mac 的 frpc：%s %v", got, err)
	}
	if n := f.hitCount("windows"); n != 0 {
		t.Fatalf("不该去下 Windows 的包：%d 次", n)
	}
}

// 三家都没有现成 frpc 的平台：不去下载，说清这台设备没有；已经放着的照用、不联网。
func TestUnsupportedPlatformDoesNotDownload(t *testing.T) {
	useFrpcPlatform(t, "linux", "386")
	f := newFrpcFake(t)
	for _, p := range []Provider{openfrpProvider{}, customProvider{}} {
		if _, err := p.EnsureFrpc(procutil.NewConsole()); err == nil || !strings.Contains(err.Error(), "linux_386") {
			t.Errorf("%s：应说这台设备没有现成的 frpc：%v", p.ID(), err)
		}
	}
	exe := filepath.Join(frpcDir("openfrp"), "frpc")
	writeFile(t, exe, fakeELF(512))
	if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != exe {
		t.Fatalf("已经放着的照用：%s %v", got, err)
	}
	if n := f.hitCount(""); n != 0 {
		t.Fatalf("不该联网：%d 次", n)
	}
}

func TestDarwinFrpOfficialOnly(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64"} {
		useFrpcPlatform(t, "darwin", arch)
		file, sum, ok := frpPackage()
		if !ok || len(sum) != 64 {
			t.Fatal("缺少 Mac 包校验值")
		}
		urls := customFrpSources(file)
		want := "https://github.com/fatedier/frp/releases/download/v" + frpVersion + "/frp_" + frpVersion + "_darwin_" + arch + ".tar.gz"
		if len(urls) != 1 || urls[0] != want {
			t.Fatalf("错误的下载源 %v", urls)
		}
	}
}
