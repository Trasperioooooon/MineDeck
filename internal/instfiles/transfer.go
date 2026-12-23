package instfiles

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/zipguard"
)

// Progress 进度回调：做了多少字节、一共多少（不知道时 total 是 0）。
type Progress func(done, total int64)

func noProgress(int64, int64) {}

// openInside 打开一个要读的文件：按打开以后的句柄核对它实际在服务器文件夹里、是普通文件，读的就是核对过的那一个。
func (s *Space) openInside(abs string) (*os.File, error) {
	f, err := inst.OpenFileInside(abs, s.Dir)
	if err != nil {
		return nil, ops.Errorf(400, "读不了 %s：%v", filepath.Base(abs), err)
	}
	return f, nil
}

// lanTransform 局域网设备读出去的东西（下载、打包下载、压缩）：转发密钥整份跳过，带行内密钥的配置把那一行遮掉。
// 本机原样。skip 为 true 时这个文件不出去；mask 为 true 时要遮。
func (s *Space) lanTransform(abs string) (skip, mask bool) {
	if !s.LAN {
		return false, false
	}
	switch s.kindOfAbs(abs) {
	case ops.ProxyConfigSecret:
		return true, false
	case ops.ProxyConfigInline:
		return false, true
	}
	return false, false
}

// readMasked 读一份带行内密钥的配置，把转发密钥那一行遮成 ***（同代理配置页给远程看的）。
func (s *Space) readMasked(abs string) ([]byte, error) {
	f, err := s.openInside(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return nil, err
	}
	return []byte(ops.RedactForwardingSecretText(string(b))), nil
}

// ---- 复制 ----

func (s *Space) planCopy(paths []string, toRel string) ([]*Target, *Target, Hold, error) {
	items, err := s.planItems(paths)
	if err != nil {
		return nil, nil, "", err
	}
	dest, err := s.Resolve(toRel)
	if err != nil {
		return nil, nil, "", err
	}
	if !dest.Exists() {
		return nil, nil, "", ops.Errorf(404, "没有 %s", toRel)
	}
	if why := s.ReadWhy(dest); why != "" {
		return nil, nil, "", ops.Errorf(403, "%s", why)
	}
	why, hold := s.IntoWrite(dest)
	if why != "" {
		return nil, nil, "", ops.Errorf(400, "%s", why)
	}
	for _, t := range items {
		if t.Link != "" {
			return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, whyLink)
		}
		if why := s.CopyWhy(t); why != "" {
			return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
		}
		if under(lower(dest.RealRel), lower(t.RealRel)) {
			return nil, nil, "", ops.Errorf(400, "不能把 %s 复制到它自己里面", t.Rel)
		}
		why, h := s.NewName(dest, filepath.Base(t.Abs))
		if why != "" {
			return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
		}
		hold = hold.merge(h)
		if t.IsDir() {
			why, h = s.treeWhy(t.Abs, joinRel(dest.RealRel, filepath.Base(t.Abs)))
			if why != "" {
				return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
			}
			hold = hold.merge(h)
		}
	}
	return items, dest, hold, nil
}

// recheckDest 长的复制、压缩写完要放到目标文件夹之前，再走一遍路径关：拷的这段时间里目标文件夹可能被换成了指到别处的联接、
// 被挪走，或者变成了放不进东西的地方（2026-12-17 Codex 复审）。
func (s *Space) recheckDest(dest *Target) error {
	d, err := s.Resolve(dest.Rel)
	if err != nil {
		return err
	}
	// 真实路径逐字比：只差大小写的另一个文件夹也算变了（RealRel 取自盘上的真实名字，没变时两次一样）
	if !d.IsDir() || d.RealRel != dest.RealRel {
		return ops.Errorf(409, "目标文件夹 %s 变了，没有放入", dest.Rel)
	}
	why, h := s.IntoWrite(d)
	if why != "" {
		return ops.Errorf(400, "%s", why)
	}
	if !heldEnough(s.Held, h) { // 现在放进去要占的位比开始时占的大（比如目标变成了存档）
		return ops.Errorf(409, "目标文件夹 %s 的情况变了，没有放入，请刷新后重试", dest.Rel)
	}
	return nil
}

// PlanCopy 复制之前查规矩。
func (s *Space) PlanCopy(paths []string, toRel string) (Hold, error) {
	_, _, h, err := s.planCopy(paths, toRel)
	return h, err
}

