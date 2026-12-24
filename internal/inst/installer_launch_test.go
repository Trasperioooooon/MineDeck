package inst

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"minedeck/internal/errhint"
	"minedeck/internal/mcsrc"
)

const (
	forgeInstallerMF = "net.minecraftforge.installer.SimpleInstaller"
	neoInstallerMF   = "net.neoforged.installer.SimpleInstaller"
	legacyForgeJar   = "zip:" + "META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\nMain-Class: net.minecraftforge.fml.relauncher.ServerLaunchWrapper\r\n\r\n"
	forgeShimJar     = "zip:" + "META-INF/MANIFEST.MF=Manifest-Version: 1.0\r\nMain-Class: net.minecraftforge.bootstrap.shim.Main\r\n\r\n"
)

func installerJar(main string) string {
	return "zip:" + manifestOf(main)
}

// 改过名的 Forge / NeoForge 安装器不能当成可启动的服务端。
func TestScanRejectsRenamedLoaderInstaller(t *testing.T) {
	for _, c := range []struct {
		name string
		file string
		main string
	}{
		{"Forge 安装器改名为 forge.jar", "forge.jar", forgeInstallerMF},
		{"NeoForge 安装器改名为 neoforge.jar", "neoforge.jar", neoInstallerMF},
		{"NeoForge 仍用 Forge 安装器主类", "server.jar", forgeInstallerMF},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{c.file: installerJar(c.main)})
			sc, err := scanServerDir(dir)
			if err == nil {
				t.Fatalf("只剩安装器时应拒绝接管，却认成了 %+v", sc)
			}
			if !strings.Contains(err.Error(), "安装器") || !strings.Contains(err.Error(), "还没有装成服务端") {
				t.Fatalf("应说明这是安装器、还没装成服务端：%v", err)
			}
		})
	}
}

// 文件名仍带 installer 的，照旧不当服务端；旁边没有别的启动文件时也给出安装器说明。
func TestScanNamedInstallerStillRejected(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"forge-1.20.1-47.3.0-installer.jar": installerJar(forgeInstallerMF),
	})
	_, err := scanServerDir(dir)
	if err == nil || !strings.Contains(err.Error(), "安装器") {
		t.Fatalf("只剩带原名的安装器时应说明是安装器：%v", err)
	}
}

// 安装器旁边有真正的服务端时，启动的是服务端。
func TestScanRenamedInstallerBesideRealServer(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"forge.jar":            installerJar(forgeInstallerMF),
		"paper-1.21.1-132.jar": "zip:" + manifestOf("io.papermc.paperclip.Main") + "|META-INF/versions.list=abc\t1.21.1\t1.21.1/paper-1.21.1.jar\n",
	})
	sc, err := scanServerDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sc.LaunchTarget != "jar:paper-1.21.1-132.jar" || sc.Core != "paper" {
		t.Fatalf("应选 Paper，实际 target=%q core=%q targets=%+v", sc.LaunchTarget, sc.Core, sc.Targets)
	}
	for _, tgt := range sc.Targets {
		if tgt.Target == "jar:forge.jar" {
			t.Fatalf("改名后的安装器不应出现在候选里：%+v", sc.Targets)
		}
	}
}

// 真正的 Forge 服务端 jar 不能被当成安装器：老版本直接 -jar 启动的，以及新版的 shim。
func TestScanKeepsRealForgeJars(t *testing.T) {
	cases := []struct {
		name   string
		files  map[string]string
		target string
		core   string
		mc     string
	}{
		{"老 Forge 1.12.2", map[string]string{
			"forge-1.12.2-14.23.5.2860.jar": legacyForgeJar,
			"minecraft_server.1.12.2.jar":   "zip:" + manifestOf("net.minecraft.server.MinecraftServer"),
		}, "jar:forge-1.12.2-14.23.5.2860.jar", "forge", "1.12.2"},
		{"老 Forge 改名为 forge.jar", map[string]string{
			"forge.jar": legacyForgeJar,
		}, "jar:forge.jar", "forge", ""},
		{"新版 Forge 的 shim", map[string]string{
			"forge-1.20.6-50.1.0-shim.jar": forgeShimJar,
		}, "jar:forge-1.20.6-50.1.0-shim.jar", "forge", "1.20.6"},
		{"Fabric 启动器主类带 installer，仍是服务端", map[string]string{
			"fabric-server-mc.1.21.1-loader.0.16.5-launcher.1.0.1.jar": "zip:" + manifestOf("net.fabricmc.installer.ServerLauncher") + "|install.properties=fabric-loader-version=0.16.5\ngame-version=1.21.1\n",
		}, "jar:fabric-server-mc.1.21.1-loader.0.16.5-launcher.1.0.1.jar", "fabric", "1.21.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, c.files)
			sc, err := scanServerDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if sc.LaunchTarget != c.target || sc.Core != c.core {
				t.Fatalf("认成了 target=%q core=%q，应为 %q %q", sc.LaunchTarget, sc.Core, c.target, c.core)
			}
			if c.mc != "" && sc.MC != c.mc {
				t.Fatalf("版本 %q，应为 %q", sc.MC, c.mc)
			}
		})
	}
}

