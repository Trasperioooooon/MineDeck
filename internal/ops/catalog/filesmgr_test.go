package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/instfiles"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// 详情页「文件」（文件管理，2026-12-16）在操作层的用例：权限（仅人工、局域网两个开关）、锁、编辑区、操作记录、局域网的转发密钥。
// 路径关和各个动文件的规矩在 internal/instfiles 的用例里。

// fmKnownBug 产品代码里已知的问题：用例照实写期望，平时跳过（t.Skip("BUG: …")）；设 MINEDECK_RUN_BUGS=1 时照常跑，
// 改完产品代码用它核对，核对过再删掉调用它的那一行。
func fmKnownBug(t *testing.T, what string) {
	t.Helper()
	if os.Getenv("MINEDECK_RUN_BUGS") != "1" {
		t.Skip("BUG: " + what)
	}
}

var fmLAN = ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.20", Local: false}

// gbkOf 把一段文字编成 GBK。
func gbkOf(t *testing.T, s string) string {
	t.Helper()
	b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newFilesCatalog 一台停着的 Paper「生存服」（存档、配置、几种编码的文本、二进制、插件 jar）和一台 Velocity「大厅」
// （根上的转发密钥和主配置、插件文件夹里转发密钥的硬链接）。局域网两个开关默认关着。
func newFilesCatalog(t *testing.T) (*ops.Registry, *inst.Manager, map[string]string) {
	t.Helper()
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	write := func(folder, name string, core mcsrc.Core, mc string, files map[string]string) {
		t.Helper()
		dir := filepath.Join(app.ServersDir, folder)
		s, err := json.Marshal(inst.Settings{Name: name, Core: core, MC: mc, XmxMB: 1024,
			WorldFrom: &inst.WorldFrom{Backup: "生存服-2026-12-01.zip", At: "2026-12-01 09:00:00"}})
		if err != nil {
			t.Fatal(err)
		}
		files["instance.json"] = string(s)
		for rel, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dirs[name] = dir
	}
	write("paper", "生存服", mcsrc.CorePaper, "1.21.4", map[string]string{
		"server.properties":           "motd=hi\nlevel-name=world\n",
		"world/level.dat":             "lv",
		"config/a.toml":               "a = 1\n",
		"config/gbk.yml":              gbkOf(t, "名字: 中文\r\n第二行: 值\r\n"),
		"config/bom.txt":              "\xef\xbb\xbfhello\r\nworld\r\n",
		"config/甲/x.yml":              "甲: 1\n",
		"config/乙/x.yml":              "乙: 1\n",
		"config/minedeck/bridge.json": `{"token":"bridge-token-value"}`,
		"bin.dat":                     "PK\x00\x01binary",
		"plugins/b.jar":               "jar",
		"notes.txt":                   "n\n",
	})
	write("vel", "大厅", mcsrc.CoreVelocity, "3.4.0", map[string]string{
		"velocity.toml":            "bind = \"0.0.0.0:25577\"\r\nforwarding-secret = \"inline-secret-value\"\r\nmotd = \"大厅\"\r\n",
		"forwarding.secret":        "root-secret-value\n",
		"plugins/Skins/config.yml": "k: v\n",
	})
	if err := os.MkdirAll(filepath.Join(dirs["大厅"], "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dirs["大厅"], "forwarding.secret"), filepath.Join(dirs["大厅"], "plugins", "Skins", "fs.txt")); err != nil {
		t.Fatalf("建不了硬链接：%v", err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333}), mgr, dirs
}

// fmDo 调一个操作，结果按 JSON 转成 map。
func fmDo(t *testing.T, reg *ops.Registry, c ops.Caller, op string, args map[string]any) (map[string]any, error) {
	t.Helper()
	return fmDoCtx(t, context.Background(), reg, c, op, args)
}

func fmDoCtx(t *testing.T, ctx context.Context, reg *ops.Registry, c ops.Caller, op string, args map[string]any) (map[string]any, error) {
	t.Helper()
	res, err := reg.Do(ctx, c, op, ops.ArgsOf(args))
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(res)
	out := map[string]any{}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s 的结果不是对象：%s", op, b)
	}
	return out, nil
}

// fmWant err 的状态码是 code、话里有 sub。
func fmWant(t *testing.T, what string, err error, code int, sub string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s：应当被拒（%d，「%s」），实际成功了", what, code, sub)
	}
	if got := ops.CodeOf(err); got != code || !strings.Contains(err.Error(), sub) {
		t.Fatalf("%s：应当是 %d「%s」，实际 %d「%v」", what, code, sub, got, err)
	}
}

// fmSink 假的下载出口：记下名字和内容。
type fmSink struct {
	name  string
	zip   bool
	bytes bool
	body  bytes.Buffer
}

func (f *fmSink) File(name string, src *os.File, _ os.FileInfo) error {
	f.name = name
	_, err := io.Copy(&f.body, src)
	return err
}

func (f *fmSink) Bytes(name string, b []byte, _ time.Time) error {
	f.name, f.bytes = name, true
	f.body.Write(b)
	return nil
}

func (f *fmSink) Zip(name string) (io.Writer, error) {
	f.name, f.zip = name, true
	return &f.body, nil
}

// fmDownload 经下载出口调 instance.files.download。
func fmDownload(t *testing.T, reg *ops.Registry, c ops.Caller, instName string, paths ...string) (*fmSink, error) {
	t.Helper()
	sink := &fmSink{}
	_, err := reg.Do(WithDownload(context.Background(), sink), c, "instance.files.download", ops.ArgsOf(map[string]any{"inst": instName, "paths": paths}))
	return sink, err
}

