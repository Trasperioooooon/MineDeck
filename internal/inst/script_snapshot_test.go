package inst

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 模拟 Windows 云同步和目录联接的类型位，保留实际文件的大小及权限。
type scriptFileInfo struct {
	fs.FileInfo
	typ fs.FileMode
}

func (i scriptFileInfo) Mode() fs.FileMode { return i.typ | i.FileInfo.Mode().Perm() }
func (i scriptFileInfo) IsDir() bool       { return i.typ.IsDir() }

func TestCloudScriptSnapshots(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"run.bat": "saved"})
	cloudStat := func(path string) (fs.FileInfo, error) {
		info, err := os.Stat(path)
		return scriptFileInfo{info, fs.ModeIrregular}, err
	}
	t.Run("接管", func(t *testing.T) {
		snaps, err := readSmallFiles(dir, []string{"run.bat"}, cloudStat)
		if err != nil || len(snaps) != 1 || string(snaps[0].data) != "saved" {
			t.Fatalf("未保存云同步脚本：%v %v", snaps, err)
		}
	})
	for _, tc := range []struct {
		name           string
		mode, followed fs.FileMode
		statErr        error
		wantOK         bool
	}{
		{"云同步文件", fs.ModeIrregular, fs.ModeIrregular, nil, true},
		{"云同步文件复查为普通文件", fs.ModeIrregular, 0, nil, true},
		{"目录联接", fs.ModeIrregular, fs.ModeDir, nil, false},
		{"云同步目录联接", fs.ModeIrregular, fs.ModeDir | fs.ModeIrregular, nil, false},
		{"失效联接", fs.ModeIrregular, 0, fs.ErrNotExist, false},
		{"符号链接", fs.ModeSymlink, 0, nil, false},
		{"带链接位的重解析点", fs.ModeIrregular | fs.ModeSymlink, 0, nil, false},
		{"文件夹", fs.ModeDir, 0, nil, false},
	} {
		t.Run("换构建/"+tc.name, func(t *testing.T) {
			stat := func(path string) (fs.FileInfo, error) {
				info, err := os.Lstat(path)
				if err != nil {
					return nil, err
				}
				return checkBuildScript(path, scriptFileInfo{info, tc.mode}, func(string) (fs.FileInfo, error) {
					if tc.mode != fs.ModeIrregular {
						t.Fatal("不应跟随符号链接或文件夹")
					}
					return scriptFileInfo{info, tc.followed}, tc.statErr
				})
			}
			if !tc.wantOK {
				// 恢复时不经过 readSmallFiles，不能依赖它再次排除文件夹。
				if _, err := stat(filepath.Join(dir, "run.bat")); err == nil || errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("应拒绝快照且不能当成文件不存在：%v", err)
				}
				return
			}
			snaps, err := readSmallFiles(dir, []string{"run.bat"}, stat)
			if err != nil || len(snaps) != 1 || string(snaps[0].data) != "saved" {
				t.Fatalf("未保存云同步脚本：%v %v", snaps, err)
			}
		})
	}
}

func TestRestoreBuildScriptRejectsLink(t *testing.T) {
	dir, target := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "run.sh")
	libDirLink(t, path, target)
	if err := (smallFile{path: path}).restoreScript(); err == nil {
		t.Fatal("不能删除安装器留下的链接")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
}

// 接管遇到不是正常文件的启动脚本时，报错要写明没有接管；换构建共用同一段读取，不带这半句。
func TestAdoptSnapshotRefusalSaysNotAdopted(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(path string) error
	}{
		{"文件夹", func(path string) error { return os.Mkdir(path, 0o755) }},
		{"超过 4 MB", func(path string) error { return os.WriteFile(path, make([]byte, 4<<20+1), 0o644) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := tc.make(filepath.Join(dir, "run.sh")); err != nil {
				t.Fatal(err)
			}
			if _, err := snapshotFiles(dir, []string{"run.sh"}); err == nil || !strings.Contains(err.Error(), "不是正常的文件") || !strings.HasSuffix(err.Error(), "，没有接管") {
				t.Fatalf("接管应拒绝并写明没有接管：%v", err)
			}
			if _, err := readSmallFiles(dir, []string{"run.sh"}, statBuildScript); err == nil || strings.Contains(err.Error(), "没有接管") {
				t.Fatalf("换构建不应提到接管：%v", err)
			}
		})
	}
}
