package instfiles

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
)

// 上传、解压、复制、压缩先把数据写进 StageDir 下这一次自己的文件夹，写完一个放一个（整个改名过去），
// 中途断了不会在服务器文件夹里留下半截文件。临时文件夹做完（成功、失败、取消）当场删掉；异常退出留下的由 SweepStaging 清。

var stageSeq atomic.Uint64

type stage struct {
	s   *Space
	dir string
}

// stageRoot 临时文件夹的根，确认它实际在服务器文件夹里（.minedeck 被换成指到外面的联接时，临时文件会写到外面去）。
func (s *Space) stageRoot() (string, error) {
	root := filepath.Join(s.Dir, filepath.FromSlash(StageDir))
	if !s.inside(root) {
		return "", ops.Errorf(400, "放临时文件的文件夹指到了服务器文件夹外面，或者查不清在哪里")
	}
	return root, nil
}

func (s *Space) newStage() (*stage, error) {
	root, err := s.stageRoot()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fsErr("建临时文件夹失败", err)
	}
	dir := filepath.Join(root, fmt.Sprintf("%d-%d", time.Now().UnixNano(), stageSeq.Add(1)))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, fsErr("建临时文件夹失败", err)
	}
	if !s.inside(dir) {
		_ = os.Remove(dir)
		return nil, ops.Errorf(400, "放临时文件的文件夹指到了服务器文件夹外面")
	}
	return &stage{s: s, dir: dir}, nil
}

func (st *stage) tempFile() (*os.File, error) { return os.CreateTemp(st.dir, "f-*.part") }

func (st *stage) close() { _ = removeTree(st.s, st.dir) }

// SweepStaging 清掉服务器文件夹里文件管理的临时文件夹中 minAge 以上没动过的东西（上次传到一半程序没了留下的）。
// 先确认临时文件夹实际在服务器文件夹里、是个真文件夹，不顺着链接、目录联接往里删。启动时对每台服务器调一次。
// 返回清掉了几项。
func SweepStaging(dir string, minAge time.Duration) int {
	s, err := Open(dir, false, false)
	if err != nil {
		return 0
	}
	root, err := s.stageRoot()
	if err != nil {
		return 0
	}
	st, err := os.Lstat(root)
	if err != nil || !linkmode.IsPlainDirInfo(st) {
		return 0
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < minAge {
			continue
		}
		p := filepath.Join(root, e.Name())
		if linkmode.IsLink(info.Mode()) || !info.IsDir() {
			if os.Remove(p) == nil { // 链接只删链接本身
				n++
			}
			continue
		}
		if removeTree(s, p) == nil {
			n++
		}
	}
	return n
}

// ---- 进来的东西（上传、解压）：先核对，再一个一个放 ----

// Incoming 一个要放进来的文件：Name 是相对目标文件夹的路径（上传文件夹、压缩包里带子路径）。
type Incoming struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Refused 一个放不进来的文件和原因。
type Refused struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// Check 上传、解压之前核对的结果。
type Check struct {
	To        string    `json:"to"`
	Count     int       `json:"count"`
	Total     int64     `json:"total"`
	Limit     int64     `json:"limit"`
	Conflicts []string  `json:"conflicts"`
	Refused   []Refused `json:"refused"`
}

// 放进来的东西同名的怎么办。
const (
	ModeOverwrite = "overwrite" // 覆盖：旧的那份移进「最近删除」；文件夹合并
	ModeSkip      = "skip"      // 跳过：最上面一层同名的整项不放
	ModeRename    = "rename"    // 保留两份：最上面一层改名加编号
)

func validMode(m string) bool { return m == ModeOverwrite || m == ModeSkip || m == ModeRename }

