package serverpack

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"
)

// isDir 工作区（MineDeck 自己摆出来的）里的文件夹在不在。
func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func readSmall(p string, max int64) ([]byte, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fileLike(st.Mode()) || st.Size() > max {
		return nil, errors.New("文件太大或不是普通文件")
	}
	return os.ReadFile(p)
}

// fileLike 按文件读得了的模式：普通文件，或者只带 ModeIrregular 的。后者是 OneDrive 这类云同步的文件：Go 1.23 起它在
// Windows 上报 ModeIrregular（Windows 11 的桌面、文档默认就在 OneDrive 里），os.Stat 也一样，读起来和普通文件没有两样。
func fileLike(m fs.FileMode) bool { return m.Type()&^fs.ModeIrregular == 0 }

// cloudFileModes 遍历时报的类型 typ、跟着查（os.Stat）到的模式 followed：是不是云同步的文件。遍历时它和目录联接一样只报
// ModeIrregular、分不开（见 internal/linkmode 和 internal/inst/backup.go 的说明）；跟着查一次，联接跟过去是文件夹，
// 云同步的文件跟过去还是它自己。
func cloudFileModes(typ, followed fs.FileMode) bool {
	return typ.Type() == fs.ModeIrregular && fileLike(followed)
}

// touch 把文件的修改时间改成现在（下载缓存按它修剪）。
func touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}
