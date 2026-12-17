package instfiles

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// junction 在 link 建一个指向 target 的目录联接（mklink /J 不用管理员权限；这台电脑没有建符号链接的权限）。
// 测试结束时只删联接本身。要在 t.TempDir() 之后调：清理按注册的倒序做，联接先删，临时目录后删。
func junction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("建不了目录联接：%v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

// shortName p 最后一段的 8.3 短名；盘上关了短名（短名和长名一样）时跳过这条用例。
func shortName(t *testing.T, p string) string {
	t.Helper()
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetShortPathName(u, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Skipf("取不到短文件名：%v", err)
	}
	short := filepath.Base(windows.UTF16ToString(buf[:n]))
	if strings.EqualFold(short, filepath.Base(p)) {
		t.Skipf("这块盘上没有生成短文件名（%s）", p)
	}
	return short
}

// 目录联接指到服务器文件夹外面：经过它的路径（在的、不在的、它本身）一律 400，什么都不读不写；
// 列表里标成 outside，不能点进去（方案第四节第 2 步、「链接本身」）。
func TestFileMgrJunctionOutsideIsRefused(t *testing.T) {
	dir := newServerDir(t, map[string]string{"data/keep.txt": "k", "notes.txt": "n"})
	outside := t.TempDir()
	put(t, outside, map[string]string{"victim.txt": "别人的文件"})
	junction(t, filepath.Join(dir, "data", "out"), outside)
	s := openSpace(t, dir, false, false)
	for _, rel := range []string{"data/out", "data/out/victim.txt", "data/out/new.txt", "data/out/a/b/c.txt"} {
		_, err := s.Resolve(rel)
		wantErr(t, "解析 "+rel, err, 400, "")
	}
	// 外面那个文件夹里又有一个指回服务器文件夹的联接：data/out/back 的真实落点在里面，但上一级 data/out 在外面，照样拒
	// （Resolve 查上一级那一步）。再往下一层 data/out/back/a.toml，落点和上一级都在里面，按规矩照常解析到 config/a.toml。
	put(t, dir, map[string]string{"config/a.toml": "a"})
	junction(t, filepath.Join(outside, "back"), filepath.Join(dir, "config"))
	_, err := s.Resolve("data/out/back")
	wantErr(t, "上一级在外面的 data/out/back", err, 400, "外面")
	if tg := resolve(t, s, "data/out/back/a.toml"); tg.RealRel != "config/a.toml" {
		t.Fatalf("落点和上一级都在里面时按真实落点解析：%q", tg.RealRel)
	}
	_, err = s.Mkdir("data/out", "x")
	wantErr(t, "在指到外面的联接里新建文件夹", err, 400, "")
	_, err = s.Create("data/out", "y.txt")
	wantErr(t, "在指到外面的联接里新建文件", err, 400, "")
	_, err = s.Move([]string{"notes.txt"}, "data/out")
	wantErr(t, "移进指到外面的联接", err, 400, "")
	_, err = s.Delete([]string{"data/out/victim.txt"})
	wantErr(t, "删外面的文件", err, 400, "")
	_, err = s.Upload(context.Background(), "data/out", ModeOverwrite, partsOf("x.txt", "x"))
	wantErr(t, "上传到指到外面的联接", err, 400, "")

	l, err := s.List(resolve(t, s, "data"))
	if err != nil {
		t.Fatal(err)
	}
	var out *Entry
	for k := range l.Entries {
		if l.Entries[k].Name == "out" {
			out = &l.Entries[k]
		}
	}
	if out == nil || out.Link != "outside" || out.Read != whyOutside || out.Lock != whyLink {
		t.Fatalf("指到外面的联接应当标成 outside、不能读不能改：%+v", out)
	}
	if got := tree(t, outside); len(got) != 2 || got[1] != "victim.txt" || readText(t, filepath.Join(outside, "victim.txt")) != "别人的文件" {
		t.Fatalf("外面的文件夹被动了：%v", got)
	}
}

// 目录联接指到服务器文件夹里面：照常能读能写，规矩按真实落点判（指到 .minedeck、config/minedeck、存档的照样受保护）；
// 联接这一项本身不能改名、移动、删除。
func TestFileMgrJunctionInsideFollowsRealTarget(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"config/a.toml":                "a = 1\n",
		"config/minedeck/bridge.json":  "{}",
		".minedeck/config-backups/x~1": "x",
		"server.properties":            "level-name=world\n",
		"world/level.dat":              "lv",
		"notes.txt":                    "n",
	})
	junction(t, filepath.Join(dir, "alias"), filepath.Join(dir, "config"))
	junction(t, filepath.Join(dir, "own"), filepath.Join(dir, ".minedeck"))
	junction(t, filepath.Join(dir, "bridge"), filepath.Join(dir, "config", "minedeck"))
	junction(t, filepath.Join(dir, "w"), filepath.Join(dir, "world"))

	s := openSpace(t, dir, true, false)
	a := resolve(t, s, "alias/a.toml")
	if !a.Exists() || a.RealRel != "config/a.toml" {
		t.Fatalf("经联接的路径按真实落点算：%+v", a)
	}
	if why, _ := s.ItemWrite(a); why != "" {
		t.Errorf("经联接改普通配置照常：%q", why)
	}
	if why, _ := s.ItemWrite(resolve(t, s, "alias")); why != whyLink {
		t.Errorf("联接本身不能改名、移动、删除：%q", why)
	}
	if why, _ := s.ItemWrite(resolve(t, s, "own/config-backups/x~1")); why == "" {
		t.Error("经联接指到 .minedeck 里的东西照样只读")
	}
	_, err := s.Create("own", "planted.txt")
	wantErr(t, "经联接往 .minedeck 里放东西", err, 400, whyIntoOwn)
	_, err = s.Mkdir("bridge", "x")
	wantErr(t, "经联接往 config/minedeck 里放东西", err, 400, whyIntoOwn)
	if why, _ := s.ItemWrite(resolve(t, s, "w/level.dat")); why != whyWorldLive {
		t.Errorf("经联接改开着的服务器的存档照样拒：%q", why)
	}
	_, err = s.Delete([]string{"alias"})
	wantErr(t, "删联接本身", err, 400, whyLink)

	l, err := s.List(resolve(t, s, ""))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Name == "alias" && (e.Link != "inside" || !e.Dir || e.Read != "" || e.Lock != whyLink) {
			t.Errorf("指到里面的联接能点进去、不能改：%+v", e)
		}
	}
	if _, err := s.List(resolve(t, s, "alias")); err != nil {
		t.Errorf("指到里面的联接能列：%v", err)
	}
	if exists(filepath.Join(dir, ".minedeck", "planted.txt")) || exists(filepath.Join(dir, "config", "minedeck", "x")) {
		t.Fatal("经联接放进了 MineDeck 自己的文件夹")
	}
}

