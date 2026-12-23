package worldimport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/errhint"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// Service 地图导入的入口：扫描结果、导入计划由它保管（绑定发起的人，过期清理），导入、换回旧图、启动时的恢复都从这里走。
type Service struct {
	M *inst.Manager

	mu      sync.Mutex
	scans   map[string]*scanResult
	uploads map[string]*uploadRef // references include scans still queued or in progress
	plans   map[string]*Plan
	cancels map[string]cancelEntry  // 导入任务编号 → 取消（只在暂存阶段生效）
	claims  map[string]*createClaim // 建服请求占着的计划编号 → 计划和扫描结果
	// active 正在进行的导入的事务目录（小写的绝对路径）。暂存在占位之外进行，「重试恢复」不能把它们当成
	// 上次没走完的暂存清掉：清掉以后复制还在往里写，最后会把半份地图当成整份换上去
	active map[string]bool
	// importing 正在导入的服务器：同一台一次只导入一张。复制到暂存区时还没占位（WorldBusy 是空的），
	// 不拦的话别的设备能再发起一次，两边各复制一份，后到的在占位时失败、白复制
	importing map[string]bool
	// jobs 正在跑的换地图任务（任务编号 → 哪台服务器、能不能取消），见 jobs.go
	jobs   map[string]*worldJob
	jobSeq int
	// sizes 恢复点大小的缓存（小写的实例目录 → 记录编号 → 大小），sizeGen 每作废一次加一，见 pointsize.go
	sizes   map[string]map[string]pointSize
	sizeGen int

	// scanSlots 同时在跑的检测的名额（见 maxConcurrentScans）
	scanSlots chan struct{}

	order versionOrder
	now   func() time.Time
	// StopTimeout「停服并导入」等服务器自己退出的最长时间
	StopTimeout time.Duration
}

// 扫描结果和计划的有效期。claimTTL 是建服请求占着计划的最长时间：新建流水线自己最多跑 90 分钟，
// 结束时会放掉；这里只是兜底，万一没放掉也不会一直占着上传的文件。
const (
	scanTTL  = 2 * time.Hour
	planTTL  = 30 * time.Minute
	claimTTL = 3 * time.Hour
)

type cancelEntry struct {
	owner string
	fn    context.CancelFunc
}

// createClaim 新建服务器的请求收下了一份计划：计划从可用的计划里拿走（同一份不能再用），
// 扫描结果钉住（过期、放弃都不删上传的文件），直到新建任务结束。
type createClaim struct {
	owner string
	p     *Plan
	r     *scanResult
	until time.Time
	used  bool // 已经开始往新服务器里放地图了（放过就不能再用）
}

// NewService 建服务，并把「新建服务器时放地图」的钩子挂到实例管理器上。
func NewService(m *inst.Manager) *Service {
	s := &Service{M: m, scans: map[string]*scanResult{}, plans: map[string]*Plan{}, cancels: map[string]cancelEntry{},
		claims: map[string]*createClaim{}, active: map[string]bool{}, importing: map[string]bool{},
		jobs: map[string]*worldJob{}, sizes: map[string]map[string]pointSize{},
		scanSlots: make(chan struct{}, maxConcurrentScans), order: manifestOrder, now: time.Now, StopTimeout: 2 * time.Minute}
	m.SetWorldPlacer(s.placeForCreate, s.ReleaseCreate)
	return s
}

// setActive 登记一个正在进行的导入的事务目录，返回撤销登记的函数。
func (s *Service) setActive(txDir string) func() {
	k := strings.ToLower(filepath.Clean(txDir))
	s.mu.Lock()
	s.active[k] = true
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.active, k)
		s.mu.Unlock()
	}
}

func (s *Service) isActive(txDir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active[strings.ToLower(filepath.Clean(txDir))]
}

// unpin 一个任务用完了扫描结果；它已经过期或被放弃、又没有别的任务在用时，从缓存里拿掉并删掉上传的文件。
func (s *Service) unpin(r *scanResult) {
	s.mu.Lock()
	r.pins--
	gone := r.pins <= 0 && r.dropped
	if gone && s.scans[r.ID] == r {
		delete(s.scans, r.ID)
	}
	s.mu.Unlock()
	if gone && r.Source.Uploaded {
		_ = s.releaseUpload(r.uploadKey)
	}
}

// dropScanLocked 把扫描结果标成不要了（getScan 从此找不到它）。有任务在用时留在缓存里、不删上传的文件，
// 好让 sweep 认得出这个文件还在用，等最后一个任务用完由 unpin 收拾；没人用就现在拿掉，返回该删的文件。
func (s *Service) dropScanLocked(r *scanResult) string {
	r.dropped = true
	if r.pins > 0 {
		return ""
	}
	delete(s.scans, r.ID)
	if !r.Source.Uploaded {
		return ""
	}
	return r.uploadKey
}

func newID(prefix string) string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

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

// sweep 清掉过期的扫描结果和计划，以及过期的上传文件。
func (s *Service) sweep() {
	now := s.now()
	s.mu.Lock()
	var drop []string
	for _, r := range s.scans {
		if now.After(r.ExpiresAt) && !r.dropped {
			if p := s.dropScanLocked(r); p != "" {
				drop = append(drop, p)
			}
		}
	}
	for id, p := range s.plans {
		if now.After(p.ExpiresAt) {
			delete(s.plans, id)
		}
	}
	var stale []*createClaim
	for id, c := range s.claims {
		if now.After(c.until) {
			stale = append(stale, c)
			delete(s.claims, id)
		}
	}
	// 还有人用的上传文件，放久了也不删：钉住的检测结果（导入、建服任务正用着，见 dropScanLocked），
	// 以及所有还没过期、没被放弃的检测结果。后一种以前不算：反复重做计划会把检测结果的有效期往后顺延，
	// 文件却只按上传的时间算，三个多小时以后别人的一次检测就会把它删掉，仍然有效的计划指向一个没了的文件
	// （2026-11-14 Codex 合并复审第 7 条）
	inUse := map[string]bool{}
	for _, r := range s.scans {
		if r.Source.Uploaded && (r.pins > 0 || !r.dropped) {
			inUse[strings.ToLower(filepath.Base(r.Source.Path))] = true
		}
	}
	s.mu.Unlock()
	for _, c := range stale {
		s.unpin(c.r)
	}
	for _, p := range drop {
		_ = s.releaseUpload(p)
	}
	if ents, err := os.ReadDir(UploadDir()); err == nil {
		for _, e := range ents {
			if inUse[strings.ToLower(e.Name())] {
				continue
			}
			s.removeUnusedUpload(filepath.Join(UploadDir(), e.Name()), now.Add(-scanTTL-time.Hour))
		}
	}
}

// Discard 用户放弃这次检测：删掉结果和上传的文件。
func (s *Service) Discard(owner, scanID string) {
	s.mu.Lock()
	r := s.scans[scanID]
	if r == nil || r.Owner != owner {
		s.mu.Unlock()
		return
	}
	for id, p := range s.plans {
		if p.ScanID == scanID {
			delete(s.plans, id)
		}
	}
	drop := s.dropScanLocked(r) // 已经开始的导入、建服任务不受影响：上传的文件等它们用完再删
	s.mu.Unlock()
	if drop != "" {
		_ = s.releaseUpload(drop)
	}
}

// ---------- 计划 ----------

// PlanReq 生成计划的请求：替换已有服务器的地图（Inst），或者新建服务器（NewInst + Core + MC）。
type PlanReq struct {
	ScanID    string     `json:"scanId"`
	Candidate string     `json:"candidate"`
	Inst      string     `json:"inst"`
	NewInst   bool       `json:"newInst"`
	Core      mcsrc.Core `json:"core"`
	MC        string     `json:"mc"`
}

