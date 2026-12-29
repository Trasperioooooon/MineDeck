package toolbox

// 整合包转服务端包（工具箱第三个工具）：会话、后台任务、缓存和产物的规矩。
// 转换本身在 internal/serverpack，模组分类在 internal/sidecheck，设计说明见 docs/计划/2026-12-05-工具箱-整合包转服务端包.md。
//
// 一个会话对应一次转换，文件都在 <cache>/toolbox/serverpack/work/<会话>/ 下：session.json、工作区 stage/、
// 生成的 serverpack.zip、验证日志 verify.log。分析、开服验证、生成三件事走后台任务（kind serverpack），同一时间只做一件。

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/clientpack"
	"minedeck/internal/diag"
	"minedeck/internal/diskguard"
	"minedeck/internal/errhint"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
	"minedeck/internal/modpack"
	"minedeck/internal/serverpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/sidecheck"
	"minedeck/internal/tasks"
	"minedeck/internal/tmpsweep"
	"minedeck/internal/winname"
	"minedeck/internal/zipguard"
)

const (
	spKeepSessions = 2                // 留几个会话（正在用的和上一个）
	spMaxAge       = 24 * time.Hour   // 程序启动时删多久以前的会话和上传
	spJarCacheMax  = int64(4) << 30   // 模组下载缓存修剪到多大
	spVerifyExtra  = int64(2) << 30   // 开服验证在产物之外大约还要多少（核心和依赖库约 1 GiB，世界和日志约 1 GiB）
	spLogKeep      = 4000             // 验证日志留多少行
	spLogShow      = 400              // 接口里带最后多少行
	spTaskKind     = "serverpack"     // 任务页按它换说法
	spZipName      = "serverpack.zip" // 会话里产物的文件名
	spSessionFile  = "session.json"   // 会话记录
	spVerifyLog    = "verify.log"     // 最近一次验证的日志
	spDefaultXmxMB = 4096             // 验证默认内存
	spDefaultWait  = 10 * time.Minute // 验证默认等多久
)

// 测试里换掉的几样（真的要联网、要跑 Java）。
type spHooks struct {
	fetch       serverpack.FetchFunc
	resolveCF   serverpack.ResolveCFFunc
	installCore func(ctx context.Context, t *tasks.Task, spec inst.CoreSpec, dir string) (inst.CoreInstall, error)
	boot        func(ctx context.Context, opt serverpack.BootOptions) (serverpack.BootResult, error)
	diskFree    func(path string) (int64, error)
	hostPublic  func(host string) bool
}

// SPMod 预览里的一个模组。
type SPMod struct {
	Loader     string          `json:"loader,omitempty"`
	Env        string          `json:"environment,omitempty"`
	Java       int             `json:"java,omitempty"`
	Deps       []modinfo.Dep   `json:"dependencies,omitempty"`
	Also       []string        `json:"also,omitempty"`
	File       string          `json:"file"`
	ID         string          `json:"id,omitempty"`
	Name       string          `json:"name,omitempty"`
	Version    string          `json:"version,omitempty"`
	Size       int64           `json:"size"`
	Group      sidecheck.Group `json:"group"`             // server、client、unsure
	Disable    bool            `json:"disable"`           // 按分类默认禁用
	Reasons    []string        `json:"reasons,omitempty"` // 中文理由
	Layer      string          `json:"layer,omitempty"`
	Confidence string          `json:"confidence,omitempty"`
	Risk       []string        `json:"risk,omitempty"` // 没加保护的客户端引用（拿不准时给人看的证据，最多 8 条）
}

// SPVerify 最近一次开服验证的结果。
type SPVerify struct {
	At            time.Time          `json:"at"`
	PlanKey       string             `json:"planKey"`       // 验证时的处置和选项的指纹（见 planKey；界面比的是下面两项）
	DisabledFiles []string           `json:"disabledFiles"` // 验证时禁用的模组（界面拿它和现在的选择比）
	Options       serverpack.Options `json:"options"`
	Passed        bool               `json:"passed"`
	Title         string             `json:"title"`
	Reason        string             `json:"reason,omitempty"`
	Findings      []diag.Finding     `json:"findings,omitempty"`
	Benign        []string           `json:"benign,omitempty"`
	Crash         string             `json:"crash,omitempty"`
	TookSec       int                `json:"tookSec"`
	Log           []string           `json:"log,omitempty"` // 最后几行（接口里只带 spLogShow 行，全部在 verify.log）
	LogLines      int                `json:"logLines"`
	Leftover      string             `json:"leftover,omitempty"` // 临时文件夹没删掉时的原因
	// Error 没跑完（找端口、装核心、放文件、改配置、起进程时出错）时的原始报错：有它时这条不算验证过（界面照旧是「开始验证」），
	// 页面上只说 Title、Reason，原文收进「复制报错信息」。
	Error string `json:"error,omitempty"`
}

// SPBuild 最近一次生成的结果。
type SPBuild struct {
	At            time.Time          `json:"at"`
	PlanKey       string             `json:"planKey"`
	DisabledFiles []string           `json:"disabledFiles"`
	Options       serverpack.Options `json:"options"`
	FileName      string             `json:"fileName"`
	Size          int64              `json:"size"`
	SHA1          string             `json:"sha1"`
	Disabled      int                `json:"disabled"`
	Kept          int                `json:"kept"`
	Removed       int                `json:"removed"`
	Level         string             `json:"level,omitempty"`
}

// spSession 一次转换（存进 session.json）。
type spSession struct {
	Candidates []clientpack.Candidate  `json:"candidates,omitempty"`
	ID         string                  `json:"id"`
	Created    time.Time               `json:"created"`
	Source     string                  `json:"source"` // upload、file、folder
	FileName   string                  `json:"fileName,omitempty"`
	Info       serverpack.PackInfo     `json:"info"`
	State      string                  `json:"state"` // analyzing、ready（分析没做完的会话直接删掉，信任站点后的重新分析没做完退回 ready）
	Mods       []SPMod                 `json:"mods"`
	Scan       *serverpack.Scan        `json:"scan,omitempty"`
	Missing    []serverpack.Missing    `json:"missing,omitempty"`
	Skipped    []string                `json:"skipped,omitempty"` // 复制或解压时跳过的文件和文件夹
	Warnings   []sidecheck.PackWarning `json:"warnings,omitempty"`
	Verify     *SPVerify               `json:"verify,omitempty"`
	Build      *SPBuild                `json:"build,omitempty"`
	SourcePath string                  `json:"sourcePath,omitempty"` // 整合包压缩包在哪（信任站点后重新分析用；接口里不给）
	TrustHosts []string                `json:"trustHosts,omitempty"` // 这次转换里用户信任的站点（下好了文件的，分析做完记进全局）
	TaskID     string                  `json:"taskId,omitempty"`     // 最近一次的后台任务（重启后任务就没了）
	Busy       string                  `json:"busy,omitempty"`       // 正在做的：analyze、verify、build
}

// SPView 接口返回的会话状态。
type SPView struct {
	CanCheck bool `json:"canCheck"`
	*spSession
	PrevDisabled int      `json:"prevDisabled"` // 整合包里本来就禁用的
	StageBytes   int64    `json:"stageBytes"`   // 按默认处置算的产物大小（未压缩）
	VerifyNeed   int64    `json:"verifyNeed"`   // 开服验证大约要占多少磁盘
	CacheFree    int64    `json:"cacheFree"`    // 缓存所在磁盘还剩多少（查不到是 -1）
	DefaultKey   string   `json:"defaultKey"`   // 按默认处置和选项的 planKey
	PendingHosts []string `json:"pendingHosts"` // 没下载的文件里，下载地址不在内置名单里的站点（可以信任后重新下载）
}