// incomingWhy 一个进来的文件能不能放到 dest 下的 name：路径每一段能用、落点不是 MineDeck 自己的东西、开着服时不进存档；
// 同一位置已有的东西不能被覆盖（开着服的插件 jar、MineDeck 自己的文件）也算放不进来。
func (s *Space) incomingWhy(dest *Target, name string) (why string, hold Hold) {
	clean, err := CleanRel(name)
	if err != nil || clean == "" {
		return "路径不对", ""
	}
	segs := strings.Split(clean, "/")
	for _, seg := range segs {
		if w := NameWhy(seg); w != "" {
			return w, ""
		}
	}
	// 按真实落点判，不按请求里写的路径：中间那一段写成 Windows 短文件名（MINEDE~1 就是 .minedeck）、
	// 大小写不同、经过指到里面的目录联接，都要还原成磁盘上实际的位置再查（2026-12-17 用例查出来的）
	t, err := s.Resolve(joinRel(dest.Rel, clean))
	if err != nil {
		if ops.CodeOf(err) == 404 { // 隐藏的（MineDeck 的临时文件、新建记号）
			return whyReserved, ""
		}
		// Linux、macOS 上经过一个文件往下找会直接报「不是目录」，解析就失败了，走不到下面同一查
		if w := midFileWhy(dest.Abs, segs); w != "" {
			return w, ""
		}
		return "路径不对", ""
	}
	real := t.RealRel
	low := lower(real)
	if s.hidden(real) || lower(filepath.Base(clean)) == lower(inst.CreatingMarker) {
		return whyReserved, ""
	}
	if ownWhy(real) != "" {
		return "MineDeck 的内部文件，不能覆盖或放入", ""
	}
	if s.levelBad || s.isWorld(real) {
		if s.Running {
			if s.levelBad {
				return whyLevelLive, ""
			}
			return whyWorldLive, ""
		}
		hold = hold.merge(inst.FilesWorldHold)
	}
	if w := midFileWhy(dest.Abs, segs); w != "" {
		return w, ""
	}
	// 已有的那一项（同一个位置）：是文件夹的不能被一个文件顶掉；是文件的看能不能被覆盖
	if t.Exists() {
		if t.IsDir() {
			return "已有同名的文件夹，不能用文件覆盖", ""
		}
		w, h := s.ItemWrite(t)
		if w != "" {
			return w, ""
		}
		hold = hold.merge(h)
	}
	if liveJar(low) && !s.Running {
		hold = hold.merge(inst.FilesJarHold)
	}
	return "", hold
}

// midFileWhy 路径中间那几层已经有同名的文件（不是文件夹）：放不进去，也不替人把那个文件挪走。
func midFileWhy(destAbs string, segs []string) string {
	for k := 1; k < len(segs); k++ {
		if st, err := os.Lstat(filepath.Join(destAbs, filepath.FromSlash(strings.Join(segs[:k], "/")))); err == nil && !st.IsDir() {
			return "已有同名的文件「" + strings.Join(segs[:k], "/") + "」，不能当文件夹用"
		}
	}
	return ""
}

// heldEnough 这一次操作占着的位（held）够不够放一个要求 need 的文件：要碰存档的必须占着存档那一种，
// 要碰 jar 的至少占着一种维护位。不够说明开始以后服务器的状态变了（比如 level-name 改了），这个文件不放。
func heldEnough(held, need Hold) bool {
	switch need {
	case "":
		return true
	case inst.FilesWorldHold:
		return held == inst.FilesWorldHold
	}
	return held != ""
}

