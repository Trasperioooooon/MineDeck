package instfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"minedeck/internal/atomicfile"
	"minedeck/internal/ops"
)

// 每个写操作分两步：PlanX 只查规矩、算出要占哪种位（调用方据此登记「修改文件」或占维护位），X 在占上以后再查一遍
// 再动手（占之前看到的可能已经变了）。X 自己会把规矩全查一遍，不靠 PlanX 查过。

// fsErr 把动文件时系统报的错换成人话和状态码。
func fsErr(what string, err error) error {
	if err == nil {
		return nil
	}
	var oe *ops.Error
	if errors.As(err, &oe) {
		return err
	}
	switch {
	case errors.Is(err, fs.ErrExist):
		return ops.Errorf(409, "%s：已存在同名项", what)
	case errors.Is(err, fs.ErrNotExist):
		return ops.Errorf(404, "%s：找不到了（可能已经删掉或改了名，刷新看看）", what)
	case errors.Is(err, fs.ErrPermission) || isBusy(err):
		return ops.Errorf(400, "%s：文件被占用或没有权限（服务器或别的程序可能正开着它）", what)
	case isCrossDevice(err):
		return ops.Errorf(400, "%s：不能跨磁盘移动", what)
	}
	return ops.Errorf(500, "%s：%v", what, err)
}

// planNew 在 parentRel 这一层新起一个叫 name 的东西：查文件夹能不能放东西、名字能不能用、有没有同名的。
func (s *Space) planNew(parentRel, name string) (d *Target, abs string, hold Hold, err error) {
	if d, err = s.Resolve(parentRel); err != nil {
		return
	}
	if !d.Exists() {
		return nil, "", "", ops.Errorf(404, "没有 %s", parentRel)
	}
	if why := s.ReadWhy(d); why != "" {
		return nil, "", "", ops.Errorf(403, "%s", why)
	}
	why, h1 := s.IntoWrite(d)
	if why != "" {
		return nil, "", "", ops.Errorf(400, "%s", why)
	}
	why, h2 := s.NewName(d, name)
	if why != "" {
		return nil, "", "", ops.Errorf(400, "%s", why)
	}
	if hit, ok := Sibling(d.Abs, name); ok {
		return nil, "", "", ops.Errorf(409, "已存在同名项（%s）", hit)
	}
	return d, filepath.Join(d.Abs, name), h1.merge(h2), nil
}

// PlanNew 新建文件夹、新建文件之前查规矩。
func (s *Space) PlanNew(parentRel, name string) (Hold, error) {
	_, _, h, err := s.planNew(parentRel, name)
	return h, err
}

// Mkdir 在 parentRel 里新建文件夹 name，返回新的路径。
func (s *Space) Mkdir(parentRel, name string) (string, error) {
	d, abs, _, err := s.planNew(parentRel, name)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(abs, 0o755); err != nil {
		return "", fsErr("新建文件夹失败", err)
	}
	return joinRel(d.Rel, name), nil
}

// Create 在 parentRel 里新建空文件 name（只在没有同名时发布，不覆盖），返回新的路径。
func (s *Space) Create(parentRel, name string) (string, error) {
	d, abs, _, err := s.planNew(parentRel, name)
	if err != nil {
		return "", err
	}
	if err := atomicfile.WriteNew(abs, nil, 0o644); err != nil {
		return "", fsErr("新建文件失败", err)
	}
	return joinRel(d.Rel, name), nil
}

