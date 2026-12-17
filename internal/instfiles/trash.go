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
	"sync"
	"sync/atomic"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/inst"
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
	batchMetaMax = 32 << 20 // 覆盖批次最多 UnzipMaxFiles 项，路径平均三百字以内都放得下；超了按文件夹里实际有的凑（见 readBatch）
	partSuffix   = ".part"  // 还没做完的一批：做完改成正式的编号，「最近删除」里不列、不清理（见 batches）
)

var batchIDRe = regexp.MustCompile(`^\d{8}-\d{6}\.\d{3}-\d+(\.part)?$`)

// activeBatches 这个进程里正在做的批次（「编号.part」文件夹的完整路径，小写）。只有这里登记着的才算还在做；
// 没登记的「编号.part」是上次做到一半程序没了（或者做完那一下改名失败）留下的，照常列出来、能恢复、能彻底删除。
// 以前按文件夹一小时内动没动过来分，上传一个大文件超过一小时、两次覆盖之间没碰文件夹时，还在用的一批会被当成留下的
// （2026-12-17 Codex 第二轮复审）。
var activeBatches sync.Map

func batchKey(dir string) string { return strings.ToLower(filepath.Clean(dir)) }

// partBusy dir 这一批是不是还在做。列清单、按编号恢复和彻底删除都把它当成不存在。
func partBusy(dir string) bool {
	if !strings.HasSuffix(dir, partSuffix) {
		return false
	}
	_, ok := activeBatches.Load(batchKey(dir))
	return ok
}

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
	dir  string // 这一批的文件夹（做的过程中是「编号.part」，close 时改成正式的编号）
	root string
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
	// 先建「编号.part」：做到一半的一批不出现在「最近删除」里，不会被别的窗口恢复、彻底删除，也不会被清理旧批次带走
	// （2026-12-17 Codex 复审：上传覆盖第一份旧文件就建了批次，后面的还在传时那一批就能被动）
	dir := filepath.Join(root, id+partSuffix)
	activeBatches.Store(batchKey(dir), struct{}{}) // 先登记再建：建好的那一刻别的请求就看得到它在做
	if err := os.Mkdir(dir, 0o755); err != nil {
		activeBatches.Delete(batchKey(dir))
		return nil, fsErr("建放已删除文件的文件夹失败", err)
	}
	return &batch{s: s, dir: dir, root: root, meta: Batch{ID: id, At: now.Format(time.RFC3339), Why: why, Items: []string{}}}, nil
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
	defer activeBatches.Delete(batchKey(filepath.Join(b.root, b.meta.ID+partSuffix))) // 不管成没成，这一批都不再「在做」
	if b.meta.Count == 0 {
		_ = os.RemoveAll(b.dir)
		return nil
	}
	data, _ := json.MarshalIndent(b.meta, "", "  ")
	if err := atomicfile.Write(filepath.Join(b.dir, batchMeta), data, 0o644); err != nil {
		return fsErr("记下删除记录失败", err)
	}
	if err := renameNoReplace(b.dir, filepath.Join(b.root, b.meta.ID)); err != nil {
		return fsErr("记下删除记录失败", err) // 东西都在「编号.part」里，不再登记为在做，照样列出来、能恢复
	}
	b.dir = filepath.Join(b.root, b.meta.ID)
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
		if partBusy(filepath.Join(root, e.Name())) { // 还在做的一批不列；没登记的「编号.part」是上次留下的，照常列出来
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
	meta := filepath.Join(dir, batchMeta)
	if st, err := os.Lstat(meta); err != nil || !st.Mode().IsRegular() {
		meta = "" // 不是普通文件（被换成了链接）：不读，按文件夹里实际有的凑
	}
	if f, err := os.Open(meta); meta != "" && err == nil {
		data, _ := io.ReadAll(io.LimitReader(f, batchMetaMax))
		f.Close()
		if json.Unmarshal(data, &b) == nil && (b.ID == id || b.ID+partSuffix == id) {
			b.ID = id
			if b.Items == nil {
				b.Items = []string{}
			}
			return b
		}
	}
	b = scanBatch(dir, id)
	if st, err := os.Stat(dir); err == nil {
		b.At = st.ModTime().Format(time.RFC3339)
	}
	return b
}