// check 核对一批进来的文件：限额、名字、同名（按最上面一层算，不分大小写）、放不进来的。
func (s *Space) check(dest *Target, files []Incoming, limit int64) (*Check, Hold, error) {
	if !dest.Exists() {
		return nil, "", ops.Errorf(404, "没有 %s", dest.Rel)
	}
	if why := s.ReadWhy(dest); why != "" {
		return nil, "", ops.Errorf(403, "%s", why)
	}
	why, hold := s.IntoWrite(dest)
	if why != "" {
		return nil, "", ops.Errorf(400, "%s", why)
	}
	c := &Check{To: dest.Rel, Limit: limit, Conflicts: []string{}, Refused: []Refused{}}
	seen := map[string]string{}
	tops := map[string]bool{}
	for _, f := range files {
		key := lower(f.Name)
		if prev, dup := seen[key]; dup {
			c.Refused = append(c.Refused, Refused{f.Name, "和「" + prev + "」只差大小写"})
			continue
		}
		seen[key] = f.Name
		w, h := s.incomingWhy(dest, f.Name)
		if w != "" {
			c.Refused = append(c.Refused, Refused{f.Name, w})
			continue
		}
		hold = hold.merge(h)
		c.Count++
		c.Total += f.Size
		top := strings.SplitN(f.Name, "/", 2)[0]
		if _, hit := Sibling(dest.Abs, top); hit && !tops[lower(top)] {
			tops[lower(top)] = true
			c.Conflicts = append(c.Conflicts, top)
		}
	}
	return c, hold, nil
}

// placer 把临时文件放进目标文件夹，同名的按 mode 处理。
type placer struct {
	s     *Space
	dest  *Target
	mode  string
	held  Hold              // 这一次操作占着的位（见 heldEnough）
	tops  map[string]string // 最上面一层的名字（小写） → 实际放成的名字；"" 表示这一整项跳过
	taken map[string]bool
	over  *batch // 覆盖掉的旧东西放进这一批（第一次覆盖时才开）

	// WorldTouched 真的往存档里放了东西（上传按目标往大里占了存档的位，没放进存档的话做完不清 WorldFrom）
	WorldTouched bool `json:"-"`

	Saved   []string `json:"saved"`
	Skipped []string `json:"skipped"`
	Renamed []Moved  `json:"renamed"`
	Size    int64    `json:"size"`
}

func (s *Space) newPlacer(dest *Target, mode string) *placer {
	return &placer{s: s, dest: dest, mode: mode, held: s.Held, tops: map[string]string{}, taken: map[string]bool{},
		Saved: []string{}, Skipped: []string{}, Renamed: []Moved{}}
}

// top 最上面一层放成什么名字（第一次碰到时按 mode 定下来）。
func (p *placer) top(top string, isDir bool) (string, bool) {
	if name, ok := p.tops[lower(top)]; ok {
		return name, name != ""
	}
	name := top
	if hit, ok := Sibling(p.dest.Abs, top); ok {
		switch p.mode {
		case ModeSkip:
			name = ""
		case ModeRename:
			name = Numbered(p.dest.Abs, top, isDir, p.taken)
			p.Renamed = append(p.Renamed, Moved{From: joinRel(p.dest.Rel, top), To: joinRel(p.dest.Rel, name)})
		default:
			name = hit // 覆盖、合并：用磁盘上那个名字，不另起一个只差大小写的
		}
	}
	p.tops[lower(top)] = name
	return name, name != ""
}