// targetOf 已有服务器的现状。
func (s *Service) targetOf(name string) (*Target, *inst.Instance, error) {
	i, err := s.M.Get(name)
	if err != nil {
		return nil, nil, err
	}
	if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
		return nil, nil, fmt.Errorf("「%s」是代理端（Velocity / Waterfall），它本身没有世界，不能导入地图。请把地图导入到它后面的游戏服务器", name)
	}
	// 世界名和设置都按「看不了就停下」读：读不了 server.properties 时不能默认成 world，
	// 自定义了世界名的服务器会被导进错的文件夹
	level, err := inst.LevelNameStrict(i.Dir)
	if err != nil {
		return nil, nil, err
	}
	t := &Target{Inst: name, Dir: i.Dir, Core: i.Core, MC: i.MC, LevelName: level, Props: map[string]string{}, launch: i.LaunchTarget}
	b, err := os.ReadFile(i.PropsPath())
	switch {
	case err == nil:
		t.Props = inst.JavaProps(b)
	case errors.Is(err, fs.ErrNotExist):
	default:
		return nil, nil, fmt.Errorf("读不了这台服务器的 server.properties：%w", err)
	}
	t.jarWV = jarWorldVersion(i.Dir, i.LaunchTarget)
	return t, i, nil
}

// targetFP 目标现状的指纹：核心、版本、level-name，以及各世界目录在不在、level.dat 的大小和修改时间。
func targetFP(t *Target) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%s|", t.Core, t.MC, t.LevelName, t.launch, t.rootConfig)
	if t.Dir != "" {
		for _, n := range worldDirNames(t.LevelName) {
			p := filepath.Join(t.Dir, filepath.FromSlash(n))
			if st, err := os.Lstat(p); err == nil {
				fmt.Fprintf(h, "%s:dir=%v|", n, st.IsDir())
				if l, err := os.Stat(filepath.Join(p, "level.dat")); err == nil {
					fmt.Fprintf(h, "%d:%d|", l.Size(), l.ModTime().UnixNano())
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// MakePlan 生成导入计划（不改任何东西）。
func (s *Service) MakePlan(ctx context.Context, owner string, req PlanReq) (*Plan, error) {
	r, err := s.getScan(owner, req.ScanID)
	if err != nil {
		return nil, err
	}
	info := r.cands[req.Candidate]
	if info == nil {
		return nil, fmt.Errorf("请选择要导入的地图")
	}
	var t *Target
	var i *inst.Instance
	if req.NewInst {
		if !mcsrc.ValidCore(req.Core) || req.MC == "" {
			return nil, fmt.Errorf("请选择核心和版本")
		}
		if mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
			return nil, fmt.Errorf("代理端（Velocity / Waterfall）没有世界，不能用地图开服")
		}
		if req.Core == mcsrc.CoreOther {
			return nil, fmt.Errorf("核心「其他（按原样启动）」仅用于接管已有服务器，不能用于新建服务器")
		}
		t = &Target{New: true, Core: req.Core, MC: req.MC, LevelName: "world",
			Props: map[string]string{"online-mode": "true"}}
	} else {
		t, i, err = s.targetOf(req.Inst)
		if err != nil {
			return nil, err
		}
	}
	p := s.evaluate(ctx, r, info, t, i)
	p.ID = newID("p")
	p.Owner = owner
	p.CreatedAt = s.now()
	p.ExpiresAt = p.CreatedAt.Add(planTTL)
	s.mu.Lock()
	s.plans[p.ID] = p
	if r.ExpiresAt.Before(p.ExpiresAt) { // 计划不能比它用的检测结果活得久
		r.ExpiresAt = p.ExpiresAt
	}
	s.mu.Unlock()
	out := *p
	return &out, nil
}

// evaluate 按地图和目标算出计划内容。
func (s *Service) evaluate(ctx context.Context, r *scanResult, info *candInfo, t *Target, i *inst.Instance) *Plan {
	c := info.c
	p := &Plan{ScanID: r.ID, CandidateID: c.ID, Inst: t.Inst, NewInst: t.New, Core: string(t.Core), MC: t.MC, LevelName: t.LevelName}
	p.Issues = append(p.Issues, r.Issues...)
	p.Issues = append(p.Issues, c.Issues...)
	if r.Kind != KindJavaWorld && r.Kind != KindDamagedWorld {
		p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "not-world", Msg: "这不是能导入的 Java 版世界"})
	}
	rel, is := relation(ctx, s.order, c.Meta, t)
	p.Relation = rel
	p.Issues = append(p.Issues, is...)
	fam := coreFamily(t.Core)
	modern, ok := isModern(ctx, s.order, t.MC)
	if !ok {
		p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "target-version-unknown",
			Msg: "认不出服务器的 Minecraft 版本「" + t.MC + "」，没法确定世界该怎么摆。联网后再试一次"})
	}
	mp, is := planMapping(c, fam, modern, t.LevelName)
	p.Issues = append(p.Issues, is...)
	p.Issues = append(p.Issues, mp.notes...)
	p.Moves = mp.moves
	p.Layout = mp.layout
	p.Issues = append(p.Issues, modChecks(c, fam)...)
	p.Issues = append(p.Issues, worldRootChecks(t)...)
	p.Issues = append(p.Issues, playerNotes(c, t)...)
	p.Issues = append(p.Issues, playNotes(c)...)
	p.Issues = append(p.Issues, hardcoreNote(c, t)...)
	// 维度：地图没提供的分开说，不能让人以为是导丢了
	for _, d := range []struct{ id, name string }{{"minecraft:the_nether", "下界"}, {"minecraft:the_end", "末地"}} {
		if !hasDim(c, d.id) {
			p.Missing = append(p.Missing, d.name)
		}
	}
	if len(p.Missing) > 0 {
		p.Issues = append(p.Issues, Issue{Sev: SevInfo, Code: "dims-not-provided",
			Msg: "地图没有提供" + strings.Join(p.Missing, "、") + "。这不是导入丢了：服务器第一次用到时会生成全新的" + strings.Join(p.Missing, "、") + "，不会沿用旧地图的"})
	}
	// 目标的旧世界：level-name 的主目录和 _nether、_the_end，有哪个移哪个
	if t.Dir != "" {
		for _, n := range worldDirNames(t.LevelName) {
			there, err := present(filepath.Join(t.Dir, filepath.FromSlash(n)))
			if err != nil { // 预览里写的「会替换哪些」不能是猜的
				p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "world-unreadable",
					Msg: "看不了这台服务器的世界文件夹「" + n + "」在不在，现在不能导入。可能有别的程序占着它", Detail: noPath(err)})
				continue
			}
			if there {
				p.Replace = append(p.Replace, n)
			}
		}
		p.Settings = settingSuggestions(c.Meta, t.Props)
		if i.Status() != "stopped" {
			p.MustStop = true
		}
		if i.LastExit() == "killed" && len(p.Replace) > 0 {
			p.Issues = append(p.Issues, Issue{Sev: SevWarn, Code: "last-killed",
				Msg: "这台服务器上次是被强制结束的，旧地图最后几分钟的进度可能没存上。恢复点保存的是现在磁盘上的样子"})
		}
		if others := otherWorlds(t.Dir, t.LevelName); len(others) > 0 {
			p.Issues = append(p.Issues, Issue{Sev: SevInfo, Code: "other-worlds",
				Msg:    "服务器文件夹里还有别的世界（多世界插件建的），它们不会被改动",
				Detail: strings.Join(firstN(others, 8), "、")})
		}
	}
	// 来源和要替换的世界是同一个位置（选了这台服务器自己的世界文件夹）：换的时候会把来源移进恢复点
	if t.Dir != "" && r.Source.Kind == "folder" {
		for _, root := range info.roots {
			src := filepath.Join(r.Source.Path, filepath.FromSlash(root))
			for _, n := range worldDirNames(t.LevelName) {
				dst := filepath.Join(t.Dir, filepath.FromSlash(n))
				if sameOrInside(src, dst) || sameOrInside(dst, src) {
					p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "source-is-target",
						Msg: "选的地图就是这台服务器正在用的世界（或者在它里面），不能拿它替换它自己"})
				}
			}
		}
	}
	// 空间：暂存一份新地图，加上余量；旧世界是改名移走的，不再占一份。
	// 加法按不溢出的算：压缩包申报的大小不可信，合计大到加上余量会溢出成负数的话，以前这里的检查就放行了
	p.NeedBytes = needWithReserve(c.Bytes, stageReserve)
	root := t.Dir
	if root == "" {
		root = app.ServersRoot()
	}
	if free, err := diskFree(root); err == nil {
		p.FreeBytes = free
		if p.NeedBytes > p.FreeBytes {
			p.Issues = append(p.Issues, Issue{Sev: SevBlock, Code: "disk-full",
				Msg: fmt.Sprintf("磁盘空间不够：这张地图要 %s，服务器所在的盘只剩 %s", fmtBytes(p.NeedBytes), fmtBytes(p.FreeBytes))})
		}
	} else {
		// 查不到剩余空间不拦死（有的盘就是查不了），但要用户自己确认放得下才往下做：
		// 这时候「空间不够就不导入」这道保护实际上没有了，不能只是提一句
		p.Issues = append(p.Issues, Issue{Sev: SevConfirm, Code: "disk-unknown",
			Msg: fmt.Sprintf("没能查到服务器所在的盘还剩多少空间。这张地图要 %s，请先自己确认放得下", fmtBytes(p.NeedBytes))})
	}
	for _, is := range p.Issues {
		switch is.Sev {
		case SevBlock:
			p.Blocked = true
		case SevConfirm:
			p.NeedConfirm = true
		}
	}
	p.Fingerprint = r.Fingerprint + "|" + info.fp + "|" + targetFP(t)
	sortIssues(p.Issues)
	return p
}

