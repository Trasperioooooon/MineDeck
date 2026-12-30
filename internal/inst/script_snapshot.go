package inst

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"minedeck/internal/atomicfile"
	"minedeck/internal/launch"
)

type smallFile struct {
	path    string
	data    []byte
	perm    fs.FileMode
	existed bool
}

// oddFileError 该是小文本文件的位置上是个文件夹，或者大得反常。接管和换构建各自补上后半句。
type oddFileError struct{ name string }

func (e *oddFileError) Error() string {
	return fmt.Sprintf("文件夹里的 %s 不是正常的文件（是个文件夹，或者大得反常）", e.name)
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
		if info.IsDir() || info.Size() > 4<<20 {
			return nil, &oddFileError{name}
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

// 换构建的快照和恢复使用相同的检查，避免向链接目标写入。
func statBuildScript(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return checkBuildScript(path, info, os.Stat)
}

func checkBuildScript(path string, info fs.FileInfo, stat func(string) (fs.FileInfo, error)) (fs.FileInfo, error) {
	if info.Mode().IsRegular() {
		return info, nil
	}
	// Windows 上云同步文件和目录联接都可能只带 ModeIrregular。跟随联接后才看得出是文件夹。
	// 复查失败也要拒绝，否则失效的联接会被当成原先不存在的脚本。
	if info.Mode().Type() == fs.ModeIrregular {
		if followed, err := stat(path); err == nil && !followed.IsDir() {
			return followed, nil
		}
	}
	return nil, fmt.Errorf("%s 不是普通文件", filepath.Base(path))
}

// 安装器有可能重建只读文件。判断用户是否保护了脚本时使用运行安装器前的权限。
// 当前脚本未能更新时，调用方统一恢复这一组文件并提醒用户从程序启动。
func writeBuildScripts(i *Instance, scripts []smallFile) error {
	for _, s := range scripts {
		if s.existed && s.perm&0o222 == 0 && filepath.Base(s.path) == launch.ScriptName(runtime.GOOS) {
			return &scriptWriteError{&os.PathError{Op: "open", Path: s.path, Err: fs.ErrPermission}}
		}
	}
	if err := writeRunScript(i); err != nil {
		return err
	}
	// 安装器还可能写出另一平台的脚本，生成脚本时也会写参数文件。
	for _, s := range scripts {
		if s.existed && s.perm&0o222 == 0 {
			if err := s.restoreScript(); err != nil {
				return &scriptWriteError{err}
			}
		}
	}
	return nil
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
	info, err := statBuildScript(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !s.existed {
			return nil
		}
	case err != nil:
		return err
	case !s.existed:
		return os.Remove(s.path)
	case info.Size() == int64(len(s.data)) && info.Mode().Perm() == s.perm:
		if body, err := os.ReadFile(s.path); err == nil && bytes.Equal(body, s.data) {
			return nil
		}
	}
	return atomicfile.WriteProtected(s.path, s.data, s.perm)
}