// place 把临时文件 tmp 放到目标文件夹下的 rel（已经核对过的路径）。
func (p *placer) place(tmp, rel string, size int64) error {
	segs := strings.Split(rel, "/")
	top, ok := p.top(segs[0], len(segs) > 1)
	if !ok {
		p.Skipped = append(p.Skipped, joinRel(p.dest.Rel, rel))
		return nil
	}
	segs[0] = top
	final := strings.Join(segs, "/")
	// 每一次放之前都重新走一遍路径关：中间那几层可能是刚被换成指到外面的联接；要碰存档、jar 的，这一次得占着维护位
	why, need := p.s.incomingWhy(p.dest, final)
	if why != "" {
		return ops.Errorf(400, "%s：%s", final, why)
	}
	if !heldEnough(p.held, need) {
		return ops.Errorf(409, "%s：服务器的状态变了，没有放入，请刷新后重试", final)
	}
	world := need == inst.FilesWorldHold // 真的改了存档里的东西才记 WorldTouched（挪走旧文件、放进新文件以后）
	t, err := p.s.Resolve(joinRel(p.dest.Rel, final))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(t.Abs), 0o755); err != nil {
		return fsErr("建文件夹失败（"+final+"）", err)
	}
	if !p.s.inside(filepath.Dir(t.Abs)) {
		return ops.Errorf(400, "%s 指到了服务器文件夹外面", final)
	}
	if t.Exists() {
		if p.mode != ModeOverwrite {
			// 跳过、保留两份时，最上面一层同名的在 top 里已经处理过了（跳过，或者换了个新名字），里面的东西不会撞名；
			// 走到这里说明核对以后又冒出来一个同名的（另一个窗口刚放进去的）：不覆盖（2026-12-17 Codex 第二轮复审）
			return ops.Errorf(409, "%s：已存在同名项", final)
		}
		if why, _ := p.s.ItemWrite(t); why != "" {
			return ops.Errorf(400, "%s：%s", final, why)
		}
		if p.over == nil {
			if p.over, err = p.s.newBatch("覆盖"); err != nil {
				return err
			}
		}
		if err := p.over.add(t); err != nil {
			return err
		}
		p.WorldTouched = p.WorldTouched || world
	}
	if err := renameNoReplace(tmp, t.Abs); err != nil {
		return fsErr("放入失败（"+final+"）", err)
	}
	p.WorldTouched = p.WorldTouched || world
	p.Saved = append(p.Saved, t.Rel)
	p.Size += size
	return nil
}

// mkdir 进来的一个空文件夹（压缩包里的目录项）。
func (p *placer) mkdir(rel string) error {
	segs := strings.Split(rel, "/")
	top, ok := p.top(segs[0], true)
	if !ok {
		return nil
	}
	segs[0] = top
	final := strings.Join(segs, "/")
	why, need := p.s.incomingWhy(p.dest, final)
	if why != "" {
		return ops.Errorf(400, "%s：%s", final, why)
	}
	if !heldEnough(p.held, need) {
		return ops.Errorf(409, "%s：服务器的状态变了，没有建这个文件夹，请刷新后重试", final)
	}
	t, err := p.s.Resolve(joinRel(p.dest.Rel, final))
	if err != nil {
		return err
	}
	if t.Exists() {
		return nil
	}
	if err := os.MkdirAll(t.Abs, 0o755); err != nil {
		return fsErr("建文件夹失败（"+final+"）", err)
	}
	p.WorldTouched = p.WorldTouched || need == inst.FilesWorldHold
	return nil
}

func (p *placer) close() error {
	if p.over != nil {
		return p.over.close()
	}
	return nil
}

// sessionLock 存档里的运行锁。服务端开着时锁着它的内容：打得开，读不了，带上它整个文件夹都复制、打包不成。
// 里面没有存档数据，服务端每次打开存档都会重写，不带也不缺东西（备份、打包交接包也都不带）。
const sessionLock = "session.lock"

// walkFiles 遍历一项（文件或文件夹）里的普通文件和文件夹，不顺着链接、目录联接走，跳过隐藏的（临时文件）和文件夹里的 session.lock。
// fn 的 rel 是相对这一项所在那一层的路径（斜杠），isDir 为 true 时是文件夹；links 数跳过了几个链接。
func (s *Space) walkFiles(t *Target, fn func(abs, rel string, d fs.DirEntry) error) (links int, err error) {
	base := filepath.Dir(t.Abs)
	err = filepath.WalkDir(t.Abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(base, p)
		rel = filepath.ToSlash(rel)
		if linkmode.IsLink(d.Type()) || d.Type()&fs.ModeSymlink != 0 {
			links++
			return nil
		}
		real := joinRel(parentOf(t.RealRel), rel)
		// 隐藏的不带；局域网设备读不到的（.minedeck、config/minedeck）打包、复制文件夹时也不带（2026-12-17 用例查出来的）
		if s.hidden(real) || (s.LAN && lanNoRead(real)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// 单独选中它时照常读，读不了就报出来，不当成做完了
		if p != t.Abs && !d.IsDir() && strings.EqualFold(d.Name(), sessionLock) {
			return nil
		}
		return fn(p, rel, d)
	})
	return links, err
}
