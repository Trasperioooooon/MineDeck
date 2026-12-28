package worldimport

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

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