// SPAnalyzeReq 开始分析。
type SPAnalyzeReq struct {
	fromImport bool
	Source     string `json:"source"` // upload、file、folder
	File       string `json:"file"`   // upload：网页层收下的暂存文件
	Path       string `json:"path"`   // file、folder：本机路径（只限本机，由操作层查）
	FileName   string `json:"fileName"`
}

// SPStart 开始了一个后台任务。
type SPStart struct {
	Session string `json:"session"`
	TaskID  string `json:"taskId"`
}

// SPPlanReq 验证和生成时带的处置和选项。
type SPPlanReq struct {
	Session string              `json:"session"`
	Choices map[string]bool     `json:"choices"` // 模组文件名 → 是否禁用；没给的按默认
	Options *serverpack.Options `json:"options"` // 没给按默认（三项都开）
}

// SPVerifyReq 开服验证。
type SPVerifyReq struct {
	SPPlanReq
	EULA       bool `json:"eula"`
	XmxMB      int  `json:"xmxMb"`
	TimeoutMin int  `json:"timeoutMin"`
}

// SPSaveReq 存进本机文件夹。
type SPSaveReq struct {
	Session string `json:"session"`
	DestDir string `json:"destDir"`
	Form    string `json:"form"` // zip（默认）、folder
}

func (s *Service) spRoot() string      { return filepath.Join(s.cacheDir, "serverpack") }
func (s *Service) spWork() string      { return filepath.Join(s.spRoot(), "work") }
func (s *Service) spVerifyDir() string { return filepath.Join(s.spRoot(), "verify") }
func (s *Service) spJars() string      { return filepath.Join(s.spRoot(), "jars") }

// ServerPackUploadDir 网页层收上传整合包的暂存文件夹；操作层只认落在这里的普通文件。
func (s *Service) ServerPackUploadDir() string { return filepath.Join(s.spRoot(), "upload") }

func (s *Service) spTasks() *tasks.Manager {
	if s.tasks != nil {
		return s.tasks
	}
	if s.mgr != nil && s.mgr.Tasks != nil {
		return s.mgr.Tasks
	}
	s.tasks = tasks.NewManager()
	return s.tasks
}

func validSessionID(id string) bool { return validDownloadID(id) }

// spInit 程序启动时：删验证留下的临时文件夹、过期的会话和上传，接上还在的会话。
func (s *Service) spInit() {
	if s.cacheDir == "" {
		return
	}
	_ = os.RemoveAll(s.spVerifyDir())
	cutoff := time.Now().Add(-spMaxAge)
	if ents, err := os.ReadDir(s.ServerPackUploadDir()); err == nil {
		for _, e := range ents {
			if st, err := e.Info(); err == nil && st.ModTime().Before(cutoff) {
				_ = os.RemoveAll(filepath.Join(s.ServerPackUploadDir(), e.Name()))
			}
		}
	}
	ents, err := os.ReadDir(s.spWork())
	if err != nil {
		return
	}
	for _, e := range ents {
		dir := filepath.Join(s.spWork(), e.Name())
		b, err := os.ReadFile(filepath.Join(dir, spSessionFile))
		var ss spSession
		if !e.IsDir() || !validSessionID(e.Name()) || err != nil || json.Unmarshal(b, &ss) != nil || ss.ID != e.Name() ||
			ss.Created.Before(cutoff) || ss.State != "ready" {
			_ = os.RemoveAll(dir)
			continue
		}
		ss.Busy, ss.TaskID = "", ""
		sweepStage(dir)
		s.spSessions[ss.ID] = &ss
	}
}

// 工作区：分析先摆进旁边的 stage.new，提交时才换成 stage（旧的先挪成 stage.old，提交以后删）。
// 重新分析（信任站点以后）没做完时第一轮的 stage 原样在；做到一半关掉程序，磁盘上的会话记录也还是第一轮的。
const (
	spStage    = "stage"
	spStageNew = "stage.new"
	spStageOld = "stage.old"
)

// swapStage 提交时把旁边摆好的 stage.new 换成 stage；第二步挪不过去时把旧的挪回来。
func swapStage(dir string) error {
	cur, next, old := filepath.Join(dir, spStage), filepath.Join(dir, spStageNew), filepath.Join(dir, spStageOld)
	_ = os.RemoveAll(old)
	hadOld := false
	if _, err := os.Lstat(cur); err == nil {
		if err := os.Rename(cur, old); err != nil {
			return fmt.Errorf("整理工作区失败：%w", err)
		}
		hadOld = true
	}
	if err := os.Rename(next, cur); err != nil {
		if hadOld {
			_ = os.Rename(old, cur)
		}
		return fmt.Errorf("整理工作区失败：%w", err)
	}
	return nil
}

// sweepStage 程序启动时：上次没提交的 stage.new 扔掉；提交时两次改名之间关了程序的，把旧的挪回来。
func sweepStage(dir string) {
	if _, err := os.Lstat(filepath.Join(dir, spStage)); err != nil {
		_ = os.Rename(filepath.Join(dir, spStageOld), filepath.Join(dir, spStage))
	}
	_ = os.RemoveAll(filepath.Join(dir, spStageNew))
	_ = os.RemoveAll(filepath.Join(dir, spStageOld))
}

func (s *Service) spSave(ss *spSession) error {
	b, err := json.MarshalIndent(ss, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(s.spWork(), ss.ID, spSessionFile), b, 0o644)
}

// spGet 按编号取会话（复制一份，调用方不能改）；找不到 404。
func (s *Service) spGet(id string) (*spSession, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !validSessionID(id) {
		return nil, ErrNotFound("转换编号不对")
	}
	s.spMu.Lock()
	defer s.spMu.Unlock()
	ss, ok := s.spSessions[id]
	if !ok {
		return nil, ErrNotFound("这次转换已经过期或被放弃了，请重新选择整合包")
	}
	cp := *ss
	return &cp, nil
}

// spBegin 占住「正在做」：同一时间只做一件（分析、验证、生成），局域网里有人连点也不会同时占几份磁盘。
func (s *Service) spBegin(id, what string) error {
	s.spMu.Lock()
	defer s.spMu.Unlock()
	for _, o := range s.spSessions {
		if o.Busy != "" {
			return &Error{Code: 409, Err: errors.New("工具箱正在转换另一个整合包，等它做完再试")}
		}
	}
	if ss, ok := s.spSessions[id]; ok {
		ss.Busy = what
	}
	return nil
}

func (s *Service) spUpdate(id string, fn func(ss *spSession)) {
	s.spMu.Lock()
	ss, ok := s.spSessions[id]
	if ok {
		fn(ss)
	}
	var cp spSession
	if ok {
		cp = *ss
	}
	s.spMu.Unlock()
	if ok && cp.State != "analyzing" {
		_ = s.spSave(&cp)
	}
}

// ---------- 分析 ----------

