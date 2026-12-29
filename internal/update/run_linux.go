//go:build linux

package update

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
)

const (
	// systemdRestartExitCode 约定退出码 42：配合 systemd 单元里的
	// RestartForceExitStatus=42 + SuccessExitStatus=42 触发更新重启且不计为异常崩溃。
	systemdRestartExitCode = 42

	maxArchiveDecompressedBytes int64 = 256 << 20 // 解压流总上限（防 gzip 炸弹）
	maxBinaryExtractBytes       int64 = 192 << 20 // 单个 minedeck 二进制提取上限
	linuxTargetBinaryName             = "minedeck"
)

var (
	exitCode           atomic.Int32
	isSystemdService   = func() bool { return os.Getenv("INVOCATION_ID") != "" || os.Getenv("MINEDECK_SYSTEMD") == "1" }
	linuxRestartRunner = startLinuxRelay
)

// ExitCode 返回退出前应使用的约定退出码（Linux systemd 更新重启时为 42，其余情况为 0）。
func ExitCode() int {
	return int(exitCode.Load())
}

// SystemdEnvWarning 检查在 systemd 服务环境下运行时当前进程是否已配置 UTF-8 语言环境。
// 若缺失则提示重新运行安装脚本以同步包含 LANG=C.UTF-8 的最新服务单元文件。
func SystemdEnvWarning() string {
	if !isSystemdService() {
		return ""
	}
	if hasUTF8Locale(os.Getenv("LC_ALL"), os.Getenv("LC_CTYPE"), os.Getenv("LANG")) {
		return ""
	}
	return "检测到当前 systemd 服务单元未配置 UTF-8 语言环境（如 LANG=C.UTF-8）；程序内更新不会替换系统服务单元文件，请在服务器终端重新运行安装脚本以同步最新服务配置"
}

func hasUTF8Locale(all, ctype, lang string) bool {
	locale, _, _ := strings.Cut(cmp.Or(all, ctype, lang), "@")
	dot := strings.LastIndexByte(locale, '.')
	if dot < 0 {
		return false
	}
	charset := locale[dot+1:]
	return strings.EqualFold(charset, "UTF-8") || strings.EqualFold(charset, "UTF8")
}

func resetPlatformState() {
	exitCode.Store(0)
}

func startSwap(string, string, string, int) error {
	return fmt.Errorf("Linux 自更新应通过 applyLinuxArchive 完成")
}

// linuxRelayScript 在非 systemd 手动运行模式下等旧进程退出且单实例锁释放后再拉起新版二进制。
// 绝不向脚本内拼接任何路径或参数，全部通过位置参数 $1..$@ 传入并 exec "$exe" "$@"。
const linuxRelayScript = `
pid="$1"
lock="$2"
exe="$3"
shift 3
pid_alive() {
  if ! kill -0 "$pid" 2>/dev/null; then
    return 1
  fi
  if [ -r "/proc/$pid/stat" ]; then
    state=$(sed -n 's/.*) \([^ ]\) .*/\1/p' "/proc/$pid/stat" 2>/dev/null)
    if [ "$state" = "Z" ] || [ "$state" = "X" ]; then
      return 1
    fi
  fi
  return 0
}
i=0
while [ "$i" -lt 900 ]; do
  if ! pid_alive; then
    break
  fi
  i=$((i + 1))
  sleep 0.1 2>/dev/null || sleep 1
done
if pid_alive; then
  exit 1
fi
if [ -n "$lock" ] && [ -e "$lock" ] && command -v flock >/dev/null 2>&1; then
  j=0
  while [ "$j" -lt 100 ]; do
    if flock -n "$lock" true 2>/dev/null; then
      break
    fi
    j=$((j + 1))
    sleep 0.05 2>/dev/null || sleep 1
  done
fi
exec "$exe" "$@"
`

func startLinuxRelay(realExe, lockPath string, pid int, args []string) error {
	cmdArgs := make([]string, 0, 5+len(args))
	cmdArgs = append(cmdArgs, "-c", linuxRelayScript, "minedeck-updater", strconv.Itoa(pid), lockPath, realExe)
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.Command("/bin/sh", cmdArgs...)
	// 切勿调用 procutil.HideWindow：它会设 Pdeathsig，导致旧父进程退出时把接棒子进程一并带走。
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	cmd.Stdin = nil
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	return cmd.Start()
}

func linuxUpdateDir() string {
	if app.CacheDir != "" {
		return app.CacheDir
	}
	return app.Base
}

// CheckInstallLocation 在更新需要停止服务器前预检，替换时仍按当前路径再次检查。
func CheckInstallLocation() error {
	if err := ensureSelfUpdateSupported(); err != nil {
		return err
	}
	_, _, err := resolveWritableLinuxBinary()
	return err
}

