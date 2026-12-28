package catalog

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/java"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
)

// cacheUsage 缓存占用分项统计（单位字节）：核心、Java、模组与合计。
// 严格白名单：只统计和清理允许的三类缓存，绝不碰 javas.json、import/、transfer/、worldimport/、modcart-upload/、toolbox/、frpc/。
type cacheUsage struct {
	Core  int64 `json:"core"`
	Java  int64 `json:"java"`
	Mods  int64 `json:"mods"`
	Total int64 `json:"total"`
}

var (
	cacheCoreEntries = []string{
		"version_manifest_v2.json",
		"vanilla",
		"fabric",
		"forge",
		"neoforge",
		"paper",
		"purpur",
		"leaves",
		"folia",
		"mohist",
		"banner",
		"velocity",
		"waterfall",
		"libraries",
	}
	cacheJavaEntries = []string{"java"}
	cacheModsEntries = []string{"mods"}
)

func measureCachePath(p string) int64 {
	st, err := os.Lstat(p)
	if err != nil || linkmode.IsLink(st.Mode()) {
		return 0
	}
	if st.Mode().IsRegular() {
		return st.Size()
	}
	if !st.IsDir() {
		return 0
	}
	var sum int64
	_ = filepath.WalkDir(p, func(cur string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				sum += info.Size()
			}
		}
		return nil
	})
	return sum
}

func measureCacheEntries(root string, entries []string) int64 {
	if root == "" {
		return 0
	}
	var sum int64
	for _, name := range entries {
		sum += measureCachePath(filepath.Join(root, name))
	}
	return sum
}

func statDownloadCache(root string) cacheUsage {
	u := cacheUsage{
		Core: measureCacheEntries(root, cacheCoreEntries),
		Java: measureCacheEntries(root, cacheJavaEntries),
		Mods: measureCacheEntries(root, cacheModsEntries),
	}
	u.Total = u.Core + u.Java + u.Mods
	return u
}

func cleanCacheEntries(root string, entries []string) error {
	if root == "" {
		return nil
	}
	cleanRoot := filepath.Clean(root)
	var firstErr error
	for _, name := range entries {
		if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			continue
		}
		target := filepath.Join(cleanRoot, name)
		st, err := os.Lstat(target)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		// 跳过符号链接或目录联接，不跟随删到缓存目录外面
		if linkmode.IsLink(st.Mode()) {
			continue
		}
		if err := os.RemoveAll(target); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (c *cat) cacheStage5Ops() {
	c.reg.Register(&ops.Op{
		Name: "app.cache.get", Title: "查看下载缓存占用", Level: ops.HumanOnly, NoLog: true,
		Desc: "按核心、Java、模组分项统计下载缓存占用字节数。",
		Run: func(_ context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			return statDownloadCache(app.CacheDir), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.cache.clean", Title: "清理下载缓存", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("清理下载缓存仅支持在本机操作", "清理下载缓存仅支持在经 SSH 转发打开的管理页里操作"),
		Desc:     "清理已下载的核心、Java 与模组安装包缓存（不影响已建好的服务器与暂存文件；有正在进行的创建或 Java 下载任务时回 409）。",
		Run: func(_ context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			if c.Mgr.HasCreating() || java.Busy() {
				return nil, ops.Errorf(409, "当前有正在进行的创建或下载任务，请等完成后再清理缓存")
			}
			var errs []error
			for _, list := range [][]string{cacheCoreEntries, cacheJavaEntries, cacheModsEntries} {
				if err := cleanCacheEntries(app.CacheDir, list); err != nil {
					errs = append(errs, err)
				}
			}
			usage := statDownloadCache(app.CacheDir)
			if len(errs) > 0 {
				return nil, ops.Errorf(500, "部分缓存文件未能清理：%v", errs[0])
			}
			return usage, nil
		},
	})
}