// 已经登记成用安装器 jar 启动的服务器，再点启动应立刻失败，不能停在「启动中」。
func TestStartRejectsLoaderInstallerJar(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	m, i := portInst(t, "安装器当服务端", "server-ip=127.0.0.1\nserver-port=25565\n", mcsrc.CoreForge)
	i.MC = "1.20.1" // 版本认出来了，缺的只是构建号：下面核对的就是这一种
	i.LaunchTarget = "jar:forge.jar"
	writeTree(t, i.Dir, map[string]string{"forge.jar": installerJar(forgeInstallerMF)})
	err := m.Start(i.Name)
	if err == nil {
		t.Fatal("用安装器 jar 启动应失败")
	}
	if !strings.Contains(err.Error(), "安装器") || !strings.Contains(err.Error(), "还没有装成服务端") {
		t.Fatalf("应说明这是安装器：%v", err)
	}
	// 从 forge.jar 认来的没有构建号，「重新安装核心」是灰的，说明里不能叫人去点它
	if why := ReinstallBlock(i.SettingsSnapshot()); !strings.Contains(why, "构建号") {
		t.Fatalf("没有构建号时应因为构建号不能重新安装核心：%q", why)
	}
	if !strings.Contains(err.Error(), "「构建」") || strings.Contains(err.Error(), "重新安装核心") {
		t.Fatalf("应指向选择构建，不指向重新安装核心：%v", err)
	}
	// 界面的提示框只放得下一句（kit/toast.js 的 errSummary 以 60 个字为限）：另给的短提示要放得下，也要指到同一处
	if hint := errhint.FromError(err); hint == "" || utf8.RuneCountInString(hint) > 60 || !strings.Contains(hint, "「构建」") {
		t.Fatalf("短提示应不超过 60 个字并指向选择构建：%q", hint)
	}
	if st := i.Status(); st != "stopped" {
		t.Fatalf("没启动，状态应还是 stopped：%s", st)
	}
	if got := i.LastStartError(); got != err.Error() {
		t.Fatalf("上次启动失败的原因：%q，应为 %q", got, err.Error())
	}
	if !slices.Contains(i.Console.Lines(), "[MineDeck] 无法启动："+err.Error()) {
		t.Fatalf("控制台里应有无法启动的说明：%q", i.Console.Lines())
	}
	if slices.ContainsFunc(i.Console.Lines(), func(l string) bool { return strings.Contains(l, "[MineDeck] 启动: java") }) {
		t.Fatalf("不该起 Java 进程：%q", i.Console.Lines())
	}
}

// 登记成原版、「其他」的服务器，启动文件后来被换成了安装器：同样拦住，但这些核心没有「构建」这一项，不能叫人去那里。
func TestStartRejectsInstallerJarOnOtherCores(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	for _, core := range []mcsrc.Core{mcsrc.CoreVanilla, mcsrc.CoreOther} {
		t.Run(string(core), func(t *testing.T) {
			m, i := portInst(t, "换成了安装器-"+string(core), "server-ip=127.0.0.1\nserver-port=25565\n", core)
			i.MC = "1.20.1"
			i.LaunchTarget = "jar:server.jar"
			writeTree(t, i.Dir, map[string]string{"server.jar": installerJar(forgeInstallerMF)})
			if CanSwitchBuild(core) {
				t.Fatalf("%s 应没有更换构建这一项，否则这条用例没有意义", core)
			}
			err := m.Start(i.Name)
			if err == nil || !strings.Contains(err.Error(), "安装器") {
				t.Fatalf("用安装器 jar 启动应失败并说明原因：%v", err)
			}
			hint := errhint.FromError(err)
			if strings.Contains(err.Error(), "「构建」") || strings.Contains(hint, "「构建」") {
				t.Fatalf("这种核心没有「构建」，不能指到那里：%v（提示 %q）", err, hint)
			}
			if hint == "" || utf8.RuneCountInString(hint) > 60 {
				t.Fatalf("短提示应不超过 60 个字：%q", hint)
			}
			if st := i.Status(); st != "stopped" {
				t.Fatalf("没启动，状态应还是 stopped：%s", st)
			}
		})
	}
}

// 真正的老 Forge 服务端 jar 仍能启动。
func TestStartKeepsLegacyForgeJar(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	ln, port := occupy(t, "127.0.0.1")
	ln.Close()
	m, i := portInst(t, "老 Forge", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreForge)
	i.MC = "1.12.2"
	i.LaunchTarget = "jar:forge-1.12.2-14.23.5.2860.jar"
	writeTree(t, i.Dir, map[string]string{"forge-1.12.2-14.23.5.2860.jar": legacyForgeJar})
	if err := m.Start(i.Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if i.Status() != "stopped" {
			_ = m.Kill(i.Name)
			waitStatus(t, i, "stopped")
		}
	})
	waitStatus(t, i, "running")
	_ = m.Kill(i.Name)
	waitStatus(t, i, "stopped")
}

func TestJarIsLoaderInstaller(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"forge.jar":  installerJar(forgeInstallerMF),
		"server.jar": legacyForgeJar,
		"fabric.jar": "zip:" + manifestOf("net.fabricmc.installer.ServerLauncher"),
		"broken.jar": "不是 zip",
	})
	if !jarIsLoaderInstaller(filepath.Join(dir, "forge.jar")) {
		t.Fatal("Forge 安装器应认出来")
	}
	if jarIsLoaderInstaller(filepath.Join(dir, "server.jar")) {
		t.Fatal("老 Forge 服务端不应认成安装器")
	}
	if jarIsLoaderInstaller(filepath.Join(dir, "fabric.jar")) {
		t.Fatal("Fabric 启动器不应认成 Forge / NeoForge 安装器")
	}
	if jarIsLoaderInstaller(filepath.Join(dir, "broken.jar")) {
		t.Fatal("读不开的 jar 不应下结论")
	}
	if jarIsLoaderInstaller(filepath.Join(dir, "missing.jar")) {
		t.Fatal("不存在的文件不应下结论")
	}
	if _, err := os.Stat(filepath.Join(dir, "forge.jar")); err != nil {
		t.Fatal(err)
	}
}
