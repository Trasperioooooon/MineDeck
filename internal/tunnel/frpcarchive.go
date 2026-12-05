package tunnel

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"minedeck/internal/diskguard"
	"minedeck/internal/zipguard"
)

// ---------- 解开 frpc 的压缩包 ----------
//
// OpenFrp、frp 官方的包 Windows 上是 zip，Linux、Mac 上是 tar.gz（见 frpcPlatform.archiveExt）。两种走同一套放文件的规矩（flatPlacer）：
//
// 以前直接往正式文件名里写，解压到一半出错（盘满、包坏了）就留下半截的 frpc，findExe 下次找到它照用，
// 隧道一直起不来，只能手动删。现在先写成不像 frpc 的临时文件，全部写完、包里记的大小（zip 还有 CRC，gzip 有整个流的 CRC）都对上，
// 再逐个改成正式名字；任何一步失败，删掉这次写出来的临时文件和已经改了名的文件，文件夹回到解压前的样子。
// 解压前就在的同名文件（用户自己放的、以前解压出来的 LICENSE）不动、不覆盖：找不到 frpc 时才解压；
// 换版本时同名的旧 frpc 已经先挪开了（parkFrpc），不会挡着新的。上次解压到一半程序被关掉留下的临时文件，开始前先清掉。
//
// 包里的路径一律抹平成文件名（frp 的包带一层目录）：带 .. 的、Windows 上不能做文件名的字符的跳过，所以写不到文件夹外面去。
// 只收普通文件：链接、设备这些跳过。解开以后一共不超过 frpcArchiveMax，包里不超过 frpcArchiveEntries 项（跳过的也算），
// tar.gz 从 gzip 里解出来的全部字节（连跳过的项和结尾）也有上限（防压缩炸弹）；写的过程中一直查磁盘余量（diskguard）。
// frpc 设成可执行（0755），不照抄包里记的权限。

// unzipDisk 解压 frpc 时查余量用的设置（是变量：测试里换 Query，造「解压到一半盘满了」）。
var unzipDisk = diskguard.Options{AllowUnknown: true}

// renameFile 解压的最后一步把临时文件改成正式名字，换版本时挪开旧文件也用它（是变量：测试里让它半路失败）。
var renameFile = os.Rename

// unzipPart 解压时临时文件的名字：带扩展名、不以 .exe 结尾，不会被当成 frpc（isFrpcExeName）。
const unzipPart = ".minedeck-unzip-*.part"

var (
	// frpcArchiveMax 一个 frpc 的包解开以后一共最多多大。三家的包解开都是几十 MB，留足余量；超过的不像 frpc 的包，当坏包。
	frpcArchiveMax int64 = 512 << 20
	// frpcArchiveEntries 一个包里最多多少项（文件夹、链接这些跳过的也算）。frp 的包是五六个文件。
	frpcArchiveEntries = 10_000
	// frpcGunzipSlack tar.gz 从 gzip 里解出来的字节，比 frpcArchiveMax 多给这么多：tar 的头、跳过的项、结尾的填充都在里面。
	frpcGunzipSlack int64 = 16 << 20
)

// errArchiveTooLarge 包解开以后太大、文件太多。
var errArchiveTooLarge = errors.New("压缩包解开以后太大或文件太多，不像 frpc 的发行包")

// extractFlat 按扩展名解开 frpc 的包（.zip 或 .tar.gz），抹平目录层级，返回这次放进去的文件名。
// 包刚下到下载缓存里、解压时却不见了（解出来的临时文件也一样），算 frpc 不见了（goneIfMissing）。
func extractFlat(archive, destDir string) ([]string, error) {
	extract := extractZipFlat
	if strings.HasSuffix(strings.ToLower(archive), ".tar.gz") {
		extract = extractTarGzFlat
	}
	names, err := extract(archive, destDir)
	return names, goneIfMissing(err)
}

// extractZipFlat 解压 zip（规矩见上）。先过 zipguard：包里申报的文件太多、清单太大的不打开，也不建文件夹。
func extractZipFlat(zipPath, destDir string) (_ []string, err error) {
	zr, err := zipguard.Open(zipPath, zipguard.Default)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	pl, err := newFlatPlacer(destDir)
	if err != nil {
		return nil, err
	}
	defer func() { pl.close(err) }()
	for _, f := range zr.File {
		if err := pl.count(); err != nil {
			return nil, err
		}
		if !f.Mode().IsRegular() { // 文件夹、链接
			continue
		}
		if err := pl.add(f.Name, int64(f.UncompressedSize64), func() (io.ReadCloser, error) { return f.Open() }); err != nil {
			return nil, err
		}
	}
	return pl.finish()
}

