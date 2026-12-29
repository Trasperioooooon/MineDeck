package inst

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// 还原备份只换世界：备份列表认得任何放进备份文件夹的 zip，包里可能还有 server.properties、名单、模组和配置。

// propsNow 还原前这台服务器自己的设置，和下面各个包里带的都不一样。
const propsNow = "level-name=world\nonline-mode=false\nview-distance=20\n"

// putBackup 在实例 s 的备份文件夹里放一份打好的包（路径 → 内容），返回文件名。
func putBackup(t *testing.T, entries map[string]string) string {
	t.Helper()
	const file = "20200101-000000.zip"
	b, err := os.ReadFile(zipOf(t, entries))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupDirOf("s"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDirOf("s"), file), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// restoredTree 服务器文件夹里的全部文件。instance.json 不算：还原以后要在里面记下世界从哪份备份来。
func restoredTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := treeOf(t, dir)
	delete(out, "instance.json")
	return out
}

// 整个服务器文件夹打成的包：还原以后世界是包里的，别的文件和还原前一字不差，包里的模组、配置、名单也没有放出来，
// MineDeck 自己的文件（run.bat、.minedeck）更不能由包来给。
func TestRestoreWholeServerZipReplacesOnlyWorld(t *testing.T) {
	m, dir := tempInstance(t)
	writeTree(t, dir, map[string]string{
		"server.properties":       propsNow,
		"ops.json":                "现在的管理员",
		"world/stale.dat":         "只有现在的世界里有",
		"world_the_end/stale.dat": "只有现在的末地里有",
	})
	file := putBackup(t, map[string]string{
		"server.properties":                   "level-name=world\nonline-mode=true\nview-distance=10\n",
		"ops.json":                            "打包时的管理员",
		"whitelist.json":                      "[]",
		"mods/old.jar":                        "jar",
		"config/x.toml":                       "x=1",
		"run.bat":                             "包里的启动脚本",
		".minedeck/start-fail.json":           "{}",
		"world/level.dat":                     "backup",
		"world/region/r.0.0.mca":              "region",
		"world_nether/DIM-1/region/r.0.0.mca": "nether",
	})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"server.properties":                   propsNow,
		"ops.json":                            "现在的管理员",
		"world/level.dat":                     "backup",
		"world/region/r.0.0.mca":              "region",
		"world_nether/DIM-1/region/r.0.0.mca": "nether",
	}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
	if !consoleHas(m.insts["s"], "另有 7 个文件") {
		t.Errorf("控制台应说明有 7 个文件没有还原：%q", m.insts["s"].Console.Lines())
	}
}

// 直接在服务器文件夹上打的包，外面多套着一层，里面又有好几个世界：按这一层里的 server.properties 认。
func TestRestoreWrappedServerZipWithSeveralWorlds(t *testing.T) {
	m, dir := tempInstance(t)
	writeTree(t, dir, map[string]string{"server.properties": propsNow})
	file := putBackup(t, map[string]string{
		"我的服务器/server.properties":         "level-name=Lobby\nonline-mode=true\n",
		"我的服务器/plugins/a.jar":             "jar",
		"我的服务器/lobby/level.dat":           "backup",
		"我的服务器/lobby_nether/level.dat":    "backup nether",
		"我的服务器/world/level.dat":           "打包时没在用的世界",
		"我的服务器/creative/region/r.0.0.mca": "x",
		"我的服务器/creative/level.dat":        "另一个世界",
	})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"server.properties": propsNow, "world/level.dat": "backup", "world_nether/level.dat": "backup nether"}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
	if i := m.insts["s"]; !consoleHas(i, "「我的服务器/lobby」") || !consoleHas(i, "另有 5 个文件") {
		t.Errorf("控制台应说明还原的是哪个世界、跳过了 5 个文件：%q", i.Console.Lines())
	}
}

// 备份以后改过 level-name：备份里的世界放进现在的世界名下面，不另起旧名字的文件夹，server.properties 不改。
func TestRestoreIntoCurrentLevelName(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"改了名字", "world", "survival"},
		{"打包时在子文件夹里", "worlds/main", "world"},
		{"现在在子文件夹里", "world", "worlds/main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			if err := os.RemoveAll(filepath.Join(dir, "world")); err != nil {
				t.Fatal(err)
			}
			props := "level-name=" + tc.to + "\nonline-mode=false\n"
			writeTree(t, dir, map[string]string{
				"server.properties":         props,
				tc.to + "/level.dat":        "current",
				tc.to + "/stale.dat":        "只有现在的世界里有",
				tc.to + "_nether/level.dat": "current nether",
				"unrelated/level.dat":       "不相干的另一个世界",
			})
			file := putBackup(t, map[string]string{
				tc.from + "/level.dat":         "backup",
				tc.from + "/region/r.0.0.mca":  "region",
				tc.from + "_nether/level.dat":  "backup nether",
				tc.from + "_the_end/level.dat": "backup end",
			})
			if err := m.RestoreBackup("s", file); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"server.properties":          props,
				tc.to + "/level.dat":         "backup",
				tc.to + "/region/r.0.0.mca":  "region",
				tc.to + "_nether/level.dat":  "backup nether",
				tc.to + "_the_end/level.dat": "backup end",
				"unrelated/level.dat":        "不相干的另一个世界",
			}
			if got := restoredTree(t, dir); !maps2Equal(got, want) {
				t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
			}
			if i := m.insts["s"]; !consoleHas(i, "「"+tc.from+"」") || !consoleHas(i, "「"+tc.to+"」") {
				t.Errorf("控制台应说明 %s 放进了 %s：%q", tc.from, tc.to, i.Console.Lines())
			}
		})
	}
}

