package inst

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
)

func TestLocateLaunchTargetCrossOS(t *testing.T) {
	const (
		forgeWin  = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"
		forgeUnix = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt"
		neoWin    = "libraries/net/neoforged/neoforge/21.1.265/win_args.txt"
		neoUnix   = "libraries/net/neoforged/neoforge/21.1.265/unix_args.txt"
	)
	for _, tc := range []struct {
		name    string
		core    mcsrc.Core
		files   []string
		wantWin string
		wantNix string
	}{
		{
			name:    "Forge 双文件并存按系统选",
			core:    mcsrc.CoreForge,
			files:   []string{forgeWin, forgeUnix},
			wantWin: "args:" + forgeWin,
			wantNix: "args:" + forgeUnix,
		},
		{
			name:    "NeoForge 双文件并存按系统选",
			core:    mcsrc.CoreNeoForge,
			files:   []string{neoWin, neoUnix},
			wantWin: "args:" + neoWin,
			wantNix: "args:" + neoUnix,
		},
		{
			name:    "多版本目录下首选存在时不用旧版备选",
			core:    mcsrc.CoreForge,
			files:   []string{"libraries/net/minecraftforge/forge/1.20.1-47.2.0/win_args.txt", forgeWin, forgeUnix},
			wantWin: "args:libraries/net/minecraftforge/forge/1.20.1-47.2.0/win_args.txt",
			wantNix: "args:" + forgeUnix,
		},
		{
			name:    "仅 win_args.txt 时双端兜底保留",
			core:    mcsrc.CoreForge,
			files:   []string{forgeWin},
			wantWin: "args:" + forgeWin,
			wantNix: "args:" + forgeWin,
		},
		{
			name:    "仅 unix_args.txt 时 Windows 拒绝、非 Windows 兜底保留",
			core:    mcsrc.CoreNeoForge,
			files:   []string{neoUnix},
			wantWin: "",
			wantNix: "args:" + neoUnix,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			m := map[string]string{}
			for _, f := range tc.files {
				m[f] = "-p libraries/a.jar\n"
			}
			writeTree(t, dir, m)
			for _, osCheck := range []struct {
				goos string
				want string
			}{{"windows", tc.wantWin}, {"linux", tc.wantNix}, {"darwin", tc.wantNix}} {
				got, err := locateLaunchTargetForOS(dir, tc.core, context.Background(), "1.20.1", "", osCheck.goos)
				if osCheck.want == "" {
					if err == nil || got != "" {
						t.Errorf("%s：应报错且不返回候选，实际 got=(%q, %v)", osCheck.goos, got, err)
					}
					continue
				}
				if err != nil || got != osCheck.want {
					t.Errorf("%s：got=(%q, %v)，want=%q", osCheck.goos, got, err, osCheck.want)
				}
			}
			gotNow, err := locateLaunchTarget(dir, tc.core, context.Background(), "1.20.1", "")
			wantNow := tc.wantNix
			if runtime.GOOS == "windows" {
				wantNow = tc.wantWin
			}
			if wantNow == "" {
				if err == nil || gotNow != "" {
					t.Errorf("当前系统 locateLaunchTarget 应报错，实际 got=(%q, %v)", gotNow, err)
				}
				return
			}
			if err != nil || gotNow != wantNow {
				t.Errorf("当前系统 locateLaunchTarget：got=(%q, %v)，want=%q", gotNow, err, wantNow)
			}
		})
	}
}