// sortIssues 严重的在前，同级保持原来的顺序。
func sortIssues(is []Issue) {
	rank := map[Severity]int{SevBlock: 0, SevConfirm: 1, SevWarn: 2, SevInfo: 3}
	sort.SliceStable(is, func(a, b int) bool { return rank[is[a].Sev] < rank[is[b].Sev] })
}

// otherWorlds 服务器根目录下别的世界（带 level.dat 的文件夹，level-name 那三个除外）。
func otherWorlds(dir, level string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	mine := map[string]bool{}
	for _, n := range worldDirNames(level) {
		mine[strings.ToLower(n)] = true
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || mine[strings.ToLower(e.Name())] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "level.dat")); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}

var (
	velocityOnRe = regexp.MustCompile(`(?m)^\s*velocity:\s*\n(?:\s+.*\n)*?\s+enabled:\s*true`)
	bungeeOnRe   = regexp.MustCompile(`(?m)^\s*bungeecord:\s*true`)
)

// behindProxy 这台服务器是不是在代理后面（玩家的 UUID 由代理转发过来）。
func behindProxy(dir string) bool {
	if dir == "" {
		return false
	}
	for _, f := range []string{filepath.Join("config", "paper-global.yml"), "paper.yml"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil && velocityOnRe.Match(b) {
			return true
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "spigot.yml")); err == nil && bungeeOnRe.Match(b) {
		return true
	}
	return false
}

// playerNotes 玩家数据的说明：默认保留来源的玩家文件；单人存档主人的进度能不能接上，看账号和正版验证。
func playerNotes(c *Candidate, t *Target) []Issue {
	var is []Issue
	m := c.Meta
	online := strings.ToLower(strings.TrimSpace(t.Props["online-mode"])) != "false"
	proxy := behindProxy(t.Dir)
	owner, file := "", ""
	switch {
	case m.SingleplayerUUID != "":
		owner, file = m.SingleplayerUUID, "players/data/"+m.SingleplayerUUID+".dat"
	case m.HasPlayerTag:
		owner = m.PlayerUUID
		if owner != "" {
			file = "playerdata/" + owner + ".dat"
		}
	}
	if owner == "00000000-0000-0000-0000-000000000000" {
		owner, file = "", "" // 迁移时找不到主人 UUID 会写成占位的 UUID，对应不上任何账号
	}
	if m.HasPlayerTag || m.SingleplayerUUID != "" {
		base := "这是单人世界。地形和建筑会保留；单人角色身上的背包、经验、末影箱、位置能不能接上，要看主人用哪个账号进服。"
		var how string
		switch {
		case owner == "":
			how = "地图里没认出主人的 UUID，服务器上没法自动对应。"
		case proxy:
			how = "这台服务器在代理（Velocity / BungeeCord）后面，进服的 UUID 由代理决定：代理开着正版验证时，主人用同一个正版账号进服，一般会读到地图里自己的那份（" + file + "）。"
		case online:
			how = "主人用玩单人时的同一个正版账号进服，服务器会读地图里的 " + file + "（单人最后一次保存时写的），一般就接上了。"
		default:
			how = "这台服务器关着正版验证（离线模式），进服的 UUID 是按名字算出来的，和正版账号的不一样，接不上。想接上：让主人先进一次服再退出，停服后把世界里 " + file + " 复制一份，改名成新生成的那个玩家文件的名字（先把新生成的那个备份），再启动。"
		}
		if m.HasPlayerTag && m.SingleplayerUUID == "" && owner != "" && !c.hasPlayerFile(owner) {
			how = "主人的进度只存在 level.dat 里（地图里没有对应的玩家文件），服务器不会读 level.dat 里的这一份，首版也不会自动转换，所以接不上。"
		}
		is = append(is, Issue{Sev: SevWarn, Code: "singleplayer-owner", Msg: base + how,
			Detail: "主人 UUID：" + owner})
	}
	if c.PlayerFiles > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "players-kept",
			Msg: fmt.Sprintf("地图带了 %d 个玩家的进度文件，会原样保留，不会和这台服务器原来的玩家文件混在一起；同一个账号进服会接上自己的进度。箱子里的东西属于世界，跟着地图走", c.PlayerFiles)})
	}
	return is
}

// hasPlayerFile 来源里有没有这个 UUID 的玩家文件（扫描时记下的清单里查）。
func (c *Candidate) hasPlayerFile(uuid string) bool {
	for _, u := range c.players {
		if strings.EqualFold(u, uuid) {
			return true
		}
	}
	return false
}

// hardcoreNote 用极限模式的地图新建服务器：新服务器会打开极限模式（见 hardcoreProps），新建向导的核对里说一句。
// 替换已有服务器的地图时不在这里：那边是「可以一起改的设置」，由人勾（见 settingSuggestions）。
func hardcoreNote(c *Candidate, t *Target) []Issue {
	if !t.New || !c.Meta.Hardcore {
		return nil
	}
	return []Issue{{Sev: SevInfo, Code: "hardcore",
		Msg: "这是一张极限模式的地图：新建的服务器会在 server.properties 里打开极限模式（hardcore=true）。极限模式下难度固定为困难，玩家死了只能旁观"}}
}

// playNotes 冒险 / 小游戏地图的玩法提示：数据包、资源包、命令。
func playNotes(c *Candidate) []Issue {
	var is []Issue
	if len(c.Datapacks) > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "datapacks",
			Msg:    fmt.Sprintf("地图自带 %d 个数据包，导入后由游戏按地图里的设置加载，会参与玩法。导入本身不运行包里的任何程序", len(c.Datapacks)),
			Detail: strings.Join(firstN(c.Datapacks, 10), "、")})
	}
	if c.ResourcePak {
		is = append(is, Issue{Sev: SevWarn, Code: "resources-zip",
			Msg: "地图带了资源包（resources.zip）。专用服务器不会把它自动发给玩家：要大家看到正确的材质，请把它放到一个大家都能下载的地址，在设置里填资源包地址，或者让每个人自己安装"})
	}
	v, ok := c.Meta.gameRule("commandBlocksEnabled", "command_blocks_work")
	if !ok {
		v, ok = c.Meta.gameRule("commandBlocksWork", "command_blocks_work")
	}
	if ok && (v == "0" || v == "false") {
		is = append(is, Issue{Sev: SevWarn, Code: "command-blocks-off",
			Msg: "这张地图的游戏规则里关掉了命令方块（command_blocks_work）。如果地图靠命令方块运作，要在游戏里用 /gamerule 打开"})
	} else if c.Meta.AllowCommands {
		is = append(is, Issue{Sev: SevInfo, Code: "commands",
			Msg: "地图允许使用命令。如果地图用到命令方块，要确认服务器允许命令方块运行：老版本在 server.properties 的 enable-command-block，新版本 server.properties 里没有这一项，改由游戏规则管（1.21.11 起叫 command_blocks_work）。MineDeck 不会自动改"})
	}
	if len(c.Readme) > 0 {
		is = append(is, Issue{Sev: SevInfo, Code: "readme",
			Msg: "地图带了说明书，里面可能写着推荐的版本、人数和需要的设置，导入前看一眼"})
	}
	return is
}

