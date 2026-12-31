package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/hostdlg"
	"minedeck/internal/inst"
	"minedeck/internal/instfiles"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
)

// 详情页「文件」（文件管理，2026-12-16）的操作。方案见 docs/计划/2026-12-16-文件管理.md，接口见 docs/设计与参考/API.md「服务器文件」。
//
//   - 全部仅人工：AI 助手、MCP、游戏内 AI、定时任务都调不了，也不在 AI 的工具清单里。给 AI 用的 instance.config.* 不变。
//   - 局域网设备要全局设置里的两个开关（app.LANFiles）：读的要「浏览和下载」，写的要「上传、修改和删除」。本机不看开关。
//   - 路径关、MineDeck 自己的文件、开着服时的存档和 jar、局域网的密钥这些规矩在 internal/instfiles。这里管权限、锁、
//     编辑区的读写（和代理配置页同一套：保留编码和换行、先备份、指纹不对回 409）、后台任务和操作记录。
//   - 锁：先按规矩算出要占什么（instfiles.Hold），空的登记「修改文件」（UseFilesInstance），不空的占维护位
//     （BeginWorldChangeInstance，要求已停止、占着时不能启动）。占上以后重新开一个 Space 再查一遍规矩再动手。

const (
	whyLANNoRead  = "开服电脑未允许局域网设备浏览文件"
	whyLANNoWrite = "开服电脑未允许局域网设备修改文件"
)

// filesAccess 局域网设备的开关：读要「浏览和下载」，写要「上传、修改和删除」。本机不看。
func filesAccess(c ops.Caller, write bool) error {
	if c.Local {
		return nil
	}
	read, w := app.LANFiles()
	if !read {
		return ops.Errorf(403, whyLANNoRead)
	}
	if write && !w {
		return ops.Errorf(403, whyLANNoWrite)
	}
	return nil
}

// filesWriteHold 整页的写会不会被拦（给列表的 write 字段）：局域网没开写、或者有任务占着这台服务器。
func (c *cat) filesWriteHold(caller ops.Caller, name string) string {
	if !caller.Local {
		if _, w := app.LANFiles(); !w {
			return whyLANNoWrite
		}
	}
	return c.Mgr.FilesBusy(name)
}

func (c *cat) filesSpace(caller ops.Caller, i *inst.Instance) (*instfiles.Space, error) {
	return instfiles.Open(i.Dir, i.Status() != "stopped", !caller.Local)
}

// filesOpen 读操作的开头：查开关、取实例、开 Space。
func (c *cat) filesOpen(caller ops.Caller, name string, write bool) (*inst.Instance, *instfiles.Space, error) {
	if err := filesAccess(caller, write); err != nil {
		return nil, nil, err
	}
	i, err := c.get(name)
	if err != nil {
		return nil, nil, err
	}
	s, err := c.filesSpace(caller, i)
	if err != nil {
		return nil, nil, err
	}
	return i, s, nil
}

// filesLock 按 hold 占位：空的登记「修改文件」，不空的占维护位。
func (c *cat) filesLock(i *inst.Instance, hold instfiles.Hold) (func(), error) {
	var release func()
	var err error
	if hold == "" {
		release, err = c.Mgr.UseFilesInstance(i)
	} else {
		release, err = c.Mgr.BeginWorldChangeInstance(i, string(hold))
	}
	if err != nil {
		return nil, ops.Wrap(400, err)
	}
	return release, nil
}

// filesLocked 写操作的固定流程：查开关 → 按 plan 算要占什么 → 占上 → 重开 Space、再按 plan 查一遍 → 交给 do。
// 返回的 release 由调用方放（后台任务要等任务做完再放）。
func (c *cat) filesLocked(caller ops.Caller, name string, plan func(*instfiles.Space) (instfiles.Hold, error)) (*inst.Instance, *instfiles.Space, func(), error) {
	i, s, err := c.filesOpen(caller, name, true)
	if err != nil {
		return nil, nil, nil, err
	}
	hold, err := plan(s)
	if err != nil {
		return nil, nil, nil, err
	}
	release, err := c.filesLock(i, hold)
	if err != nil {
		return nil, nil, nil, err
	}
	fail := func(err error) (*inst.Instance, *instfiles.Space, func(), error) {
		release()
		return nil, nil, nil, err
	}
	if s, err = c.filesSpace(caller, i); err != nil {
		return fail(err)
	}
	h2, err := plan(s)
	if err != nil {
		return fail(err)
	}
	if h2 != "" && hold == "" { // 占之前不用停服、现在要了（有人刚改了 level-name 之类）：不在没占位的情况下动存档
		return fail(ops.Errorf(409, "服务器的状态变了，请刷新后重试"))
	}
	s.Held = hold // 上传、解压一个个放文件时据此核对（instfiles.heldEnough）
	return i, s, release, nil
}

