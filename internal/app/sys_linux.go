package app

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// DiskFree 路径所在的挂载点还剩多少字节（当前用户能用的，即 statfs 的 f_bavail）。路径要已经存在。
func DiskFree(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	bsize := st.Frsize
	if bsize <= 0 {
		bsize = st.Bsize
	}
	if bsize <= 0 || st.Bavail == 0 {
		return 0, nil
	}
	bs := uint64(bsize)
	avail := uint64(st.Bavail)
	if avail > math.MaxUint64/bs {
		return math.MaxUint64, nil
	}
	return avail * bs, nil
}

var (
	procMeminfoPath = "/proc/meminfo"
	osReleasePaths  = []string{"/etc/os-release", "/usr/lib/os-release"}
	sysinfoCall     = unix.Sysinfo
	unameCall       = unix.Uname
)

// TotalRAMMB 返回物理内存总量（MB），先读 /proc/meminfo 的 MemTotal，失败时用 unix.Sysinfo 兜底，都取不到返回保守值。
func TotalRAMMB() int {
	if mb, ok := readMeminfoMB(procMeminfoPath, "MemTotal:"); ok && mb > 0 {
		return mb
	}
	var si unix.Sysinfo_t
	if err := sysinfoCall(&si); err == nil && si.Totalram > 0 {
		if mb := unitsToMB(uint64(si.Totalram), uint64(si.Unit)); mb > 0 {
			return mb
		}
	}
	return 8192
}

// AvailRAMMB 返回当前可用物理内存（MB），先读 /proc/meminfo 的 MemAvailable，取不到时用 unix.Sysinfo 兜底，都查不到返回 0（表示未知）。
func AvailRAMMB() int {
	if mb, ok := readMeminfoMB(procMeminfoPath, "MemAvailable:"); ok {
		return mb
	}
	var si unix.Sysinfo_t
	if err := sysinfoCall(&si); err == nil {
		avail := uint64(si.Freeram)
		if uint64(si.Bufferram) <= math.MaxUint64-avail {
			avail += uint64(si.Bufferram)
		}
		if avail > 0 {
			return unitsToMB(avail, uint64(si.Unit))
		}
	}
	return 0
}

// OSVersion Linux 的系统与内核版本说明，如「Ubuntu 26.04.1 LTS（内核 6.17.0-14-generic，amd64）」。
func OSVersion() string {
	name := ""
	for _, p := range osReleasePaths {
		if b, err := os.ReadFile(p); err == nil {
			if n := parseOSRelease(b); n != "" {
				name = n
				break
			}
		}
	}
	if name == "" {
		name = "Linux"
	}
	var u unix.Utsname
	if err := unameCall(&u); err == nil {
		if rel := strings.TrimSpace(unix.ByteSliceToString(u.Release[:])); rel != "" {
			return fmt.Sprintf("%s（内核 %s，%s）", name, rel, runtime.GOARCH)
		}
	}
	return fmt.Sprintf("%s（%s）", name, runtime.GOARCH)
}

func readMeminfoMB(path, prefix string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	return parseMeminfoMB(f, prefix)
}

func parseMeminfoMB(f *os.File, prefix string) (int, bool) {
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), prefix); ok {
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return 0, false
			}
			kb, err := strconv.ParseUint(fields[0], 10, 64)
			if err != nil {
				return 0, false
			}
			mb := kb / 1024
			if mb > uint64(math.MaxInt) {
				return math.MaxInt, true
			}
			return int(mb), true
		}
	}
	return 0, false
}

func unitsToMB(blocks, unit uint64) int {
	if blocks == 0 {
		return 0
	}
	if unit == 0 {
		unit = 1
	}
	var mb uint64
	if blocks > math.MaxUint64/unit {
		mb = (blocks / (1024 * 1024)) * unit
	} else {
		mb = (blocks * unit) / (1024 * 1024)
	}
	if mb > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(mb)
}

func parseOSRelease(b []byte) string {
	var pretty, name, version string
	for _, raw := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val := unquoteOSRelease(strings.TrimSpace(v))
		switch strings.TrimSpace(k) {
		case "PRETTY_NAME":
			pretty = val
		case "NAME":
			name = val
		case "VERSION":
			version = val
		case "VERSION_ID":
			if version == "" {
				version = val
			}
		}
	}
	if pretty != "" {
		return pretty
	}
	if name != "" && version != "" {
		return name + " " + version
	}
	return name
}

func unquoteOSRelease(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		var b strings.Builder
		b.Grow(len(inner))
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}