func (s *Service) getPlan(owner, id string) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plans[id]
	if p == nil || p.Owner != owner {
		return nil, fmt.Errorf("找不到这份导入计划，可能已经过期，请重新检测")
	}
	if s.now().After(p.ExpiresAt) {
		return nil, fmt.Errorf("这份导入计划已经过期，请重新检测")
	}
	return p, nil
}

// ---------- 执行：替换已有服务器的地图 ----------

// ExecReq 执行导入的请求。Confirm 必须是 "replace"（界面上点了「导入并替换」）；有要确认的项时 Acknowledge 要为真。
type ExecReq struct {
	PlanID      string   `json:"planId"`
	Confirm     string   `json:"confirm"`
	Acknowledge bool     `json:"acknowledge"`
	Settings    []string `json:"settings"` // 用户勾选要改的设置（计划里 Settings 的 Key）
	StopFirst   bool     `json:"stopFirst"`
}

var importSteps = []string{"核对地图和服务器", "复制地图到暂存区", "停服并占用这台服务器", "换上新地图"}

// Execute 替换已有服务器的地图，返回任务编号。服务器端在这里核对确认，不靠前端弹窗。
func (s *Service) Execute(owner string, req ExecReq) (string, error) {
	p, err := s.getPlan(owner, req.PlanID)
	if err != nil {
		return "", err
	}
	if p.NewInst {
		return "", fmt.Errorf("这份计划是给新建服务器用的")
	}
	if req.Confirm != "replace" {
		return "", fmt.Errorf("替换地图需要明确确认")
	}
	if p.Blocked {
		return "", fmt.Errorf("这张地图现在不能导入到这台服务器，先看预览里标红的原因")
	}
	if p.NeedConfirm && !req.Acknowledge {
		return "", fmt.Errorf("预览里有需要你确认的项（版本、模组等），确认后再导入")
	}
	if p.MustStop && !req.StopFirst {
		return "", fmt.Errorf("服务器正在运行。请先停止服务器，或者选「停服并导入」")
	}
	props := map[string]string{}
	for _, k := range req.Settings {
		found := false
		for _, sc := range p.Settings {
			if sc.Key == k {
				props[k], found = sc.After, true
			}
		}
		if !found {
			return "", fmt.Errorf("计划里没有「%s」这项设置", k)
		}
	}
	if why := s.M.WorldBusy(p.Inst); why != "" {
		return "", errors.New(why)
	}
	r, err := s.getScan(owner, p.ScanID)
	if err != nil {
		return "", err
	}
	// 计划一次只用一回：再点一次要重新检测。扫描结果钉住：任务进行中放弃检测、过期都不删上传的文件
	s.mu.Lock()
	if s.plans[p.ID] != p {
		s.mu.Unlock()
		return "", fmt.Errorf("这份导入计划已经用过了，请重新检测")
	}
	if r.dropped { // 刚刚过期或被放弃，上传的文件可能已经删了
		s.mu.Unlock()
		return "", fmt.Errorf("这次检测的结果已经过期，请重新选择地图")
	}
	if s.importing[p.Inst] {
		s.mu.Unlock()
		return "", fmt.Errorf("这台服务器正在导入另一张地图，等它完成再导入")
	}
	delete(s.plans, p.ID)
	r.pins++
	s.importing[p.Inst] = true
	s.mu.Unlock()
	t, tctx := s.M.Tasks.New(fmt.Sprintf("导入地图到 %s", p.Inst), importSteps)
	t.SetKind("world")
	t.SetInst(p.Inst) // 任务页的「完成」回到这台服务器（A53）
	ctx, cancel := context.WithCancel(withSpaceConfirmation(tctx, p))
	s.mu.Lock()
	s.cancels[t.ID()] = cancelEntry{owner: owner, fn: cancel}
	s.mu.Unlock()
	dropJob := s.addJob(p.Inst, t.ID(), jobImport, "")
	// 收尾：撤掉取消和任务的登记、放开这台服务器和钉住的检测结果。先收尾、后报结果（理由见 addJob）；中途 panic 时由 defer 兜底
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.cancels, t.ID())
			delete(s.importing, p.Inst)
			s.mu.Unlock()
			dropJob()
			cancel()
			s.unpin(r)
			s.forgetSizes()
		})
	}
	go func() {
		defer cleanup()
		res, err := s.runImport(ctx, t, r, p, props, req.StopFirst)
		cleanup()
		if err != nil {
			// 人在复制阶段点了取消（Service.Cancel 收下了）：按中性的「已取消」结束，不画成失败（同新建、导入整合包的取消，
			// 复审发现 9）。收下了取消，导入就一定没换地图（见 closeCancel）；这时要是别的原因先把导入停下了，也算取消，原因记进日志
			if t.Cancelled() {
				if !errors.Is(err, errImportCancelled) {
					t.Logf("取消的同时还遇到：%v", err)
				}
				t.EndCancelled(errImportCancelled)
				return
			}
			t.Fail(err)
			return
		}
		t.Finish(res)
	}()
	return t.ID(), nil
}

// Cancel 取消一个导入任务：只在复制到暂存区的阶段生效，开始换地图以后会做完（或退回）再结束。
// 只有发起导入的人能取消。返回 true 就一定取消得掉：地图不会被换。
//
// 「取消」和「进入不能取消的阶段」（closeCancel）在同一把锁里分先后。以前取消的登记要到整个任务结束才删，
// 复制完以后也不再看有没有被取消，所以会出现取消返回了成功、地图还是被换了（2026-11-14 Codex 合并复审第 5 条）。
func (s *Service) Cancel(owner, taskID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cancels[taskID]
	if !ok || c.owner != owner {
		return false
	}
	// 先在任务上记下「人取消了」再取消：导入那边一看到取消就会结束任务，结束的时候要已经知道是人取消的，才按「已取消」结束。
	// 只记这一笔，不开放任务页通用的取消（那条路绕过发起人检查和 closeCancel 的边界）
	if s.M != nil && s.M.Tasks != nil {
		if t := s.M.Tasks.Get(taskID); t != nil {
			t.NoteCancel()
		}
	}
	c.fn() // 在锁里取消：closeCancel 拿到锁的时候，要么已经看得到这次取消，要么这次取消还没进来（之后进来的会找不到登记）
	return true
}

// errImportCancelled 导入在复制阶段被人取消了，什么都没换。任务按「已取消」结束（tasks.EndCancelled），不是失败。
var errImportCancelled = errors.New("已取消，没有替换任何文件")

// closeCancel 导入要进入不能取消的阶段了：已经被取消就返回 false（调用方放弃，什么都不换）；
// 没被取消就把取消的登记拿掉，之后的取消请求一律得到「已经不能取消了」。
func (s *Service) closeCancel(ctx context.Context, taskID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	delete(s.cancels, taskID)
	s.setJobWhyLocked(taskID, whyStopping) // 和拿掉登记同一把锁：之后问「能不能取消」的都得到这句原因
	return true
}