// scanBatch 按一批的 files 文件夹里实际有的凑一份记录：只认叶子——文件、链接和空文件夹（删的是整个文件夹时，
// 列出它里面的东西也一样能恢复；空文件夹不列就会在恢复时丢掉，2026-12-17 Codex 第二轮复审）。
func scanBatch(dir, id string) Batch {
	b := Batch{ID: id, Items: []string{}}
	files := filepath.Join(dir, batchFiles)
	_ = filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == files {
			return nil
		}
		leaf := !d.IsDir() || linkmode.IsLink(d.Type())
		if !leaf {
			if ents, err := os.ReadDir(p); err == nil && len(ents) == 0 {
				leaf = true
			}
		}
		if leaf {
			rel, _ := filepath.Rel(files, p)
			b.Items = append(b.Items, filepath.ToSlash(rel))
			b.Count++
		}
		return nil
	})
	b.Size = treeSize(files)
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
	if partBusy(dir) {
		return "", ops.Errorf(404, "最近删除里没有这一批（可能还在删除中）")
	}
	return dir, nil
}

type restoreItem struct {
	src      string  // 最近删除里的位置
	parent   *Target // 放回去的那一层
	name     string
	dir      bool
	keepName bool // 代理端主配置：只按原名放回，原位置有了就不放（见 planRestore）
}

