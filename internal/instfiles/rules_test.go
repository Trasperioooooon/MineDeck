package instfiles

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/inst"
)

// ownTree 一台服务器：MineDeck 自己的文件都在，再加几样普通的（对照用）。
func ownTree(t *testing.T) string {
	return newServerDir(t, map[string]string{
		"instance.json":                      "{}",
		"instance.json.bak":                  "{}",
		"run.bat":                            "@echo off\n",
		"user_jvm_args.txt":                  "-Xmx2G\n",
		"gameai.json":                        "{}",
		"log4j2_17-111.xml":                  "<x/>",
		inst.PendingReportFile:               "清单\n",
		".minedeck/config-backups/a.toml~1":  "a = 0\n",
		".minedeck/world-import/":            "",
		"config/minedeck/bridge.json":        `{"token":"t"}`,
		"config/other.toml":                  "x = 1\n",
		"logs/latest.log":                    "log\n",
		"crash-reports/crash-1.txt":          "crash\n",
		"server.properties":                  "motd=hi\n",
		"notes.txt":                          "n\n",
		"dest/":                              "",
		".minedeck-creating":                 "",
		".minedeck-write-123.tmp":            "half",
		"plugins/.minedeck-download-42.part": "half",
		".minedeck/文件管理临时/1-1/f-1.part":      "half",
	})
}

func TestFileMgrShellScripts(t *testing.T) {
	dir := newServerDir(t, map[string]string{"run.sh": "start", "run.before-minedeck.sh": "backup", "sub/run.sh": "other"})
	s := openSpace(t, dir, false, false)
	for _, name := range []string{"run.sh", "run.before-minedeck.sh", "sub/run.sh"} {
		target := resolve(t, s, name)
		item, _ := s.ItemWrite(target)
		content, _ := s.ContentWrite(target)
		wantLocked := runtime.GOOS != "windows" && name != "sub/run.sh"
		for _, why := range []string{item, content} {
			if wantLocked && !strings.Contains(why, "启动脚本") || !wantLocked && why != "" {
				t.Errorf("%s 文件管理提示不正确：%q", name, why)
			}
		}
		if name != "sub/run.sh" && !inst.IsControlFile(name) {
			t.Errorf("导入规则不能受文件管理影响：%s", name)
		}
	}
}

// MineDeck 自己的文件只读：不能改名、删除、移走，也不能在编辑区整份换（方案第四节「MineDeck 自己的文件」，第八节第 6 条）。
// 同一层的普通文件照常能做，证明拒绝不是别的原因。logs、crash-reports 不算 MineDeck 自己的（文件管理里应当能清理）。
func TestFileMgrOwnFilesAreReadOnly(t *testing.T) {
	dir := ownTree(t)
	own := []string{"instance.json", "instance.json.bak", "run.bat", "user_jvm_args.txt", "gameai.json", "log4j2_17-111.xml",
		inst.PendingReportFile, ".minedeck", ".minedeck/config-backups", ".minedeck/config-backups/a.toml~1", "config/minedeck",
		"config/minedeck/bridge.json"}
	for _, rel := range own {
		s := openSpace(t, dir, false, false)
		tg := resolve(t, s, rel)
		if why, _ := s.ItemWrite(tg); why == "" {
			t.Errorf("%s 应当不能改、删、改名、移走", rel)
		}
		if !tg.IsDir() {
			if why, _ := s.ContentWrite(tg); why == "" {
				t.Errorf("%s 应当不能在编辑区整份换", rel)
			}
		}
		if _, err := s.Rename(rel, "renamed.x"); err == nil {
			t.Errorf("%s 不该改得了名", rel)
		}
		if _, err := s.Delete([]string{rel}); err == nil {
			t.Errorf("%s 不该删得掉", rel)
		}
		if _, err := s.Move([]string{rel}, "dest"); err == nil {
			t.Errorf("%s 不该移得走", rel)
		}
		if !exists(filepath.Join(dir, filepath.FromSlash(rel))) {
			t.Fatalf("%s 被动了", rel)
		}
	}
	// 对照：普通文件、日志、崩溃报告都能删
	s := openSpace(t, dir, false, false)
	for _, rel := range []string{"notes.txt", "logs/latest.log", "crash-reports"} {
		if why, _ := s.ItemWrite(resolve(t, s, rel)); why != "" {
			t.Errorf("%s 应当能改：%s", rel, why)
		}
	}
	if _, err := s.Delete([]string{"logs/latest.log", "crash-reports"}); err != nil {
		t.Fatalf("日志和崩溃报告应当能删：%v", err)
	}
}

