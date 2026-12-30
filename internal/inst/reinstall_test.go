package inst

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
	"minedeck/internal/java"
	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// 重新安装核心（B5-34）：能不能装、换哪些文件、换进去以前核对装出来的启动文件、换文件出错时恢复原样、上次没走完的收拾、整个流程。
// 真正装核心（下载、跑安装器）换成 fakeInstall：照 installCoreSteps 的样子往临时文件夹里放文件，能按需失败、停住。

func TestReinstallBlock(t *testing.T) {
	cases := []struct {
		s    Settings
		want string // 原因里要有的字；空串是能装
	}{
		{Settings{Core: mcsrc.CoreOther, MC: "1.20.1"}, "其他"},
		{Settings{Core: "weird", MC: "1.20.1", Build: "1"}, "不认识"},
		{Settings{Core: mcsrc.CorePaper, Build: "232"}, "Minecraft 版本"},
		{Settings{Core: mcsrc.CorePaper, MC: "1.21.4"}, "构建号"},
		{Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "latest"}, "构建号"},
		{Settings{Core: mcsrc.CoreVanilla, MC: "1.21.4"}, ""},
		{Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, ""},
		{Settings{Core: mcsrc.CoreVelocity, MC: "3.4.0", Build: "498"}, ""},
		{Settings{Core: mcsrc.CoreVelocity, MC: "3.4.0", LaunchTarget: "jar:renamed.jar"}, ""},
		{Settings{Core: mcsrc.CoreWaterfall, MC: "1.21", Build: " LATEST ", LaunchTarget: "jar:waterfall.jar"}, ""},
		{Settings{Core: mcsrc.CoreVelocity, MC: "3.4.0"}, "构建号"},
		{Settings{Core: mcsrc.CoreWaterfall, MC: "1.21", LaunchTarget: "jar:lib/server.jar"}, "构建号"},
		{Settings{Core: mcsrc.CoreVelocity, MC: "3.4.0", LaunchTarget: "jar:proxy-installer.jar"}, "构建号"},
	}
	for _, c := range cases {
		got := ReinstallBlock(c.s)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s %s 构建 %q，启动文件 %q：得到 %q，应含 %q", c.s.Core, c.s.MC, c.s.Build, c.s.LaunchTarget, got, c.want)
		}
	}
}

func TestCoreForeignOf(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		s    Settings
		want bool
	}{
		{Settings{}, false},
		{Settings{Adopted: true}, true},                    // 以前的接管没记，按接管算
		{Settings{Adopted: true, CoreForeign: &no}, false}, // 重新安装过
		{Settings{CoreForeign: &yes}, true},                // 导入现成服务端
	}
	for k, c := range cases {
		if got := CoreForeignOf(c.s); got != c.want {
			t.Errorf("第 %d 种：得到 %v，应为 %v", k, got, c.want)
		}
	}
}

// 控制台那一行「已重新安装核心（…）」里的核心写法：显示名自带括号的（Taiyitist（原 Banner））去掉括号那段，不套两层
func TestCoreLabel(t *testing.T) {
	for _, c := range []struct {
		s    Settings
		want string
	}{
		{Settings{Core: mcsrc.CorePaper, MC: "1.21.4", Build: "232"}, "Paper 1.21.4 构建 232"},
		{Settings{Core: mcsrc.CoreBanner, MC: "1.20.1", Build: "800"}, "Taiyitist 1.20.1 构建 800"},
		{Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, "Forge 1.20.1-47.3.0"},
		{Settings{Core: mcsrc.CoreVanilla, MC: "1.21.4"}, "原版 1.21.4"},
	} {
		if got := coreLabel(c.s); got != c.want {
			t.Errorf("%s：得到 %q，应为 %q", c.s.Core, got, c.want)
		}
	}
}

// 以前管过的目录再接管：核心和启动方式都还是 instance.json 记的那个时照原来算，换了的不照抄
func TestPrevCoreForeign(t *testing.T) {
	yes, no := true, false
	mine := &Settings{Core: mcsrc.CorePaper, LaunchTarget: "jar:server.jar"}                    // MineDeck 建的
	pack := &Settings{Core: mcsrc.CorePaper, LaunchTarget: "jar:server.jar", CoreForeign: &yes} // 导入现成服务端
	redo := &Settings{Core: mcsrc.CorePaper, LaunchTarget: "jar:server.jar", Adopted: true, CoreForeign: &no}
	cases := []struct {
		prev   *Settings
		core   mcsrc.Core
		target string
		want   string // nil / true / false
	}{
		{nil, mcsrc.CorePaper, "jar:server.jar", "nil"},
		{mine, mcsrc.CorePaper, "jar:SERVER.jar", "false"},
		{pack, mcsrc.CorePaper, "jar:server.jar", "true"},
		{redo, mcsrc.CorePaper, "jar:server.jar", "false"},
		{&Settings{Core: mcsrc.CorePaper, LaunchTarget: "jar:server.jar", Adopted: true}, mcsrc.CorePaper, "jar:server.jar", "true"},
		{mine, mcsrc.CorePaper, "jar:paper-1.21.4.jar", "nil"}, // 换了启动的 jar
		{mine, mcsrc.CorePurpur, "jar:server.jar", "nil"},      // 换了核心
	}
	for k, c := range cases {
		got := "nil"
		if v := prevCoreForeign(c.prev, c.core, c.target); v != nil {
			got = fmt.Sprint(*v)
		}
		if got != c.want {
			t.Errorf("第 %d 种：得到 %s，应为 %s", k, got, c.want)
		}
	}
}