// 大小写不同、Windows 短文件名（INSTAN~1.JSO 就是 instance.json）都绕不过受保护的东西：规矩按真实路径判。
func TestFileMgrCaseAndShortNamesCannotBypass(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"instance.json":                "{}",
		".minedeck/config-backups/x~1": "x",
		"config/minedeck/bridge.json":  "{}",
		"server.properties":            "level-name=world\n",
		"world/level.dat":              "lv",
		"world_nether/DIM-1/r":         "n",
		"plugins/Big.jar":              "jar",
		"notes.txt":                    "n",
	})
	run := openSpace(t, dir, true, false)
	for _, rel := range []string{"INSTANCE.JSON", "Instance.Json", ".MineDeck/config-backups/x~1", "CONFIG/MINEDECK/bridge.json"} {
		tg := resolve(t, run, rel)
		if why, _ := run.ItemWrite(tg); why == "" {
			t.Errorf("%s 换了大小写照样只读（真实路径 %s）", rel, tg.RealRel)
		}
	}
	for _, rel := range []string{"WORLD/level.dat", "World_Nether/DIM-1/r", "PLUGINS/big.JAR"} {
		if why, _ := run.ItemWrite(resolve(t, run, rel)); why == "" {
			t.Errorf("开着时 %s 换了大小写照样只读", rel)
		}
	}
	_, err := run.Delete([]string{"INSTANCE.JSON"})
	wantErr(t, "换大小写删 instance.json", err, 400, "仅可查看和下载")
	_, err = run.Create(".MINEDECK", "x.txt")
	wantErr(t, "换大小写往 .minedeck 里放东西", err, 400, whyIntoOwn)

	shortInst := shortName(t, filepath.Join(dir, "instance.json"))
	shortOwn := shortName(t, filepath.Join(dir, ".minedeck"))
	shortNether := shortName(t, filepath.Join(dir, "world_nether"))
	tg := resolve(t, run, shortInst)
	if tg.RealRel != "instance.json" {
		t.Fatalf("短文件名 %s 应当解析到 instance.json：%q", shortInst, tg.RealRel)
	}
	if why, _ := run.ItemWrite(tg); why == "" {
		t.Errorf("用短文件名 %s 也不能改 instance.json", shortInst)
	}
	_, err = run.Delete([]string{shortInst})
	wantErr(t, "用短文件名删 instance.json", err, 400, "仅可查看和下载")
	_, err = run.Rename(shortInst, "x.json")
	wantErr(t, "用短文件名改名 instance.json", err, 400, "仅可查看和下载")
	_, err = run.Mkdir(shortOwn, "x")
	wantErr(t, "用短文件名往 .minedeck 里新建", err, 400, whyIntoOwn)
	if why, _ := run.ItemWrite(resolve(t, run, shortNether+"/DIM-1/r")); why != whyWorldLive {
		t.Errorf("用短文件名改开着的服务器的存档照样拒：%q", why)
	}
	if why, _ := run.IntoWrite(resolve(t, run, shortNether)); why != whyWorldLive {
		t.Errorf("用短文件名往开着的服务器的存档里放东西照样拒：%q", why)
	}
	if !exists(filepath.Join(dir, "instance.json")) {
		t.Fatal("instance.json 被动了")
	}
}