func TestLocateLaunchTargetMultiBuildMixedArgs(t *testing.T) {
	const (
		oldDir  = "libraries/net/minecraftforge/forge/1.20.1-47.4.20"
		newDir  = "libraries/net/minecraftforge/forge/1.20.1-47.4.29"
		oldUnix = oldDir + "/unix_args.txt"
		oldWin  = oldDir + "/win_args.txt"
		newWin  = newDir + "/win_args.txt"
	)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		oldUnix: "-p old.jar\n",
		oldWin:  "-p old.jar\n",
		newWin:  "-p new.jar\n",
	})

	// 旧目录有 unix_args.txt、合成测试的新目录只写了 win_args.txt：
	// 非 Windows 不应第一轮仅凭旧目录命中单元素提前返回旧构建，而应汇总后按构建号挑出新构建。
	if got, err := locateLaunchTargetForOS(dir, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.29", "linux"); err != nil || got != "args:"+newWin {
		t.Errorf("linux 换到 47.4.29 应命中新构建 %s，实际 (%q, %v)", newWin, got, err)
	}
	if got, err := locateLaunchTargetForOS(dir, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.20", "linux"); err != nil || got != "args:"+oldUnix {
		t.Errorf("linux 换到 47.4.20 应命中旧构建首选 %s，实际 (%q, %v)", oldUnix, got, err)
	}
	if got, err := locateLaunchTargetForOS(dir, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.99", "linux"); err == nil || !strings.Contains(err.Error(), "没有找到构建 47.4.99 的启动文件") {
		t.Errorf("linux 找不到构建时有 2 个候选应报错不猜，实际 (%q, %v)", got, err)
	}
	if got, err := locateLaunchTargetForOS(dir, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.29", "windows"); err != nil || got != "args:"+newWin {
		t.Errorf("windows 换到 47.4.29 应命中 %s，实际 (%q, %v)", newWin, got, err)
	}

	// 只有 unix_args.txt 的旧目录 + 只有 win_args.txt 的新目录：Windows 只认 win_args.txt，Linux 两者都收进候选按构建挑
	onlyMixed := t.TempDir()
	writeTree(t, onlyMixed, map[string]string{
		oldUnix: "-p old.jar\n",
		newWin:  "-p new.jar\n",
	})
	if got, err := locateLaunchTargetForOS(onlyMixed, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.20", "linux"); err != nil || got != "args:"+oldUnix {
		t.Errorf("linux 混排 47.4.20 应命中 %s，实际 (%q, %v)", oldUnix, got, err)
	}
	if got, err := locateLaunchTargetForOS(onlyMixed, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.29", "linux"); err != nil || got != "args:"+newWin {
		t.Errorf("linux 混排 47.4.29 应命中 %s，实际 (%q, %v)", newWin, got, err)
	}
	if got, err := locateLaunchTargetForOS(onlyMixed, mcsrc.CoreForge, context.Background(), "1.20.1", "47.4.29", "windows"); err != nil || got != "args:"+newWin {
		t.Errorf("windows 应只认 %s，实际 (%q, %v)", newWin, got, err)
	}
}