func TestPlanCoreSwap(t *testing.T) {
	stage := func(files map[string]string) string {
		d := t.TempDir()
		writeTree(t, d, files)
		return d
	}
	tos := func(p corePlan) map[string]string {
		m := map[string]string{}
		for _, f := range p.files {
			m[f.from] = f.to
		}
		return m
	}

	// 老 Forge：libraries 下面的、根目录的 jar 都换；安装器本身、日志、脚本、eula、server.properties 不换
	d := stage(map[string]string{
		"libraries/a/a.jar": "a", "forge-1.12.2-14.23.5.2860.jar": "f", "minecraft_server.1.12.2.jar": "v",
		"forge-1.12.2-14.23.5.2860-installer.jar": "i", "forge-1.12.2-14.23.5.2860-installer.jar.log": "l",
		"run.bat": "b", "eula.txt": "e", "server.properties": "p", "logs/latest.log": "x",
	})
	s := Settings{Core: mcsrc.CoreForge, MC: "1.12.2", Build: "14.23.5.2860", LaunchTarget: "jar:forge-1.12.2-14.23.5.2860-universal.jar"}
	p, err := planCoreSwap(d, s, "jar:forge-1.12.2-14.23.5.2860.jar")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"libraries/a/a.jar": "libraries/a/a.jar", "forge-1.12.2-14.23.5.2860.jar": "forge-1.12.2-14.23.5.2860.jar", "minecraft_server.1.12.2.jar": "minecraft_server.1.12.2.jar"}
	if !maps2Equal(tos(p), want) || p.launchTarget != "jar:forge-1.12.2-14.23.5.2860.jar" {
		t.Errorf("老 Forge：换 %v、启动方式 %q", tos(p), p.launchTarget)
	}

	// 现代 Forge：启动方式没变就不改
	d = stage(map[string]string{"libraries/net/x/win_args.txt": "-p libraries/a.jar", "libraries/a.jar": "a", "run.sh": "s", "user_jvm_args.txt": "u"})
	s = Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", LaunchTarget: "args:libraries/net/x/win_args.txt"}
	if p, err = planCoreSwap(d, s, s.LaunchTarget); err != nil || len(p.files) != 2 || p.launchTarget != "" {
		t.Errorf("现代 Forge：%v %+v", err, p)
	}

	// Fabric：启动器 jar、原版 server.jar、fabric-server-launcher.properties
	d = stage(map[string]string{"fabric-server-mc.1.21.4-loader.0.16.9-launcher.1.0.1.jar": "f", "server.jar": "v", "fabric-server-launcher.properties": "serverJar=server.jar\n", "eula.txt": "e"})
	s = Settings{Core: mcsrc.CoreFabric, MC: "1.21.4", Build: "0.16.9", LaunchTarget: "jar:fabric-server-launch.jar"}
	if p, err = planCoreSwap(d, s, "jar:fabric-server-mc.1.21.4-loader.0.16.9-launcher.1.0.1.jar"); err != nil || len(p.files) != 3 || p.launchTarget != "jar:fabric-server-mc.1.21.4-loader.0.16.9-launcher.1.0.1.jar" {
		t.Errorf("Fabric：%v %+v", err, p)
	}

	// 只有一个 jar 的核心：换进现在启动的那个 jar（接管来的不叫 server.jar），启动方式不变
	d = stage(map[string]string{"server.jar": "new", "eula.txt": "e"})
	s = Settings{Core: mcsrc.CorePaper, MC: "1.20.1", Build: "196", LaunchTarget: "jar:paper-1.20.1-196.jar"}
	if p, err = planCoreSwap(d, s, "jar:server.jar"); err != nil || !maps2Equal(tos(p), map[string]string{"server.jar": "paper-1.20.1-196.jar"}) || p.launchTarget != "" {
		t.Errorf("接管来的 Paper：%v %v %q", err, tos(p), p.launchTarget)
	}
	// 现在的启动方式指到服务器文件夹外面、或者不是 jar：放成 server.jar 并改用它。
	// 不是根目录下的一个 jar 的也一样（交接包清单、手改坏的 instance.json 里可能写着）：子目录里的、不是 .jar 的、
	// MineDeck 自己的控制文件、安装器、Windows 上落不下原样的名字，都不往上换（复审 4-7）
	for _, cur := range []string{"jar:../other/paper.jar", "args:whatever.txt", "",
		"jar:world/level.dat", "jar:server.properties", "jar:plugins/x.jar", "jar:.minedeck/reinstall/new/server.jar",
		"jar:run.bat", "jar:paper.jar.", "jar:CON.jar", "jar:forge-1.20.1-47.3.0-installer.jar"} {
		s.LaunchTarget = cur
		if p, err = planCoreSwap(d, s, "jar:server.jar"); err != nil || !maps2Equal(tos(p), map[string]string{"server.jar": "server.jar"}) || p.launchTarget != "jar:server.jar" {
			t.Errorf("启动方式 %q：%v %v %q", cur, err, tos(p), p.launchTarget)
		}
	}
	// 什么都没装出来
	if _, err = planCoreSwap(stage(map[string]string{"eula.txt": "e"}), s, "jar:server.jar"); err == nil {
		t.Error("没有核心文件时应报错")
	}
}

func TestVerifyStagedLaunch(t *testing.T) {
	d := t.TempDir()
	writeTree(t, d, map[string]string{
		"libraries/net/f/win_args.txt": "-p libraries/a/a.jar;libraries\\b\\b.jar --add-modules ALL-MODULE-PATH\n-DlegacyClassPath=libraries/c/c.jar;libraries/a/a.jar -DlibraryDirectory=libraries\n",
		"libraries/a/a.jar":            "a", "libraries/b/b.jar": "b", "libraries/c/c.jar": "c",
	})
	// 反斜杠写的路径也认（Mac 上 filepath.ToSlash 不换反斜杠，CI 的 Mac 作业挂过这种）；同一个 jar 写了两次只算一个，加上参数文件自己
	if n, err := verifyStagedLaunch(d, "args:libraries/net/f/win_args.txt", true, launchTailReinstall); err != nil || n != 4 {
		t.Errorf("都在时应通过、核对 4 个：%d %v", n, err)
	}
	os.Remove(filepath.Join(d, "libraries", "c", "c.jar"))
	if _, err := verifyStagedLaunch(d, "args:libraries/net/f/win_args.txt", true, launchTailReinstall); err == nil || !strings.Contains(err.Error(), "libraries/c/c.jar") || !strings.HasSuffix(err.Error(), "没有替换服务器的核心") {
		t.Errorf("少了 c.jar 应报出来并保留重装说法：%v", err)
	}
	if _, err := verifyStagedLaunch(d, "args:libraries/net/f/missing.txt", true, launchTailReinstall); err == nil {
		t.Error("参数文件不在应报错")
	}
	// 参数文件是空的、半截的，一个依赖库都没列：算没装完整（正常的至少几十个）
	writeTree(t, d, map[string]string{"libraries/net/g/win_args.txt": "--add-modules ALL-MODULE-PATH\n"})
	if _, err := verifyStagedLaunch(d, "args:libraries/net/g/win_args.txt", true, launchTailReinstall); err == nil || !strings.Contains(err.Error(), "没有列出") {
		t.Errorf("参数文件里一个依赖库都没有应报错：%v", err)
	}

	// 新版 Forge（1.21.4 实物）：参数文件里只有「-jar …-shim.jar」，依赖库列在那个 jar 的 Class-Path 和 bootstrap-shim.list 里
	const shimArgs = "args:libraries/net/minecraftforge/forge/1.21.4-54.1.22/win_args.txt"
	shim := func(list string) string {
		return "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\nClass-Path: libraries/a/a.jar\r\nMain-Class: net.minecraftforge.bootstrap.shim.Main\r\n|bootstrap-shim.list=" + list
	}
	writeTree(t, d, map[string]string{
		"libraries/net/minecraftforge/forge/1.21.4-54.1.22/win_args.txt": "-Djava.net.preferIPv6Addresses=system -jar forge-1.21.4-54.1.22-shim.jar\n",
	})
	if _, err := verifyStagedLaunch(d, shimArgs, true, launchTailInstall); err == nil || !strings.Contains(err.Error(), "shim.jar 打不开") {
		t.Errorf("启动用的 shim.jar 不在应报错：%v", err)
	}
	writeTree(t, d, map[string]string{"forge-1.21.4-54.1.22-shim.jar": shim("00\tx:a:1\ta/a.jar\n00\tx:b:1\tb/b.jar\n")})
	if n, err := verifyStagedLaunch(d, shimArgs, true, launchTailInstall); err != nil || n != 4 { // 参数文件、shim.jar、两个依赖库
		t.Errorf("新版 Forge 装全了应通过、核对 4 个：%d %v", n, err)
	}
	writeTree(t, d, map[string]string{"forge-1.21.4-54.1.22-shim.jar": shim("00\tx:a:1\ta/a.jar\n00\tx:z:1\tz/z.jar\n")})
	if _, err := verifyStagedLaunch(d, shimArgs, true, launchTailInstall); err == nil || !strings.Contains(err.Error(), "libraries/z/z.jar") {
		t.Errorf("bootstrap-shim.list 里列的缺了应报出来：%v", err)
	}
	writeTree(t, d, map[string]string{"forge-1.21.4-54.1.22-shim.jar": "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\n"})
	if _, err := verifyStagedLaunch(d, shimArgs, true, launchTailInstall); err == nil || !strings.Contains(err.Error(), "没有列出") {
		t.Errorf("shim.jar 里一个依赖库都没列应报错：%v", err)
	}

	// 老 Forge 的 jar：清单的 Class-Path 折了行也要认全
	writeTree(t, d, map[string]string{
		"forge.jar":  "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\nClass-Path: libraries/a/a.jar libr\r\n aries/b/b.jar minecraft_server.1.12.2.jar\r\nMain-Class: net.minecraft.launchwrapper.Launch\r\n",
		"broken.jar": "这不是 zip",
	})
	if _, err := verifyStagedLaunch(d, "jar:forge.jar", true, launchTailReinstall); err == nil || !strings.Contains(err.Error(), "minecraft_server.1.12.2.jar") {
		t.Errorf("Class-Path 里的原版服务端不在应报出来：%v", err)
	}
	writeTree(t, d, map[string]string{"minecraft_server.1.12.2.jar": "v"})
	if _, err := verifyStagedLaunch(d, "jar:forge.jar", true, launchTailReinstall); err != nil {
		t.Errorf("Class-Path 都在时应通过：%v", err)
	}
	os.Remove(filepath.Join(d, "minecraft_server.1.12.2.jar"))
	if _, err := verifyStagedLaunch(d, "jar:forge.jar", false, launchTailReinstall); err != nil {
		t.Errorf("不是安装器装的核心不看 Class-Path：%v", err)
	}
	if _, err := verifyStagedLaunch(d, "jar:broken.jar", false, launchTailReinstall); err == nil {
		t.Error("打不开的 jar 应报错")
	}
	if _, err := verifyStagedLaunch(d, "jar:../x.jar", false, launchTailReinstall); err == nil {
		t.Error("出了临时文件夹的启动文件应报错")
	}
}

