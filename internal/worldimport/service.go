package worldimport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/serverprops"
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

// DiscardUploads 登录失效时释放这次登录上传的地图。和手动放弃检测一样，已开始的任务仍可用到结束。
func (s *Service) DiscardUploads(owner string) {
	s.mu.Lock()
	var ids []string
	for id, r := range s.scans {
		if r.Owner == owner && r.Source.Uploaded && !r.dropped {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.Discard(owner, id)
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
		t.Props = serverprops.JavaProps(b)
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

func errString(err error) string {
	if err == nil {
		return "状态异常"
	}
	return err.Error()
}

// sweepEvery 多久清一遍过期的检测结果和上传文件。
const sweepEvery = 30 * time.Minute
