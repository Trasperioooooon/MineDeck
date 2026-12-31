//go:build !windows

package catalog

import "os"

var fakeHeld []*os.File // 留着引用，免得被回收时关掉

// fakeHold 见 fakehold_windows_test.go。别的系统上打开着的文件照样换得掉。
func fakeHold(path string) {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		os.Exit(5)
	}
	fakeHeld = append(fakeHeld, f)
}