// swapCase 换文件的一个场景：服务器里原有的、临时文件夹里装出来的，以及要换的清单。
func swapCase(t *testing.T) (instDir, newDir, oldDir string, files []coreFile) {
	instDir = t.TempDir()
	writeTree(t, instDir, map[string]string{
		"world/level.dat": "world", "server.properties": "motd=keep\n", "mods/m.jar": "mod",
		"libraries/a/a.jar": "OLD-A", "libraries/b/b.jar": "OLD-B", "libraries/keep/extra.jar": "EXTRA", "paper.jar": "OLD-P",
	})
	root := filepath.Join(instDir, filepath.FromSlash(ReinstallDir))
	newDir, oldDir = filepath.Join(root, "new"), filepath.Join(root, "old")
	writeTree(t, newDir, map[string]string{"libraries/a/a.jar": "NEW-A", "libraries/b/b.jar": "NEW-B", "libraries/c/c.jar": "NEW-C", "server.jar": "NEW-P"})
	files = []coreFile{{"libraries/a/a.jar", "libraries/a/a.jar"}, {"libraries/b/b.jar", "libraries/b/b.jar"}, {"libraries/c/c.jar", "libraries/c/c.jar"}, {"server.jar", "paper.jar"}}
	return
}

// 服务器文件夹里除了临时文件夹以外的全部文件
func serverTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := treeOf(t, dir)
	for k := range out {
		if strings.HasPrefix(k, ReinstallDir+"/") {
			delete(out, k)
		}
	}
	return out
}

func TestSwapCoreFiles(t *testing.T) {
	instDir, newDir, oldDir, files := swapCase(t)
	n, err := swapCoreFiles(instDir, newDir, oldDir, files)
	if err != nil || n != 4 {
		t.Fatalf("应换好 4 个：%d %v", n, err)
	}
	want := map[string]string{
		"world/level.dat": "world", "server.properties": "motd=keep\n", "mods/m.jar": "mod",
		"libraries/a/a.jar": "NEW-A", "libraries/b/b.jar": "NEW-B", "libraries/c/c.jar": "NEW-C", "libraries/keep/extra.jar": "EXTRA", "paper.jar": "NEW-P",
	}
	if got := serverTree(t, instDir); !maps2Equal(got, want) {
		t.Errorf("换好以后：%v", got)
	}
	if got := treeOf(t, oldDir); !maps2Equal(got, map[string]string{"libraries/a/a.jar": "OLD-A", "libraries/b/b.jar": "OLD-B", "paper.jar": "OLD-P"}) {
		t.Errorf("被换下的应在 old 里：%v", got)
	}
}

// 换到第 k 下改名失败（每一下都试一遍）：服务器文件夹要一字不差地回到原样，old 里不留东西。
// 这是会动用户文件的那一段，改了恢复的代码要确认这条会挂（见日志里的反向验证）。
func TestSwapCoreFilesRollsBackAtEveryStep(t *testing.T) {
	orig := swapRename
	defer func() { swapRename = orig }()
	calls := 0
	swapRename = func(from, to string) error { calls++; return orig(from, to) }
	instDir, newDir, oldDir, files := swapCase(t)
	if _, err := swapCoreFiles(instDir, newDir, oldDir, files); err != nil {
		t.Fatal(err)
	}
	total := calls
	if total < 7 {
		t.Fatalf("换 4 个文件（3 个原来有）应改名 7 次，实际 %d", total)
	}
	for k := 1; k <= total; k++ {
		instDir, newDir, oldDir, files := swapCase(t)
		before := serverTree(t, instDir)
		calls = 0
		swapRename = func(from, to string) error {
			calls++
			if calls == k {
				return errors.New("模拟占用")
			}
			return orig(from, to)
		}
		_, err := swapCoreFiles(instDir, newDir, oldDir, files)
		if err == nil || !strings.Contains(err.Error(), "已恢复原有文件") {
			t.Errorf("第 %d 下失败：应报错并恢复，得到 %v", k, err)
			continue
		}
		if got := serverTree(t, instDir); !maps2Equal(got, before) {
			t.Errorf("第 %d 下失败以后服务器文件夹不是原样：%v", k, got)
		}
		if _, err := os.Stat(oldDir); err == nil {
			if left := treeOf(t, oldDir); len(left) > 0 {
				t.Errorf("第 %d 下失败以后 old 里还留着：%v", k, left)
			}
		}
	}
}

// 恢复也失败了（挪不回去）：报 errSwapRollbackFailed，临时文件夹留着；之后 recoverReinstall 把原有文件放回去、清掉临时文件夹。
func TestSwapRollbackFailureThenRecover(t *testing.T) {
	orig := swapRename
	defer func() { swapRename = orig }()
	instDir, newDir, oldDir, files := swapCase(t)
	calls := 0
	swapRename = func(from, to string) error {
		calls++
		// 第 3 下（b.jar 挪开以后、新的 b.jar 挪进去那一下）失败；之后恢复时把 old 里的挪回去也都失败
		if calls == 4 || strings.HasPrefix(from, oldDir) {
			return errors.New("模拟占用")
		}
		return orig(from, to)
	}
	_, err := swapCoreFiles(instDir, newDir, oldDir, files)
	if !errors.Is(err, errSwapRollbackFailed) {
		t.Fatalf("应报恢复失败：%v", err)
	}
	swapRename = orig
	n, err := recoverReinstall(instDir)
	if err != nil || n == 0 {
		t.Fatalf("收拾应放回原有文件：%d %v", n, err)
	}
	got := serverTree(t, instDir)
	for _, k := range []string{"libraries/a/a.jar", "libraries/b/b.jar", "paper.jar"} {
		if got[k] == "" {
			t.Errorf("%s 应在服务器里（新旧哪一份都行）：%v", k, got)
		}
	}
	if got["world/level.dat"] != "world" || got["libraries/keep/extra.jar"] != "EXTRA" {
		t.Errorf("别的文件不该动：%v", got)
	}
	if _, err := os.Stat(filepath.Join(instDir, filepath.FromSlash(ReinstallDir))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("临时文件夹应清掉：%v", err)
	}
}

