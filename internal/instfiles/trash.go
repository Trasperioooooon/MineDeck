package instfiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
)

// 「最近删除」：删掉的、上传和解压时被覆盖掉的东西，整项挪进 .minedeck/已删除/文件/<批次>/files/<原来的路径>，
// 不进 Windows 回收站（理由同 internal/inst/modtrash.go：移动硬盘、网络盘上回收站会直接永久删除）。
// 每一批一个文件夹，里面一份 batch.json 记着什么时候、删了哪几项。保留最近 TrashKeep 批，更早的整批清掉。
// .minedeck 是 MineDeck 自己的文件夹：交接包不带它，局域网读不到它（方案第八节第 4 条甲），这里面的东西只经这几个函数动。

// TrashKeep 保留最近几批（方案第八节第 5 条）。
var TrashKeep = 10

const (
	batchMeta    = "batch.json"
	batchFiles   = "files"
	batchMetaMax = 1 << 20
)

var batchIDRe = regexp.MustCompile(`^\d{8}-\d{6}\.\d{3}-\d+$`)

var batchSeq atomic.Uint64

// trashNow 取当前时间，测试里换成递增的时钟。
var trashNow = time.Now

// Batch 一批删除（或一次上传、解压里被覆盖掉的那些）。
type Batch struct {
	ID    string   `json:"id"`
	At    string   `json:"at"`
	Items []string `json:"items"`
	Count int      `json:"count"`
	Size  int64    `json:"size"`
	Why   string   `json:"why,omitempty"` // 空是删除；「覆盖」是上传、解压时被覆盖掉的
}

type batch struct {
	s    *Space
	dir  string // 这一批的文件夹
	meta Batch
}

// trashRoot 「最近删除」的文件夹，确认它（和要建的那一级）实际在服务器文件夹里面：.minedeck 被换成指到外面的目录联接时，
// 删掉的东西会被挪到外面去，清理旧批次时还会删外面的文件。查不清也不做。
func (s *Space) trashRoot() (string, error) {
	root := filepath.Join(s.Dir, filepath.FromSlash(TrashDir))
	if !s.inside(root) {
		return "", ops.Errorf(400, "放已删除文件的文件夹指到了服务器文件夹外面，或者查不清在哪里，没有删除")
	}
	return root, nil
}

// newBatch 开一批：建好这一批的文件夹。
func (s *Space) newBatch(why string) (*batch, error) {
	root, err := s.trashRoot()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fsErr("建放已删除文件的文件夹失败", err)
	}
	if !s.inside(root) { // 建完再看一次：建的同时被人换成了联接
		return nil, ops.Errorf(400, "放已删除文件的文件夹指到了服务器文件夹外面，没有删除")
	}
	now := trashNow()
	id := fmt.Sprintf("%s-%06d", now.Format("20060102-150405.000"), batchSeq.Add(1)%1000000) // 序号补零：同一毫秒里的几批按字符串排也是先后对的
	dir := filepath.Join(root, id)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, fsErr("建放已删除文件的文件夹失败", err)
	}
	return &batch{s: s, dir: dir, meta: Batch{ID: id, At: now.Format(time.RFC3339), Why: why, Items: []string{}}}, nil
}

