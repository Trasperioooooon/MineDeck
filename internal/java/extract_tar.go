package java

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"minedeck/internal/diskguard"
	"minedeck/internal/linkmode"
)

var (
	tarMaxEntries    = 50_000
	tarMaxTotalBytes = int64(2 << 30)   // 2 GiB
	tarMaxFileBytes  = int64(1 << 30)   // 1 GiB
	tarGunzipSlack   = int64(128 << 20) // tar 头、PAX 扩展头与尾部填充余量
)

type tarScanLink struct {
	typ      byte
	norm     string
	origName string
	linkOrig string
}

type tarPendingLink struct {
	typ        byte
	rel        string
	target     string
	linkOrig   string
	linkRel    string
	linkTarget string
}

type tarCapReader struct {
	r    io.Reader
	left int64
}

func (c *tarCapReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		n, err := c.r.Read(one[:])
		if n > 0 {
			return 0, fmt.Errorf("tar.gz 解压流超出安全上限")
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

func hasDrivePrefix(s string) bool {
	return len(s) >= 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z'))
}

func isStrictlyUnder(cleanBase, target string) bool {
	cleanTarget := filepath.Clean(target)
	prefix := cleanBase
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix += string(os.PathSeparator)
	}
	return strings.HasPrefix(cleanTarget, prefix)
}

func pathDirSlash(rel string) string {
	d := path.Dir(rel)
	if d == "." {
		return ""
	}
	return d
}

// ensurePlainDirPath 确认 cleanRoot 到 subDirRel（斜杠分隔相对路径，可为空）之间的每一级父目录都是真实目录，
// 不经过符号链接或目录联接。只从 cleanRoot 向下逐级 Lstat，不碰 cleanRoot 之上的系统目录别名（如 macOS /var）。
func ensurePlainDirPath(cleanRoot, subDirRel string) error {
	if st, err := os.Lstat(cleanRoot); err == nil {
		if !linkmode.IsPlainDirInfo(st) {
			return fmt.Errorf("目标目录不是普通文件夹: %s", cleanRoot)
		}
	} else if !os.IsNotExist(err) {
		return err
	} else if err := os.MkdirAll(cleanRoot, 0o755); err != nil {
		return err
	}
	if subDirRel == "" || subDirRel == "." {
		return nil
	}
	cur := cleanRoot
	for _, seg := range strings.Split(subDirRel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			if err := os.Mkdir(cur, 0o755); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if !linkmode.IsPlainDirInfo(st) {
			return fmt.Errorf("解压路径经过非普通目录（可能是符号链接或联接）: %s", cur)
		}
	}
	return nil
}

func sanitizeTarPath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("tar.gz 内含空路径")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "", fmt.Errorf("tar.gz 内含非法路径字符: %q", raw)
		}
	}
	if strings.HasPrefix(raw, "/") || hasDrivePrefix(raw) {
		return "", fmt.Errorf("tar.gz 内含绝对路径: %s", raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("tar.gz 内含越界路径: %s", raw)
		}
	}
	s := raw
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	s = strings.TrimRight(s, "/")
	if s == "" || s == "." {
		return "", nil
	}
	cleaned := path.Clean(s)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || hasDrivePrefix(cleaned) {
		return "", fmt.Errorf("tar.gz 内含非法路径: %s", raw)
	}
	return cleaned, nil
}

func sanitizeTarSymlinkTarget(linkname string) error {
	if linkname == "" {
		return fmt.Errorf("tar.gz 符号链接目标为空")
	}
	for _, r := range linkname {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return fmt.Errorf("tar.gz 符号链接含非法字符: %q", linkname)
		}
	}
	if strings.HasPrefix(linkname, "/") || hasDrivePrefix(linkname) {
		return fmt.Errorf("tar.gz 符号链接不允许绝对路径: %s", linkname)
	}
	return nil
}

func stripTarTop(norm, top string) string {
	if top == "" {
		return norm
	}
	if norm == top {
		return ""
	}
	return strings.TrimPrefix(norm, top+"/")
}