// 换到一半程序退出了：服务器里少的从 old 放回去，服务器里有的（换进去的新文件）不动，临时文件夹删掉。没有临时文件夹时什么都不做。
func TestRecoverReinstall(t *testing.T) {
	dir := t.TempDir()
	if n, err := recoverReinstall(dir); n != 0 || err != nil {
		t.Fatalf("没有临时文件夹：%d %v", n, err)
	}
	writeTree(t, dir, map[string]string{
		"libraries/b/b.jar": "NEW-B", "world/level.dat": "world",
		ReinstallDir + "/old/libraries/a/a.jar": "OLD-A", ReinstallDir + "/old/libraries/b/b.jar": "OLD-B",
		ReinstallDir + "/new/libraries/a/a.jar": "NEW-A",
	})
	n, err := recoverReinstall(dir)
	if err != nil || n != 1 {
		t.Fatalf("应放回 1 个：%d %v", n, err)
	}
	want := map[string]string{"libraries/a/a.jar": "OLD-A", "libraries/b/b.jar": "NEW-B", "world/level.dat": "world"}
	if got := treeOf(t, dir); !maps2Equal(got, want) {
		t.Errorf("收拾以后：%v", got)
	}
}

// .minedeck 是指到别处的目录联接：程序启动时的收拾（recoverReinstall）什么都不做，联接那头的 reinstall 不挪进来、也不删；
// 点重新安装照旧说 .minedeck 不是普通文件夹，不说「临时文件夹清理不掉」（复审 4-6）
func TestRecoverReinstallSkipsLinkedControlDir(t *testing.T) {
	base := t.TempDir()
	elsewhere := filepath.Join(base, "elsewhere")
	writeTree(t, elsewhere, map[string]string{"reinstall/old/libraries/a/a.jar": "别处的", "reinstall/new/x.jar": "别处的", "keep.txt": "别处的"})
	m, i := reinstallManager(t, Settings{Name: "联接服", Core: mcsrc.CorePaper, MC: "1.20.1", Build: "196", LaunchTarget: "jar:server.jar"},
		map[string]string{"server.jar": "OLD", "world/level.dat": "world"})
	cmd := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(i.Dir, ".minedeck"), elsewhere)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("建不了目录联接：%v %s", err, out)
	}
	before := treeOf(t, elsewhere)
	if n, err := recoverReinstall(i.Dir); n != 0 || err != nil {
		t.Errorf(".minedeck 是联接时应什么都不做：%d %v", n, err)
	}
	if got := treeOf(t, elsewhere); !maps2Equal(got, before) {
		t.Errorf("联接那头的文件被动了：%v", got)
	}
	if _, err := os.Stat(filepath.Join(i.Dir, "libraries")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("不该把联接那头的文件挪进服务器：%v", err)
	}
	called := false
	defer stubReinstallInstall(func(context.Context, *tasks.Task, CreateReq, string, func() error) (*Instance, error) {
		called = true
		return nil, errors.New("不该走到这里")
	})()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if !strings.Contains(snap.Err, ".minedeck 不是普通文件夹") || called {
		t.Errorf("应在装以前因 .minedeck 是联接而停：%q called=%v", snap.Err, called)
	}
	if got := treeOf(t, elsewhere); !maps2Equal(got, before) {
		t.Errorf("点重新安装以后联接那头的文件被动了：%v", got)
	}
}

// libraries 是指到别处的目录联接：不换（会改到别的服务器的文件），联接那头的文件不动；重新安装在下载以前就停。
func TestReinstallRefusesLinkedLibraries(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(base, "shared-libs")
	writeTree(t, shared, map[string]string{"a/a.jar": "SHARED"})
	m, i := reinstallManager(t, Settings{Name: "链接服", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", LaunchTarget: "args:libraries/net/x/win_args.txt"}, nil)
	cmd := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(i.Dir, "libraries"), shared)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("建不了目录联接：%v %s", err, out)
	}
	called := false
	restore := stubReinstallInstall(func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
		called = true
		return nil, errors.New("不该走到这里")
	})
	defer restore()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if snap.Err == "" || !strings.Contains(snap.Err, "libraries") || called {
		t.Errorf("应在下载以前因 libraries 是链接而停：%q called=%v", snap.Err, called)
	}
	if got := treeOf(t, shared); !maps2Equal(got, map[string]string{"a/a.jar": "SHARED"}) {
		t.Errorf("联接那头的文件被动了：%v", got)
	}
	// 直接换文件也一样拦（装好以后、换以前再查一遍）
	newDir := filepath.Join(base, "new")
	writeTree(t, newDir, map[string]string{"libraries/a/a.jar": "NEW"})
	if _, err := swapCoreFiles(i.Dir, newDir, filepath.Join(base, "old"), []coreFile{{"libraries/a/a.jar", "libraries/a/a.jar"}}); err == nil {
		t.Error("libraries 是链接时应拒绝换文件")
	}
	if got := treeOf(t, shared); got["a/a.jar"] != "SHARED" {
		t.Errorf("联接那头的文件被动了：%v", got)
	}
}

// ---- 整个流程（装核心换成假的） ----

func reinstallManager(t *testing.T, s Settings, files map[string]string) (*Manager, *Instance) {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, files)
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}, Tasks: tasks.NewManager()}
	i := &Instance{Settings: s, Dir: dir, Console: newConsole()}
	m.insts[s.Name] = i
	// 不联网：Forge / NeoForge 先下安装器、复用原有依赖库那一步默认跳过（同没有下载缓存的位置；TestSeedInstallerLibraries 单独测）
	orig := fetchSeedInstaller
	fetchSeedInstaller = func(context.Context, *tasks.Task, Settings, string) (string, error) {
		return "", nil
	}
	t.Cleanup(func() { fetchSeedInstaller = orig })
	return m, i
}