// MineDeck 自己做的备份走完整的一遍：备份、改世界名、再还原。
func TestRestoreOwnBackupAfterRenamingWorld(t *testing.T) {
	m, dir := tempInstance(t)
	file, err := m.CreateBackup("s", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "world"), filepath.Join(dir, "survival")); err != nil {
		t.Fatal(err)
	}
	const props = "level-name=survival\n"
	writeTree(t, dir, map[string]string{"server.properties": props, "survival/level.dat": "之后又玩了一阵"})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"server.properties": props, "survival/level.dat": "current"}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
}

// 现在还没有世界的服务器也能还原：没有旧世界可备份，不做「还原前自动」。
func TestRestoreIntoServerWithoutWorld(t *testing.T) {
	m, dir := tempInstance(t)
	if err := os.RemoveAll(filepath.Join(dir, "world")); err != nil {
		t.Fatal(err)
	}
	const props = "level-name=survival\n"
	writeTree(t, dir, map[string]string{"server.properties": props})
	file := putBackup(t, map[string]string{"world/level.dat": "backup"})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"server.properties": props, "survival/level.dat": "backup"}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
	if got := backupFiles(t, m); !slices.Equal(got, []string{file}) {
		t.Errorf("没有旧世界，不该多出备份：%v", got)
	}
}