func TestScanArgsTargetsDedupAndScriptsCrossOS(t *testing.T) {
	const (
		forgeWin  = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"
		forgeUnix = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt"
		neoWin    = "libraries/net/neoforged/neoforge/21.1.265/win_args.txt"
		neoUnix   = "libraries/net/neoforged/neoforge/21.1.265/unix_args.txt"
	)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		forgeWin:                       strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		forgeUnix:                      strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		neoWin:                         neoArgs,
		neoUnix:                        neoArgs,
		"forge-1.20.1-47.3.0-shim.jar": "zip:" + manifestOf("net.minecraftforge.bootstrap.shim.Main"),
	})

	for _, osCheck := range []struct {
		goos      string
		wantNeo   string
		wantForge string
	}{
		{"windows", "args:" + neoWin, "args:" + forgeWin},
		{"linux", "args:" + neoUnix, "args:" + forgeUnix},
		{"darwin", "args:" + neoUnix, "args:" + forgeUnix},
	} {
		cands := scanArgsTargetsForOS(dir, osCheck.goos)
		if len(cands) != 2 {
			t.Fatalf("%s 应按版本目录去重产出 2 条候选，实际 %d：%+v", osCheck.goos, len(cands), cands)
		}
		if cands[0].Target != osCheck.wantNeo || cands[1].Target != osCheck.wantForge {
			t.Errorf("%s 候选目标不对：%+v", osCheck.goos, cands)
		}
	}

	// 仅 unix_args.txt 时：Windows 不认，非 Windows 兜底保留；仅 win_args.txt 时双端均认
	onlyUnixDir := t.TempDir()
	writeTree(t, onlyUnixDir, map[string]string{neoUnix: neoArgs})
	if cands := scanArgsTargetsForOS(onlyUnixDir, "windows"); len(cands) != 0 {
		t.Errorf("Windows 不应把仅含 unix_args.txt 的目录识别为候选：%+v", cands)
	}
	for _, goos := range []string{"linux", "darwin"} {
		cands := scanArgsTargetsForOS(onlyUnixDir, goos)
		if len(cands) != 1 || cands[0].Target != "args:"+neoUnix {
			t.Errorf("%s 应保留仅存的 unix_args.txt：%+v", goos, cands)
		}
	}
	if runtime.GOOS == "windows" {
		if _, err := scanServerDir(onlyUnixDir); err == nil {
			t.Error("Windows 上 scanServerDir 应拒绝仅含 unix_args.txt 的目录")
		}
	}
	onlyWinDir := t.TempDir()
	writeTree(t, onlyWinDir, map[string]string{neoWin: neoArgs})
	for _, goos := range []string{"windows", "linux", "darwin"} {
		cands := scanArgsTargetsForOS(onlyWinDir, goos)
		if len(cands) != 1 || cands[0].Target != "args:"+neoWin {
			t.Errorf("%s 应保留仅存的 win_args.txt：%+v", goos, cands)
		}
	}

	// 单一 Forge 版本目录同时有 win_args.txt、unix_args.txt、shim.jar：scanServerDir 只能产出 1 条候选，不得误报「有 2 个能启动的文件」
	singleDir := t.TempDir()
	writeTree(t, singleDir, map[string]string{
		forgeWin:                       strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		forgeUnix:                      strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		"forge-1.20.1-47.3.0-shim.jar": "zip:" + manifestOf("net.minecraftforge.bootstrap.shim.Main"),
	})
	sc, err := scanServerDir(singleDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Targets) != 1 {
		t.Fatalf("单一 Forge 版本应去重为 1 个启动目标，实际 %d：%+v", len(sc.Targets), sc.Targets)
	}
	for _, n := range sc.Notes {
		if strings.Contains(n, "能启动的文件") {
			t.Errorf("去重后不应误报多个启动文件：%s", n)
		}
	}

	// scanScripts 跨平台优先级与姊妹目标双向命中
	scriptDir := t.TempDir()
	writeTree(t, scriptDir, map[string]string{
		"run.bat": "@echo off\r\njava -Xmx3G @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt %*\r\n",
		"run.sh":  "#!/usr/bin/env sh\njava -Xmx6G @libraries/net/neoforged/neoforge/21.1.265/unix_args.txt \"$@\"\n",
	})
	winHints := scanScriptsForOS(scriptDir, "windows")
	if !winHints.targets["args:"+forgeWin] || !winHints.targets["args:"+forgeUnix] || winHints.xmxFor("args:"+forgeUnix) != 3072 {
		t.Errorf("Windows 脚本应优先并同时命中 win/unix 姊妹目标：%+v", winHints)
	}
	nixHints := scanScriptsForOS(scriptDir, "linux")
	if !nixHints.targets["args:"+neoWin] || !nixHints.targets["args:"+neoUnix] || nixHints.xmxFor("args:"+neoWin) != 6144 {
		t.Errorf("Linux 脚本应优先 run.sh 并同时命中 win/unix 姊妹目标：%+v", nixHints)
	}

	// 只有 .bat 且含 MineDeck 自产 run.sh 时，Linux 仍应跳过自产 run.sh 并回退读 .bat
	onlyBatDir := t.TempDir()
	writeTree(t, onlyBatDir, map[string]string{
		"start.bat": "@echo off\r\njava -Xmx5G @libraries\\net\\minecraftforge\\forge\\1.20.1-47.3.0\\win_args.txt %*\r\n",
	})
	if err := launch.WriteScript(launch.Spec{Name: "mine", JavaPath: "java", XmxMB: 1024, XmsMB: 512, Target: "jar:gone.jar", Dir: onlyBatDir}, "linux"); err != nil {
		t.Fatal(err)
	}
	fbHints := scanScriptsForOS(onlyBatDir, "linux")
	if !fbHints.targets["args:"+forgeUnix] || fbHints.xmxFor("args:"+forgeUnix) != 5120 {
		t.Errorf("Linux 跳过自产 run.sh 后应回退读 start.bat：%+v", fbHints)
	}
}

