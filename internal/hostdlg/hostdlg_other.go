//go:build !windows && !darwin

package hostdlg

import "errors"

var errNotWindows = errors.New("只有 Windows 上能弹系统对话框")

func pickFolderNative(uintptr, string) (string, error)       { return "", errNotWindows }
func pickFolderFallback(string) (string, error)              { return "", errNotWindows }
func saveFileNative(uintptr, string, string) (string, error) { return "", errNotWindows }
func saveFileFallback(string, string) (string, error)        { return "", errNotWindows }
func currentThreadID() uint32                                { return 0 }
