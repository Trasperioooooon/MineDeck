package inst

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

func TestCorrectRecordedNeoInstaller(t *testing.T) {
	const neo = `{"profile":"NeoForge","version":"neoforge-21.1.268","minecraft":"1.21.1"}`
	for _, tc := range []struct {
		name, main, profile, build string
		want                       mcsrc.Core
	}{
		{"旧主类", forgeInstallerMF, neo, "", mcsrc.CoreNeoForge},
		{"新主类", neoInstallerMF, neo, "", mcsrc.CoreNeoForge},
		{"真实服务端", "net.minecraftforge.bootstrap.ForgeBootstrap", neo, "", mcsrc.CoreForge},
		{"普通 Forge", forgeInstallerMF, `{"profile":"forge","version":"1.21.1-forge-52.0.1","minecraft":"1.21.1"}`, "", mcsrc.CoreForge},
		{"配置不完整", forgeInstallerMF, `{"profile":"NeoForge","minecraft":"1.21.1"}`, "", mcsrc.CoreForge},
		{"游戏版本冲突", forgeInstallerMF, `{"profile":"NeoForge","version":"neoforge-20.4.1","minecraft":"1.20.4"}`, "", mcsrc.CoreForge},
		{"构建与游戏版本不符", forgeInstallerMF, `{"profile":"NeoForge","version":"neoforge-20.4.1","minecraft":"1.21.1"}`, "", mcsrc.CoreForge},
		{"已有构建", forgeInstallerMF, neo, "52.0.1", mcsrc.CoreForge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adoptEnv(t)
			dir := filepath.Join(app.ServersDir, "adopted")
			c := recCase{name: "legacy", core: mcsrc.CoreForge, mc: "1.21.1", build: tc.build, target: "jar:forge.jar", adopted: true}
			original := recSettingsJSON(c)
			writeTree(t, dir, map[string]string{
				"instance.json": original,
				"forge.jar":     installerJar(tc.main) + "|install_profile.json=" + tc.profile,
				"run.sh":        "unchanged",
			})
			for range 2 {
				i, err := loadManager(t).Get(c.name)
				if err != nil {
					t.Fatal(err)
				}
				s, err := readSettings(dir)
				if err != nil || i.Core != tc.want || s.Core != tc.want || s.MC != c.mc || s.Build != c.build || s.LaunchTarget != c.target || !s.Adopted {
					t.Fatalf("登记应为 %s 且只更正核心：%v %+v", tc.want, err, s)
				}
				if tc.want == mcsrc.CoreForge && mustRead(t, filepath.Join(dir, "instance.json")) != original {
					t.Fatal("不应重写设置")
				}
				if mustRead(t, filepath.Join(dir, "run.sh")) != "unchanged" {
					t.Fatal("不应改动脚本")
				}
				if _, err := os.Stat(filepath.Join(dir, "forge.jar")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestRecordedInstallerSaveFailure(t *testing.T) {
	adoptEnv(t)
	dir := filepath.Join(app.ServersDir, "unsaved")
	c := recCase{name: "legacy", core: mcsrc.CoreForge, mc: "1.21.1", target: "jar:forge.jar", adopted: true}
	original := recSettingsJSON(c)
	writeTree(t, dir, map[string]string{
		"instance.json": original,
		"forge.jar":     installerJar(forgeInstallerMF) + `|install_profile.json={"profile":"NeoForge","version":"neoforge-21.1.268","minecraft":"1.21.1"}`,
	})
	if err := os.Mkdir(filepath.Join(dir, "instance.json.tmp"), 0755); err != nil {
		t.Fatal(err)
	}
	i, err := loadManager(t).Get(c.name)
	if err != nil || i.Core != mcsrc.CoreForge || mustRead(t, filepath.Join(dir, "instance.json")) != original {
		t.Fatalf("保存失败时应保留原记录：%v", err)
	}
}

func TestRecordedNeoInstallerVersionsAndOrigin(t *testing.T) {
	mine, external := false, true
	for _, tc := range []struct {
		name, mc, profile, build string
		foreign                  *bool
		want                     bool
	}{
		{"旧复制接管未记来源", "1.21", "NeoForge", "21.0.167", nil, true},
		{"旧版小写安装配置", "1.20.2", "neoforge", "20.2.93", &external, true},
		{"未支持的旧游戏版本", "1.20.1", "NeoForge", "47.1.0", &external, false},
		{"已知是程序安装的核心", "1.21", "NeoForge", "21.0.167", &mine, false},
		{"两段游戏版本", "26.1", "NeoForge", "26.1.0.19-beta", &external, true},
		{"补丁版本冲突", "26.1", "NeoForge", "26.1.2.130", &external, false},
		{"三段游戏版本", "26.1.2", "NeoForge", "26.1.2.130", &external, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			profile := fmt.Sprintf(`{"profile":%q,"version":"neoforge-%s","minecraft":%q}`, tc.profile, tc.build, tc.mc)
			writeTree(t, dir, map[string]string{"server.jar": installerJar(forgeInstallerMF) + "|install_profile.json=" + profile})
			s := Settings{Name: "legacy", Core: mcsrc.CoreForge, MC: tc.mc, LaunchTarget: "jar:server.jar", CoreForeign: tc.foreign}
			if got := recordedNeoInstaller(s, dir); got != tc.want {
				t.Fatalf("应更正为 NeoForge=%t，实际 %t", tc.want, got)
			}
		})
	}
}