func applyLinuxArchive(archivePath string) error {
	realExe, dir, err := resolveWritableLinuxBinary()
	if err != nil {
		return err
	}
	if err := extractAndReplaceLinuxBinary(archivePath, realExe, dir); err != nil {
		return err
	}
	dl.RemoveDownload(archivePath)
	return triggerLinuxRestart(realExe)
}

func resolveWritableLinuxBinary() (realExe, dir string, err error) {
	exe, err := currentExePath()
	if err != nil {
		return "", "", fmt.Errorf("无法获取当前程序路径: %w", err)
	}
	realExe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", "", fmt.Errorf("无法解析当前程序真实路径: %w", err)
	}
	realExe = filepath.Clean(realExe)

	st, err := os.Lstat(realExe)
	if err != nil {
		return "", "", fmt.Errorf("找不到当前程序文件（%s）: %w", realExe, err)
	}
	if !st.Mode().IsRegular() {
		return "", "", fmt.Errorf("当前程序路径不是普通文件，无法在程序内替换升级：%s", realExe)
	}

	dir = filepath.Dir(realExe)
	dirSt, err := os.Stat(dir)
	if err != nil || !dirSt.IsDir() {
		return "", "", fmt.Errorf("当前程序所在目录不可用（%s）", dir)
	}
	if err := probeDirWritable(dir); err != nil {
		if isReadOnlyOrPermErr(err) {
			return "", "", readOnlyDirUpdateErr(dir)
		}
		return "", "", fmt.Errorf("当前程序所在目录不可写（%s）: %w", dir, err)
	}
	return realExe, dir, nil
}

func readOnlyDirUpdateErr(dir string) error {
	return errhint.Wrap(
		fmt.Errorf("当前程序安装在系统只读目录（%s），无法在网页升级。请在服务器终端重新运行安装脚本升级。如需保持只读，请再次带 --readonly-bin", dir),
		"只读安装无法在网页升级，请在服务器终端重新运行安装脚本。保持只读请再次带 --readonly-bin",
	)
}

func probeDirWritable(dir string) error {
	f, tmpPath, err := openExclusiveTempFile(dir, ".minedeck-write-probe-", 0o600)
	if err != nil {
		return err
	}
	_ = f.Close()
	_ = os.Remove(tmpPath)
	return nil
}

func isReadOnlyOrPermErr(err error) bool {
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, unix.EACCES) ||
		errors.Is(err, unix.EROFS) ||
		errors.Is(err, unix.EPERM)
}

func randomTempPath(dir, prefix string) (string, error) {
	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, prefix+hex.EncodeToString(rnd[:])+".tmp"), nil
}

func openExclusiveTempFile(dir, prefix string, mode uint32) (*os.File, string, error) {
	for attempt := 0; attempt < 16; attempt++ {
		tmpPath, err := randomTempPath(dir, prefix)
		if err != nil {
			return nil, "", err
		}
		var fd int
		err = ignoringEINTR(func() error {
			var e error
			fd, e = unix.Open(tmpPath, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, mode)
			return e
		})
		if err == nil {
			return os.NewFile(uintptr(fd), tmpPath), tmpPath, nil
		}
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		return nil, "", &os.PathError{Op: "open", Path: tmpPath, Err: err}
	}
	return nil, "", fmt.Errorf("无法在 %s 创建唯一临时文件", dir)
}

