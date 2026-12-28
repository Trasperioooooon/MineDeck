package worldimport

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
	"minedeck/internal/mcsrc"
)

// ---------- 扫描 ----------

// ScanPath 扫描本机路径（文件夹或文件）。只给本机的人用：调用方负责确认。
func (s *Service) ScanPath(owner, p string) (*Scan, error) {
	return s.ScanPathCtx(context.Background(), owner, p)
}

// ScanPathCtx 同 ScanPath。ctx 是发起检测的请求：它取消了（页面关了、连接断了），排队等名额的不再等，
// 正在检测的在两个世界之间停下。
func (s *Service) ScanPathCtx(ctx context.Context, owner, p string) (*Scan, error) {
	p = filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(p) {
		return nil, fmt.Errorf("请选一个完整的路径")
	}
	return s.scan(ctx, owner, p, filepath.Base(p), false)
}

// ScanUpload 扫描已经上传到缓存目录的文件（display 是上传时的文件名，只用来显示和认扩展名）。
func (s *Service) ScanUpload(owner, file, display string) (*Scan, error) {
	return s.ScanUploadCtx(context.Background(), owner, file, display)
}

// ScanUploadCtx 同 ScanUpload，ctx 的意思同 ScanPathCtx。检测没出结果（报错、被取消）时，上传的那个文件当场删掉。
func (s *Service) ScanUploadCtx(ctx context.Context, owner, file, display string) (*Scan, error) {
	if filepath.Dir(filepath.Clean(file)) != UploadDir() {
		return nil, fmt.Errorf("文件不在上传文件夹里")
	}
	return s.scan(ctx, owner, file, display, true)
}

// UploadDir 局域网上传的地图放在哪。
func UploadDir() string { return filepath.Join(app.CacheDir, "worldimport", "uploads") }

// maxConcurrentScans 同时最多跑几个检测，多出来的排队等。一次检测要把来源的文件清单读进内存（大的包有几百兆），
// 不限的话几个大包一起检测会把内存叠上去（2026-11-14 Codex 复审第 1 条）。检测本身有工作量上限，排队等得到头。
const maxConcurrentScans = 2

func (s *Service) scan(ctx context.Context, owner, p, display string, uploaded bool) (sc *Scan, err error) {
	var uploadKey string
	if uploaded {
		uploadKey, err = s.holdUpload(p)
		if err != nil {
			return nil, barePathErr("上传的文件读不了", err)
		}
	}
	// Failure releases this scan's reference, never another scan's file.
	defer func() {
		if err != nil && uploaded {
			err = errors.Join(err, barePathErr("上传的文件没能删掉", s.releaseUpload(uploadKey)))
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("检测已取消：%w", err)
	}
	select {
	case s.scanSlots <- struct{}{}:
		defer func() { <-s.scanSlots }()
	case <-ctx.Done(): // 还在排队，请求就取消了
		return nil, fmt.Errorf("检测已取消")
	}
	s.sweep()
	r, err := scanPathCtx(ctx, p, cleanText(display, 120), uploaded)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("检测已取消")
		}
		return nil, err
	}
	if r.src != nil {
		r.src.Close() // 只留结果；暂存时重新打开，顺便核对来源有没有变
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("检测已取消：%w", err)
	}
	r.uploadKey = uploadKey
	r.budget, r.kids, r.hints, r.ctx = nil, nil, nil, nil // 只在检测的过程中用
	r.ID = newID("s")
	r.Owner = owner
	r.CreatedAt = s.now()
	r.ExpiresAt = r.CreatedAt.Add(scanTTL)
	if r.Candidates == nil {
		r.Candidates = []Candidate{}
	}
	for i := range r.Candidates {
		if v := r.Candidates[i].Meta.VersionName; v != "" {
			r.Candidates[i].Meta.VersionOrder = mcsrc.VersionOrderCached(v)
		}
	}
	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("检测已取消：%w", err)
	}
	s.scans[r.ID] = r
	s.mu.Unlock()
	out := r.Scan
	return &out, nil
}

func (s *Service) getScan(owner, id string) (*scanResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.scans[id]
	if r == nil || r.Owner != owner || r.dropped {
		return nil, fmt.Errorf("找不到这次检测的结果，可能已经过期，请重新选择地图")
	}
	if s.now().After(r.ExpiresAt) {
		return nil, fmt.Errorf("这次检测的结果已经过期，请重新选择地图")
	}
	return r, nil
}