// extractTarGzFlat 解开 tar.gz（规矩见上）。打不开 gzip 头的（不是 gzip、下成了网页）不建文件夹。
func extractTarGzFlat(path, destDir string) (_ []string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return nil, fmt.Errorf("不是能解开的 tar.gz：%w", err)
	}
	pl, err := newFlatPlacer(destDir)
	if err != nil {
		return nil, err
	}
	defer func() { pl.close(err) }()
	stream := &capReader{r: gz, left: frpcArchiveMax + frpcGunzipSlack}
	tr := tar.NewReader(stream)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if err := pl.count(); err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg { // 文件夹、链接、设备、PAX 扩展头之外的特殊项（tar 包把老式的 '\x00' 也报成 TypeReg）
			continue
		}
		if err := pl.add(hdr.Name, hdr.Size, func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }); err != nil {
			return nil, err
		}
	}
	// 读到 gzip 流的结尾它才核对整个流的 CRC 和长度：tar 的结束标记后面坏了的，这一步才报出来（也算在上限里）
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return nil, err
	}
	return pl.finish()
}

// capReader 最多读出 left 个字节；读满以后底下还有数据就报 errArchiveTooLarge，正好读完的照常报 io.EOF。
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		n, err := c.r.Read(one[:])
		if n > 0 {
			return 0, fmt.Errorf("%w（gzip 解出来超过 %d MiB）", errArchiveTooLarge, (frpcArchiveMax+frpcGunzipSlack)>>20)
		}
		return 0, err
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// flatPlacer 把解出来的文件先写成临时文件、全部写完再改成正式名字；失败时清掉这次写出来的（规矩见本文件开头）。
type flatPlacer struct {
	dir     string
	lease   *diskguard.Lease
	parts   []placedPart
	seen    map[string]int // 小写的文件名 → parts 里的位置：Windows 上不分大小写，抹平以后同名的后面那个算数
	placed  []string       // 已经改成正式名字的
	total   int64
	entries int
}

type placedPart struct{ tmp, name string }

func newFlatPlacer(destDir string) (*flatPlacer, error) {
	lease, err := diskguard.Acquire(context.Background(), destDir, unzipDisk)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		lease.Close()
		return nil, err
	}
	// 上次留下的临时文件按名字逐个比对，不用 filepath.Glob：destDir 里带 [ ] 这类字符时会被当成通配符，
	// 匹配到旁边别的文件夹（比如 MineDeck[1] 匹配到 MineDeck1，2026-11-18 Codex 复审）
	if ents, err := os.ReadDir(destDir); err == nil {
		pre, suf, _ := strings.Cut(unzipPart, "*")
		for _, e := range ents {
			if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, pre) && strings.HasSuffix(n, suf) {
				_ = os.Remove(filepath.Join(destDir, n))
			}
		}
	}
	return &flatPlacer{dir: destDir, lease: lease, seen: map[string]int{}}, nil
}

// flatName 包里的路径抹平成文件名；不能用的返回空串：空的、带 ..、Windows 上不能做文件名的字符、控制字符（0x00–0x1f）、
// 末尾是点或空格的（Windows 改名时会把它们去掉：「frpc.exe.」落盘成 frpc.exe，却绕过了 isFrpcExeName 那一关）、
// Windows 的保留设备名（CON、PRN、AUX、NUL、COM1–9、LPT1–9，不分大小写，带不带扩展名都算）。
// 不管这台设备是什么系统都这样查：frpc 的包里不会有这样的名字。
func flatName(entry string) string {
	// 用不分系统的 path.Base：Windows 上 filepath.Base 会把「C:frpc.exe」开头的盘符当卷名去掉，只剩 frpc.exe，
	// 冒号那一关就查不到了；path.Base 在哪个系统上都留着它，下面照样拒掉
	base := path.Base(strings.ReplaceAll(entry, "\\", "/"))
	if base == "" || base == "." || base == "/" || strings.Contains(base, "..") || strings.ContainsAny(base, `/\:*?"<>|`) ||
		strings.ContainsFunc(base, func(r rune) bool { return r < 0x20 }) || strings.TrimRight(base, ". ") != base || reservedDeviceName(base) {
		return ""
	}
	return base
}