func (s *Service) runImport(ctx context.Context, t *tasks.Task, r *scanResult, p *Plan, props map[string]string, stopFirst bool) (string, error) {
	// 1. 核对：来源、目标都还是预览时的样子
	t.StartStep(0)
	tg, i, err := s.targetOf(p.Inst)
	if err != nil {
		return "", err
	}
	for _, issue := range worldRootChecks(tg) {
		if issue.Sev == SevBlock {
			return "", errors.New(issue.Msg)
		}
	}
	src, err := reopenCtx(ctx, r)
	if err != nil {
		if ctx.Err() != nil { // 打开来源的时候人点了取消：不带出 context canceled 这类英文原因
			return "", errImportCancelled
		}
		return "", wrapReopenSourceErr(r, fmt.Errorf("来源打不开了：%w", err))
	}
	defer src.Close()
	info, err := rebind(r, src, p.CandidateID)
	if err != nil {
		return "", err
	}
	if fp := r.Fingerprint + "|" + info.fp + "|" + targetFP(tg); fp != p.Fingerprint {
		return "", fmt.Errorf("地图或服务器在预览以后变过了（文件被改动、level-name 或版本改了），没有替换任何文件。请重新检测")
	}
	if tg.LevelName != p.LevelName || string(tg.Core) != p.Core || tg.MC != p.MC {
		return "", fmt.Errorf("服务器的设置在预览以后变过了，没有替换任何文件。请重新检测")
	}
	mp, _ := planMapping(info.c, coreFamily(tg.Core), mustModern(ctx, s.order, tg.MC), tg.LevelName)
	files, dropped, err := resolveMoves(info, mp)
	if err != nil {
		return "", err
	}
	if len(dropped) > 0 {
		t.Logf("这些文件属于旧 Bukkit 布局的服务器专用数据，不带过去：%s", strings.Join(firstN(dropped, 10), "、"))
	}

	// 2. 暂存：服务器照常运行
	t.StartStep(1)
	id := newID("w")
	j := &Journal{ID: id, Inst: p.Inst, State: TxStaging, Created: s.now(), Source: r.Source.Name,
		Candidate: candName(info.c), LevelName: tg.LevelName}
	defer s.setActive(txAbs(tg.Dir, id))() // 记录落盘之前就登记：重试恢复看到这份记录时，它一定已经在册
	if err := saveJournal(tg.Dir, j); err != nil {
		return "", fmt.Errorf("没能在服务器文件夹里建暂存区：%w", err)
	}
	var intent *inst.WorldIntent
	// 放弃：什么都没换。占过位的也告诉它世界没换，放掉时不清「现在的世界从哪份备份来」（A51）
	abandon := func(cause error) (string, error) {
		if intent != nil {
			intent.WorldUnchanged()
		}
		_ = os.RemoveAll(filepath.Join(txAbs(tg.Dir, id), stageSub))
		j.State, j.Err = TxRolledBack, cause.Error()
		_ = saveJournal(tg.Dir, j)
		return "", cause
	}
	stageRoot := filepath.Join(txAbs(tg.Dir, id), stageSub)
	waiting := func() {
		t.Logf("同一个磁盘上有其他文件正在写入，等它完成再复制地图；现在仍可取消")
	}
	if err := stageFiles(ctx, src, files, stageRoot, t.ProgressFn("复制地图"), waiting); err != nil {
		if errors.Is(err, context.Canceled) {
			return abandon(errImportCancelled)
		}
		return abandon(err)
	}
	if stagedHook != nil {
		stagedHook()
	}
	if after, err := rescan(src, info); err != nil || fingerprint(after) != info.fp {
		return abandon(fmt.Errorf("来源在复制期间变了，没有替换任何文件。请先关掉正在使用这张地图的程序，再重新检测"))
	}
	// 暂存好的这一份：哈希、大小、要搬进去的目录，哪一样读不出来都放弃，不带着猜的数往下走
	if j.NewLevelSHA, err = fileSHAStrict(filepath.Join(stageRoot, filepath.FromSlash(tg.LevelName), "level.dat")); err != nil {
		return abandon(fmt.Errorf("%w，没有替换任何文件", err))
	}
	if j.NewLevelSHA == "" {
		return abandon(fmt.Errorf("暂存的新地图少了 level.dat，没有替换任何文件"))
	}
	if j.NewBytes, err = dirBytesStrict(stageRoot); err != nil {
		return abandon(fmt.Errorf("数不清暂存区的大小，没有替换任何文件：%w", err))
	}
	dirs, err := stagedDirs(stageRoot, tg.LevelName, files)
	if err != nil {
		return abandon(err)
	}
	rememberStagedDirs(stageRoot, dirs, j)
	for _, n := range dirs {
		j.NewIn = append(j.NewIn, Step{From: txRel(id) + "/" + stageSub + "/" + n, To: n})
	}
	j.State = TxStaged
	if err := saveJournal(tg.Dir, j); err != nil {
		return abandon(err)
	}
	t.Logf("地图已复制到暂存区（%s）", fmtBytes(j.NewBytes))

	// 3. 停服、占位。从这里开始不再响应取消：要么换完，要么退回。
	// 复制完到这里还有一段（重新核对来源、算哈希、数大小、存记录），文件多、盘慢的时候不短，这期间点的取消在这里兑现
	if !s.closeCancel(ctx, t.ID()) {
		return abandon(errImportCancelled)
	}
	t.StartStep(2)
	// 有备份在跑、有设置正在保存：等它们做完才占得上位。先看一眼再停服，不然服务器被停了，导入却因为备份在跑而放弃
	if who := s.M.WorldUsers(p.Inst); who != "" {
		return abandon(fmt.Errorf("这台服务器正在%s，等它完成以后再导入。服务器没有被停，没有替换任何文件", who))
	}
	intent, err = s.M.BeginWorldIntentInstance(i, "准备换地图")
	if err != nil {
		return abandon(err)
	}
	defer intent.Release()
	if i.Status() != "stopped" {
		if !stopFirst {
			return abandon(fmt.Errorf("服务器正在运行，没有替换任何文件"))
		}
		t.Logf("正在停止服务器（等它自己保存退出，不会强制结束）…")
		if err := s.M.StopAndWait(p.Inst, s.StopTimeout); err != nil {
			if errors.Is(err, inst.ErrStopTimeout) {
				return abandon(fmt.Errorf("服务器在 %v 内没有停下，导入已取消，没有替换任何文件。服务器会继续自己关闭，可以在控制台看情况", s.StopTimeout))
			}
			return abandon(fmt.Errorf("没能停下服务器，导入已取消，没有替换任何文件：%w", err))
		}
	}
	if err := intent.Change(); err != nil {
		return abandon(err)
	}
	// 占上位以后再核对一遍：停服、占位这段时间里没人改过
	tg2, i2, err := s.targetOf(p.Inst)
	if err != nil {
		return abandon(err)
	}
	for _, issue := range worldRootChecks(tg2) {
		if issue.Sev == SevBlock {
			return abandon(errors.New(issue.Msg))
		}
	}
	if i2 != i || tg2.LevelName != tg.LevelName || tg2.Core != tg.Core || tg2.MC != tg.MC || tg2.launch != tg.launch || tg2.rootConfig != tg.rootConfig {
		return abandon(fmt.Errorf("服务器的设置在导入过程中变了，没有替换任何文件。请重新检测"))
	}
	j.LastExit = i2.LastExit()
	for _, n := range worldDirNames(tg.LevelName) {
		wp := filepath.Join(tg.Dir, filepath.FromSlash(n))
		there, err := present(wp)
		if err != nil { // 看不清原位有没有世界：不猜，什么都不换
			return abandon(fmt.Errorf("%w，没有替换任何文件", err))
		}
		if !there {
			continue
		}
		if held, err := sessionLockHeld(wp); err == nil && held {
			return abandon(fmt.Errorf("「%s」正被别的程序使用（可能是在 MineDeck 之外手动启动的服务器），没有替换任何文件。先关掉它再试", n))
		}
		j.OldOut = append(j.OldOut, Step{From: n, To: txRel(id) + "/" + oldSub + "/" + n})
	}
	// 旧世界没有 level.dat 是正常的（记成空串、之后不核对）；有却读不了，就不能当成没有
	if j.OldLevelSHA, err = fileSHAStrict(filepath.Join(tg.Dir, filepath.FromSlash(tg.LevelName), "level.dat")); err != nil {
		return abandon(fmt.Errorf("%w，没有替换任何文件", err))
	}
	for _, s := range j.OldOut {
		j.OldBytes += dirBytes(filepath.Join(tg.Dir, filepath.FromSlash(s.From)))
	}

	// 4. 换
	t.StartStep(3)
	s.setJobWhy(t.ID(), whyReplacing)
	stuck, err := commitTx(tg.Dir, j, props)
	if err != nil {
		if stuck {
			s.M.SetWorldBlock(p.Inst, "换地图没有完成，自动恢复也失败了，服务器已暂停启动。请到「世界与备份 → 换地图」里查看恢复步骤")
			return "", fmt.Errorf("恢复未完成，服务器已暂停启动：%v。所有文件都还在，查看恢复步骤：%s", err, txAbs(tg.Dir, id))
		}
		intent.WorldUnchanged() // 退回成功：现在的世界就是换图前那个
		return "", fmt.Errorf("导入中断，已恢复到导入前的世界：%v", err)
	}
	if len(j.OldOut) > 0 {
		t.Logf("导入前的世界留在恢复点里（%s），随时可以在「世界与备份 → 换地图」里换回来", fmtBytes(j.OldBytes))
	}
	// 结果里带上服务器名（A53）：任务页、AI 只看结果也知道换的是哪一台
	return fmt.Sprintf("「%s」的地图文件已导入，还没开服试过。服务器保持停止，启动后进服看看是不是这张地图", p.Inst), nil
}