// CopyResult 复制的结果。
type CopyResult struct {
	Copied []Moved `json:"copied"`
	Links  int     `json:"links"`  // 跳过了几个链接
	Secret int     `json:"secret"` // 局域网复制时跳过了几份带转发密钥的配置
}

// Copy 把几项复制进文件夹 toRel，同名的加编号。先整项拷进临时文件夹，拷完再整个改名过去，拷到一半不会留下半截的副本。
// 链接、MineDeck 的临时文件、文件夹里的 session.lock 跳过；局域网复制时带转发密钥的配置也跳过（副本按文件身份认不出来）。
func (s *Space) Copy(ctx context.Context, paths []string, toRel string, progress Progress) (*CopyResult, error) {
	items, dest, _, err := s.planCopy(paths, toRel)
	if err != nil {
		return nil, err
	}
	if progress == nil {
		progress = noProgress
	}
	var total int64
	for _, t := range items {
		total += treeSize(t.Abs)
	}
	st, err := s.newStage()
	if err != nil {
		return nil, err
	}
	defer st.close()
	lease, err := diskguard.Acquire(ctx, st.dir, diskguard.Options{Need: total, AllowUnknown: true})
	if err != nil {
		return nil, ops.Wrap(400, err)
	}
	defer lease.Close()
	res := &CopyResult{Copied: []Moved{}}
	var done int64
	taken := map[string]bool{}
	for k, t := range items {
		tmpRoot := filepath.Join(st.dir, fmt.Sprintf("c%d", k))
		if err := os.Mkdir(tmpRoot, 0o755); err != nil {
			return res, fsErr("复制失败", err)
		}
		links, err := s.walkFiles(t, func(abs, rel string, d fs.DirEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			to := filepath.Join(tmpRoot, filepath.FromSlash(rel))
			if d.IsDir() {
				return os.MkdirAll(to, 0o755)
			}
			if skip, mask := s.lanTransform(abs); skip || mask {
				res.Secret++
				return nil
			}
			n, err := s.copyFile(abs, to, lease, func(n int64) { progress(done+n, total) })
			done += n
			return err
		})
		res.Links += links
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return res, err
			}
			return res, fsErr(fmt.Sprintf("复制 %s 失败", t.Rel), err)
		}
		base := filepath.Base(t.Abs)
		src := filepath.Join(tmpRoot, base)
		if _, err := os.Lstat(src); err != nil {
			continue // 整项都跳过了（比如只有一份转发密钥）
		}
		if err := s.recheckDest(dest); err != nil {
			return res, err
		}
		name := Numbered(dest.Abs, base, t.IsDir(), taken)
		if err := renameNoReplace(src, filepath.Join(dest.Abs, name)); err != nil {
			return res, fsErr(fmt.Sprintf("复制 %s 失败", t.Rel), err)
		}
		res.Copied = append(res.Copied, Moved{From: t.Rel, To: path.Join(dest.Rel, name)})
	}
	progress(total, total)
	return res, nil
}

// copyFile 拷一个文件（新文件，不覆盖），保留修改时间。返回拷了多少字节。
func (s *Space) copyFile(from, to string, lease *diskguard.Lease, step func(int64)) (int64, error) {
	in, err := s.openInside(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(lease.Writer(out), &countReader{r: in, step: step})
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, err
	}
	if st, err := in.Stat(); err == nil {
		_ = os.Chtimes(to, st.ModTime(), st.ModTime())
	}
	return n, nil
}

type countReader struct {
	r    io.Reader
	n    int64
	step func(int64)
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.step != nil && n > 0 {
		c.step(c.n)
	}
	return n, err
}

// ---- 打包（下载、压缩） ----

// ZipStats 打包的结果。
type ZipStats struct {
	Files  int `json:"files"`
	Links  int `json:"links"`
	Secret int `json:"secret"` // 局域网打包时跳过的转发密钥
}

