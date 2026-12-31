// Package atomicfile 把一个文件整份换成新内容：先写到同一个文件夹里的临时文件、刷到盘上，再一步改名盖掉原文件。
// 任何时刻原位上要么是旧的一份、要么是新的一份，不会是半份，也不会是两次保存混在一起的东西。
package atomicfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Hook 测试用：临时文件写好、还没换上去的那一刻调用（参数是要换掉的那个文件的路径）。
var Hook func(path string)

// Write 把 data 写成 path。
//
// 临时文件的名字每次都不一样（.minedeck-write-<随机>.tmp，和原文件在同一个文件夹里，改名才是一步完成的）。
// 以前各处用的是固定的名字（原名加 .tmp）：两个保存同时进行时会打开同一个临时文件、各写各的，
// 最后换上去的内容是两次写入混在一起的（2026-11-14 Codex 第二轮复审阻挡项 3）。
// 用不同的名字以后，同时保存的两份各自完整，后改名的那一份留下。「后保存的盖掉先保存的改动」这件事它不管，
// 要靠调用方把「读、改、写」串起来（见 inst.UpdateProps）。
//
// 原文件是硬链接（A11）：临时文件改名替换会直接解除目标路径的原硬链接绑定、把目标指向新写的文件，
// 不会通过硬链接修改外面的另一份，因此即使目标硬链接数 > 1 也可以安全放行。
//
// 原文件是只读的：Windows 用忽略只读属性的扩展改名，不先改动原文件属性；文件系统不支持则报错并清理临时文件，绝不先删原文件。
// 目标或临时文件被别的程序短暂打开着时（不论原文件可写走普通改名，还是只读走扩展改名退路）：隔一会儿再试几次，约半秒为限，见 replace_windows.go。
func Write(path string, data []byte, perm fs.FileMode) error {
	return copyChecked(path, bytes.NewReader(data), perm, nil, nil, true)
}

// WriteInUse 同 Write，另外换得掉一直被别的程序打开着的目标，前提是那个程序打开时允许别人删除它。
// 对方手里的句柄此后指着旧的那一份，它再往里写的东西不会进新文件，所以只给「对方每次都按路径重新打开」的文件用，
// 不能用在日志、数据库这类一直开着写的文件上。只在 Windows 上和 Write 不同：别的系统改名本来就不看目标有没有被打开。
func WriteInUse(path string, data []byte, perm fs.FileMode) error {
	tmp, err := writeTemp(filepath.Dir(path), bytes.NewReader(data), perm, nil, nil)
	if err != nil {
		return err
	}
	return removeTempIfLeft(tmp, replaceSyncedWith(context.Background(), tmp, path, true, replaceInUseCtx))
}

// WriteChecked 检查已经写好的临时文件，通过后才替换原文件。
func WriteChecked(path string, data []byte, perm fs.FileMode, check func(string) error) error {
	return copyChecked(path, bytes.NewReader(data), perm, check, nil, false)
}

// WriteCheckedWith combines validation with a streaming write guard.
func WriteCheckedWith(path string, data []byte, perm fs.FileMode, check func(string) error, wrap func(io.Writer) io.Writer) error {
	return copyChecked(path, bytes.NewReader(data), perm, check, wrap, false)
}

// Copy 流式写完整的一份后原子替换。读改写的调用方自行持有 LockPath，避免重入。
func Copy(path string, r io.Reader, perm fs.FileMode) error {
	return copyChecked(path, r, perm, nil, nil, true)
}

// CopyWith 可给实际临时文件的写入加上磁盘余量等保护；失败时仍保留原文件。
func CopyWith(path string, r io.Reader, perm fs.FileMode, wrap func(io.Writer) io.Writer) error {
	return copyChecked(path, r, perm, nil, wrap, true)
}

// WriteProtected 保留原有只读保护。Windows 目标有只读属性或 macOS 普通文件没有写权限位时拒绝替换。
// Linux 沿用目录的改名权限。WriteChecked 和 WriteCheckedWith 也使用这项保护。
func WriteProtected(path string, data []byte, perm fs.FileMode) error {
	return copyChecked(path, bytes.NewReader(data), perm, nil, nil, false)
}