// parentOf 一个路径的上一层（洗干净的请求路径）。
func parentOf(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

func (s *Space) planRename(rel, name string) (t *Target, to string, hold Hold, err error) {
	if t, err = s.Resolve(rel); err != nil {
		return
	}
	if !t.Exists() {
		return nil, "", "", ops.Errorf(404, "没有 %s", rel)
	}
	why, h1 := s.ItemWrite(t)
	if why != "" {
		return nil, "", "", ops.Errorf(400, "%s", why)
	}
	d, err := s.Resolve(parentOf(t.Rel))
	if err != nil {
		return nil, "", "", err
	}
	why, h2 := s.NewName(d, name)
	if why != "" {
		return nil, "", "", ops.Errorf(400, "%s", why)
	}
	if t.IsDir() {
		why, h3 := s.treeWhy(t.Abs, joinRel(d.RealRel, name))
		if why != "" {
			return nil, "", "", ops.Errorf(400, "%s", why)
		}
		h2 = h2.merge(h3)
	}
	base := filepath.Base(t.Abs)
	if !strings.EqualFold(base, name) { // 只改大小写的不算重名
		if hit, ok := Sibling(d.Abs, name); ok {
			return nil, "", "", ops.Errorf(409, "已存在同名项（%s）", hit)
		}
	}
	return t, filepath.Join(d.Abs, name), h1.merge(h2), nil
}

// PlanRename 改名之前查规矩。
func (s *Space) PlanRename(rel, name string) (Hold, error) {
	_, _, h, err := s.planRename(rel, name)
	return h, err
}

// Rename 把 rel 改名成 name（同一层里），返回新的路径。只差大小写的改名可以。
func (s *Space) Rename(rel, name string) (string, error) {
	t, to, _, err := s.planRename(rel, name)
	if err != nil {
		return "", err
	}
	if filepath.Base(t.Abs) == name {
		return t.Rel, nil
	}
	if err := renameNoReplace(t.Abs, to); err != nil {
		return "", fsErr("重命名失败", err)
	}
	return joinRel(parentOf(t.Rel), name), nil
}

// Moved 移动、恢复的一项结果。
type Moved struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// planItems 批量操作的源：去重、每一项要在、数量有上限。
func (s *Space) planItems(paths []string) ([]*Target, error) {
	if len(paths) == 0 {
		return nil, ops.Errorf(400, "没有选中任何项")
	}
	if len(paths) > MaxBatch {
		return nil, ops.Errorf(400, "一次最多 %d 项", MaxBatch)
	}
	seen := map[string]bool{}
	var out []*Target
	for _, p := range paths {
		t, err := s.Resolve(p)
		if err != nil {
			return nil, err
		}
		if !t.Exists() {
			return nil, ops.Errorf(404, "没有 %s（可能已经删掉或改了名，刷新看看）", p)
		}
		if t.RealRel == "" {
			return nil, ops.Errorf(400, "%s", whyRoot)
		}
		key := lower(t.RealRel)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out, nil
}

func (s *Space) planMove(paths []string, toRel string) (items []*Target, dest *Target, hold Hold, err error) {
	if items, err = s.planItems(paths); err != nil {
		return
	}
	if dest, err = s.Resolve(toRel); err != nil {
		return
	}
	if !dest.Exists() {
		return nil, nil, "", ops.Errorf(404, "没有 %s", toRel)
	}
	if why := s.ReadWhy(dest); why != "" {
		return nil, nil, "", ops.Errorf(403, "%s", why)
	}
	why, h := s.IntoWrite(dest)
	if why != "" {
		return nil, nil, "", ops.Errorf(400, "%s", why)
	}
	hold = h
	for _, t := range items {
		why, h := s.ItemWrite(t)
		if why != "" {
			return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
		}
		hold = hold.merge(h)
		if under(lower(dest.RealRel), lower(t.RealRel)) {
			return nil, nil, "", ops.Errorf(400, "不能把 %s 移入它自己里面", t.Rel)
		}
		if lower(parentOf(t.RealRel)) == lower(dest.RealRel) {
			return nil, nil, "", ops.Errorf(400, "%s 已在此文件夹中", t.Rel)
		}
		why, h = s.NewName(dest, filepath.Base(t.Abs))
		if why != "" {
			return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
		}
		hold = hold.merge(h)
		if t.IsDir() {
			why, h = s.treeWhy(t.Abs, joinRel(dest.RealRel, filepath.Base(t.Abs)))
			if why != "" {
				return nil, nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
			}
			hold = hold.merge(h)
		}
	}
	return items, dest, hold, nil
}

// PlanMove 移动之前查规矩。
func (s *Space) PlanMove(paths []string, toRel string) (Hold, error) {
	_, _, h, err := s.planMove(paths, toRel)
	return h, err
}

// Move 把几项移进文件夹 toRel。落点有同名的加「 (2)」这样的编号。整项改名，不拷贝；中途哪一项失败就停下，
// 报错里说已经移了几项（已经移过去的留在新位置）。
func (s *Space) Move(paths []string, toRel string) ([]Moved, error) {
	items, dest, _, err := s.planMove(paths, toRel)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	var out []Moved
	for _, t := range items {
		base := filepath.Base(t.Abs)
		name := Numbered(dest.Abs, base, t.IsDir(), taken)
		if err := renameNoReplace(t.Abs, filepath.Join(dest.Abs, name)); err != nil {
			e := fsErr(fmt.Sprintf("移动 %s 失败", t.Rel), err)
			if len(out) > 0 {
				e = ops.Errorf(ops.CodeOf(e), "已移动 %d 项；%v", len(out), e)
			}
			return out, e
		}
		out = append(out, Moved{From: t.Rel, To: path.Join(dest.Rel, name)})
	}
	return out, nil
}
