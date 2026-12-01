package catalog

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
	"minedeck/internal/worldimport"
)

func (c *cat) stage3WorldLauncherOps() {
	const localMsg = "扫描或管理本机启动器存档目录仅支持在本机操作"

	scanNow := func(ctx context.Context) *worldimport.LaunchersResp {
		maxMC := ""
		tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if latest, err := mcsrc.LatestRelease(tctx); err == nil {
			maxMC = latest
		}
		cfg := app.GetConfig()
		return worldimport.ScanLaunchers(cfg.LauncherDirs, maxMC, nil)
	}

	c.reg.Register(&ops.Op{
		Name: "world.launchers.list", Title: "列出本机启动器存档", Level: ops.HumanOnly, NoLog: true,
		Desc: "扫描官方启动器（含 launcher_profiles.json 的 gameDir）与用户添加的启动器目录（含版本隔离 versions/<ver>/saves）中的单人世界存档（B3-11，仅本机）。",
		Run: func(ctx context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			if !caller.Local {
				return nil, ops.Errorf(403, "%s", localMsg)
			}
			return scanNow(ctx), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "world.launchers.add", Title: "添加启动器存档目录", Level: ops.HumanOnly,
		Desc:   "将指定的启动器目录（如 HMCL / PCL 的 .minecraft 或 saves 文件夹）写入全局配置并返回最新的启动器存档列表（仅本机）。",
		Params: ops.Object(map[string]*ops.Schema{"path": ops.String("启动器或 .minecraft 文件夹路径")}, "path"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			if !caller.Local {
				return nil, ops.Errorf(403, "%s", localMsg)
			}
			p, err := bind[struct {
				Path string `json:"path"`
			}](a)
			if err != nil {
				return nil, err
			}
			norm, err := worldimport.NormalizeLauncherDir(p.Path)
			if err != nil {
				return nil, ops.Wrap(400, err)
			}
			if _, err := app.UpdateConfig(func(cfg *app.Config) error {
				for _, cur := range cfg.LauncherDirs {
					if sameLauncherDir(cur, norm) {
						return nil
					}
				}
				if len(cfg.LauncherDirs) >= 24 {
					return ops.Errorf(400, "最多添加 24 个自定义启动器目录")
				}
				cfg.LauncherDirs = append(cfg.LauncherDirs, norm)
				return nil
			}); err != nil {
				return nil, err
			}
			return scanNow(ctx), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "world.launchers.remove", Title: "移除启动器存档目录", Level: ops.HumanOnly,
		Desc:   "从全局配置移除之前添加的自定义启动器目录并返回最新的启动器存档列表（仅本机）。",
		Params: ops.Object(map[string]*ops.Schema{"path": ops.String("要移除的启动器目录路径")}, "path"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			if !caller.Local {
				return nil, ops.Errorf(403, "%s", localMsg)
			}
			p, err := bind[struct {
				Path string `json:"path"`
			}](a)
			if err != nil {
				return nil, err
			}
			target := filepath.Clean(strings.TrimSpace(p.Path))
			if target == "" || target == "." {
				return nil, ops.Errorf(400, "缺少要移除的目录路径")
			}
			if _, err := app.UpdateConfig(func(cfg *app.Config) error {
				cfg.LauncherDirs = slices.DeleteFunc(cfg.LauncherDirs, func(cur string) bool {
					return sameLauncherDir(cur, target)
				})
				return nil
			}); err != nil {
				return nil, err
			}
			return scanNow(ctx), nil
		},
	})
}

func sameLauncherDir(a, b string) bool {
	ca, cb := filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