func ignoringEINTR(fn func() error) error {
	for {
		if err := fn(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func extractAndReplaceLinuxBinary(archivePath, realExe, dir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("无法打开已下载的更新包: %w", err)
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("更新包不是普通文件")
	}

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("更新包解压失败（不是有效的 gzip 文件）: %w", err)
	}
	defer gzr.Close()

	limited := &io.LimitedReader{R: gzr, N: maxArchiveDecompressedBytes + 1}
	tr := tar.NewReader(limited)

	var (
		foundBinary bool
		tmpPath     string
		committed   bool
	)
	defer func() {
		if !committed && tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if limited.N <= 0 {
				return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
			}
			return fmt.Errorf("读取更新包内容失败: %w", err)
		}
		cleanName, err := validateArchiveEntry(hdr)
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if cleanName != linuxTargetBinaryName {
			if _, err := io.Copy(io.Discard, tr); err != nil {
				if limited.N <= 0 {
					return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
				}
				return fmt.Errorf("校验更新包条目 %s 失败: %w", cleanName, err)
			}
			if limited.N <= 0 {
				return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
			}
			continue
		}

		if foundBinary {
			return fmt.Errorf("更新包内包含重复的程序条目 %s，已拒绝", linuxTargetBinaryName)
		}
		if hdr.Size < minUpdateExeSize {
			return fmt.Errorf("更新包内程序体积过小（%d 字节），已拒绝", hdr.Size)
		}
		if hdr.Size > maxBinaryExtractBytes {
			return fmt.Errorf("更新包内程序体积超出安全上限（%d MiB），已拒绝", maxBinaryExtractBytes>>20)
		}

		var magic [4]byte
		if _, err := io.ReadFull(tr, magic[:]); err != nil {
			if limited.N <= 0 {
				return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
			}
			return fmt.Errorf("更新包内程序头不完整: %w", err)
		}
		if magic != [4]byte{0x7f, 'E', 'L', 'F'} {
			return fmt.Errorf("更新包内的程序文件不是有效的 Linux ELF 可执行文件，已拒绝")
		}

		tmpFile, pathCreated, err := openExclusiveTempFile(dir, ".minedeck-update-", 0o600)
		if err != nil {
			if isReadOnlyOrPermErr(err) {
				return readOnlyDirUpdateErr(dir)
			}
			return fmt.Errorf("创建更新临时文件失败: %w", err)
		}
		tmpPath = pathCreated

		written, writeErr := writeExtractedELF(tmpFile, magic[:], tr, hdr.Size)
		if limited.N <= 0 {
			_ = tmpFile.Close()
			return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
		}
		if writeErr != nil {
			_ = tmpFile.Close()
			return writeErr
		}
		if written < minUpdateExeSize || written != hdr.Size {
			_ = tmpFile.Close()
			return fmt.Errorf("更新包内程序体积异常（实际 %d 字节，声明 %d 字节），已拒绝", written, hdr.Size)
		}
		if err := ignoringEINTR(func() error { return unix.Fchmod(int(tmpFile.Fd()), 0o755) }); err != nil {
			_ = tmpFile.Close()
			return fmt.Errorf("设置新版程序执行权限失败: %w", err)
		}
		if err := tmpFile.Sync(); err != nil {
			_ = tmpFile.Close()
			return fmt.Errorf("刷新新版程序到磁盘失败: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			return fmt.Errorf("关闭新版程序临时文件失败: %w", err)
		}
		foundBinary = true
	}

	if limited.N <= 0 {
		return fmt.Errorf("更新包解压体积超出安全上限（%d MiB），已拒绝", maxArchiveDecompressedBytes>>20)
	}
	if !foundBinary {
		return fmt.Errorf("更新包内缺少 %s 可执行文件", linuxTargetBinaryName)
	}

	if err := backupLinuxPrevBinary(realExe, dir); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, realExe); err != nil {
		if isReadOnlyOrPermErr(err) {
			return readOnlyDirUpdateErr(dir)
		}
		return fmt.Errorf("替换当前程序失败: %w", err)
	}
	committed = true
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("同步程序目录元数据失败: %w", err)
	}
	return nil
}

func backupLinuxPrevBinary(realExe, dir string) error {
	return backupLinuxPrevBinaryWith(realExe, dir, os.Link)
}

func backupLinuxPrevBinaryWith(realExe, dir string, linkFn func(string, string) error) error {
	srcSt, err := os.Lstat(realExe)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("检查当前程序状态失败: %w", err)
	}
	if !srcSt.Mode().IsRegular() {
		return fmt.Errorf("当前程序路径不是普通文件，无法备份旧版: %s", realExe)
	}

	prevPath := realExe + ".prev"
	if st, err := os.Lstat(prevPath); err == nil {
		if st.IsDir() {
			return fmt.Errorf("旧版备份路径 %s 不能是目录", prevPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查旧版备份路径失败: %w", err)
	}

	var prevTmp string
	committed := false
	defer func() {
		if !committed && prevTmp != "" {
			_ = os.Remove(prevTmp)
		}
	}()

	linked := false
	for attempt := 0; attempt < 16; attempt++ {
		cand, err := randomTempPath(dir, ".minedeck-prev-")
		if err != nil {
			return err
		}
		err = linkFn(realExe, cand)
		if err == nil {
			prevTmp = cand
			linked = true
			break
		}
		if errors.Is(err, os.ErrExist) || errors.Is(err, unix.EEXIST) {
			continue
		}
		if isHardlinkUnsupportedErr(err) {
			break
		}
		if isReadOnlyOrPermErr(err) {
			return readOnlyDirUpdateErr(dir)
		}
		return fmt.Errorf("备份旧版程序失败: %w", err)
	}

	if !linked {
		copied, err := copyLinuxPrevBinary(realExe, dir)
		if err != nil {
			if isReadOnlyOrPermErr(err) {
				return readOnlyDirUpdateErr(dir)
			}
			return fmt.Errorf("复制备份旧版程序失败: %w", err)
		}
		prevTmp = copied
	}

	if err := os.Rename(prevTmp, prevPath); err != nil {
		if isReadOnlyOrPermErr(err) {
			return readOnlyDirUpdateErr(dir)
		}
		return fmt.Errorf("写入旧版备份 %s 失败: %w", prevPath, err)
	}
	committed = true
	return nil
}

func isHardlinkUnsupportedErr(err error) bool {
	return errors.Is(err, unix.EXDEV) ||
		errors.Is(err, unix.EPERM) ||
		errors.Is(err, unix.ENOTSUP) ||
		errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.EMLINK)
}