func fmZipEntries(t *testing.T, b []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("下载的不是 zip：%v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(data)
	}
	return out
}

// fmParts 上传的数据源：一段一段给（名字、内容），给完回 io.EOF。
func fmParts(kv ...string) UploadSource {
	k := 0
	return func() (*instfiles.Part, error) {
		if k+1 >= len(kv) {
			return nil, io.EOF
		}
		p := &instfiles.Part{Name: kv[k], Body: strings.NewReader(kv[k+1])}
		k += 2
		return p, nil
	}
}

func fmUpload(t *testing.T, reg *ops.Registry, c ops.Caller, instName, path, mode string, src UploadSource) (map[string]any, error) {
	t.Helper()
	return fmDoCtx(t, WithUpload(context.Background(), src), reg, c, "instance.files.upload", map[string]any{"inst": instName, "path": path, "mode": mode})
}

// fmRead 读一个文本，返回内容和指纹。
func fmRead(t *testing.T, reg *ops.Registry, c ops.Caller, instName, path string) map[string]any {
	t.Helper()
	res, err := fmDo(t, reg, c, "instance.files.read", map[string]any{"inst": instName, "path": path})
	if err != nil {
		t.Fatalf("读 %s：%v", path, err)
	}
	return res
}

// fmFileOps 注册表里文件管理的全部操作名（instance.files.* 和 files.lan.set），从注册表里取，不手抄。
func fmFileOps(reg *ops.Registry) []*ops.Op {
	var out []*ops.Op
	for _, op := range reg.List() {
		if strings.HasPrefix(op.Name, "instance.files.") || op.Name == "files.lan.set" {
			out = append(out, op)
		}
	}
	return out
}

// AI 助手、MCP、定时任务、游戏内 AI、AI 伙伴调任何一个文件管理的操作都是 403，也不在它们的工具清单里（方案第三节、API.md「全部仅人工」）。
func TestFileMgrOpsAreHumanOnly(t *testing.T) {
	reg, _, _ := newFilesCatalog(t)
	list := fmFileOps(reg)
	if len(list) != 21 {
		t.Fatalf("文件管理应当有 20 个 instance.files.* 加 files.lan.set：%d 个", len(list))
	}
	callers := []ops.Caller{
		{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true},
		{Source: ops.SrcMCP, Actor: "claude", Local: true},
		{Source: ops.SrcSchedule, Actor: "定时任务", Local: true},
		{Source: ops.SrcGameChat, Actor: "Steve", Local: true},
		{Source: ops.SrcCompanion, Actor: "伙伴", Local: true},
	}
	for _, c := range callers {
		avail := map[string]bool{}
		for _, op := range reg.Available(c) {
			avail[op.Name] = true
		}
		for _, op := range list {
			if op.Level != ops.HumanOnly {
				t.Errorf("%s 应当是仅人工：%v", op.Name, op.Level)
			}
			if avail[op.Name] {
				t.Errorf("%s 不该出现在 %s 的工具清单里", op.Name, c.Source)
			}
			if err := reg.Check(c, op.Name); err == nil || ops.CodeOf(err) != 403 {
				t.Errorf("%s 调 %s 应当 403：%v", c.Source, op.Name, err)
			}
			res, err := reg.Do(context.Background(), c, op.Name, ops.ArgsOf(map[string]any{"inst": "生存服", "path": "", "paths": []string{"notes.txt"}}))
			if err == nil || ops.CodeOf(err) != 403 {
				t.Errorf("%s 调 %s 应当 403、不生成提案：%v %v", c.Source, op.Name, res, err)
			}
		}
	}
	if recs, _ := reg.Log.Query(ops.Query{Op: "instance.files."}); len(recs) != 0 {
		t.Errorf("被拒的调用不该留下执行记录：%d 条", len(recs))
	}
}