// 「里面有它」也算：config 里有 config/minedeck 时，整个 config 不能删、改名、移走（方案第四节第 4 步）。
// 对照：同样的 config 在 config/minedeck 不在时能删。
func TestFileMgrFolderContainingOwnIsLocked(t *testing.T) {
	dir := ownTree(t)
	s := openSpace(t, dir, false, false)
	_, err := s.Delete([]string{"config"})
	wantErr(t, "删除含有 config/minedeck 的 config", err, 400, "config/minedeck")
	_, err = s.Rename("config", "config2")
	wantErr(t, "改名含有 config/minedeck 的 config", err, 400, "config/minedeck")
	_, err = s.Move([]string{"config"}, "dest")
	wantErr(t, "移动含有 config/minedeck 的 config", err, 400, "config/minedeck")
	if !exists(filepath.Join(dir, "config", "minedeck", "bridge.json")) {
		t.Fatal("config/minedeck 被动了")
	}

	other := newServerDir(t, map[string]string{"config/other.toml": "x = 1\n"})
	if _, err := openSpace(t, other, false, false).Delete([]string{"config"}); err != nil {
		t.Fatalf("没有 config/minedeck 时 config 应当能删：%v", err)
	}
}

// 不能往 MineDeck 自己的文件夹里放东西，也不能新建 MineDeck 保留的名字（instance.json、新建记号、临时文件、config/minedeck）。
func TestFileMgrCannotPutIntoOwnOrUseReservedNames(t *testing.T) {
	dir := ownTree(t)
	s := openSpace(t, dir, false, false)
	for _, parent := range []string{".minedeck", ".minedeck/config-backups", ".minedeck/world-import", "config/minedeck"} {
		_, err := s.Mkdir(parent, "x")
		wantErr(t, "在 "+parent+" 里新建文件夹", err, 400, whyIntoOwn)
		_, err = s.Create(parent, "y.txt")
		wantErr(t, "在 "+parent+" 里新建文件", err, 400, whyIntoOwn)
		_, err = s.Move([]string{"notes.txt"}, parent)
		wantErr(t, "移进 "+parent, err, 400, whyIntoOwn)
		_, err = s.PlanCopy([]string{"notes.txt"}, parent)
		wantErr(t, "复制进 "+parent, err, 400, whyIntoOwn)
		_, _, err = s.UploadCheck(parent, []Incoming{{Name: "z.txt", Size: 1}})
		wantErr(t, "上传到 "+parent, err, 400, whyIntoOwn)
	}

	// 一台还没有 instance.json 的服务器（刚接管、读不到的那种）：照样不能新建这些名字
	fresh := newServerDir(t, map[string]string{"config/": "", "sub/": ""})
	fs := openSpace(t, fresh, false, false)
	for _, c := range []struct{ parent, name string }{
		{"", "instance.json"}, {"", "INSTANCE.JSON"}, {"", "run.bat"}, {"", "user_jvm_args.txt"}, {"", ".minedeck"},
		{"", ".minedeck-creating"}, {"sub", ".minedeck-creating"}, {"", ".minedeck-write-7.tmp"}, {"config", "minedeck"},
	} {
		_, err := fs.Create(c.parent, c.name)
		wantErr(t, "新建 "+c.parent+"/"+c.name, err, 400, whyReserved)
		_, err = fs.Mkdir(c.parent, c.name)
		wantErr(t, "新建文件夹 "+c.parent+"/"+c.name, err, 400, whyReserved)
	}
	if got := tree(t, fresh); len(got) != 2 {
		t.Fatalf("什么都不该建出来：%v", got)
	}
	// 对照：普通名字照常能建
	if _, err := fs.Create("sub", "ok.txt"); err != nil {
		t.Fatalf("普通文件应当能建：%v", err)
	}
}

