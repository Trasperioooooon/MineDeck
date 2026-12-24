package serverpack

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"minedeck/internal/modpack"
	"minedeck/internal/winname"
)

// Supplement 仅按缺失清单的同名 JAR 补入，源为用户选择的 mods 目录。
// 没有可核对的校验值时仍留在缺失清单，不能仅凭文件名把程序带进验证环境。
func Supplement(ctx context.Context, p *modpack.Pack, missing []Missing, dir, stage string, opt StageOptions) ([]Missing, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("无法读取模组文件夹：%w", err)
	}
	defer root.Close()
	expected := map[string]string{}
	for _, f := range p.Files {
		expected[f.Path] = f.SHA1
	}
	for _, f := range p.Pending {
		expected[f.Path] = f.SHA1
	}
	left := make([]Missing, 0, len(missing))
	limit, n := opt.limits()
	for _, m := range missing {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		base := path.Base(m.Path)
		want := expected[m.Path]
		if m.Client || len(want) != 40 || path.Dir(m.Path) != "mods" || !winname.OK(base) || !strings.HasSuffix(strings.ToLower(base), ".jar") {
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
		st, err := root.Lstat(base)
		if err != nil || !st.Mode().IsRegular() || st.Size() > limit || n == 0 {
			left = append(left, m)
			continue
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
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
			return nil, fmt.Errorf("%s 与整合包声明的校验值不符", base)
		}
		limit -= written
		n--
		opt.logf("已从本机补齐并校验：%s", base)
	}
	if len(left) == len(missing) {
		return nil, fmt.Errorf("未找到可按清单校验的同名模组")
	}
	return left, nil
}