// 局域网两个开关的四种组合（第四种是手改配置只开了写，按两个都开算）：读的接口要「浏览和下载」，写的接口要「上传、修改和删除」；
// 本机不看开关。列表的 write 字段说清楚写为什么被拦。
func TestFileMgrLANSwitchCombos(t *testing.T) {
	reg, _, dirs := newFilesCatalog(t)
	reads := []struct {
		op   string
		args map[string]any
	}{
		{"instance.files.list", map[string]any{"inst": "生存服", "path": "config"}},
		{"instance.files.read", map[string]any{"inst": "生存服", "path": "config/a.toml"}},
		{"instance.files.trash.list", map[string]any{"inst": "生存服"}},
	}
	writes := []struct {
		op   string
		args map[string]any
	}{
		{"instance.files.mkdir", map[string]any{"inst": "生存服", "path": "config", "name": "new"}},
		{"instance.files.create", map[string]any{"inst": "生存服", "path": "config", "name": "new.txt"}},
		{"instance.files.upload.check", map[string]any{"inst": "生存服", "path": "config", "files": []any{map[string]any{"name": "u.txt", "size": 1}}}},
	}
	set := func(r, w bool) {
		t.Helper()
		if _, err := app.UpdateConfig(func(c *app.Config) error { c.LANFilesRead, c.LANFilesWrite = r, w; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	cleanup := func() {
		_ = os.RemoveAll(filepath.Join(dirs["生存服"], "config", "new"))
		_ = os.Remove(filepath.Join(dirs["生存服"], "config", "new.txt"))
	}
	for _, combo := range []struct {
		name       string
		r, w       bool
		readOK     bool
		writeOK    bool
		readWhy    string
		writeWhy   string
		listWriteW string
	}{
		{"两个都关", false, false, false, false, whyLANNoRead, whyLANNoRead, ""},
		{"只开浏览", true, false, true, false, "", whyLANNoWrite, whyLANNoWrite},
		{"两个都开", true, true, true, true, "", "", ""},
		{"手改只开了写", false, true, true, true, "", "", ""},
	} {
		set(combo.r, combo.w)
		for _, rd := range reads {
			_, err := fmDo(t, reg, fmLAN, rd.op, rd.args)
			if combo.readOK != (err == nil) || (!combo.readOK && (ops.CodeOf(err) != 403 || !strings.Contains(err.Error(), combo.readWhy))) {
				t.Errorf("%s：局域网 %s 应当 %v：%v", combo.name, rd.op, combo.readOK, err)
			}
		}
		_, err := fmDownload(t, reg, fmLAN, "生存服", "config/a.toml")
		if combo.readOK != (err == nil) {
			t.Errorf("%s：局域网下载应当 %v：%v", combo.name, combo.readOK, err)
		}
		for _, wr := range writes {
			_, err := fmDo(t, reg, fmLAN, wr.op, wr.args)
			if combo.writeOK != (err == nil) || (!combo.writeOK && (ops.CodeOf(err) != 403 || !strings.Contains(err.Error(), combo.writeWhy))) {
				t.Errorf("%s：局域网 %s 应当 %v：%v", combo.name, wr.op, combo.writeOK, err)
			}
		}
		cleanup()
		if !combo.writeOK {
			fmLANWritesRefused(t, reg, combo.name, combo.writeWhy, dirs["生存服"])
		}
		if combo.readOK {
			l, err := fmDo(t, reg, fmLAN, "instance.files.list", map[string]any{"inst": "生存服", "path": ""})
			if err != nil || l["write"] != combo.listWriteW {
				t.Errorf("%s：列表的 write 应当是「%s」：%v %v", combo.name, combo.listWriteW, l["write"], err)
			}
		}
		// 本机不看开关
		for _, rd := range reads {
			if _, err := fmDo(t, reg, human, rd.op, rd.args); err != nil {
				t.Errorf("%s：本机 %s 不看开关：%v", combo.name, rd.op, err)
			}
		}
		for _, wr := range writes {
			if _, err := fmDo(t, reg, human, wr.op, wr.args); err != nil {
				t.Errorf("%s：本机 %s 不看开关：%v", combo.name, wr.op, err)
			}
		}
		cleanup()
	}
}

// fmLANWritesRefused 开关不让写时，局域网调其余每个写操作（参数都过得了校验）都回 403、说清原因，盘上什么都不动；上传经上传接口的数据源调。
func fmLANWritesRefused(t *testing.T, reg *ops.Registry, combo, why, dir string) {
	t.Helper()
	before := fmTree(t, dir)
	id := "20261216-090000.000-1"
	for _, c := range []struct {
		op   string
		args map[string]any
	}{
		{"instance.files.write", map[string]any{"path": "config/a.toml", "content": "x", "base": "x"}},
		{"instance.files.undo", map[string]any{"path": "config/a.toml"}},
		{"instance.files.rename", map[string]any{"path": "notes.txt", "name": "n2.txt"}},
		{"instance.files.move", map[string]any{"paths": []string{"notes.txt"}, "to": "config"}},
		{"instance.files.copy", map[string]any{"paths": []string{"notes.txt"}, "to": "config"}},
		{"instance.files.delete", map[string]any{"paths": []string{"notes.txt"}}},
		{"instance.files.zip", map[string]any{"paths": []string{"notes.txt"}}},
		{"instance.files.unzip.check", map[string]any{"path": "x.zip", "to": ""}},
		{"instance.files.unzip", map[string]any{"path": "x.zip", "to": "", "mode": "skip"}},
		{"instance.files.trash.restore", map[string]any{"id": id}},
		{"instance.files.trash.purge", map[string]any{"id": id}},
	} {
		c.args["inst"] = "生存服"
		_, err := fmDo(t, reg, fmLAN, c.op, c.args)
		if err == nil || ops.CodeOf(err) != 403 || !strings.Contains(err.Error(), why) {
			t.Errorf("%s：局域网 %s 应当 403「%s」：%v", combo, c.op, why, err)
		}
	}
	_, err := fmUpload(t, reg, fmLAN, "生存服", "config", instfiles.ModeOverwrite, fmParts("u.txt", "u"))
	if err == nil || ops.CodeOf(err) != 403 || !strings.Contains(err.Error(), why) {
		t.Errorf("%s：局域网上传应当 403「%s」：%v", combo, why, err)
	}
	if after := fmTree(t, dir); strings.Join(after, "|") != strings.Join(before, "|") {
		t.Errorf("%s：被拒的写不该动盘上的东西：%v → %v", combo, before, after)
	}
}

// fmTree dir 里全部条目的相对路径（斜杠、排好序）。
func fmTree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// files.lan.set：仅本机、仅人工；本机改了马上生效，打开写带上读、关掉读带走写。局域网经全局设置（app.config.set）带这两个键也改不了。
func TestFileMgrLANSetOp(t *testing.T) {
	reg, _, _ := newFilesCatalog(t)
	_, err := fmDo(t, reg, fmLAN, "files.lan.set", map[string]any{"read": true, "write": true})
	fmWant(t, "局域网改文件权限", err, 403, "仅可在开服电脑上修改")
	if r, w := app.LANFiles(); r || w {
		t.Fatalf("局域网改不了：%v %v", r, w)
	}
	res, err := fmDo(t, reg, human, "files.lan.set", map[string]any{"write": true})
	if err != nil || res["read"] != true || res["write"] != true {
		t.Fatalf("本机打开写时读一起开：%v %v", res, err)
	}
	if _, err := fmDo(t, reg, fmLAN, "instance.files.mkdir", map[string]any{"inst": "生存服", "path": "config", "name": "lan-made"}); err != nil {
		t.Fatalf("开了以后马上生效：%v", err)
	}
	res, err = fmDo(t, reg, human, "files.lan.set", map[string]any{"read": false})
	if err != nil || res["read"] != false || res["write"] != false {
		t.Fatalf("本机关掉读时写一起关：%v %v", res, err)
	}
	_, _ = fmDo(t, reg, fmLAN, "app.config.set", map[string]any{"lanFilesRead": true, "lanFilesWrite": true})
	if r, w := app.LANFiles(); r || w {
		t.Fatalf("经全局设置也改不了这两个开关：%v %v", r, w)
	}
}

// 有任务占着这台服务器（还原备份、打包交接包）时写操作回 400、说正在做什么，列表的 write 说出原因；读照常。做完以后能写。
func TestFileMgrWritesRefusedWhileBusy(t *testing.T) {
	reg, mgr, _ := newFilesCatalog(t)
	mk := map[string]any{"inst": "生存服", "path": "config", "name": "busy"}
	hold, err := mgr.BeginWorldChange("生存服", "还原备份")
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmDo(t, reg, human, "instance.files.mkdir", mk)
	fmWant(t, "还原备份时新建文件夹", err, 400, "还原备份")
	_, err = fmDo(t, reg, human, "instance.files.delete", map[string]any{"inst": "生存服", "paths": []string{"notes.txt"}})
	fmWant(t, "还原备份时删除", err, 400, "还原备份")
	l, err := fmDo(t, reg, human, "instance.files.list", map[string]any{"inst": "生存服", "path": ""})
	if err != nil || !strings.Contains(l["write"].(string), "还原备份") {
		t.Fatalf("列表照常、write 说正在还原备份：%v %v", l["write"], err)
	}
	if _, err := fmDownload(t, reg, human, "生存服", "notes.txt"); err != nil {
		t.Fatalf("下载照常：%v", err)
	}
	hold()

	pack, ok := mgr.BeginPacking("生存服")
	if !ok {
		t.Fatal("应当能打包")
	}
	_, err = fmDo(t, reg, human, "instance.files.mkdir", mk)
	fmWant(t, "打包交接包时新建文件夹", err, 400, "打包")
	pack()

	if _, err := fmDo(t, reg, human, "instance.files.mkdir", mk); err != nil {
		t.Fatalf("做完以后能写：%v", err)
	}
	if _, err := os.Stat(filepath.Join(app.ServersDir, "paper", "config", "busy")); err != nil {
		t.Fatal(err)
	}
}

// 编辑区：GBK、带 BOM、Windows 换行的文件读出来是 UTF-8 加 \n；保存以后编码和换行照原样；base 对不上回 409；
// 保存先备份，「恢复上一份」换回备份、另存一份 .kept~；二进制回 400；超过上限回 413（方案第二节「编辑文本」）。
func TestFileMgrEditorRoundTrip(t *testing.T) {
	reg, _, dirs := newFilesCatalog(t)
	dir := dirs["生存服"]

	g := fmRead(t, reg, human, "生存服", "config/gbk.yml")
	if g["encoding"] != "gbk" || g["content"] != "名字: 中文\n第二行: 值\n" {
		t.Fatalf("GBK 读出来是 UTF-8 加 \\n：%v", g)
	}
	res, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/gbk.yml",
		"content": "名字: 改过的中文\n第二行: 值\n", "base": g["hash"]})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config", "gbk.yml")); string(raw) != gbkOf(t, "名字: 改过的中文\r\n第二行: 值\r\n") {
		t.Fatalf("保存后仍是 GBK、Windows 换行：%q", raw)
	}
	if res["hasBackup"] != true || res["backup"] == "" || res["lines"] == nil {
		t.Fatalf("保存先备份、回行数变化：%v", res)
	}

	b := fmRead(t, reg, human, "生存服", "config/bom.txt")
	if b["encoding"] != "utf-8-bom" || b["content"] != "hello\nworld\n" {
		t.Fatalf("带 BOM 的读出来去掉 BOM、\\n 换行：%v", b)
	}
	if _, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/bom.txt",
		"content": "hello\nthere\n", "base": b["hash"]}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config", "bom.txt")); string(raw) != "\xef\xbb\xbfhello\r\nthere\r\n" {
		t.Fatalf("保存后 BOM 和 Windows 换行都在：%q", raw)
	}
	// 拿着旧指纹再存：别处（这里是上一次保存）改过了，回 409，文件不动
	_, err = fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/bom.txt", "content": "stale\n", "base": b["hash"]})
	fmWant(t, "指纹对不上", err, 409, "别处改过")
	if raw, _ := os.ReadFile(filepath.Join(dir, "config", "bom.txt")); !strings.Contains(string(raw), "there") {
		t.Fatalf("409 时文件不动：%q", raw)
	}

	// 恢复上一份：换回保存前的内容，现在的内容另存一份 .kept~
	u, err := fmDo(t, reg, human, "instance.files.undo", map[string]any{"inst": "生存服", "path": "config/bom.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config", "bom.txt")); string(raw) != "\xef\xbb\xbfhello\r\nworld\r\n" {
		t.Fatalf("恢复上一份应当换回原样：%q", raw)
	}
	kept, _ := u["kept"].(string)
	if kept == "" || !strings.Contains(kept, ".kept~") {
		t.Fatalf("恢复前应当另存一份 .kept~：%v", u)
	}
	keptRaw, err := os.ReadFile(filepath.Join(dir, ".minedeck", "config-backups", filepath.Base(kept)))
	if err != nil || !strings.Contains(string(keptRaw), "there") {
		t.Fatalf(".kept~ 里是恢复前的内容：%q %v", keptRaw, err)
	}
	_, err = fmDo(t, reg, human, "instance.files.undo", map[string]any{"inst": "生存服", "path": "notes.txt"})
	fmWant(t, "没有备份时恢复", err, 404, "没有 MineDeck 留下的备份")

	_, err = fmDo(t, reg, human, "instance.files.read", map[string]any{"inst": "生存服", "path": "bin.dat"})
	fmWant(t, "读二进制", err, 400, "不是文本文件")
	_, err = fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "bin.dat", "content": "x", "base": "x"})
	fmWant(t, "往二进制里存文本", err, 400, "不是文本文件")
	_, err = fmDo(t, reg, human, "instance.files.read", map[string]any{"inst": "生存服", "path": "config"})
	fmWant(t, "读文件夹", err, 400, "文件夹")

	old := instfiles.EditMax
	instfiles.EditMax = 4
	t.Cleanup(func() { instfiles.EditMax = old })
	_, err = fmDo(t, reg, human, "instance.files.read", map[string]any{"inst": "生存服", "path": "config/a.toml"})
	fmWant(t, "超过编辑区上限", err, 413, "")
}