// add 把 t 整项挪进这一批（按真实路径放，恢复时放回真实的位置）。
func (b *batch) add(t *Target) error {
	size := treeSize(t.Abs)
	dst := filepath.Join(b.dir, batchFiles, filepath.FromSlash(t.RealRel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fsErr("移入最近删除失败", err)
	}
	if err := renameNoReplace(t.Abs, dst); err != nil {
		return fsErr(fmt.Sprintf("移入最近删除失败（%s）", t.Rel), err)
	}
	b.meta.Items = append(b.meta.Items, t.RealRel)
	b.meta.Count++
	b.meta.Size += size
	return nil
}

// close 写下这一批的记录（一项都没挪进去就把空文件夹删掉），再把超出保留批数的旧批清掉。
func (b *batch) close() error {
	if b.meta.Count == 0 {
		_ = os.RemoveAll(b.dir)
		return nil
	}
	data, _ := json.MarshalIndent(b.meta, "", "  ")
	if err := atomicfile.Write(filepath.Join(b.dir, batchMeta), data, 0o644); err != nil {
		return fsErr("记下删除记录失败", err)
	}
	b.s.pruneTrash()
	return nil
}

// treeSize 一项的大小（文件夹按里面的普通文件合计，不顺着链接走）。
func treeSize(abs string) int64 {
	var n int64
	_ = filepath.WalkDir(abs, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if st, err := d.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

func (s *Space) planDelete(paths []string) ([]*Target, Hold, error) {
	items, err := s.planItems(paths)
	if err != nil {
		return nil, "", err
	}
	var hold Hold
	for _, t := range items {
		why, h := s.ItemWrite(t)
		if why != "" {
			return nil, "", ops.Errorf(400, "%s：%s", t.Rel, why)
		}
		hold = hold.merge(h)
	}
	// 选中的里面一项在另一项里面（文件夹和它里面的文件一起选了）：只挪外面那一项
	var out []*Target
	for _, t := range items {
		nested := false
		for _, o := range items {
			if o != t && strings.HasPrefix(lower(t.RealRel), lower(o.RealRel)+"/") {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, t)
		}
	}
	return out, hold, nil
}

// PlanDelete 删除之前查规矩。
func (s *Space) PlanDelete(paths []string) (Hold, error) {
	_, h, err := s.planDelete(paths)
	return h, err
}

// Delete 把几项移进「最近删除」，返回这一批的记录。中途哪一项失败就停下，已经挪进去的那几项照样记成一批（能恢复）。
func (s *Space) Delete(paths []string) (*Batch, error) {
	items, _, err := s.planDelete(paths)
	if err != nil {
		return nil, err
	}
	b, err := s.newBatch("")
	if err != nil {
		return nil, err
	}
	var moveErr error
	for _, t := range items {
		if moveErr = b.add(t); moveErr != nil {
			break
		}
	}
	if err := b.close(); err != nil && moveErr == nil {
		moveErr = err
	}
	if moveErr != nil && b.meta.Count > 0 {
		moveErr = ops.Errorf(ops.CodeOf(moveErr), "已删除 %d 项（可在最近删除中恢复）；%v", b.meta.Count, moveErr)
	}
	return &b.meta, moveErr
}

// batches 「最近删除」里的各批，新的在前。读不出记录的批（删到一半程序没了）也列出来，按文件夹里实际有的算。
func (s *Space) batches() []Batch {
	root, err := s.trashRoot()
	if err != nil {
		return nil
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []Batch
	for _, e := range ents {
		if !e.IsDir() || linkmode.IsLink(e.Type()) || !batchIDRe.MatchString(e.Name()) {
			continue
		}
		out = append(out, s.readBatch(filepath.Join(root, e.Name()), e.Name()))
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID > out[b].ID })
	return out
}

// readBatch 读一批的记录；读不出来时按 files 下面的第一层（及根上的那几项）凑一份。
func (s *Space) readBatch(dir, id string) Batch {
	b := Batch{ID: id, Items: []string{}}
	if f, err := os.Open(filepath.Join(dir, batchMeta)); err == nil {
		data, _ := io.ReadAll(io.LimitReader(f, batchMetaMax))
		f.Close()
		if json.Unmarshal(data, &b) == nil && b.ID == id {
			if b.Items == nil {
				b.Items = []string{}
			}
			return b
		}
	}
	b = Batch{ID: id, Items: []string{}}
	files := filepath.Join(dir, batchFiles)
	_ = filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == files {
			return nil
		}
		// 只认叶子：文件，或空文件夹（删的是整个文件夹时，恢复按文件夹整个放回去，这里列出它里面的文件也一样能恢复）
		if !d.IsDir() || linkmode.IsLink(d.Type()) {
			rel, _ := filepath.Rel(files, p)
			b.Items = append(b.Items, filepath.ToSlash(rel))
			b.Count++
		}
		return nil
	})
	b.Size = treeSize(files)
	if st, err := os.Stat(dir); err == nil {
		b.At = st.ModTime().Format(time.RFC3339)
	}
	return b
}

// TrashList 「最近删除」的清单：每批最多列 50 个原来的路径（Count 是一共几项）。
func (s *Space) TrashList() []Batch {
	out := s.batches()
	for k := range out {
		if len(out[k].Items) > 50 {
			out[k].Items = out[k].Items[:50]
		}
	}
	if out == nil {
		out = []Batch{}
	}
	return out
}

// pruneTrash 只留最近 TrashKeep 批，更早的整批清掉（不顺着链接、目录联接往里删）。
func (s *Space) pruneTrash() {
	bs := s.batches()
	if len(bs) <= TrashKeep {
		return
	}
	root, err := s.trashRoot()
	if err != nil {
		return
	}
	for _, b := range bs[TrashKeep:] {
		_ = removeTree(s, filepath.Join(root, b.ID))
	}
}

// removeTree 删一整个文件夹：先确认它实际在服务器文件夹里、是个真文件夹，再删。os.RemoveAll 在 Windows 上对
// 目录联接、符号链接是先删链接本身（RemoveDirectory 删的是重解析点，不碰它指着的地方），不会顺着删到外面；
// 用例里用 mklink /J 核对过（见 trash_test.go）。
func removeTree(s *Space, abs string) error {
	st, err := os.Lstat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !linkmode.IsPlainDirInfo(st) || !s.inside(abs) {
		return ops.Errorf(400, "要清理的文件夹不对，没有删除")
	}
	return atomicfile.RetryRemove(func() error { return os.RemoveAll(abs) })
}

// batchDir 一批的文件夹，编号要对、要在、要是真文件夹。
func (s *Space) batchDir(id string) (string, error) {
	if !batchIDRe.MatchString(id) {
		return "", ops.Errorf(400, "编号不对")
	}
	root, err := s.trashRoot()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, id)
	st, err := os.Lstat(dir)
	if err != nil {
		return "", ops.Errorf(404, "最近删除里没有这一批（可能已经被清掉了）")
	}
	if !linkmode.IsPlainDirInfo(st) {
		return "", ops.Errorf(400, "最近删除里的这一批不对，没有动")
	}
	return dir, nil
}

