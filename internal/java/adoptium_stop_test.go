package java

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"minedeck/internal/diskguard"
)

// 盘满了、查不到剩余空间时，后面排着的几次下载都不再试：dl.Fetch 碰上这两样会直接返回，这一次里剩下的国内镜像还没试过，
// 接着往下走的话，「仅国内镜像」时会在它们之前先去问官方地址，日志还会说成国内镜像都没下成。
func TestInstallAdoptiumStopsOnDiskErrors(t *testing.T) {
	tries := []adoptiumTry{
		{pkg: adoptiumPkg{name: "mirrors.zip"}},
		{pkg: adoptiumPkg{name: "official.zip"}, note: "国内镜像都没有下成，改用官方地址"},
	}
	run := func(first error) (asked, logged []string, err error) {
		err = installAdoptium(context.Background(), tries, t.TempDir(), ".zip",
			func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) },
			func(tr adoptiumTry) (string, error) {
				asked = append(asked, tr.pkg.name)
				if len(asked) == 1 {
					return "", first
				}
				return "", errors.New("也没下成")
			})
		return asked, logged, err
	}

	full := &diskguard.NoSpace{Need: 306 << 20, Free: 280 << 20}
	for name, stop := range map[string]error{
		"盘满":      fmt.Errorf("下载 mirrors.zip：%w", full),
		"查不到剩余空间": fmt.Errorf("下载 mirrors.zip：%w", diskguard.ErrUnknown),
	} {
		t.Run(name, func(t *testing.T) {
			asked, logged, err := run(stop)
			if !slices.Equal(asked, []string{"mirrors.zip"}) {
				t.Errorf("后面的不该再试：%v", asked)
			}
			if len(logged) != 0 {
				t.Errorf("没有走到下一次，不该记它的说明：%v", logged)
			}
			if !errors.Is(err, stop) {
				t.Errorf("应原样交回磁盘的错误：%v", err)
			}
		})
	}

	t.Run("普通的下载失败接着试下一次", func(t *testing.T) {
		asked, logged, err := run(errors.New("HTTP 404"))
		if !slices.Equal(asked, []string{"mirrors.zip", "official.zip"}) {
			t.Errorf("应接着试官方地址：%v", asked)
		}
		if len(logged) != 1 {
			t.Errorf("换到下一次时应记一句说明：%v", logged)
		}
		if err == nil {
			t.Error("两次都没下成应报错")
		}
	})

	t.Run("取消了不再试", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var asked []string
		err := installAdoptium(ctx, tries, t.TempDir(), ".zip", func(string, ...any) {}, func(tr adoptiumTry) (string, error) {
			asked = append(asked, tr.pkg.name)
			cancel()
			return "", ctx.Err()
		})
		if len(asked) != 1 || !errors.Is(err, context.Canceled) {
			t.Errorf("取消以后不该再试：%v，%v", asked, err)
		}
	})
}