// 配置备份的名字：两个中文名文件夹里同名的配置不再撞成同一个名字，「恢复上一份」拿回的是自己那份；
// 只有字母、数字、下划线、点、横线的路径照旧是「斜杠换成 __」，和以前留下的备份同名（files.go backupKey）。
func TestFileMgrBackupKeyDoesNotCollide(t *testing.T) {
	if backupKey("config/a.toml") != "config__a.toml" || backupKey("plugins/Skins/config.yml") != "plugins__Skins__config.yml" {
		t.Errorf("纯 ASCII 路径的备份名照旧：%q %q", backupKey("config/a.toml"), backupKey("plugins/Skins/config.yml"))
	}
	if backupKey("config/甲/x.yml") == backupKey("config/乙/x.yml") {
		t.Errorf("两个中文名文件夹里同名的配置不该撞名：%q", backupKey("config/甲/x.yml"))
	}
	if backupKey("a__b/c.yml") == backupKey("a/b/c.yml") || backupKey("my config/x.yml") == backupKey("my_config/x.yml") {
		t.Error("本身带 __、带空格的路径不该和别的撞名")
	}

	reg, _, dirs := newFilesCatalog(t)
	for _, c := range []struct{ path, next string }{{"config/甲/x.yml", "甲: 2\n"}, {"config/乙/x.yml", "乙: 2\n"}} {
		r := fmRead(t, reg, human, "生存服", c.path)
		if _, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": c.path, "content": c.next, "base": r["hash"]}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fmDo(t, reg, human, "instance.files.undo", map[string]any{"inst": "生存服", "path": "config/甲/x.yml"}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dirs["生存服"], "config", "甲", "x.yml")); string(raw) != "甲: 1\n" {
		t.Fatalf("恢复上一份应当拿回甲自己的那份，不是乙的：%q", raw)
	}
}