func (c *cat) filesDo(caller ops.Caller, name string, plan func(*instfiles.Space) (instfiles.Hold, error), do func(*inst.Instance, *instfiles.Space) (any, error)) (any, error) {
	i, s, release, err := c.filesLocked(caller, name, plan)
	if err != nil {
		return nil, err
	}
	defer release()
	return do(i, s)
}

// filesTask 长的写（复制、压缩、解压）当后台任务做：占好位以后起任务，任务做完再放。返回 {taskId}。
func (c *cat) filesTask(caller ops.Caller, name, title, label string, plan func(*instfiles.Space) (instfiles.Hold, error),
	run func(ctx context.Context, s *instfiles.Space, progress instfiles.Progress) (map[string]any, error), extra map[string]any) (any, error) {
	i, s, release, err := c.filesLocked(caller, name, plan)
	if err != nil {
		return nil, err
	}
	t, ctx := c.Mgr.Tasks.New(title, []string{label})
	t.SetKind("files")
	t.SetInst(i.Name)
	t.EnableCancel()
	t.StartStep(0)
	go func() {
		defer release()
		res, err := run(ctx, s, t.ProgressWith(label, tasks.Progress{Kind: "other", ItemID: "files", HideLabel: true}))
		switch {
		case err == nil:
			// 结果是一段 JSON（界面据此说复制、压缩、解压了什么，同待装清单更新的任务）：任务页看到带斜杠的结果不当一句话显示
			b, _ := json.Marshal(res)
			t.Finish(string(b))
		case t.Cancelled():
			t.EndCancelled(errors.New("已取消，已完成的部分保留"))
		default:
			t.Fail(err)
		}
	}()
	out := map[string]any{"taskId": t.ID()}
	for k, v := range extra {
		out[k] = v
	}
	return out, nil
}

// ---- 编辑区 ----

// undoReadMax 恢复上一份时另存现在这一份最多读多大。
const undoReadMax = 64 << 20

// undoLineChange 操作记录里恢复前后差了多少行。现在这一份超过编辑区上限（别处改大了）时不逐行比，
// 只记两边的大小：几十 MB 的文件逐行比要占很多内存，记录里也只是一个数（2026-12-17 Codex 第二轮复审）。
func undoLineChange(raw []byte, full string) string {
	if int64(len(raw)) > instfiles.EditMax || int64(len(full)) > instfiles.EditMax {
		return strconv.Itoa(len(raw)) + " → " + strconv.Itoa(len(full)) + " 字节"
	}
	return lineChange(sniffText(raw).decode(raw), full)
}

// textEncoding 给界面看的编码名。
func textEncoding(f textFormat) string {
	switch {
	case f.gbk:
		return "gbk"
	case f.bom:
		return "utf-8-bom"
	}
	return "utf-8"
}

// looksBinary 开头 8 KB 里有空字节的按二进制算，不在编辑区打开。
func looksBinary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8192)], 0) >= 0 }

// filesTextTarget 编辑区要读写的那个文件：要在、是文件。
func filesTextTarget(s *instfiles.Space, rel string) (*instfiles.Target, error) {
	t, err := s.Resolve(rel)
	if err != nil {
		return nil, err
	}
	if !t.Exists() {
		return nil, ops.Errorf(404, "没有 %s", rel)
	}
	if t.IsDir() {
		return nil, ops.Errorf(400, "%s 是文件夹", rel)
	}
	return t, nil
}

// ---- 操作记录：不留正文，路径多的只留前几个 ----

func (c *cat) prepareFilesLog(args ops.Args, res any, _ error) ops.Args {
	var obj map[string]any
	if json.Unmarshal(args, &obj) != nil || obj == nil {
		return args
	}
	out := map[string]any{}
	for _, k := range []string{"inst", "path", "to", "name", "mode", "id"} {
		if v, ok := obj[k]; ok {
			out[k] = v
		}
	}
	if ps, ok := obj["paths"].([]any); ok {
		if len(ps) > 10 {
			out["paths"], out["pathsCount"] = ps[:10], len(ps)
		} else {
			out["paths"] = ps
		}
	}
	if m, ok := res.(map[string]any); ok {
		for _, k := range []string{"lines", "count", "size", "taskId"} {
			if v, ok := m[k]; ok {
				out[k] = v
			}
		}
	}
	return ops.ArgsOf(out)
}

// ---- 网页层经 context 交进来的上传数据和下载出口（这两个操作照常经统一入口判权限、记操作记录） ----

type filesCtxKey int

const (
	uploadCtxKey filesCtxKey = iota
	downloadCtxKey
)

// UploadSource 上传的数据源：一段一段给（返回 io.EOF 表示没有了）。
type UploadSource func() (*instfiles.Part, error)

// WithUpload 把上传的数据源放进 ctx，给 instance.files.upload 用。
func WithUpload(ctx context.Context, next UploadSource) context.Context {
	return context.WithValue(ctx, uploadCtxKey, next)
}