// Readme 读来源里的一份说明书（按不可信的纯文本处理：去掉控制字符，限长）。
func (s *Service) Readme(owner, scanID, candID, rel string) (string, error) {
	r, err := s.getScan(owner, scanID)
	if err != nil {
		return "", err
	}
	info := r.cands[candID]
	if info == nil || !containsFold(info.c.Readme, rel) {
		return "", fmt.Errorf("没有这份说明")
	}
	src, err := reopen(r)
	if err != nil {
		return "", err
	}
	defer src.Close()
	e := src.find(rel)
	if e == nil {
		return "", fmt.Errorf("说明文件不见了")
	}
	b, err := src.readSmall(e, 256<<10)
	if err != nil {
		return "", err
	}
	text := strings.ToValidUTF8(string(b), "�")
	var sb strings.Builder
	for _, line := range strings.Split(text, "\n") {
		sb.WriteString(cleanText(strings.TrimRight(line, "\r"), 400))
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String()), nil
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// reopen 重新打开一份来源（暂存、读说明书、核对指纹时用）。
func reopen(r *scanResult) (*source, error) { return reopenCtx(context.Background(), r) }

func reopenCtx(ctx context.Context, r *scanResult) (*source, error) {
	if r.Source.Kind == "folder" {
		return openFolderCtx(ctx, r.Source.Path)
	}
	return openZipCtx(ctx, r.Source.Path)
}

// wrapReopenSourceErr 按来源类型区分打不开的原因：zip 还在但解不开时说明压缩包损坏，不要误用「未被占用」盖掉。
func wrapReopenSourceErr(r *scanResult, err error) error {
	if r == nil {
		return err
	}
	var se *sourceErr
	if errors.As(err, &se) && se.Code == "too-many" {
		return errhint.Wrap(err, "地图压缩包里文件过多或清单超限，请检查压缩包")
	}
	if r.Source.Kind == "zip" {
		f, openErr := os.Open(r.Source.Path)
		if openErr != nil {
			if errors.Is(openErr, fs.ErrNotExist) {
				return errhint.Wrap(err, "找不到选择的地图压缩包，请重新选择后再试")
			}
			return fmt.Errorf("%w（%w）", err, openErr)
		}
		_ = f.Close()
		return errhint.Wrap(err, "地图压缩包打不开或可能已损坏，请确认压缩包完整后重试")
	}
	if _, statErr := os.Stat(r.Source.Path); statErr != nil && errors.Is(statErr, fs.ErrNotExist) {
		return errhint.Wrap(err, "找不到选择的地图文件夹，请确认它没有被移动或删除")
	}
	return err
}

// rebind 在重新打开的来源上找回候选的文件清单，并重算它的指纹。
func rebind(r *scanResult, src *source, candID string) (*candInfo, error) {
	old := r.cands[candID]
	if old == nil {
		return nil, fmt.Errorf("请选择要导入的地图")
	}
	info := &candInfo{c: old.c, roots: old.roots}
	files, err := rescan(src, info)
	if err != nil {
		return nil, fmt.Errorf("地图来源读不全了，没有替换任何文件。请重新检测：%w", err)
	}
	info.files = files
	info.fp = fingerprint(info.files)
	if info.fp != old.fp {
		return nil, fmt.Errorf("地图在预览以后变过了（文件被改动），没有替换任何文件。请重新检测")
	}
	return info, nil
}

// rescan 按候选的目录重新列一遍文件（文件夹来源会重新读盘上的大小和时间）。重新读不了（文件夹被删、
// 多了联接点、文件太多）就报错：不能拿打开时的旧清单去比，那样永远对得上。
func rescan(src *source, info *candInfo) ([]entry, error) {
	if src.kind == "folder" {
		fresh, err := openFolder(src.root)
		if err != nil {
			return nil, err
		}
		src = fresh
	}
	if len(info.roots) == 1 && info.roots[0] == "" {
		return src.files, nil
	}
	var out []entry
	for _, root := range info.roots {
		out = append(out, src.under(root)...)
	}
	return out, nil
}