// stagedHook 测试用：最后一个文件复制完、还没重新核对来源的那一刻调用。
var stagedHook func()

func candName(c *Candidate) string {
	if c.Meta.LevelName != "" {
		return c.Meta.LevelName
	}
	return c.FolderName
}

func mustModern(ctx context.Context, order versionOrder, mc string) bool {
	m, _ := isModern(ctx, order, mc)
	return m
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

// ---------- 新建服务器时放地图 ----------

// CheckCreatePlan 新建服务器的请求带着计划编号时，核对计划是这个人的、是给新建用的、核心和版本对得上、没有被拦下，
// 核对通过就收下这份计划（见 createClaim）：之后它不会过期、不能再用第二次，上传的文件也不会被删，
// 直到新建任务结束时 ReleaseCreate。建服请求没能开始时（比如重名），调用方也要 ReleaseCreate。
func (s *Service) CheckCreatePlan(owner, planID string, core mcsrc.Core, mc string, ack bool) error {
	p, err := s.getPlan(owner, planID)
	if err != nil {
		return err
	}
	if err := checkCreate(p, core, mc, ack); err != nil {
		return err
	}
	r, err := s.getScan(owner, p.ScanID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plans[planID] != p || s.claims[planID] != nil {
		return fmt.Errorf("这份导入计划已经用过了，请重新检测")
	}
	if r.dropped { // 刚刚过期或被放弃，上传的文件可能已经删了
		return fmt.Errorf("这次检测的结果已经过期，请重新选择地图")
	}
	delete(s.plans, planID)
	r.pins++
	s.claims[planID] = &createClaim{owner: owner, p: p, r: r, until: s.now().Add(claimTTL)}
	return nil
}

// ReleaseCreate 新建任务结束（或没能开始）：放掉收下的计划和钉住的扫描结果。还没开始放地图就结束的
// （重名、下载失败这类），计划没过期就放回去，改一改再建不用重新检测。
func (s *Service) ReleaseCreate(owner, planID string) {
	s.mu.Lock()
	c := s.claims[planID]
	if c == nil || c.owner != owner {
		s.mu.Unlock()
		return
	}
	delete(s.claims, planID)
	if !c.used && !s.now().After(c.p.ExpiresAt) && !s.now().After(c.r.ExpiresAt) && !c.r.dropped {
		s.plans[planID] = c.p
	}
	s.mu.Unlock()
	s.unpin(c.r)
}

// CanReuseCreatePlan 判断新建服务器所用的地图导入计划是否仍在有效期且未被消耗，供任务重试检查。
func (s *Service) CanReuseCreatePlan(owner, planID string) bool {
	p, err := s.getPlan(owner, planID)
	if err != nil || !p.NewInst {
		return false
	}
	r, err := s.getScan(owner, p.ScanID)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plans[planID] == p && s.claims[planID] == nil && !r.dropped
}

func checkCreate(p *Plan, core mcsrc.Core, mc string, ack bool) error {
	if !p.NewInst {
		return fmt.Errorf("这份计划不是给新建服务器用的")
	}
	if p.Core != string(core) || p.MC != mc {
		return fmt.Errorf("选的核心或版本和检测地图时不一样了，请重新检测")
	}
	if p.Blocked {
		return fmt.Errorf("这张地图不能用这个核心和版本开服，先看预览里标红的原因")
	}
	if p.NeedConfirm && !ack {
		return fmt.Errorf("预览里有需要你确认的项（版本、模组等），确认后再开服")
	}
	return nil
}

// placeForCreate 新建流水线在登记实例之前调：把计划里的地图放进新服务器的目录（level-name 是 world）。
// 失败时整台服务器都不建（流水线会删掉目录），不会留下一台启动后随机生成新世界的实例。
// name 是新服务器的名字：建服请求收下时就定了，记进这次放地图的记录（A54；计划是检测时生成的，那时还没有名字）。
func (s *Service) placeForCreate(ctx context.Context, t *tasks.Task, owner, planID, name, dir string) error {
	s.mu.Lock()
	c := s.claims[planID]
	if c != nil && c.owner == owner {
		c.used = true
	}
	s.mu.Unlock()
	if c == nil || c.owner != owner {
		return fmt.Errorf("找不到这份导入计划，请重新检测")
	}
	p, r := c.p, c.r
	ctx = withSpaceConfirmation(ctx, p)
	src, err := reopenCtx(ctx, r)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return wrapReopenSourceErr(r, fmt.Errorf("地图来源打不开了：%w", err))
	}
	defer src.Close()
	info, err := rebind(r, src, p.CandidateID)
	if err != nil {
		return err
	}
	level, err := inst.LevelNameStrict(dir)
	if err != nil {
		return err
	}
	mp, _ := planMapping(info.c, coreFamily(mcsrc.Core(p.Core)), mustModern(ctx, s.order, p.MC), level)
	files, _, err := resolveMoves(info, mp)
	if err != nil {
		return err
	}
	id := newID("w")
	j := &Journal{ID: id, Inst: name, State: TxStaging, Created: s.now(), Source: r.Source.Name, Candidate: candName(info.c), LevelName: level}
	if err := saveJournal(dir, j); err != nil {
		return err
	}
	stageRoot := filepath.Join(txAbs(dir, id), stageSub)
	t.Logf("复制地图「%s」…", j.Candidate)
	waiting := func() { t.Logf("同一个磁盘上有其他文件正在写入，等它完成再复制地图") }
	if err := stageFiles(ctx, src, files, stageRoot, t.ProgressFn("复制地图"), waiting); err != nil {
		return err
	}
	if after, err := rescan(src, info); err != nil || fingerprint(after) != info.fp {
		return fmt.Errorf("地图来源在复制期间变了。请先关掉正在使用这张地图的程序，再重新检测")
	}
	if j.NewLevelSHA, err = fileSHAStrict(filepath.Join(stageRoot, filepath.FromSlash(level), "level.dat")); err != nil {
		return err
	}
	if j.NewLevelSHA == "" {
		return fmt.Errorf("暂存的新地图少了 level.dat")
	}
	if j.NewBytes, err = dirBytesStrict(stageRoot); err != nil {
		return fmt.Errorf("数不清暂存区的大小：%w", err)
	}
	dirs, err := stagedDirs(stageRoot, level, files)
	if err != nil {
		return err
	}
	rememberStagedDirs(stageRoot, dirs, j)
	for _, n := range dirs {
		there, err := present(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			return err
		}
		if there {
			return fmt.Errorf("新服务器的文件夹里已经有「%s」了", n)
		}
		j.NewIn = append(j.NewIn, Step{From: txRel(id) + "/" + stageSub + "/" + n, To: n})
	}
	if _, err := commitTx(dir, j, hardcoreProps(info.c)); err != nil {
		return err
	}
	t.Logf("地图已放进新服务器")
	if len(j.PropsAfter) > 0 {
		t.Logf("这是一张极限模式的地图：server.properties 里打开了极限模式（hardcore=true）")
	}
	return nil
}

// hardcoreProps 用极限模式的地图新建服务器时要写的设置（A53）：专用服务器按 server.properties 的 hardcore 开不开极限，
// 不看地图自己的标记，不写的话这张图在新服务器上就不是极限模式了。随换地图的那一步一起写（commitTx 的 props），出错一起退回。
func hardcoreProps(c *Candidate) map[string]string {
	if !c.Meta.Hardcore {
		return nil
	}
	return map[string]string{"hardcore": "true"}
}

// ---------- 恢复点、换回旧图、启动时恢复 ----------

// RestorePoint 一次导入留下的记录（界面「地图」页列出）。
type RestorePoint struct {
	ID          string    `json:"id"`
	State       string    `json:"state"`
	Created     time.Time `json:"created"`
	Source      string    `json:"source"`
	Candidate   string    `json:"candidate"`
	LevelName   string    `json:"levelName"`
	HasOld      bool      `json:"hasOld"`   // 恢复点里有导入前的世界（能换回）
	OldBytes    int64     `json:"oldBytes"` // 恢复点占的空间
	KeptBytes   int64     `json:"keptBytes"`
	StagedBytes int64     `json:"stagedBytes"` // data deliberately retained when cleanup cannot prove ownership
	Err         string    `json:"error,omitempty"`
	Stuck       []string  `json:"stuck,omitempty"`
	// CanReturn 现在能点「恢复导入前的地图」：恢复点里有旧世界，世界名和现在一样，
	// 并且是这个世界最近的一次导入（先换回最近的，才能再往前换；乱序换回会把中间那张图困在恢复点里）
	CanReturn bool `json:"canReturn"`
}

// WorldStatus 「地图」页要的东西。
type WorldStatus struct {
	LevelName string `json:"levelName"`
	Status    string `json:"status"`
	Busy      string `json:"busy,omitempty"`
	// Blocked 启动被封锁的原因（没走完、卡住或读不出来的记录），这时「重试恢复」才有用；
	// Busy 还包括正在换地图、正在复制这类一会儿就完的情况
	Blocked string         `json:"blocked,omitempty"`
	Points  []RestorePoint `json:"points"`
	Proxy   bool           `json:"proxy"`
	// Task 正在跑的换地图任务（导入或换回旧地图），别的设备打开也接得上进度（A53）。能不能取消要看是谁在问，
	// 所以 Status 不填，由操作层按调用方用 TaskOf 填上
	Task *WorldTask `json:"task,omitempty"`
}

// Status 一台服务器的世界状态和恢复点。
func (s *Service) Status(name string) (*WorldStatus, error) {
	i, err := s.M.Get(name)
	if err != nil {
		return nil, err
	}
	ws := &WorldStatus{LevelName: inst.LevelName(i.Dir), Status: i.Status(), Busy: s.M.WorldBusy(name), Points: []RestorePoint{},
		Proxy: mcsrc.KindOf(i.Core) == mcsrc.KindProxy, Blocked: s.M.WorldBlocked()[name]}
	s.mu.Lock()
	importing := s.importing[name]
	s.mu.Unlock()
	if ws.Busy == "" && importing {
		ws.Busy = "正在导入一张地图（还在复制，原来的世界没有动），等它做完"
	}
	good, bad := listJournals(i.Dir)
	latest := latestCommitted(good, ws.LevelName)
	sizes := s.pointSizes(i.Dir, good)
	for _, j := range good {
		rp := RestorePoint{ID: j.ID, State: j.State, Created: j.Created, Source: j.Source, Candidate: j.Candidate, LevelName: j.LevelName,
			Err: j.Err, Stuck: j.Stuck}
		sz := sizes[j.ID]
		rp.OldBytes, rp.KeptBytes, rp.StagedBytes = sz.old, sz.kept, sz.staged
		rp.HasOld = j.State == TxCommitted && len(j.OldOut) > 0 && rp.OldBytes > 0
		rp.CanReturn = rp.HasOld && j == latest
		ws.Points = append(ws.Points, rp)
	}
	// 读不出来的记录也列出来：它可能管着一份移到一半的世界，不能当它不存在
	for _, b := range bad {
		rp := RestorePoint{ID: b.id, State: TxUnreadable, Err: noPath(b.err), Stuck: []string{b.path(i.Dir)}}
		if !b.root {
			rp.OldBytes = countPointBytes(filepath.Join(b.path(i.Dir), oldSub)) // 读不出来的记录不缓存：每次都数
		}
		ws.Points = append(ws.Points, rp)
	}
	return ws, nil
}

// latestCommitted 这个世界名最近一次已提交的导入（只有它能换回）。js 新的在前。
func latestCommitted(js []*Journal, level string) *Journal {
	for _, j := range js {
		if j.State == TxCommitted && strings.EqualFold(j.LevelName, level) {
			return j
		}
	}
	return nil
}

type badJournal struct {
	id  string
	err error
	// root 为真时读不了的是放记录的文件夹本身，不是其中某一份记录（id 这时是那个文件夹的名字）
	root bool
}

// path 这份读不出来的记录在盘上的位置（给人看、让人去处理）。
func (b badJournal) path(dir string) string {
	if b.root {
		return filepath.Join(dir, filepath.FromSlash(inst.WorldTxDir))
	}
	return txAbs(dir, b.id)
}

// listJournals 一个实例的全部换地图记录（新的在前），以及读不出来的记录（文件坏了、内容对不上）。
// 没有 journal.json 的目录不算：记录是建暂存区之前头一个写下的，没有它就还没开始。
func listJournals(dir string) ([]*Journal, []badJournal) {
	ents, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(inst.WorldTxDir)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // 没有这个文件夹：从来没换过地图
	}
	if err != nil {
		// 文件夹在、却读不了：里面有什么不知道。按「有一份读不出来的记录」算，不能当成没有
		// （和 inst.PendingWorldTx 一个道理，2026-11-14 Codex 合并复审第 3 条）
		return nil, []badJournal{{id: filepath.Base(filepath.FromSlash(inst.WorldTxDir)), err: err, root: true}}
	}
	var out []*Journal
	var bad []badJournal
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		j, err := loadJournal(dir, e.Name())
		switch {
		case err == nil:
			out = append(out, j)
		case errors.Is(err, os.ErrNotExist):
		default:
			bad = append(bad, badJournal{id: e.Name(), err: err})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Created.After(out[b].Created) })
	sort.Slice(bad, func(a, b int) bool { return bad[a].id < bad[b].id })
	return out, bad
}