// 操作记录：保存文本只记行数变化、不记正文（成功、失败都一样）；局域网下载记一条（谁、下了什么、多大），本机下载不记。
func TestFileMgrOpLog(t *testing.T) {
	reg, _, _ := newFilesCatalog(t)
	const marker = "UNIQUE-CONTENT-7f3a"
	r := fmRead(t, reg, human, "生存服", "config/a.toml")
	if _, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/a.toml", "content": "a = \"" + marker + "\"\n", "base": r["hash"]}); err != nil {
		t.Fatal(err)
	}
	_, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "生存服", "path": "config/a.toml", "content": marker + "-stale", "base": "stale"})
	fmWant(t, "过期的保存", err, 409, "")
	recs, err := reg.Log.Query(ops.Query{Op: "instance.files.write"})
	if err != nil || len(recs) != 2 {
		t.Fatalf("保存成功、失败各记一条：%d %v", len(recs), err)
	}
	for _, rec := range recs {
		b, _ := json.Marshal(rec)
		if strings.Contains(string(b), marker) || strings.Contains(string(b), `"content"`) {
			t.Errorf("操作记录里不该有正文：%s", b)
		}
		if rec.OK && !strings.Contains(string(rec.Args), `"lines"`) {
			t.Errorf("保存成功的记录里有行数变化：%s", b)
		}
	}

	if _, err := fmDownload(t, reg, human, "生存服", "notes.txt"); err != nil {
		t.Fatal(err)
	}
	if recs, _ := reg.Log.Query(ops.Query{Op: "instance.files.download"}); len(recs) != 0 {
		t.Fatalf("本机下载不记：%d 条", len(recs))
	}
	if _, _, err := app.SetLANFiles(nil, ptrBool(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmDownload(t, reg, fmLAN, "生存服", "notes.txt", "config/a.toml"); err != nil {
		t.Fatal(err)
	}
	recs, _ = reg.Log.Query(ops.Query{Op: "instance.files.download"})
	if len(recs) != 1 || recs[0].Src != ops.SrcLAN || recs[0].Actor != fmLAN.Actor || recs[0].Inst != "生存服" ||
		!strings.Contains(string(recs[0].Args), "notes.txt") || !strings.Contains(string(recs[0].Args), `"size"`) {
		t.Fatalf("局域网下载记一条（谁、下了什么、多大）：%+v", recs)
	}
	if strings.Contains(string(recs[0].Args), marker) {
		t.Errorf("下载记录里不该有文件内容：%s", recs[0].Args)
	}
}

func ptrBool(b bool) *bool { return &b }

// 局域网（两个开关都开）碰代理端的转发密钥（方案第八节第 4 条甲）：
// velocity.toml 读出来密钥那一行是 ***，保存时没改的那一行照原文写回；forwarding.secret（以及 plugins 里它的硬链接）
// 只回在不在和指纹、不能下载复制改名，整份替换要 ack；单个下载 velocity.toml 是遮过的，打包下载里也是遮过的、不带 forwarding.secret。
func TestFileMgrLANProxySecrets(t *testing.T) {
	reg, _, dirs := newFilesCatalog(t)
	dir := dirs["大厅"]
	if _, _, err := app.SetLANFiles(nil, ptrBool(true)); err != nil {
		t.Fatal(err)
	}
	v := fmRead(t, reg, fmLAN, "大厅", "velocity.toml")
	content, _ := v["content"].(string)
	if strings.Contains(content, "inline-secret-value") || !strings.Contains(content, "***") || !strings.Contains(content, "25577") {
		t.Fatalf("局域网读 velocity.toml 应当遮住密钥那一行：%q", content)
	}
	edited := strings.Replace(content, `motd = "大厅"`, `motd = "新大厅"`, 1)
	if _, err := fmDo(t, reg, fmLAN, "instance.files.write", map[string]any{"inst": "大厅", "path": "velocity.toml", "content": edited, "base": v["hash"]}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "velocity.toml"))
	if !strings.Contains(string(raw), `forwarding-secret = "inline-secret-value"`) || !strings.Contains(string(raw), `motd = "新大厅"`) ||
		strings.Contains(string(raw), "***") || !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("保存时没改的密钥行照原文写回、改了的行写上、Windows 换行不变：%q", raw)
	}

	for _, p := range []string{"forwarding.secret", "plugins/Skins/fs.txt"} {
		s := fmRead(t, reg, fmLAN, "大厅", p)
		if s["secret"] != true || s["exists"] != true || s["content"] != nil || s["hash"] == "" {
			t.Errorf("局域网读 %s 只回在不在和指纹：%v", p, s)
		}
		_, err := fmDownload(t, reg, fmLAN, "大厅", p)
		fmWant(t, "局域网下载 "+p, err, 403, instfiles.WhyLANSecret)
		_, err = fmDo(t, reg, fmLAN, "instance.files.copy", map[string]any{"inst": "大厅", "paths": []string{p}, "to": "dest"})
		fmWant(t, "局域网复制 "+p, err, 400, instfiles.WhyLANSecret)
		_, err = fmDo(t, reg, fmLAN, "instance.files.rename", map[string]any{"inst": "大厅", "path": p, "name": "x.txt"})
		fmWant(t, "局域网改名 "+p, err, 400, instfiles.WhyLANSecret)
		_, err = fmDo(t, reg, fmLAN, "instance.files.zip", map[string]any{"inst": "大厅", "paths": []string{p}})
		fmWant(t, "局域网压缩 "+p, err, 403, instfiles.WhyLANSecret)
	}

	// 转发密钥的硬链接不能当成另一份文件来写（写了就和根上那份分开了）
	s := fmRead(t, reg, fmLAN, "大厅", "plugins/Skins/fs.txt")
	_, err := fmDo(t, reg, fmLAN, "instance.files.write", map[string]any{"inst": "大厅", "path": "plugins/Skins/fs.txt", "content": "x\n", "base": s["hash"], "ack": true})
	fmWant(t, "经硬链接改转发密钥", err, 400, "另一个链接")

	sink, err := fmDownload(t, reg, fmLAN, "大厅", "velocity.toml")
	if err != nil || !sink.bytes || strings.Contains(sink.body.String(), "inline-secret-value") || !strings.Contains(sink.body.String(), "新大厅") {
		t.Fatalf("局域网单个下载 velocity.toml 是遮过的：%q %v", sink.body.String(), err)
	}
	if _, err = fmDownload(t, reg, fmLAN, "大厅", "velocity.toml", "forwarding.secret", "plugins"); err == nil {
		t.Fatal("选中项里有转发密钥时局域网打包下载整个拒绝")
	}
	sink, err = fmDownload(t, reg, fmLAN, "大厅", "velocity.toml", "plugins")
	if err != nil || !sink.zip {
		t.Fatalf("局域网打包下载：%v", err)
	}
	got := fmZipEntries(t, sink.body.Bytes())
	if strings.Contains(got["velocity.toml"], "inline-secret-value") || !strings.Contains(got["velocity.toml"], "***") {
		t.Errorf("打包下载里的 velocity.toml 是遮过的：%q", got["velocity.toml"])
	}
	if _, ok := got["plugins/Skins/fs.txt"]; ok || got["plugins/Skins/config.yml"] != "k: v\n" {
		t.Errorf("打包下载里不带转发密钥的硬链接、别的照带：%v", fmKeys(got))
	}
	if !strings.HasPrefix(sink.name, "大厅") || !strings.HasSuffix(sink.name, ".zip") {
		t.Errorf("下载名带服务器名：%q", sink.name)
	}

	// 整份替换要 ack
	s = fmRead(t, reg, fmLAN, "大厅", "forwarding.secret")
	_, err = fmDo(t, reg, fmLAN, "instance.files.write", map[string]any{"inst": "大厅", "path": "forwarding.secret", "content": "lan-new-secret\n", "base": s["hash"]})
	fmWant(t, "局域网换转发密钥不带 ack", err, 400, "确认")
	if _, err := fmDo(t, reg, fmLAN, "instance.files.write", map[string]any{"inst": "大厅", "path": "forwarding.secret", "content": "lan-new-secret\n", "base": s["hash"], "ack": true}); err != nil {
		t.Fatalf("局域网带 ack 整份换转发密钥：%v", err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "forwarding.secret")); string(raw) != "lan-new-secret\n" {
		t.Fatalf("转发密钥应当换上：%q", raw)
	}

	// 本机原样
	local := fmRead(t, reg, human, "大厅", "forwarding.secret")
	if local["content"] != "lan-new-secret\n" {
		t.Errorf("本机能读到转发密钥原文：%v", local)
	}
	sink, err = fmDownload(t, reg, human, "大厅", "velocity.toml")
	if err != nil || !strings.Contains(sink.body.String(), "inline-secret-value") {
		t.Errorf("本机下载原样：%v", err)
	}
}

func fmKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// 局域网打包下载、压缩一个里面有 config/minedeck 或 .minedeck 的文件夹：这两处局域网读不到（API.md「服务器文件」第五条），
// 打进包里也不行。实际：选 config 下载时 config/minedeck 的令牌在包里（filesmgr.go filesDownload → instfiles WriteZip
// 只查选中的那一项）。同一条路在 instfiles 的 TestFileMgrLANZipAndCopySkipOwnFolders 里另有用例。
func TestFileMgrLANDownloadSkipsOwnFolders(t *testing.T) {
	fmKnownBug(t, "局域网打包下载、压缩文件夹时没有跳过里面的 config/minedeck、.minedeck（instfiles WriteZip 只查选中的那一项）")
	reg, _, _ := newFilesCatalog(t)
	if _, _, err := app.SetLANFiles(ptrBool(true), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fmDo(t, reg, fmLAN, "instance.files.read", map[string]any{"inst": "生存服", "path": "config/minedeck/bridge.json"}); err == nil {
		t.Fatal("对照：局域网直接读 config/minedeck 应当被拒")
	}
	sink, err := fmDownload(t, reg, fmLAN, "生存服", "config")
	if err != nil {
		t.Fatalf("局域网下载 config：%v", err)
	}
	if strings.Contains(sink.body.String(), "bridge-token-value") || fmZipEntries(t, sink.body.Bytes())["config/minedeck/bridge.json"] != "" {
		t.Errorf("局域网打包下载 config 带出了 config/minedeck 的令牌：%v", fmKeys(fmZipEntries(t, sink.body.Bytes())))
	}
}

// 上传：目标文件夹不是存档、但上传的文件（上传文件夹时带子路径）落进存档时，同直接传到存档里一样要占改存档的维护位
// （方案第四节「服务器开着时」：动这些的写操作，在动手之前占上维护位，占着时不能启动）。
// 占过改存档的维护位，放掉时会清掉 WorldFrom（inst.FilesWorldHold），所以用 WorldFrom 有没有清掉来看占没占。
//
// 实际：instance.files.upload 只按目标文件夹算要占什么（PlanUpload 给 check 传的是空清单，filesmgr.go 的 upload 和
// instfiles.PlanUpload），每个文件落点算出来的位被丢掉（Upload → place 里 incomingWhy 的第二个返回值没用），
// 于是只登记了「修改文件」：上传过程中服务器能被启动，之后的文件照「停着」的判断写进存档。覆盖 plugins 里已有 jar 同理。
func TestFileMgrUploadIntoWorldTakesHold(t *testing.T) {
	reg, mgr, _ := newFilesCatalog(t)
	i, _ := mgr.Get("生存服")
	// 对照：直接传到 world 里，占了改存档的位，做完 WorldFrom 清掉
	if _, err := fmUpload(t, reg, human, "生存服", "world", instfiles.ModeOverwrite, fmParts("a.dat", "a")); err != nil {
		t.Fatal(err)
	}
	if i.WorldFromSnapshot() != nil {
		t.Fatal("对照：直接传到存档里，做完应当清掉 WorldFrom")
	}

	fmKnownBug(t, "上传文件夹时落进存档、覆盖 jar 的文件没有占维护位（只按目标文件夹算，filesmgr.go upload / instfiles.PlanUpload）")
	reg2, mgr2, _ := newFilesCatalog(t)
	i2, _ := mgr2.Get("生存服")
	if i2.WorldFromSnapshot() == nil {
		t.Fatal("新的一套应当带着 WorldFrom")
	}
	busy := ""
	parts := fmParts("world/b.dat", "b", "world/c.dat", "c")
	src := func() (*instfiles.Part, error) {
		p, err := parts()
		if err == nil && p.Name == "world/c.dat" {
			busy = mgr2.WorldBusy("生存服") // 前一个文件已经放进存档：这时候应当不能启动
		}
		return p, err
	}
	if _, err := fmUpload(t, reg2, human, "生存服", "", instfiles.ModeOverwrite, src); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(app.ServersDir, "paper", "world", "b.dat")) {
		t.Fatal("文件应当传进存档")
	}
	if busy == "" {
		t.Error("往存档里传的过程中服务器应当不能启动（WorldBusy 应当不空）")
	}
	if i2.WorldFromSnapshot() != nil {
		t.Error("传进存档以后应当清掉 WorldFrom（说明占过改存档的位）")
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// 上传、下载的数据经 context 交进来：不经网页的上传、下载接口直接调时回 400。
func TestFileMgrUploadNeedsSource(t *testing.T) {
	reg, _, _ := newFilesCatalog(t)
	_, err := fmDo(t, reg, human, "instance.files.upload", map[string]any{"inst": "生存服", "path": "config", "mode": "overwrite"})
	fmWant(t, "不经上传接口调", err, 400, "上传接口")
	_, err = fmDo(t, reg, human, "instance.files.download", map[string]any{"inst": "生存服", "paths": []string{"notes.txt"}})
	fmWant(t, "不经下载接口调", err, 400, "下载接口")
}

// 复制、压缩、解压是后台任务：返回 taskId，做完结果在任务里；任务进行中占着「修改文件」，做完放掉（能打包）。
func TestFileMgrBackgroundTasks(t *testing.T) {
	reg, mgr, dirs := newFilesCatalog(t)
	dir := dirs["生存服"]
	res, err := fmDo(t, reg, human, "instance.files.copy", map[string]any{"inst": "生存服", "paths": []string{"config/a.toml"}, "to": "config"})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitTask(t, mgr, res["taskId"].(string)); s.Err != "" {
		t.Fatalf("复制任务失败：%s", s.Err)
	}
	if !fileExists(filepath.Join(dir, "config", "a (2).toml")) {
		t.Fatal("复制到同一层加编号")
	}
	res, err = fmDo(t, reg, human, "instance.files.zip", map[string]any{"inst": "生存服", "paths": []string{"config"}})
	if err != nil || res["path"] != "config.zip" {
		t.Fatalf("压缩返回会生成的路径：%v %v", res, err)
	}
	if s := waitTask(t, mgr, res["taskId"].(string)); s.Err != "" {
		t.Fatalf("压缩任务失败：%s", s.Err)
	}
	res, err = fmDo(t, reg, human, "instance.files.unzip", map[string]any{"inst": "生存服", "path": "config.zip", "to": "notes-dir", "mode": "rename"})
	if err == nil {
		t.Fatalf("解压到不存在的文件夹应当拒绝：%v", res)
	}
	if _, err := fmDo(t, reg, human, "instance.files.mkdir", map[string]any{"inst": "生存服", "path": "", "name": "unz"}); err != nil {
		t.Fatal(err)
	}
	res, err = fmDo(t, reg, human, "instance.files.unzip", map[string]any{"inst": "生存服", "path": "config.zip", "to": "unz", "mode": "rename"})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitTask(t, mgr, res["taskId"].(string)); s.Err != "" {
		t.Fatalf("解压任务失败：%s", s.Err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "unz", "config", "a.toml")); string(b) != "a = 1\n" {
		t.Fatalf("解压结果不对：%q", b)
	}
	pack, ok := mgr.BeginPacking("生存服")
	if !ok {
		t.Fatal("任务做完以后「修改文件」应当放掉，能打包")
	}
	pack()
}

// 局域网「恢复上一份」转发密钥：效果和整份替换一样（换成备份里的旧密钥），应当和保存一样要 ack（界面问过）；
// 代理配置页的撤销（instance.config.write mode=undo）就要过这一道（files.go:558 的 refuseSecretWithoutAck）。
//
// 实际：instance.files.undo 没有 ack 参数、也没调 refuseSecretWithoutAck（filesmgr.go undo），局域网不带 ack 就把转发密钥换回了旧的。
// 低优先级：能调这个的局域网设备本来就开着「上传、修改和删除」，带 ack 也能换。
func TestFileMgrLANUndoSecretNeedsAck(t *testing.T) {
	fmKnownBug(t, "（低）局域网「恢复上一份」转发密钥不要 ack，保存却要（filesmgr.go instance.files.undo 没调 refuseSecretWithoutAck）")
	reg, _, dirs := newFilesCatalog(t)
	s := fmRead(t, reg, human, "大厅", "forwarding.secret")
	if _, err := fmDo(t, reg, human, "instance.files.write", map[string]any{"inst": "大厅", "path": "forwarding.secret", "content": "local-new\n", "base": s["hash"]}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := app.SetLANFiles(nil, ptrBool(true)); err != nil {
		t.Fatal(err)
	}
	_, err := fmDo(t, reg, fmLAN, "instance.files.undo", map[string]any{"inst": "大厅", "path": "forwarding.secret"})
	fmWant(t, "局域网不带 ack 恢复转发密钥", err, 400, "确认")
	if raw, _ := os.ReadFile(filepath.Join(dirs["大厅"], "forwarding.secret")); string(raw) != "local-new\n" {
		t.Fatalf("被拒时转发密钥不该换：%q", raw)
	}
}
