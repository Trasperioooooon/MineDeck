package java

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
)

// Linux 上的 Java：程序名是 java，位于安装目录的 bin/java。
//
// amd64 与 arm64 支持便携 Java 自动下载（.tar.gz），其他架构需由系统包管理器安装（见 autoInstallErr）。

const exeName = "java"

// IsExeName base（路径的最后一段）是不是 Java 程序本身。Linux 文件系统区分大小写，仅认 java。
func IsExeName(base string) bool { return base == "java" }

// homeExe Java 安装目录里的 java 可执行文件。
func homeExe(home string) string { return filepath.Join(home, "bin", "java") }

// seenKey 扫描去重用的键：解开符号链接（/usr/lib/jvm/default-java、SDKMAN current 等常见别名），区分大小写。
// 同一个 Java 有几种写法时，后加进来的那种留下（见 commonJavaDirs 的顺序）。
func seenKey(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// skipJava 扫描时不看的路径：Linux 上 /usr/bin/java 是真实的系统入口或 alternatives 链接，不跳过。
func skipJava(string) bool { return false }

// registeredJavas Linux 没有注册表；系统安装路径统一在 commonJavaDirs 里扫描。
func registeredJavas(func(string)) {}

// commonJavaDirs 把常见安装位置的 Java 交给 add。/usr/lib/jvm 放在最后：当与 PATH 里的 /usr/bin/java 或其他别名
// 指向同一个真实二进制时，保留稳定的 JVM 目录路径；同一目录下真实目录放在符号链接之后，优先保留带具体版本的目录。
func commonJavaDirs(add func(string)) {
	home, _ := os.UserHomeDir()
	scanJavaGlobs(linuxJavaGlobs(home), add)
}

func linuxJavaGlobs(home string) []string {
	var globs []string
	if home != "" {
		globs = append(globs,
			filepath.Join(home, ".sdkman", "candidates", "java", "*"),
			filepath.Join(home, ".jdks", "*"),
			filepath.Join(home, ".minecraft", "runtime", "*", "linux*", "*"),
		)
	}
	globs = append(globs,
		"/usr/java",
		"/usr/java/*",
		"/opt/java",
		"/opt/java/*",
		"/opt/jdk/*",
		"/opt/jdk*",
		"/usr/lib64/jvm/*",
		"/usr/lib/jvm/*",
	)
	return globs
}

func scanJavaGlobs(globs []string, add func(string)) {
	for _, pat := range globs {
		ms, _ := filepath.Glob(pat)
		var symlinks, reals []string
		for _, m := range ms {
			linfo, err := os.Lstat(m)
			if err != nil {
				continue
			}
			// os.Stat 跟随符号链接：断掉的符号链接或不可访问项在这里跳过。
			if _, err := os.Stat(m); err != nil {
				continue
			}
			if linfo.Mode()&os.ModeSymlink != 0 {
				symlinks = append(symlinks, m)
			} else {
				reals = append(reals, m)
			}
		}
		for _, m := range symlinks {
			add(m)
		}
		for _, m := range reals {
			add(m)
		}
	}
}

// autoInstallOK 自动下载便携 Java 闸门：Linux 上 amd64 与 arm64 默认放开；其他架构默认关闭，测试可按需开关。
var autoInstallOK = runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"

// autoInstallErr 当前架构或闸门关闭时不支持自动下载便携 Java：给出清晰的包管理器安装提示。
func autoInstallErr(major int) error {
	if autoInstallOK {
		return nil
	}
	dnfVersion := strconv.Itoa(major)
	if major == 8 {
		dnfVersion = "1.8.0"
	}
	return fmt.Errorf("当前架构（%s）或设置暂不支持自动下载便携 Java %d。请先用系统的包管理器安装"+
		"（例如 Debian/Ubuntu：sudo apt install openjdk-%d-jre-headless；RHEL/Fedora：sudo dnf install java-%s-openjdk-headless；Arch：sudo pacman -S jre%d-openjdk-headless），"+
		"装好后到「设置 → Java 运行时」里点「重新扫描本机 Java」", runtime.GOARCH, major, major, dnfVersion, major)
}
