package update

import (
	"context"
	"sync/atomic"
	"time"

	"minedeck/internal/dl"
)

// 启动通知与用户手动检查只需要版本信息。仅此路径缩短近期超时的候选等待，
// 不缓存版本，也不将本次检查的地址和校验值交给下载、安装流程。
type noticeKey struct{}

// CheckNotice 返回界面检查使用的版本信息，下载和安装仍调用 Check 重新核对。
func CheckNotice(ctx context.Context, repo string) (*Release, bool, error) {
	r, has, err := Check(context.WithValue(ctx, noticeKey{}, true), repo)
	if r == nil {
		return nil, has, err
	}
	return &Release{Tag: r.Tag, Notes: r.Notes, Size: r.Size, Prerelease: r.Prerelease, Channel: r.Channel, Source: r.Source}, has, err
}

type timeoutRecord struct {
	base  string
	until time.Time
}

// 分开记录官网、GitHub API 和 GitHub 下载站。只有其他来源已经响应时才缩短等待。
// 短等待再次到期不续期，避免刚恢复但响应较慢的线路一直没有机会。
type checkRoute struct{ last atomic.Pointer[timeoutRecord] }

var siteRoute, apiRoute, sumsRoute checkRoute

func (r *checkRoute) wait(ctx context.Context, base string) time.Duration {
	if ctx.Value(noticeKey{}) != true {
		return siteChecksumTimeout
	}
	t := r.last.Load()
	if t != nil && t.base == base && time.Now().Before(t.until) {
		return siteChecksumTimeout / 6
	}
	return siteChecksumTimeout
}

func (r *checkRoute) timeout(ctx context.Context, base string, wait time.Duration) {
	if ctx.Value(noticeKey{}) == true && ctx.Err() == nil && wait == siteChecksumTimeout {
		r.last.Store(&timeoutRecord{base, time.Now().Add(time.Minute)})
	}
}

// 下载器的降级记录保留十分钟。只在本次查询确实连接失败时参考它，
// 不让其他下载的记录反复缩短已恢复站点的检查时间。
func (r *checkRoute) result(ctx context.Context, base string, err error) {
	if err == nil {
		r.reachable(base)
	} else if dl.HostDown(base) {
		r.timeout(ctx, base, r.wait(ctx, base))
	}
}

func (r *checkRoute) reachable(base string) {
	if mark := r.last.Load(); mark != nil && mark.base == base {
		r.last.CompareAndSwap(mark, nil)
	}
}
