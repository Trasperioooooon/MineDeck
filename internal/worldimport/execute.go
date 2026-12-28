package worldimport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"minedeck/internal/inst"
	"minedeck/internal/tasks"
)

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
	if err := stageFiles(ctx, src, files, stageRoot, t.ProgressWith("复制地图", tasks.Progress{Kind: "copy", ItemID: "world", HideLabel: true}), waiting); err != nil {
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