func copyLinuxPrevBinary(realExe, dir string) (string, error) {
	var fd int
	err := ignoringEINTR(func() error {
		var e error
		fd, e = unix.Open(realExe, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		return e
	})
	if err != nil {
		return "", &os.PathError{Op: "open", Path: realExe, Err: err}
	}
	src := os.NewFile(uintptr(fd), realExe)
	defer src.Close()

	dst, prevTmp, err := openExclusiveTempFile(dir, ".minedeck-prev-", 0o755)
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed {
			_ = dst.Close()
			_ = os.Remove(prevTmp)
		}
	}()

	if _, err := io.Copy(dst, src); err != nil {
		return "", err
	}
	if err := ignoringEINTR(func() error { return unix.Fchmod(int(dst.Fd()), 0o755) }); err != nil {
		return "", err
	}
	if err := dst.Sync(); err != nil {
		return "", err
	}
	if err := dst.Close(); err != nil {
		return "", err
	}
	committed = true
	return prevTmp, nil
}

func validateArchiveEntry(hdr *tar.Header) (string, error) {
	if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
		return "", fmt.Errorf("更新包包含不允许的链接条目（%s），已拒绝", hdr.Name)
	}
	if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
		return "", fmt.Errorf("更新包包含不允许的文件类型（%s），已拒绝", hdr.Name)
	}
	raw := hdr.Name
	if raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, "\\") || strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("更新包包含非法路径（%q），已拒绝", raw)
	}
	if hdr.Typeflag != tar.TypeDir && strings.HasSuffix(raw, "/") {
		return "", fmt.Errorf("更新包包含非法文件路径（%q），已拒绝", raw)
	}
	for _, seg := range strings.Split(strings.TrimSuffix(raw, "/"), "/") {
		if seg == ".." {
			return "", fmt.Errorf("更新包包含路径穿越（%q），已拒绝", raw)
		}
	}
	trimmed := strings.TrimPrefix(raw, "./")
	clean := path.Clean(trimmed)
	if clean == "." && hdr.Typeflag == tar.TypeDir {
		return ".", nil
	}
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("更新包包含非法路径（%q），已拒绝", raw)
	}
	return clean, nil
}

func writeExtractedELF(dst *os.File, magic []byte, r io.Reader, expectedSize int64) (int64, error) {
	if _, err := dst.Write(magic); err != nil {
		return 0, fmt.Errorf("写入新版程序失败: %w", err)
	}
	remainLimit := maxBinaryExtractBytes - int64(len(magic))
	n, err := io.Copy(dst, io.LimitReader(r, remainLimit+1))
	total := int64(len(magic)) + n
	if err != nil {
		return total, fmt.Errorf("提取新版程序失败: %w", err)
	}
	if total > maxBinaryExtractBytes {
		return total, fmt.Errorf("更新包内程序体积超出安全上限（%d MiB），已拒绝", maxBinaryExtractBytes>>20)
	}
	if expectedSize > 0 && total != expectedSize {
		return total, fmt.Errorf("更新包内程序字节数与包头不一致（实际 %d，声明 %d）", total, expectedSize)
	}
	return total, nil
}

func syncDir(dir string) error {
	var fd int
	err := ignoringEINTR(func() error {
		var e error
		fd, e = unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		return e
	})
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	err = ignoringEINTR(func() error { return unix.Fsync(fd) })
	// 部分虚拟/只读过渡文件系统对目录 fsync 返回 EINVAL，仅忽略明确不支持目录 fsync 的情况。
	if errors.Is(err, unix.EINVAL) {
		return nil
	}
	return err
}

func triggerLinuxRestart(realExe string) error {
	if isSystemdService() {
		log.Println("程序文件已更新，正以约定退出码 42 退出并交由 systemd 重新拉起新进程（若使用自定义单元文件请确保包含 RestartForceExitStatus=42）")
		exitCode.Store(systemdRestartExitCode)
		return nil
	}
	lockPath := ""
	if app.Base != "" {
		lockPath = filepath.Join(app.Base, ".minedeck.lock")
	}
	var args []string
	if len(os.Args) > 1 {
		args = append([]string(nil), os.Args[1:]...)
	}
	if err := linuxRestartRunner(realExe, lockPath, os.Getpid(), args); err != nil {
		return fmt.Errorf("启动更新接棒进程失败: %w", err)
	}
	return nil
}
