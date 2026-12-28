package worldimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
)

// clearUploads 程序启动时清空上传目录。检测结果只存在内存里，重启以后上传目录里的文件没有一个还有人认领；
// 以前要等下次有人检测、并且放满三个多小时才清，一个文件最大 8 GB。
func (s *Service) clearUploads() {
	ents, err := os.ReadDir(UploadDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() {
			s.removeUnusedUpload(filepath.Join(UploadDir(), e.Name()), time.Time{})
		}
	}
}

// 上传的保护（2026-11-14 Codex 访问控制复审第 2 条）。以前只限单个文件的大小：同时传几个、盘本来就快满，
// 都能把放缓存的盘写满，盘满的时候同一个盘上别的东西也写不进去。做成变量是为了测试能调。
var (
	// uploadSlots 同时最多有几个地图在上传。
	uploadSlots = make(chan struct{}, 2)
	// uploadReserve 上传时给放缓存的盘留的余量。
	uploadReserve    int64 = 1 << 30
	uploadCheckEvery int64 = 64 << 20
)

// ErrUploadTooLarge 上传超过上限。
var ErrUploadTooLarge = errors.New("上传的文件太大")

// ErrUploadBusy 同时上传的太多。
var ErrUploadBusy = errors.New("同时上传的地图太多了，等前一个传完再试")

// ErrUploadNoSpace 放上传文件的盘余量不够。
var ErrUploadNoSpace = errors.New("放上传文件的盘空间不够")

// SaveUpload 把上传流写进上传目录（流式，不过系统临时目录），超过 limit 就停。返回落盘的路径。
// expect 是对方说的大小（请求头里的长度，不知道填 0）：开始写之前，盘的余量要放得下它再多出 uploadReserve；
// 写的过程中每写一段再看一眼余量，掉到 uploadReserve 以下就停。
func SaveUpload(r io.Reader, limit, expect int64) (string, error) {
	return SaveUploadCtx(context.Background(), r, limit, expect)
}

// SaveUploadCtx also cancels while queued for the destination volume.
func SaveUploadCtx(ctx context.Context, r io.Reader, limit, expect int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if limit < 0 || limit == int64(^uint64(0)>>1) {
		return "", ErrUploadTooLarge
	}
	select {
	case uploadSlots <- struct{}{}:
		defer func() { <-uploadSlots }()
	default:
		return "", ErrUploadBusy
	}
	dir := UploadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// 接收上传只查余量，不占这个盘的独占名额：文件是按对方的网速一点点进来的，占着名额的话
	// 同一个盘上的备份、地图暂存要等它传完，第二个上传也只能干等（等久了还会被当成没有进展掐掉）。
	// 同时在传的个数由上面的 uploadSlots 管；和暂存争空间靠开头这一次检查、写的过程中隔一段再查、各自留的底
	lease, err := diskguard.Acquire(ctx, dir, diskguard.Options{Shared: true, Need: max(expect, 0), Reserve: uploadReserve, Query: diskFree, CheckEvery: uploadCheckEvery})
	if err != nil {
		var ns *diskguard.NoSpace
		if errors.As(err, &ns) {
			return "", fmt.Errorf("%w（只剩 %s）", ErrUploadNoSpace, fmtBytes(ns.Free))
		}
		return "", err
	}
	defer lease.Close()
	dest := filepath.Join(dir, newID("u")+".upload")
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	n, cerr := io.Copy(lease.Writer(f), io.LimitReader(ctxReader{ctx, r}, limit+1))
	if werr := f.Close(); cerr == nil {
		cerr = werr
	}
	if ctx.Err() != nil {
		cerr = ctx.Err()
	}
	var ns *diskguard.NoSpace
	if errors.As(cerr, &ns) {
		cerr = fmt.Errorf("%w（只剩 %s）", ErrUploadNoSpace, fmtBytes(ns.Free))
	}
	if cerr == nil && n > limit {
		cerr = ErrUploadTooLarge
	}
	if cerr != nil {
		os.Remove(dest)
		return "", diskErr(cerr)
	}
	return dest, nil
}

// sameOrInside a 是不是 b 本身或者在 b 里面。先按磁盘上的真实落点比（目录联接、符号链接、短文件名都解开；
// filepath.EvalSymlinks 从 Go 1.23 起不解目录联接，不能用），再按写法比一遍、不分大小写：真实落点查不清时靠它，
// 还不存在的那几级（RealPathStrict 原样接上，不管大小写）也靠它。两边都是用来拦的，多拦一次比漏掉好。
func sameOrInside(a, b string) bool {
	ra, errA := inst.RealPathStrict(a)
	rb, errB := inst.RealPathStrict(b)
	if errA == nil && errB == nil && inst.InsideReal(rb, ra) {
		return true
	}
	rel, err := filepath.Rel(foldAbs(b), foldAbs(a))
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// foldAbs 绝对路径的写法，统一成小写。
func foldAbs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	return strings.ToLower(filepath.Clean(p))
}

// barePathErr 把系统错误里带着的本机完整路径去掉，换成 what 这句说明，原因原样包在里面（errors.Is 照旧认得出）。
// 不是这类错误的原样返回；nil 还是 nil。上传的文件在 MineDeck 文件夹的缓存里，检测结果局域网里的人也看得到。
func barePathErr(what string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s：%w", what, pe.Err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return fmt.Errorf("%s：%w", what, le.Err)
	}
	return err
}

// noPath 错误说明里不带本机路径（读文件的错误会带上完整路径；「地图」页也给局域网里的人看）。
func noPath(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return "记录文件打不开：" + pe.Err.Error()
	}
	return err.Error()
}