func validateTarLink(cleanDest, top, norm, origName string, typ byte, linkOrig string) (tarPendingLink, error) {
	rel := stripTarTop(norm, top)
	if rel == "" {
		return tarPendingLink{}, fmt.Errorf("tar.gz 链接路径不能覆盖顶层目录: %s", origName)
	}
	target := filepath.Join(cleanDest, filepath.FromSlash(rel))
	if !isStrictlyUnder(cleanDest, target) {
		return tarPendingLink{}, fmt.Errorf("tar.gz 内含非法路径: %s", origName)
	}
	switch typ {
	case tar.TypeSymlink:
		if err := sanitizeTarSymlinkTarget(linkOrig); err != nil {
			return tarPendingLink{}, err
		}
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(linkOrig)))
		if !isStrictlyUnder(cleanDest, resolved) {
			return tarPendingLink{}, fmt.Errorf("tar.gz 符号链接目标越界: %s -> %s", origName, linkOrig)
		}
		return tarPendingLink{typ: typ, rel: rel, target: target, linkOrig: linkOrig}, nil
	case tar.TypeLink:
		linkNorm, err := sanitizeTarPath(linkOrig)
		if err != nil {
			return tarPendingLink{}, fmt.Errorf("tar.gz 硬链接目标非法 (%s -> %s): %w", origName, linkOrig, err)
		}
		if linkNorm == "" {
			return tarPendingLink{}, fmt.Errorf("tar.gz 硬链接目标不能为空: %s", origName)
		}
		if top != "" && !strings.HasPrefix(linkNorm, top+"/") {
			return tarPendingLink{}, fmt.Errorf("tar.gz 硬链接目标越出顶层目录: %s -> %s", origName, linkOrig)
		}
		linkRel := stripTarTop(linkNorm, top)
		if linkRel == "" {
			return tarPendingLink{}, fmt.Errorf("tar.gz 硬链接目标不能为顶层目录: %s", origName)
		}
		linkTarget := filepath.Join(cleanDest, filepath.FromSlash(linkRel))
		if !isStrictlyUnder(cleanDest, linkTarget) {
			return tarPendingLink{}, fmt.Errorf("tar.gz 硬链接目标越界: %s -> %s", origName, linkOrig)
		}
		return tarPendingLink{typ: typ, rel: rel, target: target, linkRel: linkRel, linkTarget: linkTarget}, nil
	}
	return tarPendingLink{}, fmt.Errorf("未知链接类型: %d", typ)
}