func TestResolveArgsRelAndLaunchArgsCrossOS(t *testing.T) {
	const (
		winRel  = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"
		unixRel = "libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt"
	)

	bothDir := t.TempDir()
	writeTree(t, bothDir, map[string]string{winRel: "win", unixRel: "unix"})

	if got := resolveArgsRelForOS(bothDir, winRel, "linux"); got != unixRel {
		t.Errorf("Linux 双文件并存应把 win_args 切为 unix_args：got=%q", got)
	}
	if got := resolveArgsRelForOS(bothDir, "libraries/net/minecraftforge/forge/1.20.1-47.3.0/WIN_ARGS.TXT", "darwin"); got != unixRel {
		t.Errorf("大小写不敏感匹配应切为 unix_args：got=%q", got)
	}
	if got := resolveArgsRelForOS(bothDir, unixRel, "windows"); got != winRel {
		t.Errorf("Windows 双文件并存应把 unix_args 切回 win_args：got=%q", got)
	}

	onlyWinDir := t.TempDir()
	writeTree(t, onlyWinDir, map[string]string{winRel: "win"})
	if got := resolveArgsRelForOS(onlyWinDir, winRel, "linux"); got != winRel {
		t.Errorf("Linux 仅存在 win_args 时应原样保留：got=%q", got)
	}

	onlyUnixDir := t.TempDir()
	writeTree(t, onlyUnixDir, map[string]string{unixRel: "unix"})
	if got := resolveArgsRelForOS(onlyUnixDir, unixRel, "windows"); got != unixRel {
		t.Errorf("Windows 仅存在 unix_args 时应原样保留：got=%q", got)
	}

	// launchArgs 与 launchFileInDir 在当前运行系统上自动选到原生参数文件
	crossTarget := "args:" + unixRel
	wantRel := winRel
	if runtime.GOOS != "windows" {
		crossTarget = "args:" + winRel
		wantRel = unixRel
	}
	inst := &Instance{
		Settings: Settings{
			Name:         "cross",
			Core:         mcsrc.CoreForge,
			MC:           "1.20.1",
			XmxMB:        2048,
			XmsMB:        1024,
			LaunchTarget: crossTarget,
		},
		Dir: bothDir,
	}
	args := launchArgs(inst)
	wantArg := "@" + filepath.FromSlash(wantRel)
	if !slices.Contains(args, wantArg) {
		t.Errorf("launchArgs 应自动切换到当前系统原生参数文件 %q，实际 %q", wantArg, args)
	}
	if got := launchFileInDir(bothDir, crossTarget); got != filepath.FromSlash(wantRel) {
		t.Errorf("launchFileInDir = %q，应为 %q", got, filepath.FromSlash(wantRel))
	}
}

