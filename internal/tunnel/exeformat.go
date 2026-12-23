package tunnel

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Linux、Mac 上的 frpc 是什么样的程序：Linux 是 ELF，Mac 是 Mach-O（Apple 芯片和 Intel 的「通用」程序是胖 Mach-O，里面装着几份）。
// 认法同 Windows 的 inspectPE：开头的标记对不对、文件头读不读得全、每一段（加载到内存的那几块）的数据是不是都在文件里。
// 头的解析交给标准库的 debug/elf、debug/macho，它们读到文件结尾以外时报 io.EOF 一类的错，这种算半截；别的解析错算不是程序。

// shortRead 读的时候文件不够长：解析程序头时碰到这个，说明文件是半截的。
func shortRead(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// rangeInFile 从 off 起的 n 个字节都在 size 字节的文件里。写成不会回绕的样子：off、n 是文件头里读来的，
// 可能大到 off+n 超出 uint64 绕回一个小数，那样直接比 off+n <= size 会把坏文件当成好的。
func rangeInFile(off, n uint64, size int64) bool {
	return size >= 0 && n <= uint64(size) && off <= uint64(size)-n
}

// truncatedAt 半截的：说明里带上文件实际多大。
func truncatedAt(size int64, what string) (exeState, string) {
	return exeTruncated, fmt.Sprintf("文件不完整，只有 %d 字节，%s", size, what)
}

// inspectELF Linux 程序（ELF）的结构检查。
func inspectELF(r io.ReaderAt, size int64) (exeState, string) {
	if size == 0 {
		return exeTruncated, "是个空文件"
	}
	head := make([]byte, 4)
	if _, err := r.ReadAt(head, 0); err != nil && !shortRead(err) {
		return exeUnknown, err.Error()
	}
	if !bytes.Equal(head, []byte(elf.ELFMAG)) {
		if size < 4 && bytes.HasPrefix([]byte(elf.ELFMAG), head[:size]) {
			return truncatedAt(size, "连程序头都不全")
		}
		return exeNotProgram, "不是 Linux 程序（开头不是 ELF 标记）"
	}
	ef, err := elf.NewFile(io.NewSectionReader(r, 0, size))
	if err != nil {
		if shortRead(err) {
			return truncatedAt(size, "连程序头都不全")
		}
		return exeNotProgram, "不是能运行的 Linux 程序（ELF 头不对）"
	}
	defer ef.Close()
	for _, p := range ef.Progs {
		if p.Filesz > 0 && !rangeInFile(p.Off, p.Filesz, size) {
			return truncatedAt(size, fmt.Sprintf("程序的一段从第 %d 字节起、有 %d 字节，超出了文件", p.Off, p.Filesz))
		}
	}
	return exeOK, ""
}

// Mach-O 的几种开头：瘦的 32 位、64 位（大小端各一种），胖的（通用程序，总是大端写的）。
const (
	machoMagic32   = 0xfeedface
	machoMagic64   = 0xfeedfacf
	machoFatMagic  = 0xcafebabe
	machoFatMagic2 = 0xcafebabf // 64 位偏移的胖 Mach-O
)

// inspectMachO Mac 程序（Mach-O）的结构检查。
func inspectMachO(r io.ReaderAt, size int64) (exeState, string) {
	if size == 0 {
		return exeTruncated, "是个空文件"
	}
	head := make([]byte, 4)
	if _, err := r.ReadAt(head, 0); err != nil && !shortRead(err) {
		return exeUnknown, err.Error()
	}
	if size < 4 {
		return exeNotProgram, "不是 Mac 程序（开头不是 Mach-O 标记）"
	}
	be, le := binary.BigEndian.Uint32(head), binary.LittleEndian.Uint32(head)
	sr := io.NewSectionReader(r, 0, size)
	switch {
	case be == machoFatMagic || be == machoFatMagic2:
		ff, err := macho.NewFatFile(sr)
		if err != nil {
			if shortRead(err) {
				return truncatedAt(size, "连程序头都不全")
			}
			return exeNotProgram, "不是能运行的 Mac 程序（Mach-O 头不对）"
		}
		defer ff.Close()
		for _, a := range ff.Arches {
			if !rangeInFile(uint64(a.Offset), uint64(a.Size), size) {
				return truncatedAt(size, fmt.Sprintf("程序本身应不少于 %d 字节", uint64(a.Offset)+uint64(a.Size)))
			}
		}
		return exeOK, ""
	case be == machoMagic32 || be == machoMagic64 || le == machoMagic32 || le == machoMagic64:
		mf, err := macho.NewFile(sr)
		if err != nil {
			if shortRead(err) {
				return truncatedAt(size, "连程序头都不全")
			}
			return exeNotProgram, "不是能运行的 Mac 程序（Mach-O 头不对）"
		}
		defer mf.Close()
		for _, l := range mf.Loads {
			if seg, ok := l.(*macho.Segment); ok && seg.Filesz > 0 && !rangeInFile(seg.Offset, seg.Filesz, size) {
				return truncatedAt(size, fmt.Sprintf("程序的一段从第 %d 字节起、有 %d 字节，超出了文件", seg.Offset, seg.Filesz))
			}
		}
		return exeOK, ""
	}
	return exeNotProgram, "不是 Mac 程序（开头不是 Mach-O 标记）"
}
