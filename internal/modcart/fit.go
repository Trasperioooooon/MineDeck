package modcart

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"time"
)

// ---- 项目的基本信息，和装不装得上某几台服务器 ----
//
// 资讯页（internal/news）用：列表和封面上的图标、下载量、更新日期，和「加入待装清单…」打开时逐台核对。
// 核对不用现成的搜索：Search 也说得出装不上的原因，但每次要按名字多推几个 slug 去查，结果又不缓存（见 cache.go），
// 一个专题乘上几台服务器，请求数很快就上去了。这里先按项目自己的说明筛（一次请求问完全部项目），
// 只有加载器和 Minecraft 版本各自都有的，才去问有没有两样都对得上的版本。两样结果都记几分钟。

// Project 一个项目给人看的几样。
type Project struct {
	Icon      string   `json:"icon,omitempty"` // 只给 Modrinth 自己 CDN 上的地址，别处的留空
	Loaders   []string `json:"loaders"`
	Downloads int64    `json:"downloads"`
	Updated   string   `json:"updated,omitempty"` // YYYY-MM-DD
}

// Target 装到哪：资源类型、加载器、Minecraft 版本，含义同 SearchQuery 的那三项（插件不按版本筛，MC 留空）。
type Target struct {
	Type    string
	Loaders []string
	MC      string
}

const iconBase = "https://cdn.modrinth.com/"

// Projects 批量查项目的基本信息，键是项目 ID。查不到的不在结果里。
func (s *Service) Projects(ctx context.Context, ids []string) (map[string]Project, error) {
	ps, err := s.projects(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Project, len(ps))
	for _, p := range ps {
		v := Project{Loaders: p.Loaders, Downloads: p.Downloads}
		if v.Loaders == nil {
			v.Loaders = []string{}
		}
		if strings.HasPrefix(p.IconURL, iconBase) {
			v.Icon = p.IconURL
		}
		if at, err := time.Parse(time.RFC3339, p.Updated); err == nil {
			v.Updated = at.Format(time.DateOnly)
		}
		out[p.ID] = v
	}
	return out, nil
}

// Checked 一个项目的核对结果。
type Checked struct {
	Loaders []string // 项目支持的全部加载器
	// Fit 按 targets 的先后各一项。空串是装得上，其余同 Exact.Reason（type、client、loader、version、loader-version），
	// 另有 missing：Modrinth 上没有这个项目
	Fit []string
}

// Fit 每个项目装不装得上每个目标，键是项目 ID。有一个没问到就整个报错，不拿半份结果说「装不上」。
func (s *Service) Fit(ctx context.Context, ids []string, targets []Target) (map[string]Checked, error) {
	ps, err := s.projects(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Checked, len(ids))
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex // 护着 fail
		fail error
		sem  = make(chan struct{}, workers)
	)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		row := make([]string, len(targets))
		p, ok := ps.find(id)
		out[id] = Checked{Loaders: p.Loaders, Fit: row}
		for k, t := range targets {
			if !ok {
				row[k] = "missing"
				continue
			}
			row[k] = cmp.Or(notAddable(p), projectReason(p, SearchQuery{Type: t.Type, Loaders: t.Loaders, MC: t.MC}))
			// 插件不看 Minecraft 版本：项目写的加载器就是它各个版本的合集，写着有就一定挑得出来，不用再把全部版本取一遍（大的插件有几千个）。
			// 没写加载器的看不出来，照样去问
			if row[k] != "" || t.MC == "" && len(p.Loaders) > 0 {
				continue
			}
			wg.Add(1)
			go func() { // 各写各的一格，不用锁
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				vs, err := s.versions(ctx, p.ID, t.Loaders, t.MC)
				if err != nil && !IsNotFound(err) {
					mu.Lock()
					if fail == nil {
						fail = err
					}
					mu.Unlock()
					cancel() // 一个问不到就不接着问了：这次的结果反正不能用
					return
				}
				switch _, ok := pickVersion(vs, t.Loaders, t.MC); {
				case err != nil: // 刚查到这个项目，版本却说没有它：刚下架的，和加入时一样说没有这个项目
					row[k] = "missing"
				case !ok && t.MC == "":
					row[k] = "loader"
				case !ok:
					row[k] = "loader-version"
				}
			}()
		}
	}
	wg.Wait()
	if fail != nil {
		return nil, fail
	}
	return out, nil
}