// 空文件夹（世界里的 datapacks 这类）照建。有的压缩工具写的文件夹条目以反斜杠结尾、不带文件夹属性，
// 当成文件解出来的话，那里会多一个同名的空文件，服务器打不开这个世界。
func TestRestoreCreatesEmptyFolders(t *testing.T) {
	m, dir := tempInstance(t)
	writeTree(t, dir, map[string]string{"server.properties": "level-name=survival\n", "survival/level.dat": "current"})
	file := putBackup(t, map[string]string{
		"world/level.dat":     "backup",
		"world/datapacks/":    "",
		`world\playerdata\`:   "",
		"world_nether/DIM-1/": "",
		"logs/":               "",
	})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "survival", "level.dat")); got != "backup" {
		t.Errorf("世界应还原成备份里的，实际 %q", got)
	}
	for _, d := range []string{"survival/datapacks", "survival/playerdata", "survival_nether/DIM-1"} {
		if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(d))); err != nil || !st.IsDir() {
			t.Errorf("空文件夹 %s 应建出来：%v", d, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "logs")); !os.IsNotExist(err) {
		t.Errorf("世界外面的空文件夹不该建出来：%v", err)
	}
}

// treeWithDirs 同 treeOf，另外列上文件夹（以斜杠结尾）。
func treeWithDirs(t *testing.T, root string) map[string]string {
	t.Helper()
	out := treeOf(t, root)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)+"/"] = ""
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// addRawEntry 往备份 file 里再加一项，条目头照 h 原样写：符号链接、加了密码的、压缩方式不认识的，正常写不出来。
func addRawEntry(t *testing.T, file string, h *zip.FileHeader) {
	t.Helper()
	const body = "x"
	p := filepath.Join(backupDirOf("s"), file)
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		if err := zw.Copy(f); err != nil {
			t.Fatal(err)
		}
	}
	zr.Close()
	h.CompressedSize64, h.UncompressedSize64 = uint64(len(body)), uint64(len(body))
	w, err := zw.CreateRaw(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlinkHeader(name string) *zip.FileHeader {
	h := &zip.FileHeader{Name: name}
	h.SetMode(fs.ModeSymlink | 0o777)
	return h
}

// 不能还原的包一开始就停下：服务器文件夹里的东西一个字节不变，也不先做「还原前自动」——份数满了的时候，
// 多做的这一份会清掉一份最旧的备份。非法路径不管在不在世界里，整包都不还原。
func TestRestoreRefusalsLeaveEverythingUntouched(t *testing.T) {
	const world = "world/level.dat"
	for _, tc := range []struct {
		name  string
		pack  map[string]string
		raw   *zip.FileHeader   // 包里另加的一项（见 addRawEntry）
		files map[string]string // 服务器文件夹里另外放的
		msg   string
	}{
		{name: "没有世界", pack: map[string]string{"server.properties": "online-mode=true\n", "ops.json": "[]"}, msg: "没有找到世界"},
		{name: "只有访达元数据", pack: map[string]string{"__MACOSX/world/level.dat": "不是世界"}, msg: "没有找到世界"},
		{name: "访达元数据也检查路径", pack: map[string]string{world: "backup", "__MACOSX/../bad": "x"}, msg: "非法路径"},
		{name: "只有插件模板", pack: map[string]string{"server.properties": "level-name=main\n", "plugins/Arena/map/level.dat": "template"}, msg: "没有找到世界"},
		{name: "包装中的插件模板", pack: map[string]string{"server/PLUGINS/Arena/map/level.dat": "template"}, msg: "没有找到世界"},
		{name: "世界里只有空文件夹", pack: map[string]string{"world/": "", "world/region/": "", "ops.json": "[]"}, msg: "没有找到世界"},
		{name: "主世界是空的，东西都在下界里", pack: map[string]string{"world/region/": "", "world_nether/level.dat": "n"}, msg: "只有「world_nether」，没有主世界"},
		{name: "主世界只剩数据包，下界还在",
			pack: map[string]string{"server.properties": "level-name=main\n", "main/datapacks/a.zip": "x", "main_nether/level.dat": "n"},
			msg:  "只有「main_nether」，没有主世界"},
		{name: "server.properties 写的是别的世界的下界",
			pack: map[string]string{"server.properties": "level-name=lobby_nether\n", "lobby/level.dat": "l", "lobby_nether/level.dat": "n", world: "w"},
			msg:  "有好几个世界（lobby、world、lobby_nether）"},
		{name: "server.properties 写的世界套在别的世界里面",
			pack: map[string]string{"server.properties": "level-name=world/sub\n", world: "w", "world/sub/level.dat": "s"},
			msg:  "有好几个世界（world、world/sub）"},
		{name: "在用的世界没有 level.dat，插件里倒有一个",
			pack: map[string]string{"server.properties": "level-name=main\n", "main/region/r.0.0.mca": "r", "plugins/Arena/map/level.dat": "模板"},
			msg:  "有好几个世界（plugins/Arena/map、main）"},
		{name: "现在这个世界名的文件夹没有 level.dat，插件里倒有一个",
			pack: map[string]string{"world/region/r.0.0.mca": "r", "plugins/Arena/map/level.dat": "模板"},
			msg:  "有好几个世界（plugins/Arena/map、world）"},
		{name: "在用的世界没有 level.dat，旁边留着和现在同名的旧世界",
			pack: map[string]string{"server.properties": "level-name=main\n", "main/region/r.0.0.mca": "r", world: "旧的", "world/region/r.0.0.mca": "旧的"},
			msg:  "有好几个世界（world、main）"},
		{name: "外面一层和现在的世界同名，里面没有世界",
			pack: map[string]string{"world/server.properties": "level-name=main\n", "world/mods/a.jar": "x", "world/ops.json": "[]"}, msg: "没有找到世界"},
		{name: "外面一层和现在的世界同名，里面只有下界",
			pack: map[string]string{"world/server.properties": "level-name=main\n", "world/mods/a.jar": "x", "world/main_nether/level.dat": "n"},
			msg:  "只有「world/main_nether」，没有主世界"},
		{name: "服务器文件夹里误放了一张地图，又没带世界",
			pack: map[string]string{"srv/server.properties": "x=1\n", "srv/eula.txt": "eula=true\n", "srv/level.dat": "l", "srv/region/r.0.0.mca": "r"}, msg: "没有找到世界"},
		{name: "同上，这个文件夹还和现在的世界同名",
			pack: map[string]string{"world/server.properties": "x=1\n", "world/eula.txt": "eula=true\n", world: "l", "world/region/r.0.0.mca": "r"}, msg: "没有找到世界"},
		{name: "两个只差大小写的文件夹里有同一个文件",
			pack: map[string]string{"World/level.dat": "l", "World/region/r.0.0.mca": "A", "world/region/r.0.0.mca": "B"}, msg: "会还原到同一个位置"},
		{name: "同一个位置既是文件又是文件夹", pack: map[string]string{world: "backup", "world/data": "x", "world/data/raids.dat": "x"}, msg: "会还原到同一个位置"},
		{name: "好几个世界，名字都对不上", pack: map[string]string{"a/level.dat": "a", "b/level.dat": "b"}, msg: "有好几个世界（a、b）"},
		{name: "两个只差大小写的世界", pack: map[string]string{"World/level.dat": "a", world: "b"}, msg: "有好几个世界"},
		{name: "只有下界和末地", pack: map[string]string{"world_nether/level.dat": "n", "world_the_end/level.dat": "e"}, msg: "只有「world_nether」「world_the_end」，没有主世界"},
		{name: "只有没存过盘的下界", pack: map[string]string{"world_nether/DIM-1/region/r.0.0.mca": "n"}, msg: "没有找到世界"},
		{name: "世界文件摊在最外层，里面还套着一份旧的",
			pack: map[string]string{"level.dat": "l", "region/r.0.0.mca": "r", "backups/old/level.dat": "旧的"}, msg: "直接放在压缩包最外层"},
		{name: "误放了 level.dat 的服务器文件夹",
			pack: map[string]string{"srv/level.dat": "误放的", "srv/server.properties": "level-name=gone\n", "srv/world/level.dat": "w"},
			msg:  "有好几个世界（srv、srv/world）"},

		{name: "外面一层里的 server.properties 写的世界不在包里",
			pack: map[string]string{"srv/server.properties": "level-name=gone\n", "srv/world/level.dat": "w", "srv/creative/level.dat": "c"},
			msg:  "有好几个世界（srv/creative、srv/world）"},
		{name: "最外层有两个文件夹",
			pack: map[string]string{"srv/server.properties": "level-name=world\n", "srv/world/level.dat": "w", "srv/creative/level.dat": "c", "other/a.txt": "x"},
			msg:  "有好几个世界"},
		{name: "最外层有两个文件夹，另一个是空的",
			pack: map[string]string{"srv/server.properties": "level-name=world\n", "srv/world/level.dat": "w", "srv/creative/level.dat": "c", "other/": ""},
			msg:  "有好几个世界"},
		{name: "最外层除了文件夹还有一个文件",
			pack: map[string]string{"srv/server.properties": "level-name=world\n", "srv/world/level.dat": "w", "srv/creative/level.dat": "c", "说明.txt": "x"},
			msg:  "有好几个世界"},
		{name: "外面套了两层",
			pack: map[string]string{"a/srv/server.properties": "level-name=world\n", "a/srv/world/level.dat": "w", "a/srv/creative/level.dat": "c"},
			msg:  "有好几个世界"},
		{name: "外面套了一层，里面有非法路径",
			pack: map[string]string{"srv/server.properties": "level-name=world\n", "srv/world/level.dat": "w", "srv/../evil": "x"}, msg: "非法路径"},

		{name: "绕回上一级", pack: map[string]string{world: "backup", "other/../world/region/r.0.0.mca": "x"}, msg: "非法路径"},
		{name: "绕到服务器文件夹外面", pack: map[string]string{world: "backup", "../evil": "x"}, msg: "非法路径"},
		{name: "绝对路径", pack: map[string]string{world: "backup", "/etc/evil": "x"}, msg: "非法路径"},
		{name: "反斜杠开头", pack: map[string]string{world: "backup", `\\host\share\evil`: "x"}, msg: "非法路径"},
		{name: "盘符", pack: map[string]string{world: "backup", "C:/evil": "x"}, msg: "非法路径"},
		{name: "世界外面的符号链接", pack: map[string]string{world: "backup"}, raw: symlinkHeader("plugins/evil"), msg: "符号链接"},

		{name: "加了密码", pack: map[string]string{world: "backup"},
			raw: &zip.FileHeader{Name: "world/region/r.0.0.mca", Method: zip.Deflate, Flags: 0x1}, msg: "加了密码"},
		{name: "压缩方式不认识", pack: map[string]string{world: "backup"},
			raw: &zip.FileHeader{Name: "world/region/r.0.0.mca", Method: 9}, msg: "不支持的压缩方式"},

		{name: "末地文件夹的位置上是一个文件", pack: map[string]string{world: "backup", "world_the_end/level.dat": "e"},
			files: map[string]string{"world_the_end": "一个普通文件"}, msg: "「world_the_end」是一个文件"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			writeTree(t, dir, map[string]string{"server.properties": propsNow, "world_nether/level.dat": "current nether"})
			writeTree(t, dir, tc.files)
			file := putBackup(t, tc.pack)
			if tc.raw != nil {
				addRawEntry(t, file, tc.raw)
			}
			writeTree(t, backupDirOf("s"), map[string]string{"20190101-000000.zip": "更早的一份"})
			setConfig(t, func(c *app.Config) { c.BackupKeep = 1 })
			tree, list := treeWithDirs(t, dir), backupFiles(t, m)

			err := m.RestoreBackup("s", file)
			if err == nil || !strings.Contains(err.Error(), tc.msg) || !strings.Contains(err.Error(), "没有还原") && !strings.Contains(err.Error(), "备份内含") {
				t.Fatalf("应当不还原并说明「%s」：%v", tc.msg, err)
			}
			if got := treeWithDirs(t, dir); !maps2Equal(got, tree) {
				t.Errorf("服务器文件夹被动了：\n之前 %q\n之后 %q", tree, got)
			}
			if got := backupFiles(t, m); !slices.Equal(got, list) {
				t.Errorf("备份列表变了：%v → %v", list, got)
			}
		})
	}
}

// 世界外面、本来就不还原的文件加了密码、压缩方式不认识，不影响还原世界。
func TestRestoreIgnoresUnreadableFilesOutsideWorld(t *testing.T) {
	m, dir := tempInstance(t)
	file := putBackup(t, map[string]string{"world/level.dat": "backup"})
	addRawEntry(t, file, &zip.FileHeader{Name: "plugins/big.db", Method: 9})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	if got := readLevel(t, dir); got != "backup" {
		t.Errorf("世界应还原成备份里的，实际 %q", got)
	}
}

// 要解进去的文件夹是指向别处的链接：删旧世界之前就停下，链接那头和现在的世界都不动，也不先做「还原前自动」。
// 断掉的链接最要紧：看着像「不存在」，等删了旧世界才发现文件夹建不出来就晚了。
func TestRestoreRefusesLinkedWorldFolder(t *testing.T) {
	for _, tc := range []struct {
		name, link string
		dangling   bool
		pack       map[string]string
	}{
		{"指到外面，包里只有一个空文件夹", "world_the_end", false, map[string]string{"world/level.dat": "backup", "world_the_end/": ""}},
		{"断掉的", "world_the_end", true, map[string]string{"world/level.dat": "backup", "world_the_end/level.dat": "end"}},
		{"断掉的，包里只有一个空文件夹", "world_the_end", true, map[string]string{"world/level.dat": "backup", "world_the_end/": ""}},
		{"世界里面的一级", "world/region", false, map[string]string{"world/level.dat": "backup", "world/region/r.0.0.mca": "region"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			outside := filepath.Join(t.TempDir(), "outside")
			writeTree(t, outside, map[string]string{"keep.dat": "外面的东西"})
			libDirLink(t, filepath.Join(dir, filepath.FromSlash(tc.link)), outside)
			if tc.dangling {
				if err := os.RemoveAll(outside); err != nil {
					t.Fatal(err)
				}
			}
			file := putBackup(t, tc.pack)
			err := m.RestoreBackup("s", file)
			if err == nil || !strings.Contains(err.Error(), "「"+tc.link+"」是指向别处的链接，没有还原") {
				t.Fatalf("应当不还原并说清是哪一个：%v", err)
			}
			if got := readLevel(t, dir); got != "current" {
				t.Errorf("没有还原，世界不该动：%q", got)
			}
			if !tc.dangling && !maps2Equal(treeOf(t, outside), map[string]string{"keep.dat": "外面的东西"}) {
				t.Errorf("链接那头被动了：%v", treeOf(t, outside))
			}
			if got := backupFiles(t, m); !slices.Equal(got, []string{file}) {
				t.Errorf("没有还原，不该多出备份：%v", got)
			}
		})
	}
}

// checkWorldFolders 单独看：世界文件夹和它上面的每一级，是链接（断掉的也算）、是普通文件都停下；不存在的、真文件夹放行。
func TestCheckWorldFolders(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"world/level.dat": "x", "file": "x"})
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	libDirLink(t, filepath.Join(dir, "link"), target)
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	libDirLink(t, filepath.Join(dir, "dangling"), gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{
		"world": "", "absent": "", "absent/main": "", "world/sub": "",
		"link": "「link」是指向别处的链接", "link/main": "「link」是指向别处的链接",
		"dangling": "「dangling」是指向别处的链接", "dangling/main": "「dangling」是指向别处的链接",
		"file": "「file」是一个文件", "file/main": "「file」是一个文件",
	} {
		err := checkWorldFolders(dir, []string{"world", folder})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s：%v，应为 %q", folder, err, want)
		}
	}
}

// packFiles 打一个包（路径 → 内容），返回里面的条目。
func packFiles(t *testing.T, entries map[string]string) []*zip.File {
	t.Helper()
	zr, err := zip.OpenReader(zipOf(t, entries))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { zr.Close() })
	return zr.File
}

// 还原世界时，文件夹条目的落点本身也不能是链接，哪怕它指回服务器文件夹里面：解的时候对文件夹只建不删，
// 这个链接会原样留在还原出来的世界里。整包原样解（checkBackupPaths）只从上一级查起，
// 见 TestBackupRestoreDoesNotLinkCheckTargetItself。
func TestRestoreFolderEntryChecksTargetItself(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"world/level.dat": "current", "config/a.toml": "a"})
	libDirLink(t, filepath.Join(dir, "world_the_end"), filepath.Join(dir, "config"))
	files := packFiles(t, map[string]string{"world/level.dat": "backup", "world_the_end/": ""})
	world, err := planWorldRestore(files, "world", restoreNames{})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkEntryPaths(world.entries, dir); err == nil || !strings.Contains(err.Error(), "「world_the_end」是指向别处的链接") {
		t.Errorf("还原世界时应当拦下：%v", err)
	}
	if err := checkBackupPaths(files, dir); err != nil {
		t.Errorf("整包原样解的查法不变：%v", err)
	}
}

// 认世界和换名字的各种情形。want 是解出来的东西各落到哪（文件夹以斜杠结尾），skipped 是不还原的文件个数。
func TestPlanWorldRestore(t *testing.T) {
	const x = "x"
	for _, tc := range []struct {
		name    string
		level   string
		pack    map[string]string
		from    string
		want    []string
		skipped int
	}{
		// 认哪一个
		{"世界改名时不选插件模板", "new", map[string]string{"old/level.dat": x, "plugins/Arena/map/level.dat": x, "plugins/Arena/map_nether/level.dat": x},
			"old", []string{"new/level.dat"}, 2},
		{"服务器明确指定的世界优先", "new", map[string]string{"server.properties": "level-name=plugins/maps/main\n", "plugins/maps/main/level.dat": x, "plugins/maps/second/level.dat": x},
			"plugins/maps/main", []string{"new/level.dat"}, 2},
		{"有现在这个世界名的", "world", map[string]string{"world/level.dat": x, "creative/level.dat": x},
			"world", []string{"world/level.dat"}, 1},
		{"包根的 server.properties 写的优先于现在的世界名", "world",
			map[string]string{"server.properties": "level-name=lobby\n", "lobby/level.dat": x, "world/level.dat": x},
			"lobby", []string{"world/level.dat"}, 2},
		{"包根的 server.properties 没写世界名：服务端用的是 world", "survival",
			map[string]string{"server.properties": "motd=x\n", "world/level.dat": x, "creative/level.dat": x},
			"world", []string{"survival/level.dat"}, 2},
		{"包根的 server.properties 写的世界名指到外面：当没有，不猜成 world", "lobby",
			map[string]string{"server.properties": "level-name=../evil\n", "world/level.dat": x, "lobby/level.dat": x},
			"lobby", []string{"lobby/level.dat"}, 2},
		{"包根的 server.properties 里世界名留空：服务端用的是 world", "survival",
			map[string]string{"server.properties": "level-name=\n", "world/level.dat": x, "creative/level.dat": x},
			"world", []string{"survival/level.dat"}, 2},
		{"包根的 server.properties 写的世界不在包里，再看现在的世界名", "world",
			map[string]string{"server.properties": "level-name=gone\n", "world/level.dat": x, "creative/level.dat": x},
			"world", []string{"world/level.dat"}, 2},
		{"包根的 server.properties 写的世界还没生成过，只有数据包", "world",
			map[string]string{"server.properties": "level-name=main\n", "main/datapacks/a.zip": x, "world/level.dat": x},
			"world", []string{"world/level.dat"}, 2},
		{"包根的 server.properties 大得不正常：当没有", "world",
			map[string]string{"server.properties": "level-name=lobby\n#" + strings.Repeat("x", 64<<10), "lobby/level.dat": x, "world/level.dat": x},
			"world", []string{"world/level.dat"}, 2},
		{"只有一个世界，名字对不上", "survival", map[string]string{"world/level.dat": x, "ops.json": x},
			"world", []string{"survival/level.dat"}, 1},
		{"外面多套了一层", "world",
			map[string]string{"srv/server.properties": "level-name=world\n", "srv/world/level.dat": x, "srv/world_nether/level.dat": x, "srv/mods/a.jar": x},
			"srv/world", []string{"world/level.dat", "world_nether/level.dat"}, 2},
		{"外面多套了一层，好几个世界：按里面的 server.properties 认", "survival",
			map[string]string{"srv/": "", "srv/server.properties": "level-name=world\n", "srv/world/level.dat": x, "srv/creative/level.dat": x},
			"srv/world", []string{"survival/level.dat"}, 2},
		{"访达元数据不影响包装目录", "world",
			map[string]string{"__MACOSX/": "", "__MACOSX/srv/._server.properties": x, ".DS_Store": x, "srv/server.properties": "level-name=main\n", "srv/main/level.dat": x, "srv/old/level.dat": x},
			"srv/main", []string{"world/level.dat"}, 4},
		{"同上，大小写不一样", "survival",
			map[string]string{"SRV/Server.properties": "level-name=world\n", "srv/World/level.dat": x, "Srv/creative/level.dat": x},
			"srv/World", []string{"survival/level.dat"}, 2},
		{"同上，没写世界名：服务端用的是 world", "survival",
			map[string]string{"srv/server.properties": "motd=x\n", "srv/world/level.dat": x, "srv/creative/level.dat": x},
			"srv/world", []string{"survival/level.dat"}, 2},
		{"同上，那一层误放了 level.dat", "survival",
			map[string]string{"srv/server.properties": "level-name=world\n", "srv/level.dat": x, "srv/world/level.dat": x},
			"srv/world", []string{"survival/level.dat"}, 2},
		{"误放了 level.dat 的服务器文件夹，旁边还有别的东西", "survival",
			map[string]string{"srv/server.properties": "level-name=world\n", "srv/eula.txt": x, "srv/level.dat": x, "srv/world/level.dat": x, "说明.txt": x},
			"srv/world", []string{"survival/level.dat"}, 4},
		{"文件夹名不是 UTF-8 的（有的工具按 GBK 写）", "我的世界", map[string]string{"\xce\xd2\xb5\xc4\xca\xc0\xbd\xe7/level.dat": x},
			"我的世界", []string{"我的世界/level.dat"}, 0},
		{"子文件夹里的世界正好叫 region", "survival", map[string]string{"maps/region/level.dat": x, "maps/region/uid.dat": x, "maps/region/region/r.0.0.mca": x},
			"maps/region", []string{"survival/level.dat", "survival/uid.dat", "survival/region/r.0.0.mca"}, 0},
		{"子文件夹里的世界正好叫 dimensions", "survival", map[string]string{"maps/Dimensions/level.dat": x, "maps/Dimensions/dimensions/a/b/region/r.mca": x},
			"maps/Dimensions", []string{"survival/level.dat", "survival/dimensions/a/b/region/r.mca"}, 0},
		{"同上，旧版布局，去过下界", "survival",
			map[string]string{"world/Dimensions/level.dat": x, "world/Dimensions/region/r.0.0.mca": x, "world/Dimensions/DIM-1/region/r.0.0.mca": x},
			"world/Dimensions", []string{"survival/level.dat", "survival/region/r.0.0.mca", "survival/DIM-1/region/r.0.0.mca"}, 0},
		{"同上，现在的世界和上一级文件夹同名", "world",
			map[string]string{"world/Dimensions/level.dat": x, "world/Dimensions/region/r.0.0.mca": x, "world/Dimensions/DIM-1/region/r.0.0.mca": x},
			"world/Dimensions", []string{"world/level.dat", "world/region/r.0.0.mca", "world/DIM-1/region/r.0.0.mca"}, 0},
		{"没存过盘、没有 level.dat", "world", map[string]string{"world/region/r.0.0.mca": x, "ops.json": x},
			"world", []string{"world/region/r.0.0.mca"}, 1},
		{"同上，26.1 起的布局", "world", map[string]string{"world/dimensions/minecraft/overworld/region/r.0.0.mca": x, "ops.json": x},
			"world", []string{"world/dimensions/minecraft/overworld/region/r.0.0.mca"}, 1},
		{"没存过盘的服务器文件夹，按 server.properties 写的名字", "survival",
			map[string]string{"server.properties": "level-name=main\n", "main/region/r.0.0.mca": x}, "main", []string{"survival/region/r.0.0.mca"}, 1},
		{"最外层误放了 level.dat 的服务器文件夹", "survival",
			map[string]string{"server.properties": "level-name=world\n", "level.dat": x, "world/level.dat": x},
			"world", []string{"survival/level.dat"}, 2},

		// 下界、末地算进主世界
		{"主世界没有 level.dat，下界里有", "survival", map[string]string{"world/region/r.0.0.mca": x, "world_nether/level.dat": x},
			"world", []string{"survival/region/r.0.0.mca", "survival_nether/level.dat"}, 0},
		{"同上，旁边还有别的世界", "world",
			map[string]string{"world/region/r.0.0.mca": x, "world_nether/level.dat": x, "lobby/level.dat": x},
			"world", []string{"world/region/r.0.0.mca", "world_nether/level.dat"}, 1},
		{"server.properties 写的世界只剩数据包和下界：当它不在包里", "world",
			map[string]string{"server.properties": "level-name=main\n", "main/datapacks/a.zip": x, "main_nether/level.dat": x, "world/level.dat": x},
			"world", []string{"world/level.dat"}, 3},
		{"原版的世界就叫 foo_nether", "foo_nether", map[string]string{"foo_nether/level.dat": x},
			"foo_nether", []string{"foo_nether/level.dat"}, 0},

		// 不算另一个世界的
		{"世界里面套着的副本", "survival", map[string]string{"world/level.dat": x, "world/backups/old/level.dat": x},
			"world", []string{"survival/level.dat", "survival/backups/old/level.dat"}, 0},
		{"世界没有 level.dat，里面套着的副本有", "world", map[string]string{"world/region/r.0.0.mca": x, "world/backups/old/level.dat": x},
			"world", []string{"world/region/r.0.0.mca", "world/backups/old/level.dat"}, 0},
		{"下界里面套着的副本", "survival", map[string]string{"world/level.dat": x, "world_nether/sub/level.dat": x},
			"world", []string{"survival/level.dat", "survival_nether/sub/level.dat"}, 0},
		{"换地图时留下的旧世界", "survival",
			map[string]string{"srv/world/level.dat": x, "srv/.minedeck/world-import/1/old/world/level.dat": x},
			"srv/world", []string{"survival/level.dat"}, 1},
		{"地图作者在世界里放了 server.properties", "survival", map[string]string{"world/level.dat": x, "world/server.properties": "level-name=world\n"},
			"world", []string{"survival/level.dat", "survival/server.properties"}, 0},

		// 路径怎么比、怎么换
		{"前缀到斜杠为止", "world", map[string]string{"world/level.dat": x, "world2/level.dat": x, "world2_nether/a": x, "worlds": x},
			"world", []string{"world/level.dat"}, 3},
		{"不分大小写，落进同一个文件夹", "world",
			map[string]string{"World/level.dat": x, "world/region/r.0.0.mca": x, "WORLD_NETHER/DIM-1/r.mca": x},
			"World", []string{"world/level.dat", "world/region/r.0.0.mca", "world_nether/DIM-1/r.mca"}, 0},
		{"反斜杠分隔、./ 开头、重复的斜杠", "survival",
			map[string]string{`world\level.dat`: x, "./world/region//r.0.0.mca": x, "./": "", "./ops.json": x},
			"world", []string{"survival/level.dat", "survival/region/r.0.0.mca"}, 1},
		{"空文件夹", "survival", map[string]string{"world/level.dat": x, "world/datapacks/": "", "world_the_end/": "", "logs/": ""},
			"world", []string{"survival/level.dat", "survival/datapacks/", "survival_the_end/"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			world, err := planWorldRestore(packFiles(t, tc.pack), tc.level, restoreNames{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range world.entries {
				if e.dir {
					e.name += "/"
				}
				got = append(got, e.name)
			}
			slices.Sort(got)
			slices.Sort(tc.want)
			if world.from != tc.from || !slices.Equal(got, tc.want) || world.skipped != tc.skipped {
				t.Errorf("认成 %q，解出 %q，跳过 %d 个；应为 %q，%q，%d 个", world.from, got, world.skipped, tc.from, tc.want, tc.skipped)
			}
		})
	}
}

// Linux 上打的包里可以有两份只差大小写的 server.properties，服务端只认全小写的那一份：结果不能看它们在包里谁先谁后。
// 写法一模一样出现两次的文件，是同一个文件打了两遍，照旧以后一个为准。
func TestPlanWorldRestoreIgnoresEntryOrder(t *testing.T) {
	lower, upper := [2]string{"server.properties", "level-name=lobby\n"}, [2]string{"Server.properties", "level-name=creative\n"}
	worlds := [][2]string{{"lobby/level.dat", "旧的"}, {"lobby/level.dat", "新的"}, {"creative/level.dat", "x"}}
	for _, entries := range [][][2]string{
		append([][2]string{lower, upper}, worlds...),
		append([][2]string{upper, lower}, worlds...),
	} {
		zr, err := zip.OpenReader(zipOrdered(t, entries))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { zr.Close() })
		world, err := planWorldRestore(zr.File, "survival", restoreNames{})
		if err != nil {
			t.Fatalf("%q：%v", entries[0][0], err)
		}
		if world.from != "lobby" || len(world.entries) != 2 || world.entries[1].name != "survival/level.dat" {
			t.Errorf("%s 在前：认成 %q，解出 %d 项；应为 lobby、2 项", entries[0][0], world.from, len(world.entries))
		}
	}
}

// 同一个位置既是文件又是文件夹，不管谁在前都要拒绝。
func TestPlanWorldRestoreClashInEitherOrder(t *testing.T) {
	file, inside, folder := [2]string{"world/data", "x"}, [2]string{"world/data/raids.dat", "x"}, [2]string{"world/data/", ""}
	for _, entries := range [][][2]string{{file, inside}, {inside, file}, {file, folder}, {folder, file}} {
		zr, err := zip.OpenReader(zipOrdered(t, append([][2]string{{"world/level.dat", "x"}}, entries...)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = planWorldRestore(zr.File, "survival", restoreNames{})
		zr.Close()
		if err == nil || !strings.Contains(err.Error(), "会还原到同一个位置（survival/data），没有还原") {
			t.Errorf("%s 在前、%s 在后：应当拒绝：%v", entries[0][0], entries[1][0], err)
		}
	}
}

// Windows 上的 server.properties 可以用反斜杠写世界名（worlds\\main）。包拿到 Linux 上还原时，那边不把反斜杠当分隔符，
// 认世界和取文件要用同一种算法：只有一边当它是分隔符的话，世界认出来了，文件却一个都取不到。
func TestPlanWorldRestoreBackslashLevelName(t *testing.T) {
	for _, file := range []string{"worlds/main/level.dat", "worlds/main/region/r.0.0.mca"} {
		world, err := planWorldRestore(packFiles(t, map[string]string{"server.properties": `level-name=worlds\\main` + "\n", file: "x"}), "survival", restoreNames{})
		if err != nil {
			t.Errorf("%s：%v", file, err)
		} else if want := "survival" + strings.TrimPrefix(file, "worlds/main"); len(world.entries) != 1 || world.entries[0].name != want {
			t.Errorf("%s：应解出 %s，实际 %d 项", file, want, len(world.entries))
		}
	}
}

// 现在的世界名就带着反斜杠。Windows 上它是分隔符；Linux、Mac 上是名字的一部分，世界文件夹就叫 worlds\main。
// 删旧世界、备份、解压要落在同一个文件夹，不然旧世界删了，备份却解到了别处。
func TestRestoreIntoLevelNameWithBackslash(t *testing.T) {
	const folder = `worlds\main`
	m, dir := tempInstance(t)
	if runtime.GOOS == "linux" && !canSaveColonName(t, dir) {
		writeTree(t, dir, map[string]string{"server.properties": `level-name=worlds\\main` + "\n"})
		file := putBackup(t, map[string]string{"worlds/main/level.dat": "new"})
		if err := m.RestoreBackup("s", file); err == nil || !strings.Contains(err.Error(), "非法路径") || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
			t.Fatalf("不允许字面反斜杠的卷应在解压前拒绝：%v", err)
		}
		return
	}
	if err := os.RemoveAll(filepath.Join(dir, "world")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, dir, map[string]string{"server.properties": `level-name=worlds\\main` + "\n", folder + "/level.dat": "current"})
	own, err := m.CreateBackup("s", "")
	if err != nil {
		t.Fatal(err)
	}
	level := filepath.Join(dir, folder, "level.dat")
	for file, want := range map[string]string{own: "current", putBackup(t, map[string]string{"worlds/main/level.dat": "Windows 上打的包"}): "Windows 上打的包"} {
		writeTree(t, dir, map[string]string{folder + "/level.dat": "之后又玩了一阵"})
		if err := m.RestoreBackup("s", file); err != nil {
			t.Fatalf("%s：%v", file, err)
		}
		if got := readFile(t, level); got != want {
			t.Errorf("%s：世界应是 %q，实际 %q", file, want, got)
		}
		if tree := restoredTree(t, dir); len(tree) != 2 {
			t.Errorf("%s：不该在别处多出文件：%q", file, tree)
		}
	}
}

// 最后一道兜底：主世界里一个文件都没取到，不管前面怎么认出来的都不还原。不然旧世界整个删掉，却什么也没解出来。
func TestTakeRefusesWorldWithoutFiles(t *testing.T) {
	p, err := readBackupPack(packFiles(t, map[string]string{"world/": "", "world/region/": "", "world_nether/level.dat": "n", "ops.json": "[]"}), restoreNames{})
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"world", "gone"} {
		if _, err := p.take(from, "world"); err == nil || !strings.Contains(err.Error(), "世界「"+from+"」是空的，没有还原") {
			t.Errorf("%s 里没有主世界的文件，应当拒绝：%v", from, err)
		}
	}
}

func TestRestorePlatformNames(t *testing.T) {
	for _, name := range []string{
		"world/12:34.json", "world/folder./map", "world/file ", "world/x:note",
		"world/data/a*.json", "world/data/a?.json", "world/data/a<.json", "world/data/a>.json",
		"world/data/a|.json", "world/data/a\".json", "world/data/a\u0001.json", "logs/10:05.log",
	} {
		t.Run(name, func(t *testing.T) {
			m, dir := tempInstance(t)
			file := putBackup(t, map[string]string{"world/level.dat": "backup", name: "value"})
			err := m.RestoreBackup("s", file)
			if runtime.GOOS == "windows" || (strings.HasPrefix(name, "world/") && !canSaveColonName(t, dir)) {
				if err == nil || (!strings.Contains(err.Error(), "非法路径") && !strings.Contains(err.Error(), "冒号")) || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
					t.Fatalf("应在改动前拒绝不支持的名称：%v", err)
				}
				return
			}
			if err != nil || readLevel(t, dir) != "backup" {
				t.Fatalf("应能还原：%v", err)
			}
			p := filepath.Join(dir, filepath.FromSlash(name))
			if strings.HasPrefix(name, "world/") {
				if got := mustRead(t, p); got != "value" {
					t.Fatalf("文件内容不符：%q", got)
				}
			} else if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("不应解开世界外的日志：%v", err)
			}
		})
	}
}

func TestRestoreOwnUnixNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不允许这些文件名")
	}
	m, dir := tempInstance(t)
	if !canSaveColonName(t, dir) {
		for _, name := range []string{"world/data/12:34.json", "world_nether/dim:1/data"} {
			file := putBackup(t, map[string]string{"world/level.dat": "backup", name: "invalid"})
			err := m.RestoreBackup("s", file)
			if err == nil || !strings.Contains(err.Error(), "冒号") || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
				t.Fatalf("应在备份和替换旧世界前拒绝 %s：%v", name, err)
			}
		}
		return
	}
	files := map[string]string{"world/data/12:34.json": "saved", "world/data/point.": "dot", "world/data/space ": "space"}
	writeTree(t, dir, files)
	file, err := m.CreateBackup("s", "")
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, dir, map[string]string{"world/data/12:34.json": "changed"})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	for k, want := range files {
		if got := mustRead(t, filepath.Join(dir, k)); got != want {
			t.Fatalf("%s 还原为 %q", k, got)
		}
	}
}

// Windows 上打的 zip，中文文件名可能是 GBK 的。Mac 的磁盘不收不是 UTF-8 的名字，照原样写会停在一半，旧世界已经没了。
func TestRestoreGBKFileNames(t *testing.T) {
	m, dir := tempInstance(t)
	file := putBackup(t, map[string]string{"world/level.dat": "backup", "world/datapacks/\xca\xfd\xbe\xdd\xb0\xfc/pack.mcmeta": "pack"})
	if err := m.RestoreBackup("s", file); err != nil || readLevel(t, dir) != "backup" {
		t.Fatalf("应能完整还原：%v", err)
	}
	if got := mustRead(t, filepath.Join(dir, "world", "datapacks", "数据包", "pack.mcmeta")); got != "pack" {
		t.Fatalf("内容不符：%q", got)
	}
}

// 备份放在 exFAT 盘时，Mac 给每个文件另存的 ._ 附属文件不是备份，不列出来，也不占份数。
func TestListBackupsSkipsAppleDouble(t *testing.T) {
	m, _ := tempInstance(t)
	file := putBackup(t, map[string]string{"world/level.dat": "backup"})
	if err := os.WriteFile(filepath.Join(backupDirOf("s"), "._"+file), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := backupFiles(t, m); !slices.Equal(got, []string{file}) {
		t.Fatalf("只应列出真正的备份：%v", got)
	}
}