// DownloadSink 下载往外写的地方，由网页层实现（设好响应头再写）。
type DownloadSink interface {
	File(name string, f *os.File, st os.FileInfo) error // 原样发一个文件
	Bytes(name string, b []byte, mod time.Time) error   // 发一段内容（局域网下载带行内密钥的配置时，遮过的那一份）
	Zip(name string) (io.Writer, error)                 // 开始发一个 zip，返回写的那一头
}

// WithDownload 把下载出口放进 ctx，给 instance.files.download 用。
func WithDownload(ctx context.Context, sink DownloadSink) context.Context {
	return context.WithValue(ctx, downloadCtxKey, sink)
}

// downloadName 下载的名字：一个文件是它自己的名字，一个文件夹是「名字.zip」，几项是「这一层的名字.zip」（根上是服务器名），
// 前面带上服务器名（同下载备份）。
func downloadName(inst string, items []*instfiles.Target) (name string, zip bool) {
	prefix := sanitizeDownloadPrefix(inst) + "-"
	if len(items) == 1 {
		base := filepath.Base(items[0].Abs)
		if !items[0].IsDir() {
			return prefix + base, false
		}
		return prefix + base + ".zip", true
	}
	parent := path.Dir(items[0].Rel)
	if parent == "." || parent == "" {
		return sanitizeDownloadPrefix(inst) + ".zip", true
	}
	return prefix + path.Base(parent) + ".zip", true
}

// filesDownload 把选中的几项写进 sink。
func (c *cat) filesDownload(ctx context.Context, s *instfiles.Space, inst string, paths []string, sink DownloadSink) (int64, error) {
	items, err := s.PlanRead(paths)
	if err != nil {
		return 0, err
	}
	name, zipped := downloadName(inst, items)
	if !zipped {
		t := items[0]
		skip, masked, err := s.LANView(t)
		if err != nil {
			return 0, err
		}
		if skip {
			return 0, ops.Errorf(403, "%s", instfiles.WhyLANSecret)
		}
		if masked != nil {
			return int64(len(masked)), sink.Bytes(name, masked, t.Info.ModTime())
		}
		f, err := s.OpenInside(t)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return 0, ops.Wrap(500, err)
		}
		return st.Size(), sink.File(name, f, st)
	}
	w, err := sink.Zip(name)
	if err != nil {
		return 0, err
	}
	var size int64
	_, err = s.WriteZip(ctx, w, items, func(done, _ int64) { size = done })
	return size, err
}

// fileSink 窗口版「另存为」：写进用户选的位置（先写同一个文件夹里的临时文件，写完再换上去；选的就是源文件本身时什么都不做）。
type fileSink struct{ dst string }

func (f *fileSink) File(_ string, src *os.File, st os.FileInfo) error {
	if dst, err := os.Stat(f.dst); err == nil {
		if dst.IsDir() {
			return ops.Errorf(400, "保存目标是一个文件夹")
		}
		if os.SameFile(st, dst) {
			return nil
		}
	}
	return atomicfile.Copy(f.dst, src, 0o644)
}

func (f *fileSink) Bytes(_ string, b []byte, _ time.Time) error {
	return atomicfile.Write(f.dst, b, 0o644)
}

func (f *fileSink) Zip(string) (io.Writer, error) {
	return nil, errors.New("fileSink.Zip 由 saveZip 处理")
}

// ---- 注册 ----