// 复用服务器原有的依赖库：安装器清单列着、SHA-1 对得上的才放进临时文件夹；对不上的（坏了）、清单里没有的不放，留给安装器重下。
func TestSeedInstallerLibraries(t *testing.T) {
	m, i := reinstallManager(t, Settings{Name: "种子", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0"}, map[string]string{
		"libraries/good/good-1.jar": "GOOD", "libraries/bad/bad-1.jar": "坏了", "libraries/extra/extra.jar": "EXTRA",
	})
	_ = m
	sum := func(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	profile := `{"libraries":[` +
		`{"name":"x:good:1","downloads":{"artifact":{"path":"good/good-1.jar","sha1":"` + sum("GOOD") + `"}}},` +
		`{"name":"x:bad:1","downloads":{"artifact":{"path":"bad/bad-1.jar","sha1":"` + sum("BAD") + `"}}},` +
		`{"name":"x:gone:1","downloads":{"artifact":{"path":"gone/gone-1.jar","sha1":"` + sum("GONE") + `"}}}]}`
	newDir := filepath.Join(i.Dir, filepath.FromSlash(ReinstallDir), "new")
	installer := filepath.Join(t.TempDir(), "forge-1.20.1-47.3.0-installer.jar")
	if err := putTree(filepath.Dir(installer), map[string]string{filepath.Base(installer): "zip:install_profile.json=" + profile}); err != nil {
		t.Fatal(err)
	}
	fetchSeedInstaller = func(context.Context, *tasks.Task, Settings, string) (string, error) { return installer, nil }
	tk, ctx := tasks.NewManager().New("测试", ReinstallSteps)
	if err := seedInstallerLibraries(ctx, tk, i.SettingsSnapshot(), i.Dir, newDir); err != nil {
		t.Fatal(err)
	}
	if got := treeOf(t, newDir); !maps2Equal(got, map[string]string{"libraries/good/good-1.jar": "GOOD"}) {
		t.Errorf("只该放进校验对得上的那一个：%v", got)
	}
	if log := strings.Join(tk.Snapshot().Log, "\n"); !strings.Contains(log, "已从服务器原有的依赖库中复用 1 个") {
		t.Errorf("任务日志应说复用了几个：%q", log)
	}
}

// 先下安装器没下下来（断网、各个源都超时）：直接以这个错误结束，不再让 installCoreSteps 把同一个文件的多源重试跑一遍；
// 红叉在「下载服务端核心」，服务器文件夹不动
func TestReinstallSeedDownloadFailureEnds(t *testing.T) {
	m, i, _ := forgeServer(t)
	before := treeOf(t, i.Dir)
	fetchSeedInstaller = func(context.Context, *tasks.Task, Settings, string) (string, error) {
		return "", errors.New("多次尝试后仍下载失败（读取超时）")
	}
	downloaded := false
	defer stubReinstallInstall(func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
		tk.StartStep(0)
		tk.StartStep(1)
		if err := prepare(); err != nil {
			return nil, err
		}
		downloaded = true // installCoreSteps 接着又去下安装器
		return nil, errors.New("多次尝试后仍下载失败（读取超时）")
	})()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if !strings.Contains(snap.Err, "读取超时") || downloaded {
		t.Errorf("先下安装器失败应直接结束、不再下第二遍：err=%q 又下了=%v", snap.Err, downloaded)
	}
	if got := strings.Join(stepStates(snap), " "); got != "done done error pending pending" {
		t.Errorf("红叉应在「下载服务端核心」：%s", got)
	}
	if got := treeOf(t, i.Dir); !maps2Equal(got, before) {
		t.Errorf("服务器文件夹被改了：%v", got)
	}
}

func stubReinstallInstall(f func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error)) func() {
	orig := reinstallInstall
	reinstallInstall = f
	return func() { reinstallInstall = orig }
}

// fakeInstall 照 installCoreSteps 的样子：标步骤、调 prepare、往 dir 里放 files，返回启动方式；gate 不为空时放完文件停在那里等它关上；
// fail 不为空时放完文件以后报这个错。只装核心（req.CoreOnly）时同 installCoreSteps 不标第五步，否则标。
// 在任务的 goroutine 里跑，不能用 t.Fatal。
func fakeInstall(files map[string]string, target string, gate chan struct{}, fail error) func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
	return func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
		tk.StartStep(0)
		tk.StartStep(1)
		if err := prepare(); err != nil {
			return nil, err
		}
		tk.StartStep(2)
		if err := putTree(dir, files); err != nil {
			return nil, err
		}
		if gate != nil {
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if fail != nil {
			return nil, fail
		}
		tk.StartStep(3)
		if !req.CoreOnly {
			tk.StartStep(4) // installCoreSteps 的第五步「写入配置文件」
		}
		return &Instance{Settings: Settings{Name: req.Name, Core: req.Core, MC: req.MC, Build: req.Build, LaunchTarget: target}, Dir: dir}, nil
	}
}

// putTree 同 writeTree（body 以 zip: 开头的写成 zip，格式「名字=内容|名字=内容」），不用 t：在任务的 goroutine 里调。
func putTree(dir string, files map[string]string) error {
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		spec, isZip := strings.CutPrefix(body, "zip:")
		if !isZip {
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				return err
			}
			continue
		}
		f, err := os.Create(p)
		if err != nil {
			return err
		}
		zw := zip.NewWriter(f)
		for _, ent := range strings.Split(spec, "|") {
			k, v, _ := strings.Cut(ent, "=")
			w, err := zw.Create(k)
			if err == nil {
				_, err = w.Write([]byte(v))
			}
			if err != nil {
				f.Close()
				return err
			}
		}
		if err := zw.Close(); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// zipEntry 解开 zip 读里面的一个文件。不能拿 zip 的原始字节找字样：内容压不压缩、压成什么样，不同版本的 Go 不一样。