func (s *Space) planRestore(id string) (string, *Batch, []restoreItem, Hold, error) {
	dir, err := s.batchDir(id)
	if err != nil {
		return "", nil, nil, "", err
	}
	realDir, err := inst.RealPathStrict(dir)
	if err != nil {
		return "", nil, nil, "", ops.Errorf(400, "查不清最近删除里这一批实际在哪里，没有恢复")
	}
	b := s.readBatch(dir, id)
	var items []restoreItem
	var hold Hold
	for _, rel := range b.Items {
		clean, err := CleanRel(rel)
		if err != nil || clean == "" {
			return "", nil, nil, "", ops.Errorf(400, "这一批的记录不对（%s），没有恢复", rel)
		}
		src := filepath.Join(dir, batchFiles, filepath.FromSlash(clean))
		st, err := os.Lstat(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue // 这一项已经不在了（手动挪走过）
		}
		if err != nil { // 在、却读不了（被占用、没权限）：不当它不在，不然恢复完会连它一起把这一批删掉
			return "", nil, nil, "", ops.Errorf(400, "读不了最近删除里的 %s：%v", clean, err)
		}
		// 来源实际要在这一批里面：中间哪一级被换成了指到别处的联接，就不经它挪东西（2026-12-17 Codex 复审）
		for _, p := range []string{src, filepath.Dir(src)} {
			if real, err := inst.RealPathStrict(p); err != nil || !inst.InsideReal(realDir, real) {
				return "", nil, nil, "", ops.Errorf(400, "最近删除里的 %s 指到了别处，没有恢复", clean)
			}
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
		if why != "" {
			return "", nil, nil, "", ops.Errorf(400, "%s：%s", clean, why)
		}
		hold = hold.merge(h)
		if st.IsDir() { // 整个文件夹放回去：里面的东西最后落到哪里也要查（会不会落进 config/minedeck、存档）
			why, h = s.treeWhy(src, joinRel(parent.RealRel, name))
			if why != "" {
				return "", nil, nil, "", ops.Errorf(400, "%s：%s", clean, why)
			}
			hold = hold.merge(h)
		}
		// 代理端主配置（根上的 forwarding.secret、velocity.toml、config.yml）原位置已经有一份：不加编号放回去。
		// 加了编号的副本按文件身份认不出是主配置，局域网就能读到旧的密钥（2026-12-17 Codex 复审）
		keep := parent.RealRel == "" && proxyMainName(name)
		if keep {
			if hit, ok := Sibling(parent.Abs, name); ok {
				return "", nil, nil, "", ops.Errorf(409, "原位置已有 %s，请先处理现在的这一份再恢复", hit)
			}
		}
		items = append(items, restoreItem{src: src, parent: parent, name: name, dir: st.IsDir(), keepName: keep})
	}
	return dir, &b, items, hold, nil
}

// proxyMainName 是不是代理端根目录主配置的名字（不分大小写）。
func proxyMainName(name string) bool {
	for _, spec := range ops.ProxyMainFiles {
		if strings.EqualFold(spec.Name, name) {
			return true
		}
	}
	return false
}

// PlanRestore 恢复一批之前查规矩。
func (s *Space) PlanRestore(id string) (Hold, error) {
	_, _, _, h, err := s.planRestore(id)
	return h, err
}

// Restore 把一批放回原来的位置；原位置已有同名的加编号（代理端主配置除外，见 planRestore）。
// 只有这一批里的东西都放回去了才删掉这一批的文件夹；还有没放回去的（中途出错、读不了），这一批留着，报错说已经恢复了几项、还剩几项。
func (s *Space) Restore(id string) ([]Moved, error) {
	dir, b, items, _, err := s.planRestore(id)
	if err != nil {
		return nil, err
	}
	return s.applyRestore(dir, b, items)
}

// applyRestore 照 planRestore 排好的一项一项放回去。和 planRestore 分开写，是为了用例能让两次恢复交错着做。
func (s *Space) applyRestore(dir string, b *Batch, items []restoreItem) ([]Moved, error) {
	var out []Moved
	fail := func(err error) ([]Moved, error) {
		s.rewriteBatch(dir, b)
		if len(out) > 0 {
			return out, ops.Errorf(ops.CodeOf(err), "已恢复 %d 项，其余留在最近删除里；%v", len(out), err)
		}
		return out, err
	}
	for _, it := range items {
		if !it.parent.Exists() {
			if err := os.MkdirAll(it.parent.Abs, 0o755); err != nil {
				return fail(fsErr("恢复失败", err))
			}
			if !s.inside(it.parent.Abs) {
				return fail(ops.Errorf(400, "恢复失败：%s 指到了服务器文件夹外面", it.parent.Rel))
			}
		}
		name := it.name
		if !it.keepName {
			name = Numbered(it.parent.Abs, it.name, it.dir, map[string]bool{})
		}
		if err := renameNoReplace(it.src, filepath.Join(it.parent.Abs, name)); err != nil {
			if it.keepName && errors.Is(err, fs.ErrExist) { // 计划以后原位置又有了一份（另一个窗口刚恢复了另一批）：不加编号
				return fail(ops.Errorf(409, "原位置已有 %s，请先处理现在的这一份再恢复", it.name))
			}
			return fail(fsErr("恢复失败", err))
		}
		out = append(out, Moved{From: joinRel(it.parent.Rel, it.name), To: joinRel(it.parent.Rel, name)})
	}
	if left := leftovers(filepath.Join(dir, batchFiles)); left > 0 {
		s.rewriteBatch(dir, b)
		return out, ops.Errorf(409, "已恢复 %d 项；还有 %d 项没能恢复，留在最近删除里", len(out), left)
	}
	_ = removeTree(s, dir) // 都放回去了：只剩空文件夹和记录，删不掉下次列出来是空的一批，可以彻底删除
	return out, nil
}

// rewriteBatch 恢复了一部分以后，按这一批里实际还剩的重写记录（时间、原因照旧）：清单上不再列已经放回去的，
// 记录里漏了的也列出来、下次能恢复（2026-12-17 Codex 第二轮复审）。写不成就算了，下次照旧按记录走。
func (s *Space) rewriteBatch(dir string, b *Batch) {
	rest := scanBatch(dir, b.ID)
	rest.At, rest.Why = b.At, b.Why
	if strings.HasSuffix(rest.ID, partSuffix) {
		rest.ID = strings.TrimSuffix(rest.ID, partSuffix)
	}
	data, _ := json.MarshalIndent(rest, "", "  ")
	_ = atomicfile.Write(filepath.Join(dir, batchMeta), data, 0o644)
}

// leftovers 一批的 files 文件夹里还剩几样东西（文件、链接；空文件夹不算）。读不了的（包括 files 本身）算还在。
func leftovers(files string) int {
	n := 0
	_ = filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p != files || !errors.Is(err, fs.ErrNotExist) {
				n++
			}
			return nil
		}
		if p != files && (!d.IsDir() || linkmode.IsLink(d.Type())) {
			n++
		}
		return nil
	})
	return n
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