// AnalyzeServerPack 开始一次转换：建会话、起后台任务（读整合包、下载、分类、净化预览）。
// file 和 folder 两种来源读的是本机任意路径，由操作层先查只限本机；upload 只认暂存文件夹里的普通文件。
func (s *Service) AnalyzeServerPack(req SPAnalyzeReq) (SPStart, error) {
	if s.cacheDir == "" {
		return SPStart{}, errors.New("没有缓存文件夹")
	}
	src := strings.TrimSpace(req.Source)
	var packPath string
	var source *serverpack.ClientSource
	var candidates []clientpack.Candidate
	var pack *modpack.Pack
	var info serverpack.PackInfo
	var err error
	switch src {
	case "upload":
		clean := filepath.Clean(req.File)
		if !req.fromImport && filepath.Dir(clean) != filepath.Clean(s.ServerPackUploadDir()) {
			return SPStart{}, ErrBadRequest("上传的整合包不在暂存文件夹里")
		}
		if st, err := os.Lstat(clean); err != nil || !st.Mode().IsRegular() {
			return SPStart{}, ErrBadRequest("找不到刚才上传的整合包，请重新选择")
		}
		packPath = clean
	case "file":
		p := strings.TrimSpace(req.Path)
		if !filepath.IsAbs(p) {
			return SPStart{}, ErrBadRequest("请选择整合包文件")
		}
		if st, err := os.Stat(p); err != nil || !clientpack.FileLike(st.Mode()) {
			return SPStart{}, ErrBadRequest("找不到这个整合包文件")
		}
		packPath = p
	case "folder":
		p := strings.TrimSpace(req.Path)
		if !filepath.IsAbs(p) {
			return SPStart{}, ErrBadRequest("请选择游戏文件夹")
		}
		packPath = p
	default:
		return SPStart{}, ErrBadRequest("来源只能是上传的文件、本机的整合包文件或游戏文件夹")
	}
	folder := src == "folder"
	if !folder {
		pack, info, err = serverpack.InspectPack(packPath)
		if src == "upload" && !req.fromImport && modpack.MayBeClient(err) {
			ok, e := modpack.UnwrapLauncher(packPath)
			if e != nil {
				return SPStart{}, ErrBadRequest(e.Error())
			}
			if ok {
				pack, info, err = serverpack.InspectPack(packPath)
			}
		}
	}
	if folder || modpack.MayBeClient(err) {
		prior := err
		candidates, err = clientpack.Discover(context.Background(), packPath, folder)
		if errors.Is(err, clientpack.ErrNoClient) && prior != nil {
			err = prior
		}
		if err == nil {
			for i := range candidates {
				if candidates[i].Name == strings.TrimSuffix(filepath.Base(packPath), filepath.Ext(packPath)) && req.FileName != "" {
					candidates[i].Name = modpack.DisplayNameFromUpload(req.FileName)
				}
			}
			if len(candidates) == 1 {
				c := candidates[0]
				info, err = serverpack.ClientInfo(c, folder)
				if err == nil {
					source = &serverpack.ClientSource{Path: packPath, Folder: folder, Candidate: c}
					candidates = nil
				} else if c.Conflict == "" && (c.Core == "" || c.Core == "forge" || c.Core == "neoforge" || c.Core == "fabric") && (c.Core == "" || c.MC == "" || c.Loader == "") {
					err = nil
				}
			}
		}
	}
	if err != nil {
		return SPStart{}, &Error{Code: 400, Err: err}
	}
	id, err := newDownloadID()
	if err != nil {
		return SPStart{}, err
	}
	if err := s.spBegin("", ""); err != nil { // 先看一眼，省得白挪文件；真正占住在下面登记会话时
		return SPStart{}, err
	}
	dir := filepath.Join(s.spWork(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return SPStart{}, err
	}
	if src == "upload" { // 挪进会话文件夹，会话删了它跟着没；网页层在这之后会删暂存文件，挪不走就不开始
		moved := filepath.Join(dir, "source.zip")
		if err := os.Rename(packPath, moved); err != nil {
			_ = os.RemoveAll(dir)
			return SPStart{}, fmt.Errorf("整理上传的整合包失败：%w", err)
		}
		packPath = moved
		if pack != nil {
			pack.ZipPath = moved
		}
		if source != nil {
			source.Path = moved
		}
	}
	name := info.Name
	if name == "" {
		name = strings.TrimSpace(req.FileName)
	}
	if name == "" {
		name = "整合包"
	}
	info.Name = name
	ss := &spSession{ID: id, Created: time.Now(), Source: src, FileName: filepath.Base(strings.TrimSpace(req.FileName)), Info: info, State: "analyzing", Mods: []SPMod{}, Busy: "analyze", SourcePath: packPath}
	if src == "folder" {
		ss.FileName = filepath.Base(packPath)
	}
	if len(candidates) > 0 {
		ss.Busy, ss.State, ss.Candidates = "", "select", candidates
		s.spMu.Lock()
		s.spSessions[id] = ss
		s.spMu.Unlock()
		s.spPrune(id)
		return SPStart{Session: id}, nil
	}
	return s.startAnalysis(ss, pack, source, false)
}

func (s *Service) startAnalysis(ss *spSession, pack *modpack.Pack, source *serverpack.ClientSource, selecting bool) (SPStart, error) {
	id, src, info := ss.ID, ss.Source, ss.Info
	dir := filepath.Join(s.spWork(), id)
	ss.State, ss.Busy = "analyzing", "analyze"
	steps := []string{"读取整合包", "下载整合包里的文件", "分析模组", "整理文件"}
	if src == "folder" {
		steps[0], steps[1] = "读取游戏文件夹", "复制游戏文件夹"
	}
	t, ctx := s.spTasks().New(fmt.Sprintf("转换整合包 %s（%s %s）", info.Name, info.Core, info.MC), steps)
	t.EnableCancel()
	t.SetKind(spTaskKind)
	ss.TaskID = t.ID()
	s.spMu.Lock()
	if old := s.spSessions[id]; selecting && (old == nil || old.State != "select") {
		s.spMu.Unlock()
		t.Fail(errors.New("版本选择已过期"))
		return SPStart{}, ErrBadRequest("版本选择已过期")
	}
	for _, o := range s.spSessions {
		if o.Busy != "" {
			s.spMu.Unlock()
			t.Fail(errors.New("工具箱正在转换另一个整合包"))
			if !selecting {
				_ = os.RemoveAll(dir)
			}
			return SPStart{}, &Error{Code: 409, Err: errors.New("工具箱正在转换另一个整合包，等它做完再试")}
		}
	}
	s.spSessions[id] = ss
	s.spMu.Unlock()
	s.spPrune(id)
	go func() {
		err := s.runAnalyze(ctx, t, id, pack, source, info, nil, "")
		if err != nil {
			s.spMu.Lock()
			delete(s.spSessions, id)
			s.spMu.Unlock()
			_ = os.RemoveAll(dir)
			if ctx.Err() != nil && t.Cancelled() {
				t.EndCancelled(errors.New("已取消转换，没有留下文件"))
				return
			}
			t.Fail(err)
			return
		}
		t.Finish(id)
	}()
	return SPStart{Session: id, TaskID: t.ID()}, nil
}

// spPrune 只留最近 spKeepSessions 个会话（keep 那个总是留着），多的连文件一起删；顺便把下载缓存修剪到上限。
func (s *Service) spPrune(keep string) {
	s.spMu.Lock()
	var list []*spSession
	for _, ss := range s.spSessions {
		list = append(list, ss)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	var drop []string
	n := 0
	for _, ss := range list {
		if ss.ID == keep || ss.Busy != "" {
			continue
		}
		n++
		if n >= spKeepSessions {
			drop = append(drop, ss.ID)
			delete(s.spSessions, ss.ID)
		}
	}
	s.spMu.Unlock()
	for _, id := range drop {
		_ = os.RemoveAll(filepath.Join(s.spWork(), id))
	}
	trimJarCache(s.spJars(), spJarCacheMax)
}

// trimJarCache 下载缓存超过 max 时从最久没用的删（命中时会更新修改时间）。
func trimJarCache(dir string, max int64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type f struct {
		p  string
		n  int64
		at time.Time
	}
	var fs []f
	var total int64
	for _, e := range ents {
		if st, err := e.Info(); err == nil && st.Mode().IsRegular() {
			fs = append(fs, f{filepath.Join(dir, e.Name()), st.Size(), st.ModTime()})
			total += st.Size()
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].at.Before(fs[j].at) })
	for _, x := range fs {
		if total <= max {
			return
		}
		if os.Remove(x.p) == nil {
			total -= x.n
		}
	}
}

// runAnalyze 读整合包、下载、分类、看要去掉的东西。摆在旁边的 stage.new 里，提交时才换成 stage，同时换上新的处置清单、
// 作废之前的验证和生成（删掉旧产物）；出错、取消都在提交之前返回，会话和 stage 还是原来的（重新分析时就是第一轮的结果）。
func (s *Service) runAnalyze(ctx context.Context, t *tasks.Task, id string, pack *modpack.Pack, source *serverpack.ClientSource, info serverpack.PackInfo, trust []string, localMods string) error {
	dir := filepath.Join(s.spWork(), id)
	stage := filepath.Join(dir, spStageNew)
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	t.StartStep(0)
	t.Logf("%s：Minecraft %s · %s %s", info.Name, info.MC, info.Core, info.Loader)
	t.StartStep(1)
	progress := tasks.Progress{Kind: "other", ItemID: "extractClient"}
	if pack != nil {
		progress = tasks.Progress{Kind: "download", ItemID: "pack"}
	}
	opt := serverpack.StageOptions{
		Fetch: s.hooks.fetch, ResolveCF: s.hooks.resolveCF, CFKey: app.CFKey(), JarCache: s.spJars(),
		Progress: func(label string, done, total int64) { t.ProgressWith(label, progress)(done, total) },
		Logf:     t.Logf,
		Trusted:  trustedFunc(trust),
	}
	// 这次转换里用户信任的站点，真的下好了（校验也过了）一个文件的，分析做完以后记进全局（同导入整合包，作者 12-05 定的第 6 条）。
	// 点了信任、却一个文件都没下成的站点不记，下次照样要确认。
	var okMu sync.Mutex
	okHosts := map[string]bool{}
	if len(trust) > 0 {
		opt.Fetched = func(f modpack.File) {
			for _, h := range modpack.HostOf(f.URLs) {
				if slices.Contains(trust, h) {
					okMu.Lock()
					okHosts[h] = true
					okMu.Unlock()
				}
			}
		}
	}
	if opt.Fetch == nil { // 这一次分析整批共用一个下载客户端，测速、换线路写进这次的任务（同导入整合包）
		opt.Fetch = inst.ModpackFetcher(t)
	}
	if opt.ResolveCF == nil {
		opt.ResolveCF = modpack.ResolveCF
	}
	var missing []serverpack.Missing
	var skipped []string
	var err error
	if pack != nil {
		if err := os.MkdirAll(s.spJars(), 0o755); err != nil {
			return err
		}
		opt.OnSkip = func(rel string) {
			if len(skipped) < 256 {
				skipped = append(skipped, rel)
			}
		}
		missing, err = serverpack.StagePack(ctx, pack, stage, opt)
		sort.Strings(skipped)
		if err == nil && (localMods != "" || len(trust) > 0) {
			opt.PriorMods = filepath.Join(dir, spStage, "mods")
			missing, err = serverpack.Supplement(ctx, missing, localMods, stage, opt)
		}
	} else {
		skipped, err = serverpack.StageClient(ctx, *source, stage, opt)
	}
	if err != nil {
		return err
	}
	for _, m := range missing {
		if !m.Client {
			t.Logf("没有下载：%s（%s）", m.Path, m.Reason)
		}
	}
	t.StartStep(2)
	t.Logf("分析 mods 里的模组：声明、名单、class 和 mixin、依赖关系")
	rep, err := sidecheck.AnalyzeDir(ctx, filepath.Join(stage, "mods"), sidecheck.AnalyzeOptions{
		Loader: string(info.Core), LegacyForge: info.Core == mcsrc.CoreForge && clientpack.LegacyMods(info.MC),
	})
	if err != nil {
		return err
	}
	var mods []SPMod
	counts := map[sidecheck.Group]int{}
	for _, r := range rep.Mods {
		if r.Meta.Disabled {
			continue // 整合包里本来就禁用的：照原样带着，不列进三栏
		}
		m := SPMod{Loader: r.Meta.Loader, Env: r.Meta.Env, Deps: r.Meta.Deps, Also: r.Meta.Also, Java: modinfo.JavaMajorOf(modinfo.Mod{Deps: r.Meta.Deps}), File: r.Meta.File, ID: r.Meta.ID, Name: r.Meta.Name, Version: r.Meta.Version, Size: r.Meta.Size,
			Group: r.Group(), Disable: r.DefaultDisable(), Reasons: r.Reasons, Layer: string(r.Layer), Confidence: r.Confidence}
		if r.Meta.Err != "" {
			m.Reasons = append([]string{r.Meta.Err}, m.Reasons...)
		}
		if len(r.SidednessEvidence) > 0 {
			m.Risk = r.SidednessEvidence[:min(8, len(r.SidednessEvidence))]
		}
		counts[m.Group]++
		mods = append(mods, m)
	}
	t.Logf("服务端也要的 %d 个，只给客户端的 %d 个，拿不准的 %d 个", counts[sidecheck.GroupServer], counts[sidecheck.GroupClient], counts[sidecheck.GroupUnsure])
	t.StartStep(3)
	sc, err := serverpack.ScanStage(ctx, stage)
	if err != nil {
		return err
	}
	if len(mods) == 0 && len(missing) == 0 {
		return &Error{Code: 400, Err: errors.New("整合包里没有模组，不需要转换")}
	}
	if !t.BeginCommit() {
		return context.Canceled
	}
	if err := swapStage(dir); err != nil {
		return err
	}
	s.spUpdate(id, func(ss *spSession) {
		ss.State, ss.Mods, ss.Scan, ss.Missing, ss.Skipped, ss.Warnings, ss.Busy = "ready", mods, sc, missing, skipped, rep.Warnings, ""
		ss.TrustHosts, ss.Verify, ss.Build = trust, nil, nil
	})
	_ = os.RemoveAll(filepath.Join(dir, spStageOld))
	_ = os.Remove(filepath.Join(dir, spZipName))
	known := app.TrustedHostFunc(app.TrustScopeModpack)
	for _, h := range trust {
		if okHosts[h] && !known(h) {
			app.TrustHost(h, app.TrustScopeModpack)
			t.Logf("已把 %s 记进信任的下载站点（设置 → 下载里可以移除）", h)
		}
	}
	t.Logf("分析完成 ✔ 在工具箱里看分类、改选项，然后开服验证或生成服务端包")
	return nil
}

// trustedFunc 全局信任过的站点，加上这次转换里用户信任的。
func trustedFunc(extra []string) func(string) bool {
	global := app.TrustedHostFunc(app.TrustScopeModpack)
	return func(h string) bool { return slices.Contains(extra, h) || global(h) }
}

// pendingHosts 没下载的文件里，下载地址不在内置名单里的站点（去重、排序）。
func pendingHosts(ss *spSession) []string {
	out := []string{}
	for _, m := range ss.Missing {
		if m.Host != "" && !slices.Contains(out, m.Host) {
			out = append(out, m.Host)
		}
	}
	sort.Strings(out)
	return out
}

// TrustServerPackHosts 信任这次转换里没下载的站点，重新下载、重新分析（做完以后处置和验证、生成的结果都从头来）。
// 站点要在没下载的文件里出现过，而且是公网地址（同导入整合包的信任）；重新分析时真的下好一个文件的站点，
// 分析做完记进全局的信任站点（作用域 modpack，和导入整合包共用一张表，见 runAnalyze）。
// 下载照旧过 SHA-1 校验，连接时还有受控客户端拦内网。
// 没做完（下载出错、取消）时退回上一次的分析结果：会话、整合包原件、工作区、验证和生成的结果都原样在，可以再点一次。
func (s *Service) TrustServerPackHosts(id string, hosts []string) (SPStart, error) {
	ss, err := s.spGet(id)
	if err != nil {
		return SPStart{}, err
	}
	if ss.State != "ready" || ss.SourcePath == "" {
		return SPStart{}, ErrBadRequest("这次转换没有需要信任的站点")
	}
	if len(hosts) == 0 {
		return SPStart{}, ErrBadRequest("请选择要信任的站点")
	}
	known := pendingHosts(ss)
	isPublic := s.hooks.hostPublic
	if isPublic == nil {
		isPublic = modpack.HostIsPublic
	}
	for _, h := range hosts {
		if !slices.Contains(known, h) {
			return SPStart{}, ErrBadRequest("这次转换里没有来自 " + h + " 的文件")
		}
		if !isPublic(h) {
			return SPStart{}, ErrBadRequest("站点 " + h + " 不是公网地址，不能信任")
		}
	}
	return s.reanalyze(ss, hosts, "")
}

// SupplementServerPack 只限本机。沿用重新下载时的副本与回退机制。
func (s *Service) SupplementServerPack(id, dir string) (SPStart, error) {
	ss, err := s.spGet(id)
	if err != nil {
		return SPStart{}, err
	}
	if !filepath.IsAbs(dir) || ss.State != "ready" || len(ss.Missing) == 0 || ss.SourcePath == "" || ss.Source == "folder" {
		return SPStart{}, ErrBadRequest("请选择本机模组文件夹")
	}
	return s.reanalyze(ss, nil, dir)
}

func (s *Service) reanalyze(ss *spSession, hosts []string, localMods string) (SPStart, error) {
	pack, info, err := serverpack.InspectPack(ss.SourcePath)
	if err != nil {
		return SPStart{}, &Error{Code: 400, Err: err}
	}
	// 新一轮摆在旁边、做完才换掉旧的，这段时间要多占一份工作区（按产物的大小估）
	if plan, err := s.spPlan(context.Background(), ss, nil, nil); err == nil {
		if err := s.spCheckDisk(s.spRoot(), spNeedFree(plan.Bytes), "重新下载并分析", "缓存所在的磁盘"); err != nil {
			return SPStart{}, err
		}
	}
	trust := append(slices.Clone(ss.TrustHosts), hosts...)
	if err := s.spBegin(ss.ID, "analyze"); err != nil {
		return SPStart{}, err
	}
	info.Name = ss.Info.Name
	t, ctx := s.spTasks().New(fmt.Sprintf("转换整合包 %s（%s %s）", info.Name, info.Core, info.MC), []string{"读取整合包", "下载整合包里的文件", "分析模组", "整理文件"})
	t.EnableCancel()
	t.SetKind(spTaskKind)
	dir := filepath.Join(s.spWork(), ss.ID)
	// 只改内存里的：磁盘上的会话记录、工作区和产物在做完之前都还是上一次的（这时关掉程序，下次启动照旧接上上一次的结果）
	s.spMu.Lock()
	if cur, ok := s.spSessions[ss.ID]; ok {
		cur.State, cur.TaskID = "analyzing", t.ID()
	}
	s.spMu.Unlock()
	go func() {
		if err := s.runAnalyze(ctx, t, ss.ID, pack, nil, info, trust, localMods); err != nil {
			_ = os.RemoveAll(filepath.Join(dir, spStageNew))
			s.spUpdate(ss.ID, func(x *spSession) { x.State, x.Busy = "ready", "" })
			if ctx.Err() != nil && t.Cancelled() {
				t.EndCancelled(errors.New("已取消重新下载，上一次的分析结果原样保留"))
				return
			}
			t.Fail(fmt.Errorf("重新下载没有完成，上一次的分析结果原样保留：%w", err))
			return
		}
		t.Finish(ss.ID)
	}()
	return SPStart{Session: ss.ID, TaskID: t.ID()}, nil
}

// ---------- 读状态 ----------

// GetServerPack 会话状态。
func (s *Service) GetServerPack(id string) (SPView, error) {
	ss, err := s.spGet(id)
	if err != nil {
		return SPView{}, err
	}
	ss.SourcePath = "" // 本机路径不给局域网看
	v := SPView{spSession: ss, CacheFree: -1, PendingHosts: pendingHosts(ss)}
	if ss.State != "ready" {
		return v, nil
	}
	v.CanCheck = true
	ss.Warnings = planWarnings(ss.Info, ss.Mods, nil, ss.Warnings)
	if ss.Verify != nil && len(ss.Verify.Log) > spLogShow {
		cp := *ss.Verify
		cp.Log = cp.Log[len(cp.Log)-spLogShow:]
		ss.Verify = &cp
	}
	plan, err := s.spPlan(context.Background(), ss, nil, nil)
	if err == nil {
		v.StageBytes, v.PrevDisabled = plan.Bytes, plan.PrevDisabled
		v.VerifyNeed = spNeedFree(plan.Bytes + spVerifyExtra)
	}
	v.DefaultKey = planKey(ss, nil, nil)
	if free, err := s.diskFree(s.spRoot()); err == nil {
		v.CacheFree = free
	}
	return v, nil
}

func (s *Service) diskFree(p string) (int64, error) {
	if s.hooks.diskFree != nil {
		return s.hooks.diskFree(p)
	}
	_ = os.MkdirAll(p, 0o755)
	return diskguard.Free(p)
}

// spNeedFree 往一个盘上写大约 bytes 字节，那个盘至少要剩多少：照 diskguard 另留 Reserve。
// 界面上的 verifyNeed、各处回 507 的判断和报错里的数都用它，一个口径（剩余在 need 和 need+Reserve 之间时不再界面不标红、一点却报不够）。
func spNeedFree(bytes int64) int64 { return bytes + diskguard.Reserve }

// spCheckDisk 写之前查 dir 所在的盘：剩的不到 need（spNeedFree 算的）回 507，报错里说的就是判断用的这两个数。查不到余量的照做。
func (s *Service) spCheckDisk(dir string, need int64, what, where string) error {
	if free, err := s.diskFree(dir); err == nil && free < need {
		return &Error{Code: 507, Err: fmt.Errorf("磁盘空间不够：%s大约要占 %s，%s只剩 %s", what, serverpack.FmtSize(need), where, serverpack.FmtSize(free))}
	}
	return nil
}

// choicesOf 按会话里已知的文件名对号：请求里给了会话里没有的文件名报 400（不拿请求里的名字拼路径）。
func choicesOf(ss *spSession, choices map[string]bool) ([]serverpack.ModChoice, error) {
	known := map[string]bool{}
	for _, m := range ss.Mods {
		known[m.File] = true
	}
	for f := range choices {
		if !known[f] {
			return nil, ErrBadRequest("处置里有不认识的模组文件：" + f)
		}
	}
	out := make([]serverpack.ModChoice, 0, len(ss.Mods))
	for _, m := range ss.Mods {
		d := m.Disable
		if v, ok := choices[m.File]; ok {
			d = v
		}
		reason := ""
		if len(m.Reasons) > 0 {
			reason = m.Reasons[0]
		}
		if d != m.Disable {
			reason = "转换时手动选择禁用"
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		out = append(out, serverpack.ModChoice{File: m.File, ID: m.ID, Name: name, Disable: d, Reason: reason})
	}
	return out, nil
}

func optsOf(ss *spSession, o *serverpack.Options) serverpack.Options {
	if o == nil {
		opt := serverpack.DefaultOptions()
		if ss.Info.Format == serverpack.FormatClient || ss.Info.Format == serverpack.FormatFolder || ss.Scan != nil && len(ss.Scan.Worlds) > 1 {
			opt.PromoteWorld = false
		}
		return opt
	}
	return *o
}

// disabledOf 按处置要禁用的模组文件名（排好序）。
func disabledOf(ss *spSession, choices map[string]bool) []string {
	cs, _ := choicesOf(ss, choices)
	out := []string{}
	for _, c := range cs {
		if c.Disable {
			out = append(out, c.File)
		}
	}
	sort.Strings(out)
	return out
}

// planKey 处置和选项合起来的指纹：验证、生成的结果记着它，接口另给按默认处置算的 defaultKey，调接口的程序拿来对照。
// 界面说「分类已改动」比的是记录里的 DisabledFiles、Options（局域网里的 http 页面算不了 SHA-1）。
func planKey(ss *spSession, choices map[string]bool, o *serverpack.Options) string {
	cs, err := choicesOf(ss, choices)
	if err != nil {
		return ""
	}
	h := sha1.New()
	for _, c := range cs {
		if c.Disable {
			fmt.Fprintf(h, "%s\n", strings.ToLower(c.File))
		}
	}
	fmt.Fprintf(h, "source=%q mc=%q core=%q loader=%q\n", ss.ID, ss.Info.MC, ss.Info.Core, ss.Info.Loader)
	op := optsOf(ss, o)
	fmt.Fprintf(h, "world=%q\n", op.World)
	fmt.Fprintf(h, "rp=%v sh=%v w=%v", op.StripResourcePacks, op.StripShaders, op.PromoteWorld)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (s *Service) spPlan(ctx context.Context, ss *spSession, choices map[string]bool, o *serverpack.Options) (*serverpack.Plan, error) {
	cs, err := choicesOf(ss, choices)
	if err != nil {
		return nil, err
	}
	if len(ss.Mods) == 0 && len(ss.Missing) > 0 {
		return nil, ErrBadRequest("尚未取得可用模组，请先补齐缺失文件")
	}
	return serverpack.BuildPlan(ctx, serverpack.PlanInput{
		Stage: filepath.Join(s.spWork(), ss.ID, spStage), Scan: ss.Scan, Info: ss.Info, Mods: cs, Missing: ss.Missing, Options: optsOf(ss, o),
	})
}

// ---------- 开服验证 ----------

// VerifyServerPack 开服验证：没同意 EULA 一律拒绝。在缓存里新建一个临时文件夹，用新建服务器的流水线装好核心，
// 放上产物（和核心重名的以核心为准），改成只在本机的空闲端口听，起服到「启动完成」或报错、超时，停服，删掉临时文件夹。
func (s *Service) VerifyServerPack(req SPVerifyReq) (SPStart, error) {
	if !req.EULA {
		return SPStart{}, &Error{Code: 400, Err: serverpack.ErrNoEULA}
	}
	ss, err := s.spGet(req.Session)
	if err != nil {
		return SPStart{}, err
	}
	if ss.State != "ready" {
		return SPStart{}, &Error{Code: 409, Err: errors.New("整合包还没分析完")}
	}
	plan, err := s.spPlan(context.Background(), ss, req.Choices, req.Options)
	if err != nil {
		return SPStart{}, err
	}
	if err := s.spCheckDisk(s.spRoot(), spNeedFree(plan.Bytes+spVerifyExtra), "开服验证", "缓存所在的磁盘"); err != nil {
		return SPStart{}, err
	}
	xmx := req.XmxMB
	if xmx < 1024 || xmx > 32768 {
		xmx = spDefaultXmxMB
	}
	wait := time.Duration(req.TimeoutMin) * time.Minute
	if wait < time.Minute || wait > time.Hour {
		wait = spDefaultWait
	}
	key := planKey(ss, req.Choices, req.Options)
	if err := s.spBegin(ss.ID, "verify"); err != nil {
		return SPStart{}, err
	}
	steps := append(inst.CoreStepNames(), "放入转换后的文件", "启动验证")
	t, ctx := s.spTasks().New(fmt.Sprintf("开服验证 %s（%s %s）", ss.Info.Name, ss.Info.Core, ss.Info.MC), steps)
	t.EnableCancel()
	t.SetKind(spTaskKind)
	s.spUpdate(ss.ID, func(x *spSession) { x.TaskID, x.Verify = t.ID(), nil }) // 新一次开始，上一次的结果作废（失败、取消都不再回到它）
	go func() {
		v, err := s.runVerify(ctx, t, ss, plan, key, xmx, wait, req.Choices, optsOf(ss, req.Options))
		s.spUpdate(ss.ID, func(x *spSession) {
			x.Busy = ""
			if v != nil {
				x.Verify = v
			}
		})
		switch {
		case v != nil && v.Passed:
			t.Finish(ss.ID)
		case ctx.Err() != nil && t.Cancelled():
			t.EndCancelled(errors.New("已取消开服验证，临时文件夹已删除"))
		case err != nil:
			t.Fail(err)
		default:
			t.Fail(errors.New(firstNonEmpty(v.Reason, v.Title)))
		}
	}()
	return SPStart{Session: ss.ID, TaskID: t.ID()}, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func (s *Service) runVerify(ctx context.Context, t *tasks.Task, ss *spSession, plan *serverpack.Plan, key string, xmx int, wait time.Duration,
	choices map[string]bool, opts serverpack.Options) (*SPVerify, error) {
	n, _ := newDownloadID()
	dir := filepath.Join(s.spVerifyDir(), ss.ID+"-"+n[:6])
	t.Logf("开服验证在临时文件夹里进行，验证完就删：%s", dir)
	// 和第 3 步上的「预计占用」（verifyNeed）、余量不够时 507 报错里的是同一个数
	t.Logf("产物 %s，加上核心、依赖库和世界大约要占 %s", serverpack.FmtSize(plan.Bytes), serverpack.FmtSize(spNeedFree(plan.Bytes+spVerifyExtra)))
	v, err := s.verifyIn(ctx, t, ss, plan, key, xmx, wait, dir, choices, opts)
	if v == nil && err != nil && ctx.Err() == nil {
		// 没跑完（找端口、装核心、放文件、改配置、起进程时出错）也记一条：界面照这条说没能完成，原文给「复制报错信息」，不算验证过
		v = &SPVerify{At: time.Now(), PlanKey: key, DisabledFiles: disabledOf(ss, choices), Options: opts, Title: "开服验证没能完成",
			Reason: errhint.FromError(err), Error: err.Error(), Log: lastLines(t.Snapshot().Log, spLogKeep)}
		v.LogLines = len(v.Log)
	}
	// 停服以后（成功、失败、取消都一样）删掉临时文件夹；删不掉的记下来，程序下次启动时再清
	if left := removeAllRetry(dir); left != "" {
		t.Logf("⚠ 临时文件夹没删干净（%s），下次启动 MineDeck 时会再清一次", left)
		if v != nil {
			v.Leftover = left
		}
	}
	return v, err
}

func (s *Service) verifyIn(ctx context.Context, t *tasks.Task, ss *spSession, plan *serverpack.Plan, key string, xmx int, wait time.Duration, dir string,
	choices map[string]bool, opts serverpack.Options) (*SPVerify, error) {
	port, err := freeLocalPort()
	if err != nil {
		return nil, fmt.Errorf("找不到空闲端口：%w", err)
	}
	install := s.hooks.installCore
	if install == nil {
		if s.mgr == nil {
			return nil, errors.New("服务器管理没有准备好")
		}
		install = s.mgr.InstallCoreInto
	}
	core, err := install(ctx, t, inst.CoreSpec{Core: ss.Info.Core, MC: ss.Info.MC, Build: ss.Info.Loader, Port: port, XmxMB: xmx}, dir)
	if err != nil {
		return nil, err
	}
	t.StartStep(5)
	sink := &serverpack.DirSink{Root: dir, Skip: func(dest string) bool {
		if strings.EqualFold(dest, "server.properties") {
			return false // 包里的为准（世界名这些），下面再改端口、把世界名定成安全的
		}
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(dest)))
		return err == nil // 和刚装好的核心重名的不采用（同导入服务端包）
	}}
	if err := plan.Emit(ctx, sink, t.ProgressWith("放入转换后的文件", tasks.Progress{Kind: "other", ItemID: "convertedFiles", HideLabel: true})); err != nil {
		return nil, err
	}
	if len(sink.Skipped) > 0 {
		t.Logf("这些文件和刚装好的核心重名，用的是核心的：%s", strings.Join(sink.Skipped[:min(8, len(sink.Skipped))], "、"))
	}
	if plan.LevelNote != "" {
		t.Logf("%s", plan.LevelNote)
	}
	// 只在本机的空闲端口听；level-name 也一起定成服务端会读到的安全值（inst.LevelName：指到外面的是 world），
	// 不然起服会把世界建到验证文件夹外面、改写别处的存档。几项一起改，改完按服务端的读法核一遍（serverprops.ForceProps）。
	props := filepath.Join(dir, "server.properties")
	if err := serverprops.ForceProps(props, [][2]string{{"server-port", strconv.Itoa(port)}, {"server-ip", "127.0.0.1"}, {"enable-query", "false"},
		{"enable-rcon", "false"}, {"level-name", inst.LevelName(dir)}}); err != nil {
		return nil, fmt.Errorf("改 server.properties 失败：%w", err)
	}
	t.Logf("验证用的服务端只在本机的 %d 端口听，不对外开放", port)
	t.StartStep(6)
	t.Logf("启动服务端（最多等 %d 分钟）…", int(wait/time.Minute))
	boot := s.hooks.boot
	if boot == nil {
		boot = serverpack.Boot
	}
	res, err := boot(ctx, serverpack.BootOptions{Java: core.JavaPath, Args: core.LaunchArgs, Dir: dir, Timeout: wait,
		OnLine: func(line string) { t.Logf("%s", line) }})
	if err != nil {
		return nil, err
	}
	verdict := serverpack.Judge(serverpack.JudgeInput{Result: res, Core: string(ss.Info.Core), MC: ss.Info.MC,
		ModsDir: filepath.Join(dir, "mods"), Crash: serverpack.LatestCrash(dir), Timeout: wait})
	if res.Cancelled {
		return nil, context.Canceled
	}
	v := &SPVerify{At: time.Now(), PlanKey: key, DisabledFiles: disabledOf(ss, choices), Options: opts, Passed: verdict.Passed, Title: verdict.Title, Reason: verdict.Reason,
		Findings: verdict.Findings, Benign: verdict.Benign, Crash: verdict.Crash, TookSec: int(res.Took / time.Second),
		Log: res.Lines, LogLines: res.LineCount}
	_ = atomicfile.Write(filepath.Join(s.spWork(), ss.ID, spVerifyLog), []byte(strings.Join(res.Lines, "\r\n")), 0o644)
	v.Log = lastLines(v.Log, spLogKeep)
	if verdict.Passed {
		t.Logf("✔ %s", verdict.Title)
	} else {
		t.Logf("✘ %s：%s", verdict.Title, verdict.Reason)
	}
	return v, nil
}

// lastLines 最后 n 行。
func lastLines(lines []string, n int) []string {
	if len(lines) > n {
		return lines[len(lines)-n:]
	}
	return lines
}

// removeAllRetry 删临时文件夹；Java 刚退出时 Windows 上文件可能还占着一会儿，隔一下再试。删不掉返回原因。
func removeAllRetry(dir string) string {
	if _, err := os.Lstat(dir); err != nil {
		return ""
	}
	var err error
	for i := 0; i < 5; i++ {
		if err = os.RemoveAll(dir); err == nil {
			return ""
		}
		time.Sleep(time.Duration(i+1) * 400 * time.Millisecond)
	}
	return err.Error()
}

// freeLocalPort 本机回环上一个空闲端口。
func freeLocalPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// ---------- 生成 ----------

// BuildServerPack 照处置和选项生成服务端包压缩包，放在会话文件夹里（不进工具箱 1 GiB 的下载缓存）。
func (s *Service) BuildServerPack(req SPPlanReq) (SPStart, error) {
	ss, err := s.spGet(req.Session)
	if err != nil {
		return SPStart{}, err
	}
	if ss.State != "ready" {
		return SPStart{}, &Error{Code: 409, Err: errors.New("整合包还没分析完")}
	}
	plan, err := s.spPlan(context.Background(), ss, req.Choices, req.Options)
	if err != nil {
		return SPStart{}, err
	}
	if err := s.spCheckDisk(s.spRoot(), spNeedFree(plan.Bytes), "生成服务端包", "缓存所在的磁盘"); err != nil {
		return SPStart{}, err
	}
	key := planKey(ss, req.Choices, req.Options)
	if err := s.spBegin(ss.ID, "build"); err != nil {
		return SPStart{}, err
	}
	t, ctx := s.spTasks().New(fmt.Sprintf("生成服务端包 %s（%s %s）", ss.Info.Name, ss.Info.Core, ss.Info.MC), []string{"写出服务端包"})
	t.EnableCancel()
	t.SetKind(spTaskKind)
	s.spUpdate(ss.ID, func(x *spSession) { x.TaskID = t.ID() })
	go func() {
		b, err := s.runBuild(ctx, t, ss, plan, key)
		if b != nil {
			b.DisabledFiles, b.Options = disabledOf(ss, req.Choices), optsOf(ss, req.Options)
		}
		s.spUpdate(ss.ID, func(x *spSession) {
			x.Busy = ""
			if b != nil {
				x.Build = b
			}
		})
		switch {
		case err == nil:
			t.Finish(ss.ID)
		case ctx.Err() != nil && t.Cancelled():
			t.EndCancelled(errors.New("已取消生成"))
		default:
			t.Fail(err)
		}
	}()
	return SPStart{Session: ss.ID, TaskID: t.ID()}, nil
}

func (s *Service) runBuild(ctx context.Context, t *tasks.Task, ss *spSession, plan *serverpack.Plan, key string) (*SPBuild, error) {
	t.StartStep(0)
	dir := filepath.Join(s.spWork(), ss.ID)
	final := filepath.Join(dir, spZipName)
	tmp := final + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	h := sha1.New()
	cw := &countWriter{w: io.MultiWriter(f, h)}
	zw := zip.NewWriter(cw)
	err = plan.Emit(ctx, &serverpack.ZipSink{W: zw, At: time.Now()}, t.ProgressWith("写出服务端包", tasks.Progress{Kind: "other", ItemID: "serverPack", HideLabel: true}))
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	if !t.BeginCommit() {
		_ = os.Remove(tmp)
		return nil, context.Canceled
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	b := &SPBuild{At: time.Now(), PlanKey: key, FileName: spFileName(ss.Info), Size: cw.n, SHA1: hex.EncodeToString(h.Sum(nil)),
		Disabled: plan.DisabledMods, Kept: plan.KeptMods, Removed: len(plan.Removed), Level: plan.LevelName}
	t.Logf("服务端包已生成 ✔ %s（%s），禁用 %d 个模组、留下 %d 个", b.FileName, serverpack.FmtSize(b.Size), b.Disabled, b.Kept)
	if plan.LevelNote != "" {
		t.Logf("%s", plan.LevelNote)
	}
	return b, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// spFileName 产物的文件名：<整合包名>-<版本>-服务端.zip（名字里不能用的字换掉）。
func spFileName(info serverpack.PackInfo) string {
	stem := info.Name
	if info.Version != "" {
		stem += "-" + info.Version
	}
	return safeFileStem(stem, "整合包") + "-服务端.zip"
}

// ServerPackFile 生成好的服务端包在哪、叫什么（下载接口边读边发）。
type ServerPackFile struct {
	Path     string    `json:"path"`
	FileName string    `json:"fileName"`
	At       time.Time `json:"at"`
}

// ServerPackDownload 生成好的压缩包在哪、叫什么。
func (s *Service) ServerPackDownload(id string) (string, string, time.Time, error) {
	ss, err := s.spGet(id)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if ss.Build == nil {
		return "", "", time.Time{}, ErrNotFound("还没有生成服务端包")
	}
	p := filepath.Join(s.spWork(), ss.ID, spZipName)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return "", "", time.Time{}, ErrNotFound("生成的服务端包已经不在了，请重新生成")
	}
	return p, ss.Build.FileName, ss.Build.At, nil
}

// 自选保存位置不登记到启动扫描范围。再次保存时也避开本次运行中可能仍在复制的文件。
var copySessionStart = time.Now()

// SaveServerPack 把生成的压缩包复制进本机的文件夹，或者解开成一个文件夹放进去（只限本机，由操作层查）。
// 文件夹形式把生成好的压缩包解进一个同名文件夹（路径照样查一遍）。目标里已经有同名的文件或文件夹时不覆盖。
// 写之前查保存文件夹所在盘的余量（产物常有 1.5–3 GB）。
func (s *Service) SaveServerPack(ctx context.Context, req SPSaveReq) (string, error) {
	ss, err := s.spGet(req.Session)
	if err != nil {
		return "", err
	}
	if ss.Build == nil {
		return "", ErrBadRequest("请先生成服务端包")
	}
	dest := strings.TrimSpace(req.DestDir)
	if !filepath.IsAbs(dest) {
		return "", ErrBadRequest(saveDirNotAbs(runtime.GOOS, false))
	}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		return "", ErrBadRequest("指定的保存文件夹不存在")
	}
	src := filepath.Join(s.spWork(), ss.ID, spZipName)
	checkDest := func(size int64, what string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 上次复制中断遗留的压缩包会占用这次保存所需的空间。
		tmpsweep.ServerPackCopies(filepath.Clean(dest), max(time.Hour, time.Since(copySessionStart)))
		return s.spCheckDisk(dest, spNeedFree(size), what, "保存文件夹所在的磁盘")
	}
	switch req.Form {
	case "", "zip":
		target := filepath.Join(dest, ss.Build.FileName)
		if !winname.OK(ss.Build.FileName) {
			return "", ErrBadRequest("生成文件名不合规")
		}
		if _, err := os.Lstat(target); err == nil {
			return "", spExists(ss.Build.FileName)
		}
		if err := checkDest(ss.Build.Size, "服务端包"); err != nil {
			return "", err
		}
		return target, copyNewFile(ctx, src, target)
	case "folder":
		name := strings.TrimSuffix(ss.Build.FileName, ".zip")
		if !winname.OK(name) {
			return "", ErrBadRequest("生成文件名不合规")
		}
		target := filepath.Join(dest, name)
		if _, err := os.Lstat(target); err == nil {
			return "", spExists(name)
		}
		zr, err := zipguard.OpenContext(ctx, src, zipguard.Default)
		if err != nil {
			return "", err
		}
		defer zr.Close()
		var size int64
		for _, f := range zr.File {
			size += int64(f.UncompressedSize64)
		}
		if err := checkDest(size, "解开的服务端包"); err != nil {
			return "", err
		}
		if err := os.Mkdir(target, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return "", spExists(name)
			}
			return "", err
		}
		if err := extractZip(ctx, zr.Reader, target); err != nil {
			_ = os.RemoveAll(target)
			return "", err
		}
		return target, nil
	}
	return "", ErrBadRequest("保存形式只能是压缩包或文件夹")
}

// spExists 保存时目标里已经有同名的文件或文件夹（不覆盖）。
func spExists(name string) error {
	return &Error{Code: 409, Err: fmt.Errorf("文件夹里已经有 %s，换个文件夹或先挪走它", name)}
}

// extractZip 把自己生成的服务端包解进 dir（路径照样查一遍）。
func extractZip(ctx context.Context, zr *zip.Reader, dir string) error {
	sink := &serverpack.DirSink{Root: dir}
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.HasSuffix(f.Name, "/") || !f.Mode().IsRegular() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = sink.File(f.Name, int64(f.UncompressedSize64), rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// copyNewFile 把 src 复制成 dst：先写进同一个文件夹里随机名字的临时文件，写完只在 dst 还不存在时放上去（atomicfile.PublishNew），
// 复制途中那里冒出同名的也不盖掉（回 409）。出错、取消时删掉临时文件。
func copyNewFile(ctx context.Context, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dst), ".minedeck-copy-*.tmp")
	if err != nil {
		return err
	}
	tmp := out.Name()
	_, err = io.Copy(out, readerCtx{ctx, in})
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if err = atomicfile.PublishNew(tmp, dst); errors.Is(err, fs.ErrExist) {
			err = spExists(filepath.Base(dst))
		}
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

type readerCtx struct {
	ctx context.Context
	r   io.Reader
}

func (r readerCtx) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// ImportCopy 「直接导入成服务器」的第一步：把产物复制进 importDir（导入的上传文件夹）。导入成功后导入那边会删掉它收到的文件，
// 所以给它一份副本，会话里的产物不动。返回副本路径和显示用的文件名。复制前查 importDir 所在盘的余量。
func (s *Service) ImportCopy(ctx context.Context, id, importDir string) (string, string, error) {
	src, name, _, err := s.ServerPackDownload(id)
	if err != nil {
		return "", "", err
	}
	st, err := os.Stat(src)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(importDir, 0o755); err != nil {
		return "", "", err
	}
	if err := s.spCheckDisk(importDir, spNeedFree(st.Size()), "服务端包的副本", "缓存所在的磁盘"); err != nil {
		return "", "", err
	}
	n, err := newDownloadID()
	if err != nil {
		return "", "", err
	}
	dst := filepath.Join(importDir, n+".zip")
	if err := copyNewFile(ctx, src, dst); err != nil {
		return "", "", err
	}
	return dst, name, nil
}

// DiscardServerPack 放弃一次转换，删掉它的文件。正在做的不能放弃（先取消任务）。
func (s *Service) DiscardServerPack(id string) error {
	ss, err := s.spGet(id)
	if err != nil {
		return err
	}
	if ss.Busy != "" {
		return &Error{Code: 409, Err: errors.New("这次转换正在进行，请先在任务里取消")}
	}
	s.spMu.Lock()
	if cur := s.spSessions[ss.ID]; cur == nil || cur.Busy != "" {
		s.spMu.Unlock()
		return &Error{Code: 409, Err: errors.New("转换状态已变化")}
	}
	delete(s.spSessions, ss.ID)
	s.spMu.Unlock()
	return os.RemoveAll(filepath.Join(s.spWork(), ss.ID))
}