// WriteZip 把几项打成 zip 写进 w：文件以它的名字放在包的根上，文件夹连同里面的东西放进以它的名字命名的文件夹。
// 链接、MineDeck 的临时文件、文件夹里的 session.lock 跳过；局域网打包时转发密钥跳过、带行内密钥的配置写遮过的那一份。边读边写，不先在盘上存一份。
func (s *Space) WriteZip(ctx context.Context, w io.Writer, items []*Target, progress Progress) (*ZipStats, error) {
	if progress == nil {
		progress = noProgress
	}
	var total, done int64
	for _, t := range items {
		total += treeSize(t.Abs)
	}
	zw := zip.NewWriter(w)
	st := &ZipStats{}
	for _, t := range items {
		if t.Link != "" {
			st.Links++
			continue
		}
		links, err := s.walkFiles(t, func(abs, rel string, d fs.DirEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() {
				_, err := zw.CreateHeader(&zip.FileHeader{Name: rel + "/", Method: zip.Store, Modified: modTime(d)})
				return err
			}
			skip, mask := s.lanTransform(abs)
			if skip {
				st.Secret++
				return nil
			}
			fw, err := zw.CreateHeader(&zip.FileHeader{Name: rel, Method: zip.Deflate, Modified: modTime(d)})
			if err != nil {
				return err
			}
			st.Files++
			if mask {
				b, err := s.readMasked(abs)
				if err != nil {
					return err
				}
				_, err = fw.Write(b)
				return err
			}
			f, err := s.openInside(abs)
			if err != nil {
				return err
			}
			n, err := io.Copy(fw, &countReader{r: f, step: func(n int64) { progress(done+n, total) }})
			f.Close()
			done += n
			return err
		})
		st.Links += links
		if err != nil {
			return st, err
		}
	}
	if err := zw.Close(); err != nil {
		return st, err
	}
	progress(total, total)
	return st, nil
}

func modTime(d fs.DirEntry) time.Time {
	if st, err := d.Info(); err == nil {
		return st.ModTime()
	}
	return time.Now()
}

// PlanRead 下载、压缩的源：每一项要在、能读。
func (s *Space) PlanRead(paths []string) ([]*Target, error) {
	items, err := s.planItems(paths)
	if err != nil {
		return nil, err
	}
	for _, t := range items {
		if why := s.ReadWhy(t); why != "" {
			return nil, ops.Errorf(403, "%s：%s", t.Rel, why)
		}
	}
	return items, nil
}

func (s *Space) planCompress(paths []string) ([]*Target, *Target, string, Hold, error) {
	items, err := s.PlanRead(paths)
	if err != nil {
		return nil, nil, "", "", err
	}
	parent := parentOf(items[0].Rel)
	for _, t := range items {
		if parentOf(t.Rel) != parent {
			return nil, nil, "", "", ops.Errorf(400, "要压缩的几项不在同一个文件夹里")
		}
	}
	dest, err := s.Resolve(parent)
	if err != nil {
		return nil, nil, "", "", err
	}
	why, hold := s.IntoWrite(dest)
	if why != "" {
		return nil, nil, "", "", ops.Errorf(400, "%s", why)
	}
	base := filepath.Base(s.Dir)
	if parent != "" {
		base = path.Base(parent)
	}
	if len(items) == 1 {
		base = filepath.Base(items[0].Abs)
		if !items[0].IsDir() {
			if ext := filepath.Ext(base); ext != "" && ext != base {
				base = strings.TrimSuffix(base, ext)
			}
		}
	}
	name := base + ".zip"
	if w := NameWhy(name); w != "" {
		name = "压缩包.zip"
	}
	why, h := s.NewName(dest, name)
	if why != "" {
		return nil, nil, "", "", ops.Errorf(400, "%s", why)
	}
	return items, dest, name, hold.merge(h), nil
}

// PlanCompress 压缩之前查规矩，返回会生成的名字（落盘时重名再加编号）。
func (s *Space) PlanCompress(paths []string) (string, Hold, error) {
	_, dest, name, h, err := s.planCompress(paths)
	if err != nil {
		return "", "", err
	}
	return joinRel(dest.Rel, Numbered(dest.Abs, name, false, nil)), h, nil
}

