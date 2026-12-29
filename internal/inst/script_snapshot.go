package inst

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"minedeck/internal/atomicfile"
)

type smallFile struct {
	path    string
	data    []byte
	perm    fs.FileMode
	existed bool
}

// 接管和原地运行安装器都只需保存少量小文本。读不了与原本不存在必须区分，避免恢复时误删。
func readSmallFiles(dir string, names []string, stat func(string) (fs.FileInfo, error)) ([]smallFile, error) {
	var saved []smallFile
	for _, name := range names {
		path := filepath.Join(dir, name)
		info, err := stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			saved = append(saved, smallFile{path: path})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("读不了 %s：%w", name, err)
		}
		if !info.Mode().IsRegular() || info.Size() > 4<<20 {
			return nil, fmt.Errorf("文件夹里的 %s 不是正常的文件（是个文件夹，或者大得反常）", name)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读不了 %s：%w", name, err)
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = 0644
		}
		saved = append(saved, smallFile{path, body, perm, true})
	}
	return saved, nil
}

func restoreBuildScripts(scripts []smallFile) error {
	var errs []error
	for _, s := range scripts {
		if err := s.restoreScript(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// 只恢复安装器可能写过的普通文件。不递归删除同名文件夹，也不向链接目标写入。
func (s smallFile) restoreScript() error {
	info, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !s.existed {
			return nil
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s 不是普通文件", filepath.Base(s.path))
	case !s.existed:
		return os.Remove(s.path)
	case info.Size() == int64(len(s.data)) && info.Mode().Perm() == s.perm:
		if body, err := os.ReadFile(s.path); err == nil && bytes.Equal(body, s.data) {
			return nil
		}
	}
	return atomicfile.WriteProtected(s.path, s.data, s.perm)
}