func zipEntry(t *testing.T, path, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	b, err := fs.ReadFile(zr, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// stepStates 任务各步的状态，按 ReinstallSteps 的顺序。
func stepStates(s tasks.Snapshot) []string {
	var out []string
	for _, st := range s.Steps {
		out = append(out, st.Status)
	}
	return out
}

func waitReinstall(t *testing.T, m *Manager, id string) tasks.Snapshot {
	t.Helper()
	s := waitTask(t, m, id)
	// 先放占位再标结束：任务一显示结束，马上就能启动、重试，不撞上「正在重新安装核心」
	if why := m.WorldBusy(s.Inst); why != "" {
		t.Errorf("任务已经显示结束，占位还没放：%s", why)
	}
	return s
}

const rcForgeArgs = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"

func forgeServer(t *testing.T) (*Manager, *Instance, map[string]string) {
	t.Helper()
	files := map[string]string{
		"world/level.dat": "world", "server.properties": "motd=keep\n", "mods/create.jar": "mod", "config/x.toml": "cfg", "eula.txt": "eula=true\n",
		rcForgeArgs: "-p libraries/a/a.jar;libraries/b/b.jar\n", "libraries/a/a.jar": "OLD-A（坏的）", "libraries/keep/extra.jar": "EXTRA",
		launch.ScriptName(runtime.GOOS): "old", "user_jvm_args.txt": "# old\n",
	}
	m, i := reinstallManager(t, Settings{Name: "机械动力", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", XmxMB: 4096, XmsMB: 1024,
		JavaPath: `C:\Java\bin\java.exe`, LaunchTarget: "args:" + rcForgeArgs, ExtraJVM: []string{"-XX:+UseG1GC"}, Adopted: true}, files)
	return m, i, files
}

var forgeStaged = map[string]string{
	rcForgeArgs: "-p libraries/a/a.jar;libraries/b/b.jar\n", "libraries/a/a.jar": "NEW-A", "libraries/b/b.jar": "NEW-B",
	"run.bat": "forge 自带", "run.sh": "forge 自带", "user_jvm_args.txt": "# forge 自带\n", "eula.txt": "eula=true\n", "server.properties": "motd=MineDeck 服务器\n",
}

func TestReinstallForge(t *testing.T) {
	m, i, files := forgeServer(t)
	gate := make(chan struct{})
	defer stubReinstallInstall(fakeInstall(forgeStaged, "args:"+rcForgeArgs, gate, nil))()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	// 装的时候占着位：不能启动、不能删除、不能再装一遍
	if err := m.Start(i.Name); err == nil || !strings.Contains(err.Error(), "正在重新安装核心") {
		t.Errorf("装的时候应拦住启动：%v", err)
	}
	if _, err := m.BeginWorldChangeInstance(i, "删除"); err == nil || !strings.Contains(err.Error(), "正在重新安装核心") {
		t.Errorf("装的时候应拦住删除，并说清在做什么：%v", err)
	}
	if _, err := m.ReinstallCoreAsync(i.Name); err == nil {
		t.Error("装的时候不该再开一个")
	}
	close(gate)
	snap := waitReinstall(t, m, id)
	if snap.Err != "" || snap.Kind != "core" || snap.Inst != i.Name || len(snap.Steps) != len(ReinstallSteps) {
		t.Fatalf("任务应成功：%+v", snap)
	}
	if got := strings.Join(stepStates(snap), " "); got != "done done done done done" {
		t.Errorf("成功以后五步都打勾：%s", got)
	}
	got := treeOf(t, i.Dir)
	for _, k := range []string{"world/level.dat", "server.properties", "mods/create.jar", "config/x.toml", "eula.txt", "libraries/keep/extra.jar"} {
		if got[k] != files[k] {
			t.Errorf("%s 不该动：%q", k, got[k])
		}
	}
	if got["libraries/a/a.jar"] != "NEW-A" || got["libraries/b/b.jar"] != "NEW-B" {
		t.Errorf("依赖库应换成新装的：%v", got)
	}
	otherScript := "run.sh"
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		otherScript = "run.bat"
	}
	if _, ok := got[otherScript]; ok {
		t.Errorf("安装器自带的 %s 不该换进来", otherScript)
	}
	scriptName := launch.ScriptName(runtime.GOOS)
	if !strings.Contains(got[scriptName], "win_args.txt") || !strings.Contains(got[scriptName], "-Xmx4096M") || !strings.Contains(got[scriptName], "UseG1GC") {
		t.Errorf("%s 应按这台服务器的设置重新生成：%q", scriptName, got[scriptName])
	}
	if (runtime.GOOS == "linux" || runtime.GOOS == "darwin") && !isOurRunSh([]byte(got[scriptName])) {
		t.Errorf("Linux 上生成的 run.sh 应带有 MineDeck 标记：%q", got[scriptName])
	}
	if !strings.Contains(got["user_jvm_args.txt"], "-Xmx4096M") {
		t.Errorf("user_jvm_args.txt 应按设置重新生成：%q", got["user_jvm_args.txt"])
	}
	for k := range got {
		if strings.HasPrefix(k, ".minedeck/reinstall") {
			t.Errorf("临时文件夹应清掉：%s", k)
		}
	}
	s := i.SettingsSnapshot()
	if s.LaunchTarget != "args:"+rcForgeArgs || CoreForeignOf(s) || s.XmxMB != 4096 || len(s.ExtraJVM) != 1 {
		t.Errorf("设置：启动方式、内存、参数不变，核心记成 MineDeck 装的：%+v", s)
	}
	if !strings.Contains(strings.Join(i.Console.Lines(), "\n"), "已重新安装核心（Forge 1.20.1-47.3.0）") {
		t.Error("控制台应记一行")
	}
	// 任务日志的说法同草图（task.js 的 coreOps）
	logText := strings.Join(snap.Log, "\n")
	for _, want := range []string{"先在临时文件夹中安装，装好之前不改动服务器文件夹", "已核对启动要用的 3 个文件，都在", "已替换核心文件 3 个",
		"已按这台服务器的设置重新生成 " + launch.ScriptName(runtime.GOOS) + "、user_jvm_args.txt", "核心已重新安装 ✔ 存档、模组与配置均未改动，下次启动生效"} {
		if !strings.Contains(logText, want) {
			t.Errorf("任务日志应有「%s」：%q", want, snap.Log)
		}
	}
	if why := m.WorldBusy(i.Name); why != "" {
		t.Errorf("装完以后占位应放掉：%s", why)
	}
}

// 中了「换构建以后启动的还是旧版本」的服务器（v3.3.0、v3.3.1 换过构建的 Forge / NeoForge）：记下的构建是 47.4.29，
// 启动方式还指着 47.4.20，两个版本的文件夹都在。重新安装核心是按记下的构建在空的临时文件夹里装，装出来只有 47.4.29 这一个，
// 换进去以后启动方式、run.bat 跟着改过来；旧版本的文件夹照旧留着。
func TestReinstallRepointsStaleLaunchTarget(t *testing.T) {
	const oldArgs = "libraries/net/minecraftforge/forge/1.20.1-47.4.20/win_args.txt"
	const newArgs = "libraries/net/minecraftforge/forge/1.20.1-47.4.29/win_args.txt"
	m, i := reinstallManager(t, Settings{Name: "换过构建", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.4.29", XmxMB: 4096, XmsMB: 1024,
		JavaPath: `C:\Java\bin\java.exe`, LaunchTarget: "args:" + oldArgs}, map[string]string{
		oldArgs: "-p libraries/a/a.jar\n", newArgs: "-p libraries/a/a.jar\n", "libraries/a/a.jar": "OLD-A", "world/level.dat": "world", launch.ScriptName(runtime.GOOS): "old",
	})
	defer stubReinstallInstall(fakeInstall(map[string]string{newArgs: "-p libraries/a/a.jar\n", "libraries/a/a.jar": "NEW-A"}, "args:"+newArgs, nil, nil))()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitReinstall(t, m, id); snap.Err != "" {
		t.Fatalf("任务应成功：%+v", snap)
	}
	if s := i.SettingsSnapshot(); s.Build != "47.4.29" || s.LaunchTarget != "args:"+newArgs {
		t.Errorf("启动方式应跟上记下的构建：%s、%s", s.Build, s.LaunchTarget)
	}
	got := treeOf(t, i.Dir)
	if bat := got[launch.ScriptName(runtime.GOOS)]; !strings.Contains(bat, filepath.FromSlash(newArgs)) || strings.Contains(bat, filepath.FromSlash(oldArgs)) {
		t.Errorf("%s 应启动 47.4.29：%q", launch.ScriptName(runtime.GOOS), bat)
	}
	if _, ok := got[oldArgs]; !ok {
		t.Error("旧版本的文件夹不该动")
	}
}

// 重新安装 NeoForge（复核 R1-2）：先下好、放进临时文件夹的安装器，installCoreSteps 第 2 步直接用（startCoreDownload）：
// 不再解析下载信息、不再下（那句「NeoForge 安装器按……校验」只出一次），也不再标这一步（刚才下安装器时换线路的提示还在）。
// 先下安装器换成替身，装核心的其余部分照 fakeInstall 的样子；第 2 步开头的 startCoreDownload 是真的，它要是联网就记下来。
func TestReinstallNeoForgeUsesSeededInstaller(t *testing.T) {
	const args = "libraries/net/neoforged/neoforge/21.1.77/win_args.txt"
	const note = "NeoForge 安装器按官方 maven 公布的 SHA-1 校验"
	m, i := reinstallManager(t, Settings{Name: "新服", Core: mcsrc.CoreNeoForge, MC: "1.21.1", Build: "21.1.77", XmxMB: 2048, LaunchTarget: "args:" + args},
		map[string]string{args: "-p libraries/a/a.jar\n", "libraries/a/a.jar": "OLD-A", "world/level.dat": "world"})
	fetchSeedInstaller = func(_ context.Context, tk *tasks.Task, _ Settings, newDir string) (string, error) {
		tk.Logf("%s", note)                                            // 同 fetchToInstance 下载前记的那句
		tk.NetSwitch("bmclapi2.bangbang93.com", "maven.neoforged.net") // 下安装器时换了线路
		p := filepath.Join(newDir, "neoforge-21.1.77-installer.jar")
		return p, os.WriteFile(p, []byte("installer"), 0o644)
	}
	var calls atomic.Int32
	oldTransport := dl.Client.Transport
	dl.Client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("测试里不联网")
	})
	t.Cleanup(func() { dl.Client.Transport = oldTransport })
	var mid tasks.Snapshot
	var name string
	var startErr error
	defer stubReinstallInstall(func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
		tk.StartStep(0)
		tk.StartStep(1)
		if err := prepare(); err != nil {
			return nil, err
		}
		name, startErr = startCoreDownload(ctx, tk, req, dir)
		mid = tk.Snapshot()
		if startErr != nil {
			return nil, startErr
		}
		if err := putTree(dir, map[string]string{args: "-p libraries/a/a.jar\n", "libraries/a/a.jar": "NEW-A"}); err != nil {
			return nil, err
		}
		tk.StartStep(3)
		return &Instance{Settings: Settings{Name: req.Name, Core: req.Core, MC: req.MC, Build: req.Build, LaunchTarget: "args:" + args}, Dir: dir}, nil
	})()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if snap.Err != "" || startErr != nil {
		t.Fatalf("应装好：%s %v", snap.Err, startErr)
	}
	if name != "neoforge-21.1.77-installer.jar" {
		t.Errorf("第 2 步应直接用放好的安装器：%q", name)
	}
	if n := strings.Count(strings.Join(snap.Log, "\n"), note); n != 1 {
		t.Errorf("安装器的校验说明应只出一次，出了 %d 次：%q", n, snap.Log)
	}
	if got := strings.Join(stepStates(mid), " "); got != "done done running pending pending" {
		t.Errorf("第 2 步开头时应还在「下载服务端核心」：%s", got)
	}
	if mid.NetSwitch == nil || mid.NetSwitch.Host != "maven.neoforged.net" {
		t.Errorf("下安装器时换线路的提示不该被第二次标第 2 步清掉：%+v", mid.NetSwitch)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("安装器已经放好了，不该再联网解析、下载：%d 次", n)
	}
	if got := treeOf(t, i.Dir); got["libraries/a/a.jar"] != "NEW-A" || got["world/level.dat"] != "world" {
		t.Errorf("依赖库应换成新装的、存档不动：%v", got)
	}
}