// reservedDeviceName Windows 的保留设备名：点前面那一段（去掉末尾空格）是 CON、PRN、AUX、NUL、CONIN$、CONOUT$、
// COM1–COM9、LPT1–LPT9，以及第四个字是上标 ¹²³ 的 COM、LPT（Windows 也把它们当设备，Go 的 filepath.IsLocal 同样拦）。
func reservedDeviceName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	r := []rune(stem)
	if len(r) != 4 || !(strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) {
		return false
	}
	return r[3] >= '1' && r[3] <= '9' || r[3] == '¹' || r[3] == '²' || r[3] == '³'
}

// count 包里又读到一项（跳过的也算）：超过 frpcArchiveEntries 就不解了。
func (p *flatPlacer) count() error {
	if p.entries++; p.entries > frpcArchiveEntries {
		return fmt.Errorf("%w（超过 %d 项）", errArchiveTooLarge, frpcArchiveEntries)
	}
	return nil
}

// add 写一个文件到临时文件。size 是包里记的大小，写出来的字节数要和它一样（多一个字节都不收）。
func (p *flatPlacer) add(entry string, size int64, open func() (io.ReadCloser, error)) error {
	if err := p.lease.Check(0); err != nil {
		return err
	}
	name := flatName(entry)
	if name == "" {
		return nil
	}
	if size < 0 || size > frpcArchiveMax-p.total {
		return fmt.Errorf("%w（解开以后超过 %d MiB）", errArchiveTooLarge, frpcArchiveMax>>20)
	}
	if _, err := os.Lstat(filepath.Join(p.dir, name)); err == nil {
		return nil
	}
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp, err := p.write(entry, size, rc)
	if err != nil {
		return err
	}
	p.total += size
	if isFrpcExeName(name) {
		if err := os.Chmod(tmp, 0o755); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if k, ok := p.seen[strings.ToLower(name)]; ok {
		_ = os.Remove(p.parts[k].tmp)
		p.parts[k] = placedPart{tmp, name}
		return nil
	}
	p.seen[strings.ToLower(name)] = len(p.parts)
	p.parts = append(p.parts, placedPart{tmp, name})
	return nil
}

// write 写进 dir 下的临时文件，返回它的路径；出错时不留下它。zip 的 CRC 在读到这个文件结尾时由 archive/zip 核对，
// 读错了这一步就报错；写出来的字节数也要和包里记的一样。
func (p *flatPlacer) write(entry string, size int64, r io.Reader) (string, error) {
	w, err := os.CreateTemp(p.dir, unzipPart)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(p.lease.Writer(w), io.LimitReader(r, size+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = fmt.Errorf("%s 解压出来的大小不对（%d / %d 字节）", entry, n, size)
	}
	if err != nil {
		_ = os.Remove(w.Name())
		return "", err
	}
	return w.Name(), nil
}

// finish 全部写完：逐个改成正式名字，返回放进去的文件名。
func (p *flatPlacer) finish() ([]string, error) {
	for _, part := range p.parts {
		dest := filepath.Join(p.dir, part.name)
		if _, err := os.Lstat(dest); err == nil { // 解压的这会儿冒出来的：不覆盖
			_ = os.Remove(part.tmp)
			continue
		}
		if err := renameFile(part.tmp, dest); err != nil {
			return nil, err
		}
		p.placed = append(p.placed, part.name)
	}
	p.parts = nil
	return p.placed, nil
}

// close 解压结束：失败的话删掉这次写出来的临时文件和已经改了名的文件；放开磁盘余量的名额。
func (p *flatPlacer) close(err error) {
	if err != nil {
		for _, part := range p.parts {
			_ = os.Remove(part.tmp)
		}
		for _, n := range p.placed {
			_ = os.Remove(filepath.Join(p.dir, n))
		}
	}
	p.lease.Close()
}

// placeFile 把一个文件（樱花下回来的 frpc 就是程序本身，不是压缩包）按解压的规矩放进 dir、改名叫 name（见 flatPlacer），
// 返回放进去的文件名。同名的已经在就不放（换版本时旧的已经先挪开了）。刚下到下载缓存里、放的时候却不见了，算 frpc 不见了（goneIfMissing）。
func placeFile(src, dir, name string) (_ []string, err error) {
	defer func() { err = goneIfMissing(err) }()
	st, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	pl, err := newFlatPlacer(dir)
	if err != nil {
		return nil, err
	}
	defer func() { pl.close(err) }()
	if err := pl.add(name, st.Size(), func() (io.ReadCloser, error) { return os.Open(src) }); err != nil {
		return nil, err
	}
	return pl.finish()
}
