package serverpack

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"minedeck/internal/clientpack"
	"minedeck/internal/winname"
)

func (m Missing) canSupplement() bool {
	base := path.Base(m.Path)
	return !m.Client && isHex40(strings.ToLower(m.expectedSHA1)) &&
		m.Path == "mods/"+base && winname.OK(base) && strings.HasSuffix(strings.ToLower(base), ".jar")
}

func hasMod(root *os.Root, base string, limit int64) bool {
	if root == nil {
		return false
	}
	st, err := root.Lstat(base)
	if err != nil || !clientpack.FileLike(st.Mode()) {
		return false
	}
	if st.Mode().Type() == fs.ModeIrregular {
		followed, err := root.Stat(base)
		return err == nil && clientpack.CloudFileModes(st.Mode(), followed.Mode()) && followed.Size() <= limit
	}
	return st.Size() <= limit
}

// Supplement 先沿用上一轮工作区里同名的模组，再从本次选择的文件夹补齐。
// 两处都按本轮清单重新校验，共用大小和数量上限，不保存用户的本机路径。
func Supplement(ctx context.Context, missing []Missing, dir, stage string, opt StageOptions) ([]Missing, error) {
	var local, previous *os.Root
	var err error
	if dir != "" {
		local, err = os.OpenRoot(dir)
		if err != nil {
			return nil, fmt.Errorf("无法读取模组文件夹：%w", err)
		}
		defer local.Close()
	}
	if opt.PriorMods != "" {
		previous, err = os.OpenRoot(opt.PriorMods)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("无法读取模组文件夹：%w", err)
		}
		if previous != nil {
			defer previous.Close()
		}
	}
	added := false
	left := make([]Missing, 0, len(missing))
	limit, n := opt.limits()
	for _, m := range missing {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !m.canSupplement() || n == 0 {
			left = append(left, m)
			continue
		}
		dest, err := stagePath(stage, m.Path)
		if err != nil {
			return nil, err
		}
		if _, err := os.Lstat(dest); err == nil {
			left = append(left, m)
			continue
		}
		base := path.Base(m.Path)
		root := previous
		if !hasMod(previous, base, limit) {
			if !hasMod(local, base, limit) {
				left = append(left, m)
				continue
			}
			root = local
		}
		f, err := root.Open(base)
		if err != nil {
			return nil, err
		}
		h := sha1.New()
		written, err := writeStageFile(dest, io.TeeReader(f, h), limit, &opt)
		f.Close()
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.expectedSHA1) {
			// 已存在的目标不会再次补入，校验失败的副本必须先清理。
			mismatch := fmt.Errorf("%s 与整合包声明的校验值不符", base)
			return nil, errors.Join(mismatch, os.Remove(dest))
		}
		added = added || root == local
		limit -= written
		n--
		opt.logf("已从本机补齐并校验：%s", base)
	}
	if local != nil && !added {
		return nil, fmt.Errorf("未找到可按清单校验的同名模组")
	}
	return left, nil
}