// 新建记号、MineDeck 起名的临时文件、文件管理的临时文件夹不出现在列表里，也当作没有（解析回 404）。
// .minedeck 本身照常列出来（只读）。
func TestFileMgrHiddenEntries(t *testing.T) {
	dir := ownTree(t)
	s := openSpace(t, dir, false, false)
	listNames := func(rel string) map[string]Entry {
		t.Helper()
		l, err := s.List(resolve(t, s, rel))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Entry{}
		for _, e := range l.Entries {
			out[e.Name] = e
		}
		return out
	}
	root := listNames("")
	for _, hidden := range []string{".minedeck-creating", ".minedeck-write-123.tmp"} {
		if _, ok := root[hidden]; ok {
			t.Errorf("根上不该列出 %s", hidden)
		}
	}
	if e, ok := root[".minedeck"]; !ok || !e.Dir || e.Lock == "" {
		t.Errorf(".minedeck 应当列出来、标着只读：%+v %v", e, ok)
	}
	if e := root["instance.json"]; e.Lock == "" || e.Read != "" {
		t.Errorf("instance.json 本机能看、不能改：%+v", e)
	}
	if _, ok := listNames("plugins")[".minedeck-download-42.part"]; ok {
		t.Error("plugins 里下载到一半的临时文件不该列出")
	}
	if _, ok := listNames(".minedeck")["文件管理临时"]; ok {
		t.Error("文件管理的临时文件夹不该列出")
	}
	for _, rel := range []string{".minedeck-creating", ".minedeck-write-123.tmp", StageDir, StageDir + "/1-1/f-1.part"} {
		if _, err := s.Resolve(rel); err == nil {
			t.Errorf("%s 应当当作没有", rel)
		}
	}
}

// liveTree 一台开着、存档叫 world 的 Paper：存档三件套、模组和插件的 jar、根上的核心、插件的配置文件夹。
func liveTree(t *testing.T, level string) string {
	return newServerDir(t, map[string]string{
		"server.properties":        "level-name=" + level + "\n",
		level + "/level.dat":       "lv",
		level + "_nether/DIM-1/r":  "n",
		level + "_the_end/DIM1/r":  "e",
		"mods/a.jar":               "jar",
		"plugins/b.jar":            "jar",
		"plugins/sub/c.jar":        "jar",
		"plugins/Cfg/config.yml":   "k: v\n",
		"server.jar":               "core",
		"config/x.toml":            "x = 1\n",
		"notes.txt":                "n",
		"worlds-other/readme.txt":  "r",
		"incoming/new.jar":         "jar",
		"incoming/level-extra.dat": "x",
	})
}

