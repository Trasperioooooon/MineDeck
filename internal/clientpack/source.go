package clientpack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"minedeck/internal/linkmode"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
)

// Source 只在一次检查或复制期间打开。相对名一律相对于用户选中的根。
type Source struct {
	tree    fs.FS
	root    *os.Root
	archive *zipguard.ReadCloser
	label   string
	budget  int64
}

func Open(ctx context.Context, name string, folder bool) (*Source, error) {
	s := &Source{label: filepath.Base(name), budget: 64 << 20}
	if folder {
		r, err := os.OpenRoot(name)
		if err != nil {
			return nil, fmt.Errorf("无法打开游戏文件夹：%w", err)
		}
		s.root = r
		s.tree = r.FS()
		return s, nil
	}
	z, err := zipguard.OpenContext(ctx, name, zipguard.Default)
	if err != nil {
		return nil, err
	}
	s.archive = z
	// archive/zip 的 FS 会自行清理路径。先检查原名，再让它建立只读索引。
	files := z.File[:0]
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			z.Close()
			return nil, err
		}
		n := strings.TrimPrefix(zipguard.Name(f), "./")
		key := strings.TrimSuffix(n, "/")
		if key == "" || key == "." {
			continue
		}
		if !fs.ValidPath(key) || strings.ContainsAny(key, ":\x00") || strings.Count(key, "/") > 128 {
			z.Close()
			return nil, fmt.Errorf("客户端压缩包内的路径无效：%q", key)
		}
		if !f.Mode().IsRegular() && !f.Mode().IsDir() {
			continue
		}
		f.Name = n
		files = append(files, f)
	}
	z.File = files
	s.tree = z.Reader
	s.label = strings.TrimSuffix(s.label, filepath.Ext(s.label))
	return s, nil
}

func (s *Source) Close() error {
	if s.root != nil {
		return s.root.Close()
	}
	return s.archive.Close()
}

// FileLike 允许普通文件和仅带 ModeIrregular 的云同步文件。后者在 Windows 上
// 即使跟随链接再查一次也可能保留 ModeIrregular。
func FileLike(m fs.FileMode) bool { return m.Type()&^fs.ModeIrregular == 0 }

// CloudFileModes 目录联接也可能只报 ModeIrregular，但跟随它查到的是目录。
func CloudFileModes(typ, followed fs.FileMode) bool {
	return typ.Type() == fs.ModeIrregular && FileLike(followed)
}

// 选中的根可以是联接，子目录逐段检查，元数据和游戏内容走相同规则。
func (s *Source) check(n string) error {
	if n == "." {
		return nil
	}
	if !fs.ValidPath(n) || !winname.PathOK(n) {
		return fs.ErrInvalid
	}
	if s.root == nil {
		return nil
	}
	dir := "."
	for _, seg := range strings.Split(n, "/") {
		dir = path.Join(dir, seg)
		st, err := s.root.Lstat(filepath.FromSlash(dir))
		if err != nil {
			return err
		}
		if linkmode.IsLink(st.Mode()) {
			if st.Mode().Type() == fs.ModeIrregular {
				if followed, err := s.root.Stat(filepath.FromSlash(dir)); err == nil && CloudFileModes(st.Mode(), followed.Mode()) {
					continue
				}
			}
			return fs.ErrInvalid
		}
	}
	return nil
}

func (s *Source) list(n string) []fs.DirEntry {
	if s.check(n) != nil {
		return nil
	}
	entries, _ := fs.ReadDir(s.tree, n)
	return entries
}

func (s *Source) read(n string, limit int64) []byte {
	if s.budget <= 0 || s.check(n) != nil {
		return nil
	}
	f, err := s.tree.Open(n)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !FileLike(info.Mode()) || info.Size() < 0 || info.Size() > limit || info.Size() > s.budget {
		return nil
	}
	s.budget -= max(info.Size(), 4096)
	b, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(b)) != info.Size() {
		return nil
	}
	return b
}

// 同一父目录下的文件共用逐段检查过的目录句柄。只缓存路径会在目录被替换后跟进新的链接。
func (s *Source) checkedDir(dir string) (*Source, error) {
	if err := s.check(dir); err != nil {
		return nil, err
	}
	root, err := s.root.OpenRoot(filepath.FromSlash(dir))
	if err != nil {
		return nil, err
	}
	return &Source{root: root, tree: root.FS()}, nil
}

// Visit 按所选游戏目录读取内容，跳过不需要的子树，不把其它版本解到工作区。
func (s *Source) Visit(ctx context.Context, game string, accept func(string, bool) bool, write func(string, io.Reader) error) error {
	if err := s.check(game); err != nil {
		return err
	}
	src, parent := s, "."
	defer func() {
		if src != s {
			src.Close()
		}
	}()
	count := 0
	return fs.WalkDir(s.tree, game, func(n string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n == game {
			return nil
		}
		count++
		if count > 400000 || strings.Count(n, "/") > 128 {
			return errors.New("游戏文件夹的层数或条目数过多")
		}
		rel := strings.TrimPrefix(n, game+"/")
		if !accept(rel, e.IsDir()) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if linkmode.IsLink(e.Type()) && e.Type() != fs.ModeIrregular {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		if !FileLike(e.Type()) {
			return nil
		}
		if s.root != nil {
			if dir := path.Dir(n); dir != parent {
				next, err := s.checkedDir(dir)
				if err != nil {
					return fmt.Errorf("无法读取客户端文件 %s：%w", rel, err)
				}
				if src != s {
					src.Close()
				}
				src, parent = next, dir
			}
			n = e.Name()
		}
		if err := src.check(n); err != nil {
			if e.Type() == fs.ModeIrregular {
				return nil
			}
			return fmt.Errorf("无法读取客户端文件 %s：%w", rel, err)
		}
		r, err := src.tree.Open(n)
		if err != nil {
			return err
		}
		defer r.Close()
		if err := write(rel, r); err != nil {
			return fmt.Errorf("读取 %s 失败：%w", rel, err)
		}
		return nil
	})
}