func writeTemp(dir string, r io.Reader, perm fs.FileMode, check func(string) error, wrap func(io.Writer) io.Writer) (_ string, err error) {
	f, err := os.CreateTemp(dir, ".minedeck-write-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			if e := os.Remove(tmp); e != nil && !errors.Is(e, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("清理临时文件失败：%w", e))
			}
		}
	}()
	var w io.Writer = f
	if wrap != nil {
		w = wrap(w)
	}
	_, err = io.Copy(w, r)
	if err == nil {
		err = f.Chmod(perm)
	}
	// 要保存为只读的文件关闭后无法再按读写方式打开。用创建时的句柄刷盘，
	// 不临时放宽原文件或待发布文件的权限。
	syncBeforeClose := perm.Perm()&0o600 != 0o600
	if err == nil && syncBeforeClose {
		if e := f.Sync(); e != nil {
			err = fmt.Errorf("刷盘临时文件失败：%w", e)
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if check != nil {
		if err := check(tmp); err != nil {
			return "", err
		}
	}
	if !syncBeforeClose {
		if err := syncTemp(context.Background(), tmp); err != nil {
			return "", err
		}
	}
	cleanup = false
	return tmp, nil
}

func removeTempIfLeft(tmp string, err error) error {
	if e := os.Remove(tmp); e != nil && !errors.Is(e, fs.ErrNotExist) {
		return errors.Join(err, fmt.Errorf("清理临时文件失败：%w", e))
	}
	return err
}

func copyChecked(path string, r io.Reader, perm fs.FileMode, check func(string) error, wrap func(io.Writer) io.Writer, allowReadOnly bool) (err error) {
	tmp, err := writeTemp(filepath.Dir(path), r, perm, check, wrap)
	if err != nil {
		return err
	}
	return removeTempIfLeft(tmp, replaceSynced(context.Background(), tmp, path, allowReadOnly))
}

// WriteNew 把 data 写进同一个文件夹的临时文件、刷盘后只在目标不存在时通过 PublishNew 一步发布；
// 目标已存在时返回满足 errors.Is(err, fs.ErrExist) 的错误、不动目标，并在返回前清理临时文件。
func WriteNew(path string, data []byte, perm fs.FileMode) error {
	tmp, err := writeTemp(filepath.Dir(path), bytes.NewReader(data), perm, nil, nil)
	if err != nil {
		return err
	}
	return removeTempIfLeft(tmp, publishSynced(tmp, path))
}

// Replace 将已写完的同卷临时文件换到 path。失败时 tmp 留给调用方清理，绝不先删原文件。
// 临时文件先刷盘，再用平台的改名操作发布；不能据此保证故障存储设备的断电行为。
func Replace(tmp, path string) error { return ReplaceContext(context.Background(), tmp, path) }

// ReplaceContext 同 Replace，但刷盘前重开与替换目标被短暂占用时的重试等待响应 ctx 取消。
func ReplaceContext(ctx context.Context, tmp, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := syncTemp(ctx, tmp); err != nil {
		return err
	}
	return replaceSynced(ctx, tmp, path, true)
}

// PublishNew 将已写完的同卷临时文件发布到 path；与 Replace 的唯一区别是只在目标不存在时才放上去，绝不覆盖已有文件。
// 目标已存在时立即返回满足 errors.Is(err, fs.ErrExist) 的错误且不动目标；失败时 tmp 留给调用方清理。
// 需要排队的调用方照 Replace 的规矩自行持有 LockPath。
func PublishNew(tmp, path string) error {
	if err := syncTemp(context.Background(), tmp); err != nil {
		return err
	}
	return publishSynced(tmp, path)
}

func publishSynced(tmp, path string) error {
	if Hook != nil {
		Hook(path)
	}
	if err := publishNew(tmp, path); err != nil {
		return fmt.Errorf("发布文件失败：%w", err)
	}
	return nil
}

func syncTemp(ctx context.Context, tmp string) error {
	f, err := openForSyncCtx(ctx, tmp)
	if err != nil {
		return err
	}
	err = f.Sync()
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("刷盘临时文件失败：%w", err)
	}
	return nil
}

func replaceSynced(ctx context.Context, tmp, path string, allowReadOnly bool) error {
	return replaceSyncedWith(ctx, tmp, path, allowReadOnly, replaceCtx)
}

func replaceSyncedWith(ctx context.Context, tmp, path string, allowReadOnly bool, replace func(ctx context.Context, tmp, path string, old fs.FileInfo) error) error {
	var old fs.FileInfo
	if allowReadOnly {
		old, _ = os.Lstat(path)
	}
	if old != nil {
		_ = os.SameFile(old, old)
	} // Windows 延迟取得文件编号；在测试钩子和重试之前固定身份。
	if Hook != nil {
		Hook(path)
	}
	if err := replace(ctx, tmp, path, old); err != nil {
		return fmt.Errorf("替换文件失败：%w", err)
	}
	return nil
}