// 服务器开着时（启动中、运行中、停止中都算）：存档三件套和里面的东西、mods 和 plugins 里的 jar、根上的核心只读，
// 里面有 jar 的插件文件夹也不能整体动；改配置照常（方案第四节「服务器开着时」，第二节「几种拦下来的样子」）。
func TestFileMgrRunningLocksWorldAndJars(t *testing.T) {
	dir := liveTree(t, "world")
	s := openSpace(t, dir, true, false)
	locked := map[string]string{
		"world":                whyWorldLive,
		"world/level.dat":      whyWorldLive,
		"world_nether":         whyWorldLive,
		"world_nether/DIM-1/r": whyWorldLive,
		"world_the_end/DIM1/r": whyWorldLive,
		"mods/a.jar":           "模组文件被占用",
		"plugins/b.jar":        "插件文件被占用",
		"plugins/sub/c.jar":    "插件文件被占用",
		"server.jar":           whyCoreLive,
		"plugins":              "其中的插件文件被占用",
		"plugins/sub":          "其中的插件文件被占用",
		"mods":                 "其中的模组文件被占用",
	}
	for rel, want := range locked {
		why, hold := s.ItemWrite(resolve(t, s, rel))
		if !strings.Contains(why, want) || hold != "" {
			t.Errorf("开着时 %s 应当因为「%s」只读：「%s」%q", rel, want, why, hold)
		}
	}
	for _, rel := range []string{"plugins/Cfg", "plugins/Cfg/config.yml", "config/x.toml", "notes.txt", "worlds-other"} {
		if why, hold := s.ItemWrite(resolve(t, s, rel)); why != "" || hold != "" {
			t.Errorf("开着时 %s 照常能改：「%s」%q", rel, why, hold)
		}
	}
	// 往存档里放东西不行；往 plugins 里放新 jar 可以（重启后加载），不用占位
	if why, _ := s.IntoWrite(resolve(t, s, "world")); why != whyWorldLive {
		t.Errorf("开着时不能往存档里放东西：%q", why)
	}
	if why, hold := s.IntoWrite(resolve(t, s, "plugins")); why != "" || hold != "" {
		t.Errorf("开着时 plugins 能放新东西：%q %q", why, hold)
	}
	if why, hold := s.NewName(resolve(t, s, "plugins"), "new.jar"); why != "" || hold != "" {
		t.Errorf("开着时往 plugins 里新放 jar 可以、不用占位：%q %q", why, hold)
	}
	if why, _ := s.NewName(resolve(t, s, ""), "world_nether2"); why != "" {
		t.Errorf("和存档名只是前缀相同的不算存档：%q", why)
	}
	// 实际做一遍：删存档和 jar 被拒、盘上不动；改名配置照常
	_, err := s.Delete([]string{"world/level.dat"})
	wantErr(t, "开着时删存档", err, 400, whyWorldLive)
	_, err = s.Delete([]string{"plugins/b.jar"})
	wantErr(t, "开着时删插件", err, 400, "插件文件被占用")
	_, err = s.Move([]string{"incoming/level-extra.dat"}, "world")
	wantErr(t, "开着时往存档里移东西", err, 400, whyWorldLive)
	if _, err := s.Move([]string{"incoming/new.jar"}, "plugins"); err != nil {
		t.Fatalf("开着时往 plugins 里移一个新 jar 应当可以：%v", err)
	}
	if _, err := s.Rename("config/x.toml", "y.toml"); err != nil {
		t.Fatalf("开着时改配置的名字应当可以：%v", err)
	}
	if !exists(filepath.Join(dir, "world", "level.dat")) || !exists(filepath.Join(dir, "plugins", "b.jar")) {
		t.Fatal("存档或插件被动了")
	}
}

// 停着时改存档、jar 照常能做，但要占维护位：存档用 FilesWorldHold（做完清 WorldFrom），只动 jar 用 FilesJarHold；
// 两样都动时按存档算。不碰这些的写不用占位。
func TestFileMgrStoppedReturnsHolds(t *testing.T) {
	dir := liveTree(t, "world")
	s := openSpace(t, dir, false, false)
	cases := map[string]Hold{
		"world":                inst.FilesWorldHold,
		"world/level.dat":      inst.FilesWorldHold,
		"world_the_end/DIM1/r": inst.FilesWorldHold,
		"plugins/b.jar":        inst.FilesJarHold,
		"plugins":              inst.FilesJarHold,
		"mods/a.jar":           inst.FilesJarHold,
		"server.jar":           inst.FilesJarHold,
		"plugins/Cfg":          "",
		"config/x.toml":        "",
	}
	for rel, want := range cases {
		why, hold := s.ItemWrite(resolve(t, s, rel))
		if why != "" || hold != want {
			t.Errorf("停着时 %s 应当能改、占 %q：「%s」%q", rel, want, why, hold)
		}
	}
	h, err := s.PlanDelete([]string{"plugins/b.jar", "world/level.dat"})
	if err != nil || h != inst.FilesWorldHold {
		t.Errorf("同时动 jar 和存档按存档占：%q %v", h, err)
	}
	h, err = s.PlanDelete([]string{"plugins/b.jar", "notes.txt"})
	if err != nil || h != inst.FilesJarHold {
		t.Errorf("只动 jar：%q %v", h, err)
	}
	if h, err := s.PlanNew("plugins", "new.jar"); err != nil || h != inst.FilesJarHold {
		t.Errorf("停着时往 plugins 里新建 jar 也占 jar 的位（占着时不能启动）：%q %v", h, err)
	}
	if h, err := s.PlanNew("world", "x"); err != nil || h != inst.FilesWorldHold {
		t.Errorf("停着时往存档里新建占存档的位：%q %v", h, err)
	}
	if h, err := s.PlanRename("config/x.toml", "y.toml"); err != nil || h != "" {
		t.Errorf("改配置的名字不用占位：%q %v", h, err)
	}
}

