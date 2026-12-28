package update

import "context"

// noticeKey 标记只要版本信息的检查：启动时的后台检查和用户点的「检查更新」。它们不去 GitHub 取校验文件，
// GitHub 不通时少等一轮。校验值在下载前由 Check 取回比对，对不上时在那里拒绝。
type noticeKey struct{}

func noticeOnly(ctx context.Context) bool { return ctx.Value(noticeKey{}) == true }

// CheckNotice 返回界面检查使用的版本信息，不带安装地址和校验值，下载和安装仍调用 Check 重新核对。
func CheckNotice(ctx context.Context, repo string) (*Release, bool, error) {
	r, has, err := Check(context.WithValue(ctx, noticeKey{}, true), repo)
	if r == nil {
		return nil, has, err
	}
	return &Release{Tag: r.Tag, Notes: r.Notes, Size: r.Size, Prerelease: r.Prerelease, Channel: r.Channel, Source: r.Source}, has, err
}