// Compress 把几项（同一个文件夹里的）压成 zip，放在它们所在的那一层，返回 zip 的路径和统计。
func (s *Space) Compress(ctx context.Context, paths []string, progress Progress) (string, *ZipStats, error) {
	items, dest, name, _, err := s.planCompress(paths)
	if err != nil {
		return "", nil, err
	}
	st, err := s.newStage()
	if err != nil {
		return "", nil, err
	}
	defer st.close()
	f, err := st.tempFile()
	if err != nil {
		return "", nil, fsErr("压缩失败", err)
	}
	lease, err := diskguard.Acquire(ctx, st.dir, diskguard.Options{AllowUnknown: true})
	if err != nil {
		f.Close()
		return "", nil, ops.Wrap(400, err)
	}
	defer lease.Close()
	stats, err := s.WriteZip(ctx, lease.Writer(f), items, progress)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return "", stats, err
		}
		return "", stats, fsErr("压缩失败", err)
	}
	if err := s.recheckDest(dest); err != nil {
		return "", stats, err
	}
	final := Numbered(dest.Abs, name, false, nil)
	if err := renameNoReplace(f.Name(), filepath.Join(dest.Abs, final)); err != nil {
		return "", stats, fsErr("压缩失败", err)
	}
	return joinRel(dest.Rel, final), stats, nil
}

// ---- 解压 ----

// zipEntries 读压缩包的清单（用 zipguard 打开：申报的条目数、清单大小超了直接拒）。名字统一成斜杠；
// 包里的链接、往上走的、绝对路径的条目记成放不进来。
func (s *Space) zipEntries(zt *Target) (*zipguard.ReadCloser, []Incoming, []Refused, error) {
	if zt.IsDir() || !strings.EqualFold(filepath.Ext(zt.Abs), ".zip") {
		return nil, nil, nil, ops.Errorf(400, "%s 不是 zip 压缩包", zt.Rel)
	}
	zr, err := zipguard.Open(zt.Abs, zipguard.Default)
	if err != nil {
		return nil, nil, nil, ops.Errorf(400, "打不开这个压缩包：%v", err)
	}
	var in []Incoming
	var refused []Refused
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		isDir := strings.HasSuffix(name, "/")
		name = strings.TrimSuffix(name, "/")
		switch {
		case f.Mode()&fs.ModeSymlink != 0:
			refused = append(refused, Refused{name, "压缩包里的链接不解出"})
			continue
		case name == "" || strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.Contains(name, ":"):
			refused = append(refused, Refused{name, "路径不对"})
			continue
		}
		if isDir {
			continue // 目录项在 Unzip 里按需建
		}
		in = append(in, Incoming{Name: name, Size: int64(f.UncompressedSize64)})
	}
	return zr, in, refused, nil
}

// UnzipCheck 解压之前核对：会解出几个文件、多大，同名的、放不进来的。
func (s *Space) UnzipCheck(zipRel, toRel string) (*Check, Hold, error) {
	zt, err := s.Resolve(zipRel)
	if err != nil {
		return nil, "", err
	}
	if !zt.Exists() {
		return nil, "", ops.Errorf(404, "没有 %s", zipRel)
	}
	if why := s.ReadWhy(zt); why != "" {
		return nil, "", ops.Errorf(403, "%s", why)
	}
	dest, err := s.Resolve(toRel)
	if err != nil {
		return nil, "", err
	}
	zr, in, refused, err := s.zipEntries(zt)
	if err != nil {
		return nil, "", err
	}
	zr.Close()
	if len(in) > UnzipMaxFiles {
		return nil, "", ops.Errorf(400, "压缩包里的文件超过 %d 个，没有解压", UnzipMaxFiles)
	}
	c, hold, err := s.check(dest, in, UnzipMaxBytes)
	if err != nil {
		return nil, "", err
	}
	c.Refused = append(refused, c.Refused...)
	return c, hold, nil
}