// 接管来的 Paper：装出来的 server.jar 换进它现在启动的那个 jar，别的 server.jar 不动，启动方式不变
func TestReinstallAdoptedPaper(t *testing.T) {
	m, i := reinstallManager(t, Settings{Name: "老服", Core: mcsrc.CorePaper, MC: "1.20.1", Build: "196", LaunchTarget: "jar:paper-1.20.1-196.jar", Adopted: true},
		map[string]string{"paper-1.20.1-196.jar": "OLD", "server.jar": "别的东西", "world/level.dat": "world", "plugins/p.jar": "plugin"})
	defer stubReinstallInstall(fakeInstall(map[string]string{"server.jar": "zip:META-INF/MANIFEST.MF=Main-Class: io.papermc.paperclip.Main\r\n", "eula.txt": "e"}, "jar:server.jar", nil, nil))()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if snap.Err != "" {
		t.Fatalf("应成功：%s", snap.Err)
	}
	logText := strings.Join(snap.Log, "\n")
	if !strings.Contains(logText, "已替换 paper-1.20.1-196.jar") || !strings.Contains(logText, "核心已重新安装 ✔ 存档、插件与配置均未改动") ||
		strings.Contains(logText, "已核对启动要用的") || strings.Contains(logText, "user_jvm_args.txt") {
		t.Errorf("只有一个 jar 的核心，任务日志同草图：%q", snap.Log)
	}
	got := treeOf(t, i.Dir)
	if mf := zipEntry(t, filepath.Join(i.Dir, "paper-1.20.1-196.jar"), "META-INF/MANIFEST.MF"); !strings.Contains(mf, "paperclip") || got["server.jar"] != "别的东西" || got["plugins/p.jar"] != "plugin" {
		t.Errorf("应只换现在启动的那个 jar：%v", got)
	}
	if s := i.SettingsSnapshot(); s.LaunchTarget != "jar:paper-1.20.1-196.jar" {
		t.Errorf("启动方式不该变：%q", s.LaunchTarget)
	}
}

// 代理端重装：流水线另外准备了 Java 就一起换上（以前给 Velocity 4 配了 21）；
// 这里的流水线是假的，只看换上这一步；该不该准备、该不该换（比如用户自己选了更高的）见 TestReinstallProxyKeepsUsableJava。
// 便携的那套装不完整时不换、重装照样算成。别的核心重装不改 Java。
func TestReinstallRaisesProxyJava(t *testing.T) {
	adoptEnv(t) // 便携 Java 放在临时的 runtimes 里
	portable := java.Exe(25)
	for _, c := range []struct {
		name      string
		core      mcsrc.Core
		have      int
		installed bool
		want      int
		log       string
	}{
		{"配低了", mcsrc.CoreVelocity, 21, true, 25, "已从 Java 21 换成 Java 25"},
		{"便携的已经卸了", mcsrc.CoreVelocity, 21, false, 21, "没能把 Java 21 换成 Java 25"},
		{"不是代理端", mcsrc.CorePaper, 21, true, 21, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_ = os.RemoveAll(java.Dir(25))
			if c.installed {
				writeTree(t, filepath.Dir(portable), map[string]string{filepath.Base(portable): "java"})
			}
			oldJava := filepath.Join(t.TempDir(), "old", fakeJavaBin())
			m, i := reinstallManager(t, Settings{Name: "代理", Core: c.core, MC: "4.3.2-SNAPSHOT", Build: "59", XmxMB: 1024, XmsMB: 512,
				JavaMajor: c.have, JavaPath: oldJava, LaunchTarget: "jar:server.jar"}, map[string]string{"server.jar": "OLD"})
			install := fakeInstall(map[string]string{"server.jar": "zip:META-INF/MANIFEST.MF=Main-Class: x.Main\r\n"}, "jar:server.jar", nil, nil)
			defer stubReinstallInstall(func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error) {
				staged, err := install(ctx, tk, req, dir, prepare)
				if err == nil {
					staged.JavaMajor, staged.JavaPath = 25, portable
				}
				return staged, err
			})()
			var writes atomic.Int32
			original := atomicfile.Hook
			atomicfile.Hook = func(path string) {
				if path == filepath.Join(i.Dir, launch.ScriptName(runtime.GOOS)) {
					writes.Add(1)
				}
			}
			t.Cleanup(func() { atomicfile.Hook = original })
			id, err := m.ReinstallCoreAsync(i.Name)
			if err != nil {
				t.Fatal(err)
			}
			snap := waitReinstall(t, m, id)
			if snap.Err != "" {
				t.Fatalf("应成功：%s", snap.Err)
			}
			if n := writes.Load(); n != 1 {
				t.Errorf("应按最终 Java 只写一次启动脚本，实际 %d 次", n)
			}
			wantPath := oldJava
			if c.want == 25 {
				wantPath = portable
			}
			if major, p := i.JavaSnapshot(); major != c.want || p != wantPath {
				t.Errorf("Java %d %s，应为 %d %s", major, p, c.want, wantPath)
			}
			log := strings.Join(snap.Log, "\n")
			if (c.log == "") == strings.Contains(log, "这个版本需要 Java") || !strings.Contains(log, c.log) {
				t.Errorf("日志应含 %q：%s", c.log, log)
			}
			if c.want == 25 {
				if got := mustRead(t, filepath.Join(i.Dir, launch.ScriptName(runtime.GOOS))); !strings.Contains(got, "java-25") {
					t.Errorf("%s 应跟着换：%s", launch.ScriptName(runtime.GOOS), got)
				}
				if got := mustRead(t, filepath.Join(i.Dir, "instance.json")); !strings.Contains(got, `"javaMajor": 25`) {
					t.Errorf("应存进 instance.json：%s", got)
				}
			}
		})
	}
}