// level-name 带子目录（worlds/main）时，「里面有存档」的上一级 worlds 开着服时也不能动（方案第四节第 4 步）；
// worlds 下面别的文件夹照常。
func TestFileMgrNestedLevelName(t *testing.T) {
	dir := newServerDir(t, map[string]string{
		"server.properties":         "level-name=worlds/main\n",
		"worlds/main/level.dat":     "lv",
		"worlds/main_nether/DIM-1/": "",
		"worlds/other/level.dat":    "other",
		"world/level.dat":           "不是这台在用的存档",
	})
	run := openSpace(t, dir, true, false)
	for _, rel := range []string{"worlds", "worlds/main", "worlds/main/level.dat", "worlds/main_nether"} {
		if why, _ := run.ItemWrite(resolve(t, run, rel)); why != whyWorldLive {
			t.Errorf("开着时 %s 应当只读：%q", rel, why)
		}
	}
	// 2026-12-17 起开着服时带 level.dat 的文件夹一律算存档（开着服改了 level-name，进程用的还是启动时那一个，见 Space.isWorld），
	// 所以 worlds/other、world 开着服时也只读；没有 level.dat 的照常能改
	for _, rel := range []string{"worlds/other", "world"} {
		if why, _ := run.ItemWrite(resolve(t, run, rel)); why != whyWorldLive {
			t.Errorf("开着时带 level.dat 的 %s 也只读：%q", rel, why)
		}
	}
	if why, _ := run.ItemWrite(resolve(t, run, "worlds/main_nether/DIM-1")); why != whyWorldLive {
		t.Errorf("worlds/main_nether 里面的照样只读：%q", why)
	}
	stopOther := openSpace(t, dir, false, false)
	if why, hold := stopOther.ItemWrite(resolve(t, stopOther, "worlds/other")); why != "" || hold != "" {
		t.Errorf("停着时 worlds/other 不是配置里的存档，照常能改、不用占位：%q %q", why, hold)
	}
	_, err := run.Delete([]string{"worlds"})
	wantErr(t, "开着时删含有存档的 worlds", err, 400, whyWorldLive)
	stop := openSpace(t, dir, false, false)
	if why, hold := stop.ItemWrite(resolve(t, stop, "worlds")); why != "" || hold != inst.FilesWorldHold {
		t.Errorf("停着时动 worlds 要占存档的位：%q %q", why, hold)
	}
}

// server.properties 读不了（这里把它建成文件夹）：不知道存档在哪，开着时所有写都拒，停着时都按碰存档占位。
func TestFileMgrUnreadablePropertiesLocksEverything(t *testing.T) {
	dir := newServerDir(t, map[string]string{"server.properties/": "", "config/x.toml": "x = 1\n", "notes.txt": "n"})
	run := openSpace(t, dir, true, false)
	if why, _ := run.ItemWrite(resolve(t, run, "config/x.toml")); why != whyLevelLive {
		t.Errorf("开着时查不清存档在哪，改配置也拒：%q", why)
	}
	_, err := run.Create("", "new.txt")
	wantErr(t, "开着时新建文件", err, 400, "server.properties")
	stop := openSpace(t, dir, false, false)
	if why, hold := stop.ItemWrite(resolve(t, stop, "notes.txt")); why != "" || hold != inst.FilesWorldHold {
		t.Errorf("停着时按碰存档占位：%q %q", why, hold)
	}
}
