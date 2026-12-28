package java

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
	"runtime"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"

	"minedeck/internal/diskguard"
	"minedeck/internal/linkmode"
	"minedeck/internal/msg"
)

const (
	maxSymlinkHops         = 40
	maxSymlinkResolveSteps = 4096
)

var (
	tarMaxEntries    = 50_000
	tarMaxTotalBytes = int64(2 << 30)   // 2 GiB
	tarMaxFileBytes  = int64(1 << 30)   // 1 GiB
	tarGunzipSlack   = int64(128 << 20) // tar 头、PAX 扩展头与尾部填充余量
)

type tarScanEntry struct {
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
			return 0, msg.Errorf("runtime.tar.limit", nil, "tar.gz 解压流超出安全上限")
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

// APFS 默认同时忽略大小写和规范等价的 Unicode 拼写。预检和链接模拟须使用同一套键。
func archiveFold(name string) string {
	if runtime.GOOS == "darwin" {
		name = norm.NFD.String(name)
	}
	return strings.ToLower(name)
}

func tarKey(name string) string {
	if runtime.GOOS == "darwin" {
		return archiveFold(name)
	}
	return name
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
			return msg.Errorf("runtime.tar.target", msg.Args{"path": cleanRoot}, "目标目录不是普通文件夹: %s", cleanRoot)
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
			return msg.Errorf("runtime.tar.parent", msg.Args{"path": cur}, "解压路径经过非普通目录（可能是符号链接或联接）: %s", cur)
		}
	}
	return nil
}

func sanitizeTarPath(raw string) (string, error) {
	if raw == "" {
		return "", msg.Errorf("runtime.tar.empty", nil, "tar.gz 内含空路径")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "", msg.Errorf("runtime.tar.illegal", msg.Args{"path": raw}, "tar.gz 内含非法路径字符: %q", raw)
		}
	}
	if strings.HasPrefix(raw, "/") || hasDrivePrefix(raw) {
		return "", msg.Errorf("runtime.tar.absolute", msg.Args{"path": raw}, "tar.gz 内含绝对路径: %s", raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", msg.Legacy(msg.Errorf("runtime.tar.traversal", msg.Args{"path": raw}, "tar.gz 条目路径含上级目录段 ..，已拒绝: %s", raw), fmt.Sprintf("tar.gz 内含越界路径: %s", raw))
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
		return "", msg.Errorf("runtime.tar.path", msg.Args{"path": raw}, "tar.gz 内含非法路径: %s", raw)
	}
	return cleaned, nil
}

func sanitizeSymlinkTarget(label *msg.Message, linkname string) error {
	if linkname == "" {
		return msg.Errorf("runtime.tar.emptyTarget", msg.Args{"label": label}, "%s目标为空", label)
	}
	for _, r := range linkname {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return msg.Errorf("runtime.tar.invalidTarget", msg.Args{"label": label, "target": linkname}, "%s含非法字符: %q", label, linkname)
		}
	}
	if strings.HasPrefix(linkname, "/") || hasDrivePrefix(linkname) {
		return msg.Errorf("runtime.tar.absoluteTarget", msg.Args{"label": label, "target": linkname}, "%s不允许绝对路径: %s", label, linkname)
	}
	return nil
}

func sanitizeTarSymlinkTarget(linkname string) error {
	return sanitizeSymlinkTarget(msg.New("runtime.tar.symlink", nil, "tar.gz 符号链接"), linkname)
}

