package cases

import (
	"log"
	"slices"
)

// attach 重新接管的任务刚结束时，查询可能先于任务结束通知到达。两边都可以调用。
// 无法匹配的记录仍保留在磁盘上，不能仅凭同名把故障交给新服务器。
func (s *Service) attach(inst string) {
	if s.o.Current == nil || inst == "" {
		return
	}
	s.mu.Lock()
	s.loadLocked()
	found := false
	for _, c := range s.parked {
		if c.Inst == inst {
			found = true
			break
		}
	}
	gone := s.gone[inst]
	s.mu.Unlock()
	if !found {
		return
	}
	// 查询实例会占用管理器的锁，不与故障记录锁嵌套。
	now, ok := s.o.Current(inst)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone[inst] != gone {
		return
	}
	changed := false
	for id, c := range s.parked {
		if c.Inst != inst {
			continue
		}
		sameDir := c.FolderID != "" && c.FolderID == now.FolderID
		if !(c.sameInstance(now.CreatedAt) && (!now.CreatedAt.IsZero() || sameDir)) && !(now.Recovered && sameDir) {
			continue
		}
		delete(s.parked, id)
		s.cases = append(s.cases, c)
		changed = true
		c.InstCreated, c.FolderID = now.CreatedAt, now.FolderID
		if err := s.saveLocked(c); err != nil {
			log.Println("存故障记录失败:", err)
		}
	}
	if changed {
		slices.SortFunc(s.cases, func(a, b *Case) int { return a.Opened.Compare(b.Opened) })
	}
}
