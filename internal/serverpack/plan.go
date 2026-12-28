package serverpack

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/serverprops"
	"minedeck/internal/winname"
)

// Options 用户在预览里选的净化项。客户端模组一律是禁用（改名成 .jar.disabled），不删。
type Options struct {
	World              string `json:"world,omitempty"`    // 仅允许选择本次扫描列出的存档
	StripResourcePacks bool   `json:"stripResourcePacks"` // 去掉纯资源包（带 data/ 的留着）
	StripShaders       bool   `json:"stripShaders"`       // 去掉光影包
	PromoteWorld       bool   `json:"promoteWorld"`       // 把 saves 里的存档提成服务端的世界
}

// DefaultOptions 三项都开。
func DefaultOptions() Options {
	return Options{StripResourcePacks: true, StripShaders: true, PromoteWorld: true}
}

// ModChoice 一个模组最后怎么处置（mods 下的 jar，按文件名对号）。
type ModChoice struct {
	File    string `json:"file"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Disable bool   `json:"disable"`
	Reason  string `json:"reason,omitempty"` // 分类给的理由，写进说明
}

// PlanInput 算产物清单要的东西。
type PlanInput struct {
	Stage    string
	Scan     *Scan
	Info     PackInfo
	Mods     []ModChoice
	Missing  []Missing
	Options  Options
	JavaArgs string // 写进 variables.txt 的 JAVA_ARGS；空串按模组个数给个内存建议
}

// Entry 产物里的一个文件：从工作区的 Src 复制到产物的 Dest（斜杠分隔）。
type Entry struct {
	Src  string
	Dest string
	Size int64
}

// GenFile MineDeck 写的文件（variables.txt、服务端说明.txt、改过的 server.properties）。
type GenFile struct {
	Dest string
	Data []byte
}

// Plan 产物清单。
type Plan struct {
	Entries       []Entry
	Generated     []GenFile
	Removed       []Item // 没放进产物的（启动器文件、纯资源包、光影、单机残留、多出来的存档）
	LevelName     string // 提成世界时用的文件夹名；没有世界时空着
	LevelNote     string // 整合包自带的 server.properties 里 level-name 不能照用、换成了 world 时的一句说明（写进说明文件和任务日志）
	Bytes         int64  // 产物合计大小（未压缩）
	DisabledMods  int
	KeptMods      int
	PrevDisabled  int // 整合包里本来就禁用的
	disabledNames []ModChoice
}

// 产物根上一律不放的：MineDeck 自己写的两份、启动脚本、eula.txt（同意 EULA 是开服的人自己的事，验证时只写进临时文件夹）。
var rootDrop = map[string]bool{
	"variables.txt": true, ReadmeName: true, "eula.txt": true, "server.properties": true,
	"start.bat": true, "start.sh": true, "start.ps1": true, "run.sh": true, "start.command": true,
}

// ReadmeName 产物里那份中文说明的文件名。
const ReadmeName = "服务端说明.txt"

// 世界文件夹不能和这些重名（小写）。
var reservedRoot = map[string]bool{
	"mods": true, "config": true, "defaultconfigs": true, "kubejs": true, "datapacks": true, "global_packs": true,
	"scripts": true, "schematics": true, "resourcepacks": true, "libraries": true, "logs": true, "crash-reports": true,
	"saves": true, "versions": true, "assets": true, "plugins": true, "world_nether": true, "world_the_end": true,
}

// BuildPlan 按分类、选项算出产物里放什么。只读工作区。
func BuildPlan(ctx context.Context, in PlanInput) (*Plan, error) {
	if in.Scan == nil {
		return nil, errors.New("还没有分析工作区")
	}
	p := &Plan{}
	choice := map[string]ModChoice{}
	for _, m := range in.Mods {
		choice[strings.ToLower(m.File)] = m
	}
	skipPrefix := map[string]string{} // 小写的相对路径（文件或文件夹）→ 原因
	for _, it := range in.Scan.Junk {
		skipPrefix[strings.ToLower(it.Path)] = it.Reason
		p.Removed = append(p.Removed, it)
	}
	if in.Options.StripShaders {
		for _, it := range in.Scan.Shaders {
			skipPrefix[strings.ToLower(it.Path)] = it.Reason
			p.Removed = append(p.Removed, it)
		}
	}
	if in.Options.StripResourcePacks {
		for _, rp := range in.Scan.ResourcePacks {
			if !rp.Keep {
				skipPrefix[strings.ToLower(rp.Path)] = rp.Reason
				p.Removed = append(p.Removed, Item{Path: rp.Path, Reason: rp.Reason, Size: rp.Size})
			}
		}
	}
	// 存档：挑一个提成世界（优先叫 world 的），别的和单机残留不要；不提的话整个 saves 都不要
	var world *World
	if in.Scan.SavesDir != "" {
		if in.Options.PromoteWorld && len(in.Scan.Worlds) > 0 {
			w := pickWorld(in.Scan.Worlds)
			if in.Options.World != "" {
				found := false
				for _, candidate := range in.Scan.Worlds {
					if candidate.Dir == in.Options.World {
						w = candidate
						found = true
						break
					}
				}
				if !found {
					return nil, errors.New("选择的存档已不存在，请重新选择")
				}
			} else if len(in.Scan.Worlds) > 1 && (in.Info.Format == FormatFolder || in.Info.Format == FormatClient) {
				return nil, errors.New("请选择要转为服务器世界的存档")
			}
			world = &w
			name, err := levelNameFor(in.Stage, w.Dir)
			if err != nil {
				return nil, err
			}
			p.LevelName = name
			for _, o := range in.Scan.Worlds {
				if o.Dir != w.Dir {
					p.Removed = append(p.Removed, Item{Path: in.Scan.SavesDir + "/" + o.Dir, Reason: "多出来的存档（服务端只用一个世界）", Size: o.Size, Dir: true})
				}
			}
		} else {
			size, _ := dirSize(filepath.Join(in.Stage, in.Scan.SavesDir))
			why := "单机存档（没有选「提成世界」）"
			if len(in.Scan.Worlds) == 0 {
				why = "单机存档文件夹（里面没有完整的存档）"
			}
			p.Removed = append(p.Removed, Item{Path: in.Scan.SavesDir, Reason: why, Size: size, Dir: true})
		}
	}
	savesLow := strings.ToLower(in.Scan.SavesDir)
	disabledSeen := map[string]modSlot{}
	err := filepath.WalkDir(in.Stage, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if full == in.Stage {
			return nil
		}
		relOS, err := filepath.Rel(in.Stage, full)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		low := strings.ToLower(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if _, skip := skipPrefix[low]; skip {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		dest := rel
		switch {
		case !strings.Contains(rel, "/") && rootDrop[low]:
			return nil
		case inst.IsControlFile(rel):
			return nil
		case savesLow != "" && (low == savesLow || strings.HasPrefix(low, savesLow+"/")):
			if world == nil {
				return nil
			}
			inWorld, ok := strings.CutPrefix(rel, in.Scan.SavesDir+"/"+world.Dir+"/")
			if !ok {
				return nil
			}
			if worldResidue(inWorld) {
				p.Removed = append(p.Removed, Item{Path: rel, Reason: "单机存档里的玩家数据和记录", Size: st.Size()})
				return nil
			}
			dest = p.LevelName + "/" + inWorld
		case strings.HasPrefix(low, "mods/") && !strings.Contains(rel[5:], "/"):
			name := rel[5:]
			lowName := strings.ToLower(name)
			switch {
			case strings.HasSuffix(lowName, ".jar.disabled"):
				p.PrevDisabled++
				if p.dupDisabled(disabledSeen, Entry{Src: full, Dest: dest, Size: st.Size()}, rel, false) {
					return nil
				}
			case strings.HasSuffix(lowName, ".jar"):
				if c, ok := choice[lowName]; ok && c.Disable {
					dest = rel + ".disabled"
					p.DisabledMods++
					p.disabledNames = append(p.disabledNames, c)
					if p.dupDisabled(disabledSeen, Entry{Src: full, Dest: dest, Size: st.Size()}, rel, true) {
						return nil
					}
				} else {
					p.KeptMods++
				}
			}
		}
		p.Entries = append(p.Entries, Entry{Src: full, Dest: dest, Size: st.Size()})
		p.Bytes += st.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(p.Entries, func(i, j int) bool { return p.Entries[i].Dest < p.Entries[j].Dest })
	sort.Slice(p.Removed, func(i, j int) bool { return p.Removed[i].Path < p.Removed[j].Path })
	props, note, err := serverProps(in.Stage, in.Scan.HasProps, p.LevelName)
	if err != nil {
		return nil, err
	}
	if props != nil {
		p.Generated = append(p.Generated, GenFile{Dest: "server.properties", Data: props})
	}
	p.LevelNote = note
	javaArgs := strings.TrimSpace(in.JavaArgs)
	if javaArgs == "" {
		javaArgs = suggestJavaArgs(p.KeptMods)
	}
	p.Generated = append(p.Generated,
		GenFile{Dest: "variables.txt", Data: RenderVariables(in.Info.Core, in.Info.MC, in.Info.Loader, javaArgs)},
		GenFile{Dest: ReadmeName, Data: renderReadme(in, p)},
	)
	for _, g := range p.Generated {
		p.Bytes += int64(len(g.Data))
	}
	return p, nil
}

// modSlot mods 里一个 .jar.disabled 落点已经记下的那一份。
type modSlot struct {
	idx      int    // 在 Entries 里的位置
	rel      string // 工作区里的相对路径
	disabled bool   // 是这次刚禁用的（改了名的）
}

// dupDisabled 同一个模组新旧两份：foo.jar 要禁用、mods 里本来又有 foo.jar.disabled（玩家排错、更新模组时常留下），
// 两份会落到同一个名字（大小写不同也算，Windows 上是同一个文件），压缩包里出现重名条目，开服验证落盘时后一份还被当成
// 和核心重名。留刚禁用的那份（整合包正在用的版本），另一份不要了、列进 Removed（说明文件里有）。
// e 已经处理掉（换进去了或者不要）时返回 true；不重名时记下它的位置、返回 false，由调用方照常放进 Entries。
func (p *Plan) dupDisabled(seen map[string]modSlot, e Entry, rel string, justDisabled bool) bool {
	key := winname.Fold(e.Dest)
	prev, dup := seen[key]
	if !dup {
		seen[key] = modSlot{idx: len(p.Entries), rel: rel, disabled: justDisabled}
		return false
	}
	// 默认不要这一份（它还没放进 Entries、没算进 Bytes）
	keepRel, dropRel, dropSize, dropJust := prev.rel, rel, e.Size, justDisabled
	if justDisabled && !prev.disabled { // 先记下的是本来就禁用的那份：换成这一份
		old := p.Entries[prev.idx]
		p.Bytes += e.Size - old.Size
		p.Entries[prev.idx] = e
		seen[key] = modSlot{idx: prev.idx, rel: rel, disabled: true}
		keepRel, dropRel, dropSize, dropJust = rel, prev.rel, old.Size, false
	}
	if dropJust {
		p.DisabledMods-- // 两份都是刚禁用的：只会出现在区分大小写的文件夹里
	} else {
		p.PrevDisabled--
	}
	p.Removed = append(p.Removed, Item{Path: dropRel, Reason: "和 " + keepRel + " 禁用以后重名，留的是 " + keepRel, Size: dropSize})
	return true
}

func pickWorld(ws []World) World {
	for _, w := range ws {
		if strings.EqualFold(w.Dir, "world") {
			return w
		}
	}
	return ws[0]
}

// levelNameFor 世界文件夹叫什么：存档原来的名字是英文字母、数字、下划线、连字符，又不和根上已有的重名，就用它；否则叫 world。
// 中文名不用：server.properties 是按 ISO-8859-1 读的，写进去要转义，别的开服工具未必照着读。
func levelNameFor(stage, dir string) (string, error) {
	ents, err := os.ReadDir(stage)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, e := range ents {
		taken[strings.ToLower(e.Name())] = true
	}
	ok := func(n string) bool {
		low := strings.ToLower(n)
		return n != "" && len(n) <= 64 && asciiName(n) && !taken[low] && !reservedRoot[low] && !rootDrop[low]
	}
	for _, n := range []string{dir, "world"} {
		if ok(n) {
			return n, nil
		}
	}
	for i := 1; i <= 100; i++ {
		if n := fmt.Sprintf("world_%d", i); ok(n) {
			return n, nil
		}
	}
	return "", errors.New("找不到能用的世界文件夹名")
}

func asciiName(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// serverProps 产物里的 server.properties：工作区带了的照用，提了世界时把 level-name 改成世界文件夹；
// 没带、又提了世界时只写一行 level-name。导入时按这行识别，在导入副本里补上正版验证和允许飞行。
//
// 带的这份是整合包从网上带来的：level-name 指到服务端文件夹外面的，开服时世界会建到外面、改写别处的存档，MineDeck 自己
// 导入时也不收。没提世界时按导入的规矩查（inst.CheckLevelNameData：指到外面、写法有歧义的都不行），不行就换成 world，
// note 里说一句。改和查都按服务端（java.util.Properties）的读法：同一项写几行、空白或冒号分隔、键里带转义、行尾续行，
// 服务端认的和按行切出来的不是一回事。有续行的也算写法有歧义：续行能把一行越界的 level-name 藏过检查，别的开服工具改写
// 被续的那一行（比如改端口）时它又露出来；serverprops.ForcePropData 改出来的把接起来的行合成了一行，没有续行。
func serverProps(stage string, has bool, level string) (data []byte, note string, err error) {
	if !has {
		if level == "" {
			return nil, "", nil
		}
		return []byte("level-name=" + level + "\n"), "", nil
	}
	src, _, ok := foldedFile(stage, "server.properties")
	if !ok {
		return nil, "", nil
	}
	b, err := readSmall(src, 1<<20)
	if err != nil {
		return nil, "", fmt.Errorf("整合包里的 server.properties 读不了：%w", err)
	}
	if level != "" {
		return serverprops.ForcePropData(b, "level-name", level), "", nil
	}
	if serverprops.HasContinuation(b) {
		note = "整合包自带的 server.properties 里有一行以反斜杠结尾、把下一行接了上去，这种写法能把 level-name 藏起来，已经把接起来的行合成一行，level-name 改成 world"
		return serverprops.ForcePropData(b, "level-name", "world"), note, nil
	}
	if name, ok := inst.CheckLevelNameData(b); !ok {
		// 原文进说明文件和任务日志：截短，转义出来的换行这类控制字符换成空格
		name = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, name)
		if r := []rune(name); len(r) > 60 {
			name = string(r[:60]) + "…"
		}
		note = fmt.Sprintf("整合包自带的 server.properties 里 level-name 写的是「%s」，世界会建到服务端文件夹外面，或者这一项的写法有歧义，已经改成 world", name)
		return serverprops.ForcePropData(b, "level-name", "world"), note, nil
	}
	return b, "", nil
}

func foldedFile(root, name string) (string, string, bool) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return "", "", false
	}
	for _, e := range ents {
		if e.Type().IsRegular() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(root, e.Name()), e.Name(), true
		}
	}
	return "", "", false
}

func suggestJavaArgs(mods int) string {
	if mods > 150 {
		return "-Xms2G -Xmx8G"
	}
	if mods > 60 {
		return "-Xms2G -Xmx6G"
	}
	return "-Xms2G -Xmx4G"
}

// ---------- 写产物 ----------

// Sink 产物写到哪里。
type Sink interface {
	File(dest string, size int64, r io.Reader) error
}

// Emit 照清单把产物写进 sink。progress 可以为 nil。
func (p *Plan) Emit(ctx context.Context, sink Sink, progress func(done, total int64)) error {
	var done int64
	for _, e := range p.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := os.Open(e.Src)
		if err != nil {
			return err
		}
		err = sink.File(e.Dest, e.Size, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("写 %s 失败：%w", e.Dest, err)
		}
		done += e.Size
		if progress != nil {
			progress(done, p.Bytes)
		}
	}
	for _, g := range p.Generated {
		if err := sink.File(g.Dest, int64(len(g.Data)), strings.NewReader(string(g.Data))); err != nil {
			return fmt.Errorf("写 %s 失败：%w", g.Dest, err)
		}
	}
	return nil
}

// DirSink 写进一个文件夹。Skip 给了时，它说不要的文件不写（开服验证时，和刚装好的核心重名的以核心为准）；
// Wrap 给了时，写文件经它包一层（查磁盘余量）。
type DirSink struct {
	Root    string
	Skip    func(dest string) bool
	Wrap    func(w io.Writer) io.Writer
	Skipped []string
}

func (s *DirSink) File(dest string, size int64, r io.Reader) error {
	target, err := stagePath(s.Root, dest)
	if err != nil {
		return err
	}
	if s.Skip != nil && s.Skip(dest) {
		s.Skipped = append(s.Skipped, dest)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	var w io.Writer = f
	if s.Wrap != nil {
		w = s.Wrap(f)
	}
	_, err = io.Copy(w, io.LimitReader(r, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ZipSink 写进一个 zip。jar、zip 这类本来就压过的直接存，别的压缩。
type ZipSink struct {
	W   *zip.Writer
	At  time.Time
	dir map[string]bool
}

func (s *ZipSink) File(dest string, size int64, r io.Reader) error {
	if s.dir == nil {
		s.dir = map[string]bool{}
	}
	// 先写各级文件夹条目：有的解压工具和 Windows 自带的解压对没有文件夹条目的 zip 处理得不好
	for d := path.Dir(dest); d != "." && d != "/" && !s.dir[d]; d = path.Dir(d) {
		s.dir[d] = true
		if _, err := s.W.CreateHeader(&zip.FileHeader{Name: d + "/", Modified: s.At}); err != nil {
			return err
		}
	}
	h := &zip.FileHeader{Name: dest, Modified: s.At, Method: zip.Deflate}
	low := strings.ToLower(dest)
	for _, ext := range []string{".jar", ".jar.disabled", ".zip", ".png", ".ogg", ".mca"} {
		if strings.HasSuffix(low, ext) {
			h.Method = zip.Store
		}
	}
	h.SetMode(0o644)
	w, err := s.W.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.LimitReader(r, size+1))
	return err
}