// validateSymlinkGraph 按 POSIX VFS 语义对整套相对符号链接图做逐分量模拟解析：
// 1. 禁止任何软链的父路径经过另一条软链；
// 2. 遇到 ".." 且深度栈已为空（试图退到目标根目录之上再折返或越界）立即拒绝；
// 3. 每走一步若命中软链表则展开并计总跳数，超过 maxSymlinkHops 判循环拒绝；
// 4. 最终落点必须严格位于目标根目录之内（len(stack) > 0），对悬空软链前缀同样成立。
func validateSymlinkGraph(label *msg.Message, symlinks map[string]string) error {
	if len(symlinks) == 0 {
		return nil
	}
	keys := make([]string, 0, len(symlinks))
	for k := range symlinks {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	foldCase := runtime.GOOS != "linux"
	var lowerMap map[string]string
	if foldCase {
		lowerMap = make(map[string]string, len(symlinks))
		for _, k := range keys {
			lk := archiveFold(k)
			if _, dup := lowerMap[lk]; dup {
				return msg.Legacy(msg.Errorf("runtime.tar.conflict", msg.Args{"label": label, "path": k}, "%s存在大小写或 Unicode 等价写法的路径冲突: %s", label, k), fmt.Sprintf("%s含大小写冲突路径: %s", label, k))
			}
			lowerMap[lk] = symlinks[k]
		}
	}
	lookup := func(rel string) (string, bool) {
		if v, ok := symlinks[rel]; ok {
			return v, true
		}
		if foldCase {
			v, ok := lowerMap[archiveFold(rel)]
			return v, ok
		}
		return "", false
	}

	for _, rel := range keys {
		linkTarget := symlinks[rel]
		if err := sanitizeSymlinkTarget(label, linkTarget); err != nil {
			return err
		}
		for parent := pathDirSlash(rel); parent != ""; parent = pathDirSlash(parent) {
			if _, isLink := lookup(parent); isLink {
				return msg.Errorf("runtime.tar.throughLink", msg.Args{"label": label, "path": rel}, "%s路径经过符号链接父目录: %s", label, rel)
			}
		}

		var stack []string
		if dir := pathDirSlash(rel); dir != "" {
			stack = append(stack, strings.Split(dir, "/")...)
		}
		queue := strings.Split(linkTarget, "/")
		hops := 1
		steps := 0
		for len(queue) > 0 {
			steps++
			if steps > maxSymlinkResolveSteps {
				return msg.Errorf("runtime.tar.depth", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s解析步骤过多（可能存在循环）: %s -> %s", label, rel, linkTarget)
			}
			seg := queue[0]
			queue = queue[1:]
			if seg == "" || seg == "." {
				continue
			}
			if seg == ".." {
				if len(stack) == 0 {
					return msg.Errorf("runtime.tar.escaped", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s目标越界: %s -> %s", label, rel, linkTarget)
				}
				stack = stack[:len(stack)-1]
				continue
			}
			if len(stack) == 0 && hasDrivePrefix(seg) {
				return msg.Errorf("runtime.tar.volume", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s不允许驱动器路径: %s -> %s", label, rel, linkTarget)
			}
			stack = append(stack, seg)
			cur := strings.Join(stack, "/")
			if nextTarget, isLink := lookup(cur); isLink {
				hops++
				if hops > maxSymlinkHops {
					return msg.Errorf("runtime.tar.loop", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s存在循环或跳转层数过多: %s -> %s", label, rel, linkTarget)
				}
				if err := sanitizeSymlinkTarget(label, nextTarget); err != nil {
					return err
				}
				stack = stack[:len(stack)-1]
				nextSegs := strings.Split(nextTarget, "/")
				if len(nextSegs)+len(queue) > maxSymlinkResolveSteps {
					return msg.Errorf("runtime.tar.long", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s解析路径过长: %s -> %s", label, rel, linkTarget)
				}
				merged := make([]string, 0, len(nextSegs)+len(queue))
				merged = append(merged, nextSegs...)
				merged = append(merged, queue...)
				queue = merged
			}
		}
		if len(stack) == 0 {
			return msg.Errorf("runtime.tar.root", msg.Args{"label": label, "path": rel, "target": linkTarget}, "%s目标越界（不能指向根目录）: %s -> %s", label, rel, linkTarget)
		}
	}
	return nil
}

// verifyExtractedSymlinksOnDisk 在软链落盘后扫描 cleanDest 内所有链接做磁盘侧兜底校验，
// 既防残留旧软链借跳，也在真实文件系统上核对所有非悬空软链的最终目标严格位于 cleanDest 内。
func verifyExtractedSymlinksOnDisk(label *msg.Message, cleanDest string) error {
	onDisk := map[string]string{}
	err := filepath.WalkDir(cleanDest, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == cleanDest {
			return nil
		}
		if !linkmode.IsLink(d.Type()) {
			return nil
		}
		if d.Type()&os.ModeSymlink == 0 {
			return msg.Errorf("runtime.tar.reparse", msg.Args{"label": label, "path": p}, "%s目录内含非法重解析点: %s", label, p)
		}
		raw, rerr := os.Readlink(p)
		if rerr != nil {
			return msg.Errorf("runtime.tar.read", msg.Args{"label": label, "error": msg.Cause(rerr)}, "读取%s失败: %w", label, rerr)
		}
		if raw == "" || filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) || hasDrivePrefix(raw) {
			return msg.Errorf("runtime.tar.changed", msg.Args{"label": label, "path": p, "target": raw}, "%s磁盘实测非法目标: %s -> %q", label, p, raw)
		}
		normTarget := raw
		if os.PathSeparator == '\\' {
			normTarget = filepath.ToSlash(raw)
		}
		if err := sanitizeSymlinkTarget(label, normTarget); err != nil {
			return err
		}
		rel, rerr := filepath.Rel(cleanDest, p)
		if rerr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return msg.Errorf("runtime.tar.pathEscape", msg.Args{"label": label, "path": p}, "%s路径越界: %s", label, p)
		}
		onDisk[filepath.ToSlash(rel)] = normTarget
		return nil
	})
	if err != nil {
		return err
	}
	if len(onDisk) == 0 {
		return nil
	}
	if err := validateSymlinkGraph(label, onDisk); err != nil {
		return err
	}
	realDest, err := filepath.EvalSymlinks(cleanDest)
	if err != nil {
		return msg.Errorf("runtime.tar.validate", msg.Args{"label": label, "error": msg.Cause(err)}, "校验%s目标目录失败: %w", label, err)
	}
	keys := make([]string, 0, len(onDisk))
	for k := range onDisk {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		full := filepath.Join(cleanDest, filepath.FromSlash(rel))
		resolved, err := filepath.EvalSymlinks(full)
		if err == nil {
			if !isStrictlyUnder(realDest, resolved) {
				return msg.Errorf("runtime.tar.resolved", msg.Args{"label": label, "path": rel}, "%s磁盘实测越界: %s", label, rel)
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return msg.Errorf("runtime.tar.mismatch", msg.Args{"label": label, "path": rel, "error": msg.Cause(err)}, "%s磁盘实测校验失败 (%s): %w", label, rel, err)
		}
	}
	return nil
}

func validateTarEntriesTree(relType map[string]byte) error {
	keys := make([]string, 0, len(relType))
	for k := range relType {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		for parent := pathDirSlash(rel); parent != ""; parent = pathDirSlash(parent) {
			pt, ok := relType[parent]
			if !ok || pt == tar.TypeDir {
				continue
			}
			if pt == tar.TypeSymlink {
				return msg.Errorf("runtime.tar.parentLink", msg.Args{"path": rel, "parentPath": parent}, "tar.gz 路径经过符号链接父目录: %s（父路径 %s）", rel, parent)
			}
			return msg.Errorf("runtime.tar.parentType", msg.Args{"path": rel, "parentPath": parent}, "tar.gz 路径父目录与非目录条目冲突: %s（父路径 %s）", rel, parent)
		}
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
		return tarPendingLink{}, msg.Errorf("runtime.tar.top", msg.Args{"path": origName}, "tar.gz 链接路径不能覆盖顶层目录: %s", origName)
	}
	target := filepath.Join(cleanDest, filepath.FromSlash(rel))
	if !isStrictlyUnder(cleanDest, target) {
		return tarPendingLink{}, msg.Errorf("runtime.tar.linkPath", msg.Args{"path": origName}, "tar.gz 内含非法路径: %s", origName)
	}
	switch typ {
	case tar.TypeSymlink:
		if err := sanitizeTarSymlinkTarget(linkOrig); err != nil {
			return tarPendingLink{}, err
		}
		if err := validateSymlinkGraph(msg.New("runtime.tar.symlink", nil, "tar.gz 符号链接"), map[string]string{rel: linkOrig}); err != nil {
			return tarPendingLink{}, err
		}
		return tarPendingLink{typ: typ, rel: rel, target: target, linkOrig: linkOrig}, nil
	case tar.TypeLink:
		linkNorm, err := sanitizeTarPath(linkOrig)
		if err != nil {
			return tarPendingLink{}, msg.Errorf("runtime.tar.hard", msg.Args{"path": origName, "target": linkOrig, "error": msg.Cause(err)}, "tar.gz 硬链接目标非法 (%s -> %s): %w", origName, linkOrig, err)
		}
		if linkNorm == "" {
			return tarPendingLink{}, msg.Errorf("runtime.tar.emptyHard", msg.Args{"path": origName}, "tar.gz 硬链接目标不能为空: %s", origName)
		}
		if top != "" && !strings.HasPrefix(linkNorm, top+"/") {
			return tarPendingLink{}, msg.Errorf("runtime.tar.outsideHard", msg.Args{"path": origName, "target": linkOrig}, "tar.gz 硬链接目标越出顶层目录: %s -> %s", origName, linkOrig)
		}
		linkRel := stripTarTop(linkNorm, top)
		if linkRel == "" {
			return tarPendingLink{}, msg.Errorf("runtime.tar.topHard", msg.Args{"path": origName}, "tar.gz 硬链接目标不能为顶层目录: %s", origName)
		}
		linkTarget := filepath.Join(cleanDest, filepath.FromSlash(linkRel))
		if !isStrictlyUnder(cleanDest, linkTarget) {
			return tarPendingLink{}, msg.Errorf("runtime.tar.hardEscape", msg.Args{"path": origName, "target": linkOrig}, "tar.gz 硬链接目标越界: %s -> %s", origName, linkOrig)
		}
		return tarPendingLink{typ: typ, rel: rel, target: target, linkRel: linkRel, linkTarget: linkTarget}, nil
	}
	return tarPendingLink{}, msg.Errorf("runtime.tar.unknown", msg.Args{"linkType": msg.ID(typ)}, "未知链接类型: %d", typ)
}

func scanTarGz(ctx context.Context, tarGzPath, cleanDest string) (total int64, top string, err error) {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return 0, "", msg.Errorf("runtime.tar.open", msg.Args{"error": msg.Cause(err)}, "打开 tar.gz 失败: %w", err)
	}
	defer f.Close()

	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return 0, "", msg.Errorf("runtime.tar.gzip", msg.Args{"error": msg.Cause(err)}, "打开 tar.gz 失败: %w", err)
	}
	defer gz.Close()

	stream := &tarCapReader{r: gz, left: tarMaxTotalBytes + tarGunzipSlack}
	tr := tar.NewReader(stream)

	entries := 0
	hasNonEmpty := false
	uniform := true
	hasSlash := false
	bareNonDir := map[string]bool{}
	seenNorm := map[string]byte{}
	var items []tarScanEntry

	for {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, "", msg.Errorf("runtime.tar.next", msg.Args{"error": msg.Cause(err)}, "读取 tar.gz 失败: %w", err)
		}
		entries++
		if entries > tarMaxEntries {
			return 0, "", msg.Errorf("runtime.tar.entries", msg.Args{"maxEntries": tarMaxEntries}, "tar.gz 内条目过多（超过 %d 个）", tarMaxEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeRegA, tar.TypeSymlink, tar.TypeLink:
		default:
			return 0, "", msg.Errorf("runtime.tar.type", msg.Args{"entryType": msg.ID(hdr.Typeflag), "path": hdr.Name}, "tar.gz 内含不支持的条目类型 (%d): %s", hdr.Typeflag, hdr.Name)
		}
		norm, err := sanitizeTarPath(hdr.Name)
		if err != nil {
			return 0, "", err
		}
		if norm == "" {
			if hdr.Typeflag != tar.TypeDir {
				return 0, "", msg.Errorf("runtime.tar.emptyMember", msg.Args{"path": hdr.Name}, "tar.gz 内含非法空路径条目: %q", hdr.Name)
			}
			continue
		}
		if prev, dup := seenNorm[tarKey(norm)]; dup {
			if prev == tar.TypeDir && hdr.Typeflag == tar.TypeDir {
				continue
			}
			return 0, "", msg.Errorf("runtime.tar.duplicate", msg.Args{"path": hdr.Name}, "tar.gz 内含重复路径条目: %s", hdr.Name)
		}
		seenNorm[tarKey(norm)] = hdr.Typeflag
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
				return 0, "", msg.Errorf("runtime.tar.size", msg.Args{"path": hdr.Name}, "tar.gz 单文件大小超出限制: %s", hdr.Name)
			}
			if total > tarMaxTotalBytes-hdr.Size {
				return 0, "", msg.Errorf("runtime.tar.total", nil, "tar.gz 解压总大小超出限制")
			}
			total += hdr.Size
		case tar.TypeSymlink:
			if err := sanitizeTarSymlinkTarget(hdr.Linkname); err != nil {
				return 0, "", err
			}
		case tar.TypeLink:
			if _, err := sanitizeTarPath(hdr.Linkname); err != nil {
				return 0, "", msg.Errorf("runtime.tar.source", msg.Args{"path": hdr.Name, "target": hdr.Linkname, "error": msg.Cause(err)}, "tar.gz 硬链接目标非法 (%s -> %s): %w", hdr.Name, hdr.Linkname, err)
			}
		}
		items = append(items, tarScanEntry{typ: hdr.Typeflag, norm: norm, origName: hdr.Name, linkOrig: hdr.Linkname})
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return 0, "", msg.Errorf("runtime.tar.checksum", msg.Args{"error": msg.Cause(err)}, "校验 tar.gz 压缩流失败: %w", err)
	}
	if entries == 0 || !hasNonEmpty {
		return 0, "", msg.Errorf("runtime.tar.noFiles", nil, "tar.gz 压缩包为空")
	}
	if !uniform || !hasSlash {
		top = ""
	}
	if top != "" && bareNonDir[top] {
		return 0, "", msg.Errorf("runtime.tar.topConflict", msg.Args{"name": top}, "tar.gz 顶层目录与非目录条目同名冲突: %s", top)
	}

	relType := make(map[string]byte, len(items))
	symlinks := map[string]string{}
	var hardlinks []tarPendingLink
	for _, it := range items {
		rel := stripTarTop(it.norm, top)
		if rel == "" {
			continue
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(rel))
		if !isStrictlyUnder(cleanDest, target) {
			return 0, "", msg.Errorf("runtime.tar.invalid", msg.Args{"path": it.origName}, "tar.gz 内含非法路径: %s", it.origName)
		}
		relType[tarKey(rel)] = it.typ
		switch it.typ {
		case tar.TypeSymlink:
			lnk, err := validateTarLink(cleanDest, top, it.norm, it.origName, it.typ, it.linkOrig)
			if err != nil {
				return 0, "", err
			}
			symlinks[lnk.rel] = lnk.linkOrig
		case tar.TypeLink:
			lnk, err := validateTarLink(cleanDest, top, it.norm, it.origName, it.typ, it.linkOrig)
			if err != nil {
				return 0, "", err
			}
			hardlinks = append(hardlinks, lnk)
		}
	}
	if err := validateTarEntriesTree(relType); err != nil {
		return 0, "", err
	}
	for _, hl := range hardlinks {
		t, ok := relType[tarKey(hl.linkRel)]
		if !ok || (t != tar.TypeReg && t != tar.TypeRegA) {
			return 0, "", msg.Errorf("runtime.tar.member", msg.Args{"path": hl.rel, "target": hl.linkRel}, "tar.gz 硬链接源不是归档内普通文件: %s -> %s", hl.rel, hl.linkRel)
		}
	}
	if err := validateSymlinkGraph(msg.New("runtime.tar.symlink", nil, "tar.gz 符号链接"), symlinks); err != nil {
		return 0, "", err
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
			logf("%s", msg.Original(msg.New("runtime.tar.busy", nil, "这个盘上正有别的大批量写入在进行（备份、还原、导入地图这类），等它做完再解压 Java"), "这个盘上正有别的大批量写入在进行（备份、还原、导入地图这类），等它做完再解压 Java；不想等可以取消这个任务"))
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
		return msg.Errorf("runtime.tar.reopen", msg.Args{"error": msg.Cause(err)}, "打开 tar.gz 失败: %w", err)
	}
	defer f.Close()

	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return msg.Errorf("runtime.tar.decompress", msg.Args{"error": msg.Cause(err)}, "打开 tar.gz 失败: %w", err)
	}
	defer gz.Close()

	stream := &tarCapReader{r: gz, left: tarMaxTotalBytes + tarGunzipSlack}
	tr := tar.NewReader(stream)

	seenEntries := 0
	var writtenTotal int64
	var pendingLinks []tarPendingLink
	seenRel := map[string]byte{}
	pass2Symlinks := map[string]string{}

	for {
		if err := lease.Check(0); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return msg.Errorf("runtime.tar.header", msg.Args{"error": msg.Cause(err)}, "读取 tar.gz 失败: %w", err)
		}
		seenEntries++
		if seenEntries > tarMaxEntries {
			return msg.Errorf("runtime.tar.tooMany", msg.Args{"maxEntries": tarMaxEntries}, "tar.gz 内条目过多（超过 %d 个）", tarMaxEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeRegA, tar.TypeSymlink, tar.TypeLink:
		default:
			return msg.Errorf("runtime.tar.unsupported", msg.Args{"entryType": msg.ID(hdr.Typeflag), "path": hdr.Name}, "tar.gz 内含不支持的条目类型 (%d): %s", hdr.Typeflag, hdr.Name)
		}
		norm, err := sanitizeTarPath(hdr.Name)
		if err != nil {
			return err
		}
		rel := stripTarTop(norm, top)
		if rel == "" {
			if hdr.Typeflag != tar.TypeDir {
				return msg.Errorf("runtime.tar.overwrite", msg.Args{"path": hdr.Name}, "tar.gz 非目录条目不能覆盖顶层目录: %s", hdr.Name)
			}
			continue
		}
		if prev, dup := seenRel[rel]; dup {
			if prev == tar.TypeDir && hdr.Typeflag == tar.TypeDir {
				continue
			}
			return msg.Errorf("runtime.tar.repeated", msg.Args{"path": rel}, "tar.gz 内含重复路径条目: %s", rel)
		}
		seenRel[rel] = hdr.Typeflag
		target := filepath.Join(cleanDest, filepath.FromSlash(rel))
		if !isStrictlyUnder(cleanDest, target) {
			return msg.Errorf("runtime.tar.illegalPath", msg.Args{"path": hdr.Name}, "tar.gz 内含非法路径: %s", hdr.Name)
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
				return msg.Errorf("runtime.tar.quota", msg.Args{"path": hdr.Name}, "tar.gz 解压内容超过大小上限: %s", hdr.Name)
			}
			if err := ensurePlainDirPath(cleanDest, pathDirSlash(rel)); err != nil {
				return err
			}
			if _, lerr := os.Lstat(target); lerr == nil {
				return msg.Errorf("runtime.tar.exists", msg.Args{"path": rel}, "tar.gz 文件与已有条目同名冲突: %s", rel)
			}
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 || rel == "bin/java" || (javaPlat.OS == "darwin" && strings.HasSuffix(rel, "/bin/java")) || strings.HasSuffix(rel, "/jspawnhelper") || rel == "jspawnhelper" {
				mode = 0o755
			}
			w, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, cerr := io.Copy(lease.Writer(w), io.LimitReader(tr, limit+1))
			if cerr == nil && n > limit {
				cerr = msg.Errorf("runtime.tar.totalLimit", msg.Args{"path": hdr.Name}, "tar.gz 解压内容超过大小上限: %s", hdr.Name)
			}
			if cerr == nil && n != hdr.Size {
				cerr = msg.Errorf("runtime.tar.length", msg.Args{"path": hdr.Name}, "tar.gz 文件大小与头信息不符: %s", hdr.Name)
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
			if hdr.Typeflag == tar.TypeSymlink {
				pass2Symlinks[lnk.rel] = lnk.linkOrig
			}
			pendingLinks = append(pendingLinks, lnk)
		}
	}

	if _, err := io.Copy(io.Discard, stream); err != nil {
		return msg.Errorf("runtime.tar.verify", msg.Args{"error": msg.Cause(err)}, "校验 tar.gz 压缩流失败: %w", err)
	}
	if err := validateTarEntriesTree(seenRel); err != nil {
		return err
	}
	if err := validateSymlinkGraph(msg.New("runtime.tar.symlink", nil, "tar.gz 符号链接"), pass2Symlinks); err != nil {
		return err
	}

	for _, lnk := range pendingLinks {
		if err := lease.Check(0); err != nil {
			return err
		}
		if err := ensurePlainDirPath(cleanDest, pathDirSlash(lnk.rel)); err != nil {
			return err
		}
		if _, lerr := os.Lstat(lnk.target); lerr == nil {
			return msg.Errorf("runtime.tar.collision", msg.Args{"path": lnk.rel}, "tar.gz 链接与已有条目同名冲突: %s", lnk.rel)
		}
		switch lnk.typ {
		case tar.TypeSymlink:
			if err := os.Symlink(filepath.FromSlash(lnk.linkOrig), lnk.target); err != nil {
				return err
			}
		case tar.TypeLink:
			t, ok := seenRel[lnk.linkRel]
			if !ok || (t != tar.TypeReg && t != tar.TypeRegA) {
				return msg.Errorf("runtime.tar.hardSource", msg.Args{"path": lnk.rel, "target": lnk.linkRel}, "tar.gz 硬链接源不是归档内普通文件: %s -> %s", lnk.rel, lnk.linkRel)
			}
			if err := ensurePlainDirPath(cleanDest, pathDirSlash(lnk.linkRel)); err != nil {
				return err
			}
			lst, lerr := os.Lstat(lnk.linkTarget)
			if lerr != nil || linkmode.IsLink(lst.Mode()) || !lst.Mode().IsRegular() {
				return msg.Errorf("runtime.tar.regular", msg.Args{"path": lnk.rel, "target": lnk.linkRel}, "tar.gz 硬链接源不是普通文件: %s -> %s", lnk.rel, lnk.linkRel)
			}
			if err := os.Link(lnk.linkTarget, lnk.target); err != nil {
				return err
			}
		}
	}
	if err := verifyExtractedSymlinksOnDisk(msg.New("runtime.tar.symlink", nil, "tar.gz 符号链接"), cleanDest); err != nil {
		return err
	}
	return nil
}