// Unzip 解压到文件夹 toRel，同名的按 mode 处理。压缩包当不可信的东西：每一项都重新过路径关，放不进来的跳过（记在 Skipped），
// 解出来的合计超过 UnzipMaxBytes、文件超过 UnzipMaxFiles 时停下（已经放好的留着，正在解的那个不留半截）。
func (s *Space) Unzip(ctx context.Context, zipRel, toRel, mode string, progress Progress) (res *placer, err error) {
	if !validMode(mode) {
		return nil, ops.Errorf(400, "mode 只能是 overwrite、skip、rename")
	}
	c, _, err := s.UnzipCheck(zipRel, toRel)
	if err != nil {
		return nil, err
	}
	if c.Total > UnzipMaxBytes {
		return nil, ops.Errorf(400, "解压后合计 %d 字节，超过 %d 字节的上限，没有解压", c.Total, UnzipMaxBytes)
	}
	if progress == nil {
		progress = noProgress
	}
	refused := map[string]bool{}
	for _, r := range c.Refused {
		refused[r.Name] = true
	}
	zt, err := s.Resolve(zipRel)
	if err != nil {
		return nil, err
	}
	dest, err := s.Resolve(toRel)
	if err != nil {
		return nil, err
	}
	zr, _, _, err := s.zipEntries(zt)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	st, err := s.newStage()
	if err != nil {
		return nil, err
	}
	defer st.close()
	lease, err := diskguard.Acquire(ctx, st.dir, diskguard.Options{Need: c.Total, AllowUnknown: true})
	if err != nil {
		return nil, ops.Wrap(400, err)
	}
	defer lease.Close()
	p := s.newPlacer(dest, mode)
	defer func() { // 覆盖掉的旧东西那一批要记下来、发布出去；没记成要说，不能当成功
		if cerr := p.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	var done int64
	files := 0
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		name := strings.TrimSuffix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
		if refused[name] || name == "" {
			if name != "" {
				p.Skipped = append(p.Skipped, joinRel(dest.Rel, name))
			}
			continue
		}
		if strings.HasSuffix(strings.ReplaceAll(f.Name, `\`, "/"), "/") {
			if w, _ := s.incomingWhy(dest, name); w == "" {
				if err := p.mkdir(name); err != nil {
					return p, err
				}
			}
			continue
		}
		if files++; files > UnzipMaxFiles {
			return p, ops.Errorf(400, "压缩包里的文件超过 %d 个，后面的没有解压", UnzipMaxFiles)
		}
		tmp, err := st.tempFile()
		if err != nil {
			return p, fsErr("解压失败", err)
		}
		rc, err := f.Open()
		if err != nil {
			tmp.Close()
			return p, ops.Errorf(400, "压缩包里的 %s 打不开：%v", name, err)
		}
		// 申报的大小可以是假的：按实际解出来的字节数算，超了就停
		budget := UnzipMaxBytes - done
		n, err := io.Copy(lease.Writer(tmp), io.LimitReader(&countReader{r: rc, step: func(n int64) { progress(done+n, c.Total) }}, budget+1))
		rc.Close()
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return p, fsErr("解压失败（"+name+"）", err)
		}
		if n > budget {
			return p, ops.Errorf(400, "解压出来的内容超过 %d 字节的上限，后面的没有解压", UnzipMaxBytes)
		}
		done += n
		if err := p.place(tmp.Name(), name, n); err != nil {
			return p, err
		}
	}
	progress(c.Total, c.Total)
	return p, nil
}

// ---- 上传 ----

// UploadCheck 上传之前核对。
func (s *Space) UploadCheck(toRel string, files []Incoming) (*Check, Hold, error) {
	if len(files) > UnzipMaxFiles {
		return nil, "", ops.Errorf(400, "一次最多上传 %d 个文件", UnzipMaxFiles)
	}
	dest, err := s.Resolve(toRel)
	if err != nil {
		return nil, "", err
	}
	return s.check(dest, files, UploadLimit)
}

// Part 上传的一段：相对目标文件夹的路径和内容。
type Part struct {
	Name string
	Body io.Reader
}

// Upload 一段一段收上传的文件（next 返回 io.EOF 表示没有了），先写进临时文件，收完一个放一个。
// 放不进来的那一段读完丢掉、记进 Skipped。合计超过 UploadLimit 时停下（已经放好的留着，正在收的那个不留半截）。
func (s *Space) Upload(ctx context.Context, toRel, mode string, next func() (*Part, error)) (res *placer, err error) {
	if !validMode(mode) {
		return nil, ops.Errorf(400, "mode 只能是 overwrite、skip、rename")
	}
	dest, err := s.Resolve(toRel)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.check(dest, nil, UploadLimit); err != nil {
		return nil, err
	}
	st, err := s.newStage()
	if err != nil {
		return nil, err
	}
	defer st.close()
	// 接收上传的速度由网络决定：不占这个盘的独占名额，只看余量；查不到余量就停（同 diskguard 里接收上传的规矩）
	lease, err := diskguard.Acquire(ctx, st.dir, diskguard.Options{Shared: true})
	if err != nil {
		return nil, ops.Wrap(400, err)
	}
	defer lease.Close()
	p := s.newPlacer(dest, mode)
	defer func() { // 覆盖掉的旧东西那一批要记下来、发布出去；没记成要说，不能当成功
		if cerr := p.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	var done int64
	parts := 0
	seen := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		part, err := next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var oe *ops.Error
			if errors.As(err, &oe) {
				return p, err // 网页层已经给了状态码（比如超过上限的 413）
			}
			return p, ops.Errorf(400, "上传中断：%v", err)
		}
		if parts++; parts > UnzipMaxFiles {
			return p, ops.Errorf(400, "一次最多上传 %d 个文件，后面的没有保存", UnzipMaxFiles)
		}
		key := lower(part.Name)
		if w, _ := s.incomingWhy(dest, part.Name); w != "" || seen[key] {
			// 放不进来的那一段也读完、也算进合计：上限管的是这一次一共收了多少
			n, err := io.Copy(io.Discard, io.LimitReader(part.Body, UploadLimit-done+1))
			if done += n; done > UploadLimit {
				return p, ops.Errorf(413, "上传的内容超过单次 %d 字节的上限，后面的没有保存", UploadLimit)
			}
			if err != nil {
				return p, ops.Errorf(400, "上传中断（%s）：%v", part.Name, err)
			}
			p.Skipped = append(p.Skipped, joinRel(dest.Rel, part.Name))
			continue
		}
		seen[key] = true
		tmp, err := st.tempFile()
		if err != nil {
			return p, fsErr("上传失败", err)
		}
		budget := UploadLimit - done
		n, err := io.Copy(lease.Writer(tmp), io.LimitReader(part.Body, budget+1))
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return p, ops.Errorf(400, "上传中断（%s）：%v", part.Name, err)
		}
		if n > budget {
			return p, ops.Errorf(413, "上传的内容超过单次 %d 字节的上限，后面的没有保存", UploadLimit)
		}
		done += n
		if err := p.place(tmp.Name(), part.Name, n); err != nil {
			return p, err
		}
	}
	return p, nil
}

// PlanUpload 上传之前查规矩，返回要占的位。开始的时候还不知道要传哪些文件（流式的，一段一段来），往大里算：
// 停着服时，目标文件夹里面有存档（或者就是存档、或者 server.properties 读不出来）就按碰存档占位，
// 目标是服务器文件夹本身、或在 mods、plugins 里面，就按碰 jar 占位。开着服时只登记，落进存档的、覆盖开着服占着的 jar 的文件
// 本来就一个个拒掉（见 incomingWhy）。
func (s *Space) PlanUpload(toRel string) (Hold, error) {
	dest, err := s.Resolve(toRel)
	if err != nil {
		return "", err
	}
	_, h, err := s.check(dest, nil, UploadLimit)
	if err != nil {
		return "", err
	}
	if !s.Running {
		if s.levelBad || s.worldSelf(dest.RealRel) || s.worldContains(dest.RealRel) {
			h = h.merge(inst.FilesWorldHold)
		}
		if dest.RealRel == "" || jarZone(dest.RealRel) {
			h = h.merge(inst.FilesJarHold)
		}
	}
	return h, nil
}

// OpenInside 打开 t 来读（按句柄核对它实际在服务器文件夹里、是普通文件）。
func (s *Space) OpenInside(t *Target) (*os.File, error) { return s.openInside(t.Abs) }

// ReadAll 读 t 的全部内容，最多 max 字节（超了报 413）。
func (s *Space) ReadAll(t *Target, max int64) ([]byte, error) {
	f, err := s.openInside(t.Abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, ops.Errorf(500, "读不了 %s：%v", t.Rel, err)
	}
	if int64(len(b)) > max {
		return nil, ops.Errorf(413, "%s 超过 %d MB，无法在此编辑，可下载", t.Rel, max>>20)
	}
	return b, nil
}

// LANView 局域网设备读出去的 t（单个文件下载）：skip 为 true 时不能给（转发密钥），masked 不是 nil 时给遮过的这一份。
func (s *Space) LANView(t *Target) (skip bool, masked []byte, err error) {
	skip, mask := s.lanTransform(t.Abs)
	if skip || !mask {
		return skip, nil, nil
	}
	masked, err = s.readMasked(t.Abs)
	return false, masked, err
}