func (c *cat) filesMgrOps() {
	pathS := func(desc string) *ops.Schema { return ops.String(desc).Len(0, 4096) }
	pathsS := ops.Array("几项的路径（相对服务器文件夹，斜杠分隔）", ops.String("路径").Len(1, 4096)).MaxLen(instfiles.MaxBatch)
	modeS := ops.String("同名的怎么办：overwrite 覆盖（旧的移进最近删除）、skip 跳过、rename 保留两份").OneOf(instfiles.ModeOverwrite, instfiles.ModeSkip, instfiles.ModeRename)
	logPrep := func(args ops.Args, res any, err error) ops.Args { return c.prepareFilesLog(args, res, err) }
	type pathArgs struct {
		Inst string `json:"inst"`
		Path string `json:"path"`
	}
	type nameArgs struct {
		Inst string `json:"inst"`
		Path string `json:"path"`
		Name string `json:"name"`
	}
	type pathsArgs struct {
		Inst  string   `json:"inst"`
		Paths []string `json:"paths"`
		To    string   `json:"to"`
	}

	c.reg.Register(&ops.Op{
		Name: "instance.files.list", Title: "列出服务器文件", Level: ops.HumanOnly, NoLog: true,
		Desc:   "详情页「文件」：列服务器文件夹里的一层。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("相对服务器文件夹的路径，空串是服务器文件夹本身")}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathArgs](a)
			if err != nil {
				return nil, err
			}
			_, s, err := c.filesOpen(caller, p.Inst, false)
			if err != nil {
				return nil, err
			}
			d, err := s.Resolve(p.Path)
			if err != nil {
				return nil, err
			}
			if !d.Exists() {
				return nil, ops.Errorf(404, "没有 %s", p.Path)
			}
			l, err := s.List(d)
			if err != nil {
				return nil, err
			}
			return map[string]any{"path": l.Path, "entries": l.Entries, "total": l.Total, "more": l.More, "into": l.Into,
				"write": c.filesWriteHold(caller, p.Inst), "running": l.Running}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.read", Title: "读服务器文件", Level: ops.HumanOnly, NoLog: true,
		Desc:   "详情页「文件」的编辑区：读一个文本文件（统一成 UTF-8、\\n 换行）。局域网读转发密钥只回在不在和指纹。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("文件的路径")}, "path"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathArgs](a)
			if err != nil {
				return nil, err
			}
			i, s, err := c.filesOpen(caller, p.Inst, false)
			if err != nil {
				return nil, err
			}
			t, err := filesTextTarget(s, p.Path)
			if err != nil {
				return nil, err
			}
			kind := s.KindOf(t)
			if why := s.ReadWhy(t); why != "" && !(kind == ops.ProxyConfigSecret && !caller.Local) {
				return nil, ops.Errorf(403, "%s", why)
			}
			b, err := s.ReadAll(t, instfiles.EditMax)
			if err != nil {
				return nil, err
			}
			if looksBinary(b) {
				return nil, ops.Errorf(400, "%s 不是文本文件，无法在此编辑，可下载", t.Rel)
			}
			f := sniffText(b)
			full := f.decode(b)
			hash := configHash(full, true, caller.Local)
			hasBackup := latestBackup(i, t.RealRel) != ""
			if !caller.Local && kind == ops.ProxyConfigSecret {
				return map[string]any{"path": t.Rel, "secret": true, "exists": true, "hash": hash, "hasBackup": hasBackup}, nil
			}
			view := full
			if !caller.Local && kind.InlineSecret() {
				view = ops.RedactForwardingSecretText(full)
			}
			lock, _ := s.ContentWrite(t)
			return map[string]any{"path": t.Rel, "content": view, "hash": hash, "hasBackup": hasBackup, "encoding": textEncoding(f),
				"size": len(b), "lock": lock}, nil
		},
	})

	type writeArgs struct {
		Inst    string `json:"inst"`
		Path    string `json:"path"`
		Content string `json:"content"`
		Base    string `json:"base"`
		Ack     bool   `json:"ack"`
	}
	textPlan := func(rel string) func(*instfiles.Space) (instfiles.Hold, error) {
		return func(s *instfiles.Space) (instfiles.Hold, error) {
			t, err := filesTextTarget(s, rel)
			if err != nil {
				return "", err
			}
			why, h := s.ContentWrite(t)
			if why != "" {
				return "", ops.Errorf(400, "%s", why)
			}
			return h, nil
		}
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.write", Title: "保存服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc: "详情页「文件」的编辑区：保存一个文本文件。先备份，保留原来的编码和换行；base 和现在的文件对不上回 409。",
		Params: withInst(map[string]*ops.Schema{
			"path":    pathS("文件的路径"),
			"content": ops.String("完整的新内容").Len(0, 3_000_000),
			"base":    ops.String("打开或上次保存拿到的内容指纹").Len(1, 80),
			"ack":     ops.Boolean("局域网整份换转发密钥时界面问过"),
		}, "path", "content", "base"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[writeArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, textPlan(p.Path), func(i *inst.Instance, s *instfiles.Space) (any, error) {
				// 同一台服务器的保存、恢复排队做（和 instance.config.write 同一把）：两个窗口同时存同一个文件时，
				// 不能都拿着改之前读到的指纹通过检查、后写的把先写的盖掉
				unlock, err := inst.LockKeyContext(ctx, "config|"+i.Name)
				if err != nil {
					return nil, err
				}
				defer unlock()
				t, err := filesTextTarget(s, p.Path)
				if err != nil {
					return nil, err
				}
				if writeWouldDetach(i, t.Abs) {
					return nil, ops.Errorf(400, "这个路径是代理端主配置的另一个链接，请改原来的那份文件")
				}
				kind := s.KindOf(t)
				if err := refuseSecretWithoutAck(caller, kind, p.Ack); err != nil {
					return nil, err
				}
				raw, err := s.ReadAll(t, instfiles.EditMax)
				if err != nil {
					return nil, err
				}
				if looksBinary(raw) {
					return nil, ops.Errorf(400, "%s 不是文本文件", t.Rel)
				}
				f := sniffText(raw)
				old := f.decode(raw)
				if p.Base != configHash(old, true, caller.Local) {
					return nil, ops.Errorf(409, "这份文件在别处改过了，请重新打开后再改")
				}
				next := strings.ReplaceAll(p.Content, "\r\n", "\n")
				if !caller.Local && kind.InlineSecret() {
					next = ops.RestoreUnchangedForwardingSecrets(old, next) // 编辑框里遮成 *** 的那一行没改过：照原文写回
				}
				data, err := f.encode(next)
				if err != nil {
					return nil, err
				}
				if int64(len(data)) > instfiles.EditMax { // 存进去以后自己就打不开了（2026-12-17 Codex 复审）
					return nil, ops.Errorf(413, "保存后超过 %d MB，无法在此编辑，没有保存", instfiles.EditMax>>20)
				}
				if realInside(i.Dir, backupDir(i)) != nil {
					return nil, ops.Errorf(400, "放配置备份的文件夹指到了服务器文件夹外面，或者查不清在哪里，没有修改")
				}
				bk, err := backupConfig(i, t.RealRel, raw)
				if err != nil {
					return nil, ops.Errorf(500, "备份原文件失败，没有修改：%v", err)
				}
				if err := writeAtomic(i, t.Abs, data); err != nil {
					return nil, ops.Wrap(500, err)
				}
				return map[string]any{"path": t.Rel, "hash": configHash(f.decode(data), true, caller.Local), "hasBackup": true,
					"backup": bk, "lines": lineChange(old, next)}, nil
			})
		},
	})

	type undoArgs struct {
		Inst string `json:"inst"`
		Path string `json:"path"`
		Ack  bool   `json:"ack"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.undo", Title: "恢复服务器文件的上一份", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」的编辑区：先把现在的内容另存一份，再换成最近的备份。局域网恢复转发密钥要带 ack（和整份替换一样）。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("文件的路径"), "ack": ops.Boolean("局域网恢复转发密钥时界面问过")}, "path"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[undoArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, textPlan(p.Path), func(i *inst.Instance, s *instfiles.Space) (any, error) {
				unlock, err := inst.LockKeyContext(ctx, "config|"+i.Name)
				if err != nil {
					return nil, err
				}
				defer unlock()
				t, err := filesTextTarget(s, p.Path)
				if err != nil {
					return nil, err
				}
				if writeWouldDetach(i, t.Abs) {
					return nil, ops.Errorf(400, "这个路径是代理端主配置的另一个链接，请改原来的那份文件")
				}
				if err := refuseSecretWithoutAck(caller, s.KindOf(t), p.Ack); err != nil {
					return nil, err // 恢复上一份等于整份换掉转发密钥：和保存一样要界面问过（2026-12-17 用例查出来的）
				}
				if realInside(i.Dir, backupDir(i)) != nil {
					return nil, ops.Errorf(400, "放配置备份的文件夹指到了服务器文件夹外面，或者查不清在哪里，没有恢复")
				}
				bk := latestBackup(i, t.RealRel)
				if bk == "" {
					return nil, ops.Errorf(404, "%s 没有 MineDeck 留下的备份，恢复不了", t.Rel)
				}
				b, err := readBackupInside(i, bk)
				if err != nil {
					return nil, ops.Wrap(500, err)
				}
				raw, err := s.ReadAll(t, undoReadMax) // 现在这一份比编辑区的上限大（别处改大了）也照样能恢复成上一份
				if err != nil {
					return nil, err
				}
				kept, err := keepBeforeUndo(i, t.RealRel, raw)
				if err != nil {
					return nil, ops.Errorf(500, "留存当前内容失败，没有恢复：%v", err)
				}
				if err := writeAtomic(i, t.Abs, b); err != nil {
					return nil, ops.Wrap(500, err)
				}
				_ = os.Remove(bk)
				full := sniffText(b).decode(b)
				return map[string]any{"path": t.Rel, "hash": configHash(full, true, caller.Local), "hasBackup": latestBackup(i, t.RealRel) != "",
					"kept": kept, "lines": undoLineChange(raw, full)}, nil
			})
		},
	})

	for _, mk := range []struct{ name, title string }{{"instance.files.mkdir", "新建文件夹"}, {"instance.files.create", "新建文件"}} {
		dir := mk.name == "instance.files.mkdir"
		c.reg.Register(&ops.Op{
			Name: mk.name, Title: mk.title, Level: ops.HumanOnly, PrepareLog: logPrep,
			Desc:   "详情页「文件」：在 path 这一层" + mk.title + " name。",
			Params: withInst(map[string]*ops.Schema{"path": pathS("放在哪一层"), "name": ops.String("名称").Len(1, 255)}, "name"),
			Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
				p, err := bind[nameArgs](a)
				if err != nil {
					return nil, err
				}
				return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanNew(p.Path, p.Name) },
					func(_ *inst.Instance, s *instfiles.Space) (any, error) {
						var rel string
						var err error
						if dir {
							rel, err = s.Mkdir(p.Path, p.Name)
						} else {
							rel, err = s.Create(p.Path, p.Name)
						}
						if err != nil {
							return nil, err
						}
						return map[string]any{"path": rel}, nil
					})
			},
		})
	}

	c.reg.Register(&ops.Op{
		Name: "instance.files.rename", Title: "重命名服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把 path 改名成 name（同一层里），只差大小写的改名可以。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("要改名的那一项"), "name": ops.String("新名称").Len(1, 255)}, "path", "name"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[nameArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanRename(p.Path, p.Name) },
				func(_ *inst.Instance, s *instfiles.Space) (any, error) {
					rel, err := s.Rename(p.Path, p.Name)
					if err != nil {
						return nil, err
					}
					return map[string]any{"path": rel}, nil
				})
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.move", Title: "移动服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把几项移进文件夹 to，落点有同名的加编号。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS, "to": pathS("移进哪个文件夹")}, "paths"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathsArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanMove(p.Paths, p.To) },
				func(_ *inst.Instance, s *instfiles.Space) (any, error) {
					moved, err := s.Move(p.Paths, p.To)
					if moved == nil {
						moved = []instfiles.Moved{}
					}
					if err != nil {
						return nil, err
					}
					return map[string]any{"moved": moved, "count": len(moved)}, nil
				})
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.copy", Title: "复制服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把几项复制进文件夹 to（后台任务），同名的加编号，链接跳过。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS, "to": pathS("复制到哪个文件夹")}, "paths"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathsArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesTask(caller, p.Inst, "复制文件（"+p.Inst+"）", "复制", func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanCopy(p.Paths, p.To) },
				func(ctx context.Context, s *instfiles.Space, pr instfiles.Progress) (map[string]any, error) {
					res, err := s.Copy(ctx, p.Paths, p.To, pr)
					if err != nil {
						return nil, err
					}
					items := make([]string, 0, len(res.Copied))
					for _, m := range res.Copied {
						items = append(items, m.To)
					}
					return map[string]any{"to": p.To, "items": items, "skipped": res.Links, "secret": res.Secret}, nil
				}, nil)
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.delete", Title: "删除服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把几项移进服务器文件夹里的 .minedeck/已删除/文件/，能在「最近删除」里恢复。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS}, "paths"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathsArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanDelete(p.Paths) },
				func(_ *inst.Instance, s *instfiles.Space) (any, error) {
					b, err := s.Delete(p.Paths)
					if err != nil {
						return nil, err
					}
					return map[string]any{"id": b.ID, "count": b.Count, "size": b.Size}, nil
				})
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.zip", Title: "压缩服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把同一个文件夹里的几项压成 zip，放在那一层（后台任务）。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS}, "paths"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[pathsArgs](a)
			if err != nil {
				return nil, err
			}
			_, s0, err := c.filesOpen(caller, p.Inst, true)
			if err != nil {
				return nil, err
			}
			will, _, err := s0.PlanCompress(p.Paths)
			if err != nil {
				return nil, err
			}
			return c.filesTask(caller, p.Inst, "压缩文件（"+p.Inst+"）", "压缩", func(s *instfiles.Space) (instfiles.Hold, error) {
				_, h, err := s.PlanCompress(p.Paths)
				return h, err
			}, func(ctx context.Context, s *instfiles.Space, pr instfiles.Progress) (map[string]any, error) {
				rel, st, err := s.Compress(ctx, p.Paths, pr)
				if err != nil {
					return nil, err
				}
				return map[string]any{"path": rel, "skipped": st.Links, "secret": st.Secret}, nil
			}, map[string]any{"path": will})
		},
	})

	type unzipArgs struct {
		Inst string `json:"inst"`
		Path string `json:"path"`
		To   string `json:"to"`
		Mode string `json:"mode"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.unzip.check", Title: "解压前核对", Level: ops.HumanOnly, NoLog: true,
		Desc:   "详情页「文件」：解压之前看会解出几个文件、多大，哪些同名、哪些放不进来。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("zip 文件"), "to": pathS("解压到哪个文件夹")}, "path"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[unzipArgs](a)
			if err != nil {
				return nil, err
			}
			_, s, err := c.filesOpen(caller, p.Inst, true)
			if err != nil {
				return nil, err
			}
			ch, _, err := s.UnzipCheck(p.Path, p.To)
			if err != nil {
				return nil, err
			}
			// 解压前核对的样子照 API.md：大小叫 size，放不进来的那几条用 path（上传前核对是 total、name）
			refused := make([]map[string]string, 0, len(ch.Refused))
			for _, r := range ch.Refused {
				refused = append(refused, map[string]string{"path": r.Name, "why": r.Why})
			}
			return map[string]any{"to": ch.To, "count": ch.Count, "size": ch.Total, "conflicts": ch.Conflicts, "refused": refused}, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "instance.files.unzip", Title: "解压服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把 zip 解压到文件夹 to（后台任务），同名的按 mode 处理。压缩包当不可信输入。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("zip 文件"), "to": pathS("解压到哪个文件夹"), "mode": modeS}, "path", "mode"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[unzipArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesTask(caller, p.Inst, "解压文件（"+p.Inst+"）", "解压", func(s *instfiles.Space) (instfiles.Hold, error) {
				_, h, err := s.UnzipCheck(p.Path, p.To)
				return h, err
			}, func(ctx context.Context, s *instfiles.Space, pr instfiles.Progress) (map[string]any, error) {
				res, err := s.Unzip(ctx, p.Path, p.To, p.Mode, pr)
				if err != nil {
					return nil, err
				}
				return map[string]any{"to": p.To, "items": res.Saved, "skipped": len(res.Skipped)}, nil
			}, nil)
		},
	})

	type uploadCheckArgs struct {
		Inst  string               `json:"inst"`
		Path  string               `json:"path"`
		Files []instfiles.Incoming `json:"files"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.upload.check", Title: "上传前核对", Level: ops.HumanOnly, NoLog: true,
		Desc: "详情页「文件」：上传之前看合计多大、哪些同名、哪些放不进来。",
		Params: withInst(map[string]*ops.Schema{
			"path": pathS("传到哪个文件夹"),
			"files": ops.Array("要传的文件", ops.Object(map[string]*ops.Schema{
				"name": ops.String("相对目标文件夹的路径").Len(1, 4096),
				"size": ops.Integer("大小（字节）").Range(0, 1<<50),
			}, "name", "size")).MaxLen(instfiles.UnzipMaxFiles),
		}, "files"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[uploadCheckArgs](a)
			if err != nil {
				return nil, err
			}
			_, s, err := c.filesOpen(caller, p.Inst, true)
			if err != nil {
				return nil, err
			}
			ch, _, err := s.UploadCheck(p.Path, p.Files)
			return ch, err
		},
	})

	type uploadArgs struct {
		Inst string `json:"inst"`
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.upload", Title: "上传服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：上传文件到文件夹 path（只能经网页的上传接口调用）。",
		Params: withInst(map[string]*ops.Schema{"path": pathS("传到哪个文件夹"), "mode": modeS}, "mode"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[uploadArgs](a)
			if err != nil {
				return nil, err
			}
			next, ok := ctx.Value(uploadCtxKey).(UploadSource)
			if !ok {
				return nil, ops.Errorf(400, "只能经上传接口调用")
			}
			return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanUpload(p.Path) },
				func(i *inst.Instance, s *instfiles.Space) (any, error) {
					res, err := s.Upload(ctx, p.Path, p.Mode, next)
					// 上传开始时不知道要传什么，按目标往大里占了存档的位；一个文件都没放进存档，放位时不清「当前世界从哪份备份还原」
					if s.Held == inst.FilesWorldHold && (res == nil || !res.WorldTouched) {
						c.Mgr.WorldUnchanged(i)
					}
					if res == nil {
						return nil, err
					}
					out := map[string]any{"saved": res.Saved, "skipped": res.Skipped, "renamed": res.Renamed, "size": res.Size, "count": len(res.Saved)}
					if err != nil {
						return nil, ops.Errorf(ops.CodeOf(err), "已保存 %d 个文件；%v", len(res.Saved), err)
					}
					return out, nil
				})
		},
	})

	type downloadArgs struct {
		Inst  string   `json:"inst"`
		Paths []string `json:"paths"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.download", Title: "下载服务器文件", Level: ops.HumanOnly, NoLog: true,
		Desc:   "详情页「文件」：下载一个文件，或者把几项打成 zip 下载（只能经网页的下载接口调用）。局域网设备的下载记一条操作记录。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS}, "paths"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			start := time.Now()
			p, err := bind[downloadArgs](a)
			if err != nil {
				return nil, err
			}
			sink, ok := ctx.Value(downloadCtxKey).(DownloadSink)
			if !ok {
				return nil, ops.Errorf(400, "只能经下载接口调用")
			}
			_, s, err := c.filesOpen(caller, p.Inst, false)
			if err != nil {
				return nil, err
			}
			size, err := c.filesDownload(ctx, s, p.Inst, p.Paths, sink)
			if !caller.Local { // 局域网设备的下载记一条（谁、下了哪些、多大）；本机的不记
				c.reg.Record(caller, "instance.files.download", c.prepareFilesLog(a, map[string]any{"size": size}, err), err, time.Since(start))
			}
			return map[string]any{"size": size}, err
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.files.saveas", Title: "服务器文件另存为", Level: ops.HumanOnly, LocalOnly: true,
		LocalMsg: ops.LocalOnlyMsg("另存为对话框仅支持在本机桌面窗口使用，请改用浏览器下载", "另存为对话框仅支持在经 SSH 转发打开的管理页里桌面窗口使用，请改用浏览器下载"), PrepareLog: logPrep,
		Desc:   "详情页「文件」：弹本机「另存为」，把一个文件（或几项打成的 zip）保存到用户选的位置；不是窗口版时返回 fallback: true。",
		Params: withInst(map[string]*ops.Schema{"paths": pathsS}, "paths"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[downloadArgs](a)
			if err != nil {
				return nil, err
			}
			_, s, err := c.filesOpen(caller, p.Inst, false)
			if err != nil {
				return nil, err
			}
			items, err := s.PlanRead(p.Paths)
			if err != nil {
				return nil, err
			}
			if !stage4HasWindow() {
				return map[string]any{"saved": false, "fallback": true}, nil
			}
			name, zipped := downloadName(p.Inst, items)
			dst, err := stage4SaveFile("另存为", name, log.Printf)
			if err != nil {
				if errors.Is(err, hostdlg.ErrBusy) {
					return nil, ops.Wrap(409, err)
				}
				return nil, ops.Wrap(500, err)
			}
			if dst == "" {
				return map[string]any{"saved": false, "cancelled": true}, nil
			}
			if zipped {
				if err := saveZip(ctx, s, items, dst); err != nil {
					return nil, err
				}
			} else if _, err := c.filesDownload(ctx, s, p.Inst, p.Paths, &fileSink{dst: dst}); err != nil {
				return nil, err
			}
			return map[string]any{"saved": true, "path": dst}, nil
		},
	})

	type trashArgs struct {
		Inst string `json:"inst"`
		ID   string `json:"id"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.files.trash.list", Title: "查看最近删除", Level: ops.HumanOnly, NoLog: true,
		Desc:   "详情页「文件」：最近删除的几批，新的在前。",
		Params: withInst(nil),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[trashArgs](a)
			if err != nil {
				return nil, err
			}
			_, s, err := c.filesOpen(caller, p.Inst, false)
			if err != nil {
				return nil, err
			}
			return map[string]any{"keep": instfiles.TrashKeep, "batches": s.TrashList()}, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "instance.files.trash.restore", Title: "恢复删除的服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：把最近删除里的一批放回原来的位置，同名的加编号。",
		Params: withInst(map[string]*ops.Schema{"id": ops.String("批次编号").Len(1, 64)}, "id"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[trashArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, func(s *instfiles.Space) (instfiles.Hold, error) { return s.PlanRestore(p.ID) },
				func(_ *inst.Instance, s *instfiles.Space) (any, error) {
					out, err := s.Restore(p.ID)
					if out == nil {
						out = []instfiles.Moved{}
					}
					if err != nil {
						return nil, err
					}
					return map[string]any{"restored": out, "count": len(out)}, nil
				})
		},
	})
	c.reg.Register(&ops.Op{
		Name: "instance.files.trash.purge", Title: "彻底删除服务器文件", Level: ops.HumanOnly, PrepareLog: logPrep,
		Desc:   "详情页「文件」：彻底删除最近删除里的一批，删了找不回来。",
		Params: withInst(map[string]*ops.Schema{"id": ops.String("批次编号").Len(1, 64)}, "id"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[trashArgs](a)
			if err != nil {
				return nil, err
			}
			return c.filesDo(caller, p.Inst, func(*instfiles.Space) (instfiles.Hold, error) { return "", nil },
				func(_ *inst.Instance, s *instfiles.Space) (any, error) {
					n, err := s.Purge(p.ID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"count": n}, nil
				})
		},
	})

	c.reg.Register(&ops.Op{
		// 同 ai.assistant.set：Linux 无界面版上用密码登录的远程管理员也能拨（Windows 上没有远程管理员身份）
		Name: "files.lan.set", Title: "修改局域网设备的文件权限", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: "局域网设备的文件权限仅可在开服电脑上修改",
		Desc:     "局域网登录的设备能不能在详情页「文件」里浏览和下载（read）、上传修改和删除（write）。打开 write 时 read 一起打开，关掉 read 时 write 一起关掉。",
		Params:   ops.Object(map[string]*ops.Schema{"read": ops.Boolean("浏览和下载文件"), "write": ops.Boolean("上传、修改和删除文件")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Read  *bool `json:"read"`
				Write *bool `json:"write"`
			}](a)
			if err != nil {
				return nil, err
			}
			r, w, err := app.SetLANFiles(p.Read, p.Write)
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			return map[string]any{"read": r, "write": w}, nil
		},
	})
}

// saveZip 另存为一个 zip：写进目标文件夹里的临时文件，写完再换上去。
func saveZip(ctx context.Context, s *instfiles.Space, items []*instfiles.Target, dst string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".minedeck-write-*.tmp")
	if err != nil {
		return ops.Errorf(500, "无法在目标文件夹创建文件：%v", err)
	}
	_, err = s.WriteZip(ctx, tmp, items, nil)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = atomicfile.Replace(tmp.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return ops.Errorf(500, "另存为失败：%v", err)
	}
	return nil
}