func TestSameLaunchTargetPrevTrustAndReinstallCrossOS(t *testing.T) {
	const (
		winTarget  = "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt"
		unixTarget = "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt"
	)
	if !sameLaunchTarget(winTarget, unixTarget) || !sameLaunchTarget(unixTarget, winTarget) {
		t.Fatal("同一版本目录的 win_args 与 unix_args 应视为同一启动目标")
	}
	if sameLaunchTarget(winTarget, "args:libraries/net/minecraftforge/forge/1.20.1-47.4.0/unix_args.txt") {
		t.Fatal("不同版本目录不应视为同一启动目标")
	}
	if sameLaunchTarget("", winTarget) || sameLaunchTarget("jar:a.jar", "jar:b.jar") {
		t.Fatal("空目标或不同 jar 不应匹配")
	}

	no := false
	prev := &Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", LaunchTarget: winTarget, CoreForeign: &no}
	if v := prevCoreForeign(prev, mcsrc.CoreForge, unixTarget); v == nil || *v {
		t.Errorf("跨系统姊妹 LaunchTarget 应继承 CoreForeign=false，实际 %v", v)
	}

	// 从 Windows 拷过来的目录（instance.json.bak 里是 win_args.txt），在当前系统扫描仍保留 prev 信息
	dir := t.TempDir()
	prevJSON, _ := json.Marshal(Settings{
		Name: "跨系统老服", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0",
		LaunchTarget: winTarget, XmxMB: 4096, ExtraJVM: []string{"-XX:+UseZGC"},
	})
	writeTree(t, dir, map[string]string{
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt":  strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt": strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		settingsBackup: string(prevJSON),
	})
	sc, err := scanServerDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantTarget := winTarget
	if runtime.GOOS != "windows" {
		wantTarget = unixTarget
	}
	if sc.LaunchTarget != wantTarget || sc.Core != "forge" || sc.Build != "47.3.0" || sc.XmxMB != 4096 || !slices.Equal(sc.ExtraJVM, []string{"-XX:+UseZGC"}) {
		t.Errorf("跨系统接管扫描应继承 prev 设置并选中本机参数文件：%q %+v", wantTarget, sc)
	}

	// importedFromScan 姊妹目标互通
	pack := &modpack.Pack{Format: modpack.FormatServer, Core: mcsrc.CoreForge, MC: "1.20.1", Loader: "47.3.0", Launch: winTarget}
	imp, ok := importedFromScan(&AdoptScan{LaunchTarget: unixTarget}, pack)
	if !ok || imp.launch != unixTarget || imp.core != mcsrc.CoreForge {
		t.Errorf("importedFromScan 应识别姊妹目标并采用 scan 结果：ok=%v %+v", ok, imp)
	}

	// 重装核心：旧设置是 win_args.txt，重装产出了 unix_args.txt，应当顺便纠正为 unix_args.txt 且验证冒号分隔的 unix_args.txt
	stageDir := t.TempDir()
	writeTree(t, stageDir, map[string]string{
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt": "-p libraries/a/a.jar:libraries/b/b.jar --add-modules ALL-MODULE-PATH\n-DlegacyClassPath=libraries/c/c.jar:libraries/a/a.jar\n",
		"libraries/a/a.jar": "a", "libraries/b/b.jar": "b", "libraries/c/c.jar": "c",
	})
	plan, err := planCoreSwap(stageDir, Settings{Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.3.0", LaunchTarget: winTarget}, unixTarget)
	if err != nil || plan.launchTarget != unixTarget {
		t.Fatalf("跨系统重装应顺利纠正 launchTarget：err=%v plan=%+v", err, plan)
	}
	if n, err := verifyStagedLaunch(stageDir, unixTarget, true, launchTailReinstall); err != nil || n != 4 {
		t.Fatalf("unix_args.txt（冒号分隔）应核对 4 个文件通过：n=%d err=%v", n, err)
	}
	_ = os.Remove(filepath.Join(stageDir, "libraries", "c", "c.jar"))
	if _, err := verifyStagedLaunch(stageDir, unixTarget, true, launchTailReinstall); err == nil || !strings.Contains(err.Error(), "libraries/c/c.jar") {
		t.Errorf("unix_args.txt 缺少依赖库时应精确报出缺失路径：%v", err)
	}
}

func TestAdoptLinuxScriptBackupAndUntouchedWinBat(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("仅 Linux 验证接管时备份 run.sh、生成 run.sh 且不覆写 run.bat")
	}
	m, user := adoptEnv(t)
	dir := filepath.Join(user, "forge-srv")
	const forgeBat = "@echo off\r\nREM Forge bat\r\njava @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt %*\r\n"
	const forgeSh = "#!/usr/bin/env sh\n# Forge requires a configured set of both JVM and program arguments.\njava -Xmx5G @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt \"$@\"\n"
	writeTree(t, dir, map[string]string{
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt":  strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt": strings.Replace(forgeArgs, "%s", "47.3.0", 1),
		"run.bat":           forgeBat,
		"run.sh":            forgeSh,
		"user_jvm_args.txt": "-Xmx5G\n",
		"eula.txt":          "eula=true\n",
	})
	sc, err := m.ScanAdopt(dir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := adopt(t, m, AdoptReq{
		Dir: dir, Name: sc.Name, Core: mcsrc.CoreForge, MC: sc.MC, Build: sc.Build,
		LaunchTarget: sc.LaunchTarget, XmxMB: sc.XmxMB, JavaMajor: 17, JavaPath: testJava17,
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if got := mustRead(t, filepath.Join(dir, runShBackup)); got != forgeSh {
		t.Errorf("原 run.sh 应备份为 %s，实际 %q", runShBackup, got)
	}
	if got := mustRead(t, filepath.Join(dir, "run.bat")); got != forgeBat {
		t.Errorf("Linux 接管不应改动原 run.bat：%q", got)
	}
	newSh := mustRead(t, filepath.Join(dir, "run.sh"))
	if !isOurRunSh([]byte(newSh)) || !strings.Contains(newSh, "unix_args.txt") {
		t.Errorf("生成的 run.sh 不对：%s", newSh)
	}
	instObj, _ := m.Get(sc.Name)
	mineFiles := instObj.MineDeckFiles()
	if !slices.Contains(mineFiles, "run.sh") || !slices.Contains(mineFiles, runShBackup) || slices.Contains(mineFiles, "run.bat") {
		t.Errorf("MineDeckFiles 应列 run.sh 与 %s、不应列 run.bat：%q", runShBackup, mineFiles)
	}
}
