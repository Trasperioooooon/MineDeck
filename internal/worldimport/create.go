package worldimport

import (
	"context"
	"fmt"
	"path/filepath"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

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
	if err := stageFiles(ctx, src, files, stageRoot, t.ProgressWith("复制地图", tasks.Progress{Kind: "copy", ItemID: "world"}), waiting); err != nil {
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