// Restore 换回导入前的地图，返回任务编号。导入以后服务器可能已经启动过、改写过导入的世界：那一份会留在旁边，不删。
func (s *Service) Restore(name, txID, confirm string) (string, error) {
	if confirm != "restore" {
		return "", fmt.Errorf("换回旧地图需要明确确认")
	}
	i, err := s.M.Get(name)
	if err != nil {
		return "", err
	}
	if why := s.M.WorldBusy(name); why != "" { // 正在换地图，或者有没走完的记录（封锁）：占位时还会再查一遍
		return "", errors.New(why)
	}
	j, err := loadJournal(i.Dir, txID)
	if err != nil {
		return "", fmt.Errorf("找不到这次导入的记录")
	}
	if err := restorable(i.Dir, j); err != nil {
		return "", err
	}
	t, _ := s.M.Tasks.New(fmt.Sprintf("把 %s 换回导入前的地图", name), []string{"占用这台服务器", "换回旧地图", "核对"})
	t.SetKind("world")
	t.SetInst(name)
	dropJob := s.addJob(name, t.ID(), jobRestore, whyRestoring)
	cleanup := func() { dropJob(); s.forgetSizes() } // 先收尾、后报结果，理由见 addJob
	go func() {
		defer cleanup()
		res, err := s.runRestore(t, i, txID)
		cleanup()
		if err != nil {
			t.Fail(err)
			return
		}
		t.Finish(res)
	}()
	return t.ID(), nil
}

// runRestore 换回旧地图的任务本身（Restore 在后台跑它），返回给人看的结果。占位在返回之前放掉。
func (s *Service) runRestore(t *tasks.Task, i *inst.Instance, txID string) (string, error) {
	name := i.Name
	t.StartStep(0)
	release, err := s.M.BeginWorldChangeInstance(i, "换回旧地图")
	if err != nil {
		return "", err
	}
	defer release()
	// 占上位以后再看一遍：等位的这段时间里，别的换回可能刚做完或者退回了
	j, err := loadJournal(i.Dir, txID)
	if err == nil {
		err = restorable(i.Dir, j)
	}
	if err != nil {
		s.M.WorldUnchanged(i) // 什么都没换：放掉占位时不清「现在的世界从哪份备份来」（A51）
		return "", err
	}
	t.StartStep(1)
	stuck, err := restoreTx(i.Dir, j)
	if err != nil {
		if stuck {
			s.M.SetWorldBlock(name, "换回旧地图没有完成，自动恢复也失败了，服务器已暂停启动。请到「世界与备份 → 换地图」里查看恢复步骤")
			return "", fmt.Errorf("恢复未完成，服务器已暂停启动：%v", err)
		}
		s.M.WorldUnchanged(i) // 没换成或者退回成功：现在的世界还是换回之前那个
		return "", fmt.Errorf("没能换回旧地图，导入的地图还在原位：%v", err)
	}
	t.StartStep(2)
	checked := "" // 只有导入时旧世界有 level.dat 才核对过
	if j.OldLevelSHA != "" {
		checked = "，旧地图的 level.dat 核对一致"
	}
	return fmt.Sprintf("「%s」已经换回导入前的地图%s。导入的那份（包括启动后的改动）留在旁边，确认不要了可以删掉", name, checked), nil
}