// 上传、解压时，进来的路径中间那一段是短文件名（MINEDE~1 就是 .minedeck、WORLD_~1 就是 world_nether）：
// 落点实际在 .minedeck 里、在开着的服务器的存档里，应当和直接写 .minedeck/x 一样放不进来。
//
// 实际：incomingWhy 判 MineDeck 自己的文件、存档时用的是请求里的原样路径（joinRel(dest.RealRel, clean)），
// 只有落点上已经有文件时才按 Resolve 出来的真实路径再看一遍；新文件按原样路径判，于是放进去了（stage.go:144-160）。
func TestFileMgrIncomingShortNameBypass(t *testing.T) {
	knownBug(t, "上传、解压的路径中间段写成短文件名能把新文件放进 .minedeck、放进开着的服务器的存档（stage.go incomingWhy 按原样路径判规矩）")
	dir := newServerDir(t, map[string]string{
		".minedeck/config-backups/x~1": "x",
		"server.properties":            "level-name=world\n",
		"world/level.dat":              "lv",
		"world_nether/DIM-1/r":         "n",
	})
	shortOwn := shortName(t, filepath.Join(dir, ".minedeck"))
	shortNether := shortName(t, filepath.Join(dir, "world_nether"))

	stop := openSpace(t, dir, false, false)
	c, _, err := stop.UploadCheck("", []Incoming{{Name: shortOwn + "/planted.txt", Size: 1}, {Name: ".minedeck/direct.txt", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedNames(c.Refused); !contains(got, shortOwn+"/planted.txt") || !contains(got, ".minedeck/direct.txt") {
		t.Errorf("上传前核对：经短文件名进 .minedeck 应当和直接写 .minedeck 一样放不进来：%+v", c.Refused)
	}
	if _, err := stop.Upload(context.Background(), "", ModeOverwrite, partsOf(shortOwn+"/planted.txt", "p")); err != nil {
		t.Logf("上传返回：%v", err)
	}
	if exists(filepath.Join(dir, ".minedeck", "planted.txt")) {
		t.Errorf("上传经短文件名 %s 把文件放进了 .minedeck", shortOwn)
	}

	writeZip(t, filepath.Join(dir, "in.zip"), []zipEntry{{Name: shortOwn + "/viazip.txt", Body: "z"}})
	if _, err := openSpace(t, dir, false, false).Unzip(context.Background(), "in.zip", "", ModeOverwrite, nil); err != nil {
		t.Logf("解压返回：%v", err)
	}
	if exists(filepath.Join(dir, ".minedeck", "viazip.txt")) {
		t.Errorf("解压经短文件名 %s 把文件放进了 .minedeck", shortOwn)
	}

	run := openSpace(t, dir, true, false)
	c, _, err = run.UploadCheck("", []Incoming{{Name: shortNether + "/DIM-1/new.mca", Size: 1}, {Name: "world_nether/DIM-1/direct.mca", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedNames(c.Refused); !contains(got, shortNether+"/DIM-1/new.mca") {
		t.Errorf("上传前核对：开着时经短文件名进存档应当放不进来：%+v", c.Refused)
	}
	if _, err := run.Upload(context.Background(), "", ModeOverwrite, partsOf(shortNether+"/DIM-1/new.mca", "m")); err != nil {
		t.Logf("上传返回：%v", err)
	}
	if exists(filepath.Join(dir, "world_nether", "DIM-1", "new.mca")) {
		t.Errorf("开着时上传经短文件名 %s 往存档里放了新文件", shortNether)
	}
}

// .minedeck 被换成指到外面的目录联接：删除拒绝、什么都不挪（不然删掉的东西会被挪到外面去，清理旧批次时还会删外面的文件）；
// 上传、复制要用的临时文件夹也在 .minedeck 下面，同样拒绝、外面不留东西。
func TestFileMgrMinedeckJunctionOutsideRefusesTrashAndStage(t *testing.T) {
	dir := newServerDir(t, map[string]string{"notes.txt": "n", "config/a.toml": "a"})
	outside := t.TempDir()
	junction(t, filepath.Join(dir, ".minedeck"), outside)
	s := openSpace(t, dir, false, false)
	_, err := s.Delete([]string{"notes.txt"})
	wantErr(t, ".minedeck 指到外面时删除", err, 400, "外面")
	if !exists(filepath.Join(dir, "notes.txt")) {
		t.Fatal("notes.txt 被挪走了")
	}
	_, err = s.Upload(context.Background(), "config", ModeOverwrite, partsOf("b.toml", "b"))
	wantErr(t, ".minedeck 指到外面时上传", err, 400, "外面")
	_, err = s.Copy(context.Background(), []string{"notes.txt"}, "config", nil)
	wantErr(t, ".minedeck 指到外面时复制", err, 400, "外面")
	if got := tree(t, outside); len(got) != 0 {
		t.Fatalf("外面的文件夹里不该多出东西：%v", got)
	}
	if got := s.TrashList(); len(got) != 0 {
		t.Fatalf(".minedeck 指到外面时最近删除应当是空的：%v", got)
	}
}

// 复制、压缩、打包下载时跳过链接（方案第四节「链接本身」），跳过了几个写进结果；副本和包里没有链接指着的外面的内容，外面不动。
func TestFileMgrCopyAndZipSkipLinks(t *testing.T) {
	dir := newServerDir(t, map[string]string{"pack/own.txt": "own", "dest/": ""})
	outside := t.TempDir()
	put(t, outside, map[string]string{"secret.txt": "外面的内容"})
	junction(t, filepath.Join(dir, "pack", "out"), outside)
	s := openSpace(t, dir, false, false)

	res, err := s.Copy(context.Background(), []string{"pack"}, "dest", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Links != 1 || readText(t, filepath.Join(dir, "dest", "pack", "own.txt")) != "own" || exists(filepath.Join(dir, "dest", "pack", "out")) {
		t.Fatalf("复制跳过链接、记一个：%+v %v", res, tree(t, filepath.Join(dir, "dest")))
	}

	rel, st, err := s.Compress(context.Background(), []string{"pack"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := zipEntriesOf(t, []byte(readText(t, filepath.Join(dir, filepath.FromSlash(rel)))))
	if st.Links != 1 || got["pack/own.txt"] != "own" {
		t.Fatalf("压缩跳过链接、记一个：%+v %v", st, keysOf(got))
	}
	for name, body := range got {
		if strings.Contains(name, "out") || strings.Contains(body, "外面的内容") {
			t.Fatalf("包里不该有链接指着的外面的内容：%v", keysOf(got))
		}
	}
	if got := tree(t, outside); len(got) != 1 || readText(t, filepath.Join(outside, "secret.txt")) != "外面的内容" {
		t.Fatalf("外面的文件夹被动了：%v", got)
	}
}