func scanTarGz(ctx context.Context, tarGzPath, cleanDest string) (total int64, top string, err error) {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return 0, "", fmt.Errorf("打开 tar.gz 失败: %w", err)
	}
	defer f.Close()

	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return 0, "", fmt.Errorf("打开 tar.gz 失败: %w", err)
	}
	defer gz.Close()

	stream := &tarCapReader{r: gz, left: tarMaxTotalBytes + tarGunzipSlack}
	tr := tar.NewReader(stream)

	entries := 0
	hasNonEmpty := false
	uniform := true
	hasSlash := false
	bareNonDir := map[string]bool{}
	var links []tarScanLink

	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, "", fmt.Errorf("读取 tar.gz 失败: %w", err)
		}
		entries++
		if entries > tarMaxEntries {
			return 0, "", fmt.Errorf("tar.gz 内条目过多（超过 %d 个）", tarMaxEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeRegA, tar.TypeSymlink, tar.TypeLink:
		default:
			return 0, "", fmt.Errorf("tar.gz 内含不支持的条目类型 (%d): %s", hdr.Typeflag, hdr.Name)
		}
		norm, err := sanitizeTarPath(hdr.Name)
		if err != nil {
			return 0, "", err
		}
		if norm == "" {
			if hdr.Typeflag != tar.TypeDir {
				return 0, "", fmt.Errorf("tar.gz 内含非法空路径条目: %q", hdr.Name)
			}
			continue
		}
		hasNonEmpty = true
		first, _, slash := strings.Cut(norm, "/")
		if slash {
			hasSlash = true
		} else if hdr.Typeflag != tar.TypeDir {
			bareNonDir[norm] = true
		}
		if top == "" {
			top = first
		} else if first != top {
			uniform = false
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > tarMaxFileBytes {
				return 0, "", fmt.Errorf("tar.gz 单文件大小超出限制: %s", hdr.Name)
			}
			if total > tarMaxTotalBytes-hdr.Size {
				return 0, "", fmt.Errorf("tar.gz 解压总大小超出限制")
			}
			total += hdr.Size
		case tar.TypeSymlink:
			if err := sanitizeTarSymlinkTarget(hdr.Linkname); err != nil {
				return 0, "", err
			}
			links = append(links, tarScanLink{typ: hdr.Typeflag, norm: norm, origName: hdr.Name, linkOrig: hdr.Linkname})
		case tar.TypeLink:
			if _, err := sanitizeTarPath(hdr.Linkname); err != nil {
				return 0, "", fmt.Errorf("tar.gz 硬链接目标非法 (%s -> %s): %w", hdr.Name, hdr.Linkname, err)
			}
			links = append(links, tarScanLink{typ: hdr.Typeflag, norm: norm, origName: hdr.Name, linkOrig: hdr.Linkname})
		}
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return 0, "", fmt.Errorf("校验 tar.gz 压缩流失败: %w", err)
	}
	if entries == 0 || !hasNonEmpty {
		return 0, "", fmt.Errorf("tar.gz 压缩包为空")
	}
	if !uniform || !hasSlash {
		top = ""
	}
	if top != "" && bareNonDir[top] {
		return 0, "", fmt.Errorf("tar.gz 顶层目录与非目录条目同名冲突: %s", top)
	}
	for _, l := range links {
		if _, err := validateTarLink(cleanDest, top, l.norm, l.origName, l.typ, l.linkOrig); err != nil {
			return 0, "", err
		}
	}
	return total, top, nil
}

func extractTarGz(tarGzPath, destDir string) error {
	return extractTarGzCtx(context.Background(), tarGzPath, destDir, nil)
}

