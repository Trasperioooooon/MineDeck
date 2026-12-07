package app

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// 【探针，不合并】Linux 无界面版摸底用的最小实现，见 docs/计划/2026-12-07-Linux无界面版-摸底.md。

func DiskFree(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

// meminfoMB 读 /proc/meminfo 里的一项（kB），换成 MB；读不到返回 0。
func meminfoMB(key string) int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), key+":"); ok {
			fs := strings.Fields(rest)
			if len(fs) > 0 {
				n, _ := strconv.Atoi(fs[0])
				return n / 1024
			}
		}
	}
	return 0
}

func TotalRAMMB() int {
	if n := meminfoMB("MemTotal"); n > 0 {
		return n
	}
	return 8192
}

func AvailRAMMB() int { return meminfoMB("MemAvailable") }

func OSVersion() string {
	name := "Linux"
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(ln, "PRETTY_NAME="); ok {
				name = strings.Trim(v, `"`)
			}
		}
	}
	var u unix.Utsname
	if unix.Uname(&u) == nil {
		return name + "（内核 " + unix.ByteSliceToString(u.Release[:]) + "，" + runtime.GOARCH + "）"
	}
	return name + "（" + runtime.GOARCH + "）"
}