// 装失败、装出来的不全、取消、换文件出错：服务器文件夹一字不差，临时文件夹清掉；失败按失败、取消按已取消结束。
// 红叉（取消是灰叉）打在出事的那一步上：装出来的不全是「安装服务端」，换文件出错才是最后一步「替换核心文件」。
func TestReinstallFailureKeepsServer(t *testing.T) {
	broken := map[string]string{rcForgeArgs: "-p libraries/a/a.jar;libraries/b/b.jar\n", "libraries/a/a.jar": "NEW-A"} // b.jar 没装出来
	origRename := swapRename
	defer func() { swapRename = origRename }()
	cases := []struct {
		name     string
		install  func(gate chan struct{}) func(ctx context.Context, tk *tasks.Task, req CreateReq, dir string, prepare func() error) (*Instance, error)
		cancel   bool
		swapFail bool
		want     string
		steps    string
	}{
		{"安装器失败", func(chan struct{}) func(context.Context, *tasks.Task, CreateReq, string, func() error) (*Instance, error) {
			return fakeInstall(forgeStaged, "", nil, errors.New("安装器多次运行失败"))
		}, false, false, "安装器多次运行失败", "done done error pending pending"},
		{"装出来的不全", func(chan struct{}) func(context.Context, *tasks.Task, CreateReq, string, func() error) (*Instance, error) {
			return fakeInstall(broken, "args:"+rcForgeArgs, nil, nil)
		}, false, false, "libraries/b/b.jar", "done done done error pending"},
		{"取消", func(gate chan struct{}) func(context.Context, *tasks.Task, CreateReq, string, func() error) (*Instance, error) {
			return fakeInstall(forgeStaged, "args:"+rcForgeArgs, gate, nil)
		}, true, false, "已取消，原有核心保持不变", "done done cancelled pending pending"},
		{"换文件出错", func(chan struct{}) func(context.Context, *tasks.Task, CreateReq, string, func() error) (*Instance, error) {
			return fakeInstall(forgeStaged, "args:"+rcForgeArgs, nil, nil)
		}, false, true, "已恢复原有文件", "done done done done error"},
	}
	for _, c := range cases {
		m, i, _ := forgeServer(t)
		before := treeOf(t, i.Dir)
		gate := make(chan struct{})
		restore := stubReinstallInstall(c.install(gate))
		swapRename = origRename
		if c.swapFail {
			calls := 0
			swapRename = func(from, to string) error { // 第二下（第一个新文件挪进去）失败
				if calls++; calls == 2 {
					return errors.New("模拟占用")
				}
				return origRename(from, to)
			}
		}
		id, err := m.ReinstallCoreAsync(i.Name)
		if err != nil {
			t.Fatal(err)
		}
		if c.cancel {
			if !m.Tasks.Cancel(id) {
				t.Fatalf("%s：应能取消", c.name)
			}
		}
		snap := waitReinstall(t, m, id)
		restore()
		if !strings.Contains(snap.Err, c.want) || snap.Cancelled != c.cancel {
			t.Errorf("%s：结束得不对：err=%q cancelled=%v", c.name, snap.Err, snap.Cancelled)
		}
		if got := strings.Join(stepStates(snap), " "); got != c.steps {
			t.Errorf("%s：各步状态 %s，应为 %s", c.name, got, c.steps)
		}
		if got := treeOf(t, i.Dir); !maps2Equal(got, before) {
			t.Errorf("%s：服务器文件夹被改了：%v", c.name, got)
		}
		if s := i.SettingsSnapshot(); !CoreForeignOf(s) {
			t.Errorf("%s：没装成，核心还是原来那份（接管来的）", c.name)
		}
	}
}

func TestReinstallRefuses(t *testing.T) {
	m, i, _ := forgeServer(t)
	i.state = "running"
	if _, err := m.ReinstallCoreAsync(i.Name); !errors.Is(err, ErrReinstallRunning) {
		t.Errorf("开着时应拒绝：%v", err)
	}
	i.state = "stopped"
	release, err := m.BeginWorldChangeInstance(i, "换地图测试")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReinstallCoreAsync(i.Name); err == nil || !strings.Contains(err.Error(), "正在换地图测试") {
		t.Errorf("别的操作占着位时应拒绝，并说出是什么：%v", err)
	}
	release()
	m2, i2 := reinstallManager(t, Settings{Name: "其他", Core: mcsrc.CoreOther, MC: "1.20.1"}, nil)
	if _, err := m2.ReinstallCoreAsync(i2.Name); !errors.Is(err, ErrReinstallBlocked) {
		t.Errorf("核心是「其他」时应拒绝：%v", err)
	}
}

// 先放占位再标结束（同 transfer.Export）：一看到任务结束就点启动或重试，不该撞上「正在重新安装核心」。
// 不睡、一直查快照，好在标结束和放占位之间的那一下就看到结束；成功、失败各跑几遍。
func TestReinstallReleasesHoldBeforeEnd(t *testing.T) {
	for k := 0; k < 20; k++ {
		m, i, _ := forgeServer(t)
		var fail error
		if k%2 == 1 {
			fail = errors.New("安装器多次运行失败")
		}
		restore := stubReinstallInstall(fakeInstall(forgeStaged, "args:"+rcForgeArgs, nil, fail))
		id, err := m.ReinstallCoreAsync(i.Name)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(taskWaitLimit) // 这里不用 waitTask：要不睡地一直查，见上面的说明
		for !m.Tasks.Get(id).Snapshot().Ended {
			if time.Now().After(deadline) {
				t.Fatal("任务没结束")
			}
		}
		if why := m.WorldBusy(i.Name); why != "" {
			t.Fatalf("第 %d 遍：任务已经显示结束，占位还没放：%s", k+1, why)
		}
		restore()
	}
}

// 换地图那一套占位会在收尾时清掉「当前世界从哪份备份来」；重新安装核心不动世界，不清
func TestReinstallKeepsWorldFrom(t *testing.T) {
	m, i, _ := forgeServer(t)
	i.WorldFrom = &WorldFrom{Backup: "2026-12-01_10-00-00.zip", At: "2026-12-01 10:05:00"}
	defer stubReinstallInstall(fakeInstall(forgeStaged, "args:"+rcForgeArgs, nil, nil))()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	waitReinstall(t, m, id)
	if i.WorldFromSnapshot() == nil {
		t.Error("重新安装核心不该清掉 WorldFrom")
	}
}

func TestReinstallScriptWarning(t *testing.T) {
	script := launch.ScriptName(runtime.GOOS)
	m, i := reinstallManager(t, Settings{Name: "原服", Core: mcsrc.CorePaper, MC: "1.20.1", Build: "196", LaunchTarget: "jar:server.jar"},
		map[string]string{"server.jar": "before", script + "/marker": "unchanged"})
	defer stubReinstallInstall(fakeInstall(map[string]string{"server.jar": "zip:META-INF/MANIFEST.MF=Main-Class: io.papermc.paperclip.Main\r\n"}, "jar:server.jar", nil, nil))()
	id, err := m.ReinstallCoreAsync(i.Name)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitReinstall(t, m, id)
	if snap.Err != "" || len(snap.Warnings) != 1 || snap.Warnings[0].Kind != "launch-script" || !strings.Contains(snap.Warnings[0].Title, script) {
		t.Fatalf("应已完成重装并单独提示脚本失败：%v %+v", snap.Err, snap.Warnings)
	}
	if mustRead(t, filepath.Join(i.Dir, script, "marker")) != "unchanged" || !strings.Contains(zipEntry(t, filepath.Join(i.Dir, "server.jar"), "META-INF/MANIFEST.MF"), "paperclip") {
		t.Fatal("应替换核心并保留占用脚本名的文件夹")
	}
}
