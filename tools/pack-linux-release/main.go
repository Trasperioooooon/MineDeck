// Command pack-linux-release 将交叉编译出的 Linux 二进制、安装脚本与 systemd 单元打包为发布压缩包。
// 使用标准库 archive/tar + compress/gzip 在 Go 内统一生成 tar 头权限与 LF 行尾，避免在 Windows runner 上打包丢权限或混入 CRLF。
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func main() {
	binPath := flag.String("bin", "", "已编译好的 Linux minedeck 二进制路径")
	installPath := flag.String("install", "", "install.sh 路径")
	servicePath := flag.String("service", "", "minedeck.service 路径")
	outPath := flag.String("out", "", "输出 .tar.gz 路径")
	flag.Parse()

	if err := packLinuxRelease(*binPath, *installPath, *servicePath, *outPath); err != nil {
		fmt.Fprintf(os.Stderr, "pack-linux-release: %v\n", err)
		os.Exit(1)
	}
}

func packLinuxRelease(binPath, installPath, servicePath, outPath string) error {
	if binPath == "" || installPath == "" || servicePath == "" || outPath == "" {
		return fmt.Errorf("必须同时提供 -bin、-install、-service 与 -out 参数")
	}

	binFile, err := os.Open(binPath)
	if err != nil {
		return fmt.Errorf("打开二进制 %s 失败: %w", binPath, err)
	}
	defer binFile.Close()

	binStat, err := binFile.Stat()
	if err != nil {
		return fmt.Errorf("读取二进制 %s 状态失败: %w", binPath, err)
	}
	if !binStat.Mode().IsRegular() || binStat.Size() < 4 {
		return fmt.Errorf("二进制 %s 不是有效的普通可执行文件", binPath)
	}
	var magic [4]byte
	if _, err := io.ReadFull(binFile, magic[:]); err != nil {
		return fmt.Errorf("读取二进制 %s 文件头失败: %w", binPath, err)
	}
	if magic != [4]byte{0x7f, 'E', 'L', 'F'} {
		return fmt.Errorf("二进制 %s 不是有效的 Linux ELF 可执行文件", binPath)
	}
	if _, err := binFile.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("重置二进制 %s 读取位置失败: %w", binPath, err)
	}

	installData, err := readNormalizedLF(installPath)
	if err != nil {
		return err
	}
	serviceData, err := readNormalizedLF(servicePath)
	if err != nil {
		return err
	}

	outDir := filepath.Dir(outPath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("创建输出目录 %s 失败: %w", outDir, err)
	}
	tmpFile, err := os.CreateTemp(outDir, ".pack-linux-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时输出文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	gw, err := gzip.NewWriterLevel(tmpFile, gzip.BestCompression)
	if err != nil {
		return fmt.Errorf("初始化 gzip 压缩失败: %w", err)
	}
	tw := tar.NewWriter(gw)
	fixedTime := time.Unix(0, 0).UTC()

	if err := writeTarEntryFromReader(tw, "minedeck", 0o755, binStat.Size(), fixedTime, binFile); err != nil {
		return err
	}
	if err := writeTarEntryBytes(tw, "install.sh", 0o755, fixedTime, installData); err != nil {
		return err
	}
	if err := writeTarEntryBytes(tw, "minedeck.service", 0o644, fixedTime, serviceData); err != nil {
		return err
	}

	if err := tw.Close(); err != nil {
		return fmt.Errorf("关闭 tar 写入器失败: %w", err)
	}
	if err := gw.Close(); err != nil {
		return fmt.Errorf("关闭 gzip 写入器失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭输出文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return fmt.Errorf("重命名输出压缩包失败: %w", err)
	}
	committed = true
	return nil
}

func readNormalizedLF(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 状态失败: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s 不是普通文件", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	b = bytes.ReplaceAll(b, []byte("\r"), nil)
	return b, nil
}

func writeTarEntryBytes(tw *tar.Writer, name string, mode int64, modTime time.Time, data []byte) error {
	return writeTarEntryFromReader(tw, name, mode, int64(len(data)), modTime, bytes.NewReader(data))
}

func writeTarEntryFromReader(tw *tar.Writer, name string, mode, size int64, modTime time.Time, r io.Reader) error {
	hdr := &tar.Header{
		Name:     name,
		Mode:     mode,
		Size:     size,
		Typeflag: tar.TypeReg,
		ModTime:  modTime,
		Uid:      0,
		Gid:      0,
		Uname:    "root",
		Gname:    "root",
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("写入 tar 头 %s 失败: %w", name, err)
	}
	n, err := io.CopyN(tw, r, size)
	if err != nil {
		return fmt.Errorf("写入 tar 数据 %s 失败: %w", name, err)
	}
	if n != size {
		return fmt.Errorf("写入 tar 数据 %s 长度不符（写入 %d，期望 %d）", name, n, size)
	}
	return nil
}