// extractTarGzCtx 两遍流式安全解压 JRE .tar.gz 至 destDir，自动剥离统一顶层目录，
// 拒绝设备/FIFO/未知条目与目录软链穿透，写完普通文件后设置可执行位并建立内部链接，中途任何失败整目录回滚。
func extractTarGzCtx(ctx context.Context, tarGzPath, destDir string, logf func(string, ...any)) (err error) {
	cleanDest := filepath.Clean(destDir)
	total, top, err := scanTarGz(ctx, tarGzPath, cleanDest)
	if err != nil {
		return err
	}

	need := max(total-dirSize(destDir), 0)
	opt := diskguard.Options{AllowUnknown: true, Need: need, Query: extractDiskFree}
	if logf != nil {
		opt.OnWait = func() {
			logf("这个盘上正有别的大批量写入在进行（备份、还原、导入地图这类），等它做完再解压 Java；不想等可以取消这个任务")
		}
	}
	lease, err := diskguard.Acquire(ctx, destDir, opt)
	if err != nil {
		return err
	}
	defer lease.Close()

	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(destDir)
		}
	}()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	f, err := os.Open(tarGzPath)
	if err != nil {
		return fmt.Errorf("打开 tar.gz 失败: %w", err)
	}
	defer f.Close()

	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return fmt.Errorf("打开 tar.gz 失败: %w", err)
	}
	defer gz.Close()

	stream := &tarCapReader{r: gz, left: tarMaxTotalBytes + tarGunzipSlack}
	tr := tar.NewReader(stream)

	seenEntries := 0
	var writtenTotal int64
	var pendingLinks []tarPendingLink

	for {
		if err := lease.Check(0); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("读取 tar.gz 失败: %w", err)
		}
		seenEntries++
		if seenEntries > tarMaxEntries {
			return fmt.Errorf("tar.gz 内条目过多（超过 %d 个）", tarMaxEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeRegA, tar.TypeSymlink, tar.TypeLink:
		default:
			return fmt.Errorf("tar.gz 内含不支持的条目类型 (%d): %s", hdr.Typeflag, hdr.Name)
		}
		norm, err := sanitizeTarPath(hdr.Name)
		if err != nil {
			return err
		}
		rel := stripTarTop(norm, top)
		if rel == "" {
			if hdr.Typeflag != tar.TypeDir {
				return fmt.Errorf("tar.gz 非目录条目不能覆盖顶层目录: %s", hdr.Name)
			}
			continue
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(rel))
		if !isStrictlyUnder(cleanDest, target) {
			return fmt.Errorf("tar.gz 内含非法路径: %s", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := ensurePlainDirPath(cleanDest, rel); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			rem := tarMaxTotalBytes - writtenTotal
			limit := min(tarMaxFileBytes, rem)
			if hdr.Size < 0 || hdr.Size > limit {
				return fmt.Errorf("tar.gz 解压内容超过大小上限: %s", hdr.Name)
			}
			if err := ensurePlainDirPath(cleanDest, pathDirSlash(rel)); err != nil {
				return err
			}
			if st, lerr := os.Lstat(target); lerr == nil {
				if st.IsDir() {
					return fmt.Errorf("tar.gz 文件与目录同名冲突: %s", rel)
				}
				if rerr := os.Remove(target); rerr != nil {
					return rerr
				}
			}
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 || rel == "bin/java" || strings.HasSuffix(rel, "/jspawnhelper") || rel == "jspawnhelper" {
				mode = 0o755
			}
			w, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, cerr := io.Copy(lease.Writer(w), io.LimitReader(tr, limit+1))
			if cerr == nil && n > limit {
				cerr = fmt.Errorf("tar.gz 解压内容超过大小上限: %s", hdr.Name)
			}
			if cerr == nil && n != hdr.Size {
				cerr = fmt.Errorf("tar.gz 文件大小与头信息不符: %s", hdr.Name)
			}
			if cerr == nil {
				cerr = w.Chmod(mode)
			}
			if werr := w.Close(); cerr == nil {
				cerr = werr
			}
			if cerr != nil {
				return cerr
			}
			writtenTotal += n
		case tar.TypeSymlink, tar.TypeLink:
			lnk, err := validateTarLink(cleanDest, top, norm, hdr.Name, hdr.Typeflag, hdr.Linkname)
			if err != nil {
				return err
			}
			pendingLinks = append(pendingLinks, lnk)
		}
	}

	if _, err := io.Copy(io.Discard, stream); err != nil {
		return fmt.Errorf("校验 tar.gz 压缩流失败: %w", err)
	}

	for _, lnk := range pendingLinks {
		if err := lease.Check(0); err != nil {
			return err
		}
		if err := ensurePlainDirPath(cleanDest, pathDirSlash(lnk.rel)); err != nil {
			return err
		}
		if st, lerr := os.Lstat(lnk.target); lerr == nil {
			if st.IsDir() {
				return fmt.Errorf("tar.gz 链接与目录同名冲突: %s", lnk.rel)
			}
			if rerr := os.Remove(lnk.target); rerr != nil {
				return rerr
			}
		}
		switch lnk.typ {
		case tar.TypeSymlink:
			if err := os.Symlink(filepath.FromSlash(lnk.linkOrig), lnk.target); err != nil {
				return err
			}
		case tar.TypeLink:
			if err := ensurePlainDirPath(cleanDest, pathDirSlash(lnk.linkRel)); err != nil {
				return err
			}
			lst, lerr := os.Lstat(lnk.linkTarget)
			if lerr != nil || !lst.Mode().IsRegular() {
				return fmt.Errorf("tar.gz 硬链接源不是普通文件: %s -> %s", lnk.rel, lnk.linkRel)
			}
			if err := os.Link(lnk.linkTarget, lnk.target); err != nil {
				return err
			}
		}
	}
	return nil
}