type restoreItem struct {
	src    string  // 最近删除里的位置
	parent *Target // 放回去的那一层
	name   string
	dir    bool
}

func (s *Space) planRestore(id string) (string, *Batch, []restoreItem, Hold, error) {
	dir, err := s.batchDir(id)
	if err != nil {
		return "", nil, nil, "", err
	}
	b := s.readBatch(dir, id)
	var items []restoreItem
	var hold Hold
	for _, rel := range b.Items {
		clean, err := CleanRel(rel)
		if err != nil || clean == "" {
			continue
		}
		src := filepath.Join(dir, batchFiles, filepath.FromSlash(clean))
		st, err := os.Lstat(src)
		if err != nil {
			continue // 这一项已经不在了（手动挪走过）
		}
		parent, err := s.Resolve(parentOf(clean))
		if err != nil {
			return "", nil, nil, "", err
		}
		if parent.Exists() {
			why, h := s.IntoWrite(parent)
			if why != "" {
				return "", nil, nil, "", ops.Errorf(400, "%s：%s", clean, why)
			}
			hold = hold.merge(h)
		}
		name := path.Base(clean)
		why, h := s.NewName(parent, name)
		if why != "" && why != "请输入名称" {
			return "", nil, nil, "", ops.Errorf(400, "%s：%s", clean, why)
		}
		hold = hold.merge(h)
		items = append(items, restoreItem{src: src, parent: parent, name: name, dir: st.IsDir()})
	}
	return dir, &b, items, hold, nil
}

// PlanRestore 恢复一批之前查规矩。
func (s *Space) PlanRestore(id string) (Hold, error) {
	_, _, _, h, err := s.planRestore(id)
	return h, err
}

// Restore 把一批放回原来的位置；原位置已有同名的加编号。都放回去以后删掉这一批的文件夹。
func (s *Space) Restore(id string) ([]Moved, error) {
	dir, _, items, _, err := s.planRestore(id)
	if err != nil {
		return nil, err
	}
	var out []Moved
	for _, it := range items {
		if !it.parent.Exists() {
			if err := os.MkdirAll(it.parent.Abs, 0o755); err != nil {
				return out, fsErr("恢复失败", err)
			}
			if !s.inside(it.parent.Abs) {
				return out, ops.Errorf(400, "恢复失败：%s 指到了服务器文件夹外面", it.parent.Rel)
			}
		}
		name := Numbered(it.parent.Abs, it.name, it.dir, map[string]bool{})
		if err := renameNoReplace(it.src, filepath.Join(it.parent.Abs, name)); err != nil {
			return out, fsErr("恢复失败", err)
		}
		out = append(out, Moved{From: joinRel(it.parent.Rel, it.name), To: joinRel(it.parent.Rel, name)})
	}
	if err := removeTree(s, dir); err != nil {
		return out, nil // 都放回去了，只剩空文件夹和记录没删掉：下次列出来是空的一批，可以彻底删除
	}
	return out, nil
}

// Purge 彻底删除一批。返回这一批有几项。
func (s *Space) Purge(id string) (int, error) {
	dir, err := s.batchDir(id)
	if err != nil {
		return 0, err
	}
	n := s.readBatch(dir, id).Count
	if err := removeTree(s, dir); err != nil {
		return 0, fsErr("彻底删除失败", err)
	}
	return n, nil
}
