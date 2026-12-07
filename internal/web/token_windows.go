//go:build windows

package web

import (
	"errors"
	"os"
)

func openTokenFileChecked(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("令牌文件不是普通文件")
	}
	return f, nil
}