// restorable 这次导入现在能不能换回：已提交、导入前有旧世界、世界名没改过，并且是这个世界最近的一次导入。
func restorable(dir string, j *Journal) error {
	if j.State != TxCommitted {
		return fmt.Errorf("这次导入现在不能换回（状态：%s）", j.State)
	}
	if len(j.OldOut) == 0 {
		return fmt.Errorf("这次导入之前服务器还没有世界，没有可以换回的旧地图")
	}
	cur, err := inst.LevelNameStrict(dir)
	if err != nil {
		return fmt.Errorf("现在不能换回：%w", err)
	}
	if !strings.EqualFold(cur, j.LevelName) {
		return fmt.Errorf("导入以后 level-name 改过了（现在是 %s，导入时是 %s），没法自动换回。先把 level-name 改回去", cur, j.LevelName)
	}
	js, bad := listJournals(dir)
	// 这台服务器上只要还有没走完、卡住或者读不出来的换地图记录，就什么都不换回：那份记录管着的世界现在在哪、
	// 之后会被搬到哪还没定，这时候再动原位上的世界，等它恢复时会把搬错的东西当成自己的清掉。
	// 内存里的封锁标志也拦这件事（BeginWorldChange），这里按盘上的记录再看一遍，不只靠那个标志
	if len(bad) > 0 {
		return fmt.Errorf("这台服务器有换地图的记录读不出来，现在不能换回。请先到「世界与备份 → 换地图」里按提示处理")
	}
	for _, o := range js {
		switch o.State {
		case TxCommitted, TxRolledBack, TxRestored, TxStaging, TxStaged:
		default:
			return fmt.Errorf("这台服务器有一次换地图还没走完（状态：%s），现在不能换回。请先到「世界与备份 → 换地图」里点「重试恢复」", o.State)
		}
	}
	if l := latestCommitted(js, j.LevelName); l == nil || l.ID != j.ID {
		return fmt.Errorf("这之后又导入过别的地图。请先换回最近那一次导入前的地图，再往前换")
	}
	return nil
}

// DeletePoint 删掉一次导入留下的东西（恢复点、换回时留在旁边的世界）。删了就不能再换回。
func (s *Service) DeletePoint(name, txID, confirm string) error {
	if confirm != "delete" {
		return fmt.Errorf("删除恢复点需要明确确认")
	}
	i, err := s.M.Get(name)
	if err != nil {
		return err
	}
	if why := s.M.WorldBusy(name); why != "" {
		return errors.New(why)
	}
	j, err := loadJournal(i.Dir, txID)
	if err != nil {
		return fmt.Errorf("找不到这次导入的记录")
	}
	switch j.State {
	case TxCommitted, TxRolledBack, TxRestored:
	default:
		return fmt.Errorf("这次导入还没处理完（状态：%s），现在不能删", j.State)
	}
	release, err := s.M.BeginWorldChangeInstance(i, "删除恢复点")
	if err != nil {
		return err
	}
	defer release()
	defer s.forgetSizes()
	// 占上位以后重新读一遍再删：等位的这段时间里，换回可能刚好在这份记录上失败了（状态已经不是「已提交」），
	// 这时候它的文件夹里放着要靠它救回来的世界，不能照着占位之前的判断删掉
	j, err = loadJournal(i.Dir, txID)
	if err != nil {
		return fmt.Errorf("找不到这次导入的记录")
	}
	switch j.State {
	case TxCommitted, TxRolledBack, TxRestored:
	default:
		return fmt.Errorf("这次导入还没处理完（状态：%s），现在不能删", j.State)
	}
	return os.RemoveAll(txAbs(i.Dir, txID))
}

// RecoverAll 程序启动时调（在任何导入开始之前）：处理每台服务器没走完的换地图记录，处理好了解除启动封锁；
// 暂存到一半就退出的（没碰目标世界，也没封锁启动），顺手把暂存区清掉。
func (s *Service) RecoverAll() {
	s.clearUploads()
	go func() { // 之后定时清一遍：以前只在有人检测时才清，关掉页面以后过期的上传文件一直留着
		for range time.Tick(sweepEvery) {
			s.sweep()
		}
	}()
	blocked := s.M.WorldBlocked()
	for _, i := range s.M.List() {
		_, isBlocked := blocked[i.Name]
		s.recoverInstance(i, isBlocked)
	}
}

// recoverInstance 处理一台服务器的记录。withCommit 为假时只清暂存到一半的（这台没有封锁，说明没有切换到一半的）。
func (s *Service) recoverInstance(i *inst.Instance, withCommit bool) {
	defer s.forgetSizes() // 退回以后还会删暂存区：记录落盘以后大小才定下来
	ok := true
	js, bad := listJournals(i.Dir)
	for _, b := range bad {
		i.Console.Append("[MineDeck] 有一份换地图的记录读不出来（" + b.err.Error() + "），为了不在半成品的世界上启动，服务器已暂停启动。所有文件都还在：" + txAbs(i.Dir, b.id))
	}
	for _, j := range js {
		switch j.State {
		case TxCommitted, TxRolledBack, TxRestored:
			continue
		case TxStaging, TxStaged:
			if s.isActive(txAbs(i.Dir, j.ID)) { // 正在进行的导入（重试恢复时可能碰上），不是上次留下的
				continue
			}
		default:
			if !withCommit {
				continue
			}
		}
		if err := recoverTx(i.Dir, j); err != nil || j.State == TxStuck {
			ok = false
			i.Console.Append("[MineDeck] 上次换地图没有完成，自动恢复失败：" + errString(err) + "。服务器已暂停启动，所有文件都还在：" + txAbs(i.Dir, j.ID))
			continue
		}
		if j.State == TxRolledBack && withCommit {
			i.Console.Append("[MineDeck] 上次换地图没有完成，已经恢复到之前的世界")
		}
	}
	switch {
	case len(bad) > 0:
		// 读不出来的记录不管写着什么状态都封锁（状态本身不可信）：加载实例时的检查只看得出一部分坏法，
		// 步骤里的路径对不上这类要到这里才查得出来，所以没封锁的实例（withCommit 为假）也要在这里封上
		s.M.SetWorldBlock(i.Name, inst.WorldTxUnreadable)
	case !withCommit:
	case !ok:
		s.M.SetWorldBlock(i.Name, "上次换地图没能自动恢复，服务器已暂停启动。请到「世界与备份 → 换地图」里查看恢复步骤")
	default:
		// 处理完再按盘上的记录看一遍（和加载实例时设封锁的是同一个判断）：还没走完的还在，就不解除
		s.M.SetWorldBlock(i.Name, inst.PendingWorldTx(i.Dir))
	}
}

// Retry 对卡住的记录再试一次自动恢复（界面「重试恢复」）。只处理这一台：别的服务器上可能正有导入在暂存。
func (s *Service) Retry(name string) error {
	i, err := s.M.Get(name)
	if err != nil {
		return err
	}
	if i.Status() != "stopped" {
		return fmt.Errorf("请先停止服务器")
	}
	release, err := s.M.BeginWorldRecovery(name, "恢复地图") // 被封锁的服务器正是要恢复的：只有这条路能在封锁时占位
	if err != nil {
		return err
	}
	// 占的位只包住恢复这一步，中途出了意外（panic）也放得掉。下面的 WorldBusy 要看的是封锁还在不在，
	// 所以必须在查之前放掉，不能拖到函数返回
	func() {
		defer release()
		s.recoverInstance(i, true)
	}()
	if why := s.M.WorldBusy(name); why != "" {
		return errors.New(why)
	}
	return nil
}

func errString(err error) string {
	if err == nil {
		return "状态异常"
	}
	return err.Error()
}

// sweepEvery 多久清一遍过期的检测结果和上传文件。
const sweepEvery = 30 * time.Minute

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
