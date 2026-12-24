package serverpack

import (
	"errors"
	"os"
	"strings"
	"time"

	"minedeck/internal/clientpack"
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
	if !clientpack.FileLike(st.Mode()) || st.Size() > max {
		return nil, errors.New("文件太大或不是普通文件")
	}
	return os.ReadFile(p)
}

// touch 把文件的修改时间改成现在（下载缓存按它修剪）。
func touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}
