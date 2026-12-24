package modpack

import (
	"errors"
	"testing"

	"minedeck/internal/mcsrc"
)

func TestLoaderInstallerMain(t *testing.T) {
	for main, want := range map[string]bool{
		"net.minecraftforge.installer.SimpleInstaller":          true,
		"net.neoforged.installer.SimpleInstaller":               true,
		"net.minecraftforge.fml.relauncher.ServerLaunchWrapper": false,
		"net.minecraftforge.bootstrap.shim.Main":                false,
		"net.fabricmc.installer.ServerLauncher":                 false,
		"net.minecraft.bundler.Main":                            false,
		"":                                                      false,
	} {
		if got := LoaderInstallerMain(main); got != want {
			t.Errorf("LoaderInstallerMain(%q) = %v，应为 %v", main, got, want)
		}
	}
}

func installerJarBytes(t *testing.T, main string) string {
	t.Helper()
	return jarOf(t, map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: " + main + "\r\n\r\n",
		"install_profile.json": `{"spec":1,"profile":"forge"}`,
	})
}

func legacyForgeJarBytes(t *testing.T) string {
	t.Helper()
	return jarOf(t, map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraftforge.fml.relauncher.ServerLaunchWrapper\r\n\r\n",
	})
}

// 改过名的安装器不能让压缩包被认成已经装好的 Forge 服务端。
func TestParseRenamedLoaderInstaller(t *testing.T) {
	var hint interface{ Hint() string }
	_, err := Parse(mkZip(t, map[string]string{
		"eula.txt":   "eula=true\n",
		"forge.jar":  installerJarBytes(t, "net.minecraftforge.installer.SimpleInstaller"),
		"mods/a.jar": "placeholder",
	}))
	if err == nil || !errors.As(err, &hint) || hint.Hint() != "看着像现成服务端，但没认出核心和版本" {
		t.Fatalf("改名为 forge.jar 的安装器不应认成服务端：%v", err)
	}

	_, err = Parse(mkZip(t, map[string]string{
		"eula.txt":     "eula=true\n",
		"neoforge.jar": installerJarBytes(t, "net.neoforged.installer.SimpleInstaller"),
	}))
	if err == nil || !errors.As(err, &hint) || hint.Hint() != "看着像现成服务端，但没认出核心和版本" {
		t.Fatalf("改名后的 NeoForge 安装器不应认成服务端：%v", err)
	}
}

// 安装器旁边有真正的服务端时，仍按那台服务端认。
func TestParseRenamedInstallerBesidePaper(t *testing.T) {
	p, err := Parse(mkZip(t, map[string]string{
		"forge.jar":            installerJarBytes(t, "net.minecraftforge.installer.SimpleInstaller"),
		"paper-1.20.1-100.jar": paperJar(t),
		"server.properties":    "server-port=25565\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != FormatServer || p.Core != mcsrc.CorePaper || p.Launch != "jar:paper-1.20.1-100.jar" {
		t.Fatalf("应认成 Paper：format=%s core=%s launch=%s", p.Format, p.Core, p.Launch)
	}
}

// 老 Forge 直接用 -jar 启动的服务端 jar 仍能认出来。
func TestParseLegacyForgeJar(t *testing.T) {
	p, err := Parse(mkZip(t, map[string]string{
		"forge-1.12.2-14.23.5.2860.jar": legacyForgeJarBytes(t),
		"minecraft_server.1.12.2.jar":   jarOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.server.MinecraftServer\r\n\r\n"}),
		"libraries/x.jar":               "x",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Core != mcsrc.CoreForge || p.MC != "1.12.2" || p.Launch != "jar:forge-1.12.2-14.23.5.2860.jar" {
		t.Fatalf("应认成老 Forge：core=%s mc=%s launch=%s", p.Core, p.MC, p.Launch)
	}
}

func TestCandFromJarBytesSkipsInstaller(t *testing.T) {
	c := candFromJarBytes("forge.jar", map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\r\nMain-Class: net.minecraftforge.installer.SimpleInstaller\r\n\r\n"),
	})
	if c.launch != "" || c.core != "" {
		t.Fatalf("安装器不应成为启动候选：%+v", c)
	}
	// 较新的 NeoForge 安装器是另一个包名。撤掉主类判断时它会落进「认不出核心的 jar」，照样拿到一个启动候选，
	// 所以这里直接看候选是不是空的；只看整包解析的报错分不出这两种情形
	c = candFromJarBytes("neoforge.jar", map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\r\nMain-Class: net.neoforged.installer.SimpleInstaller\r\n\r\n"),
	})
	if c.launch != "" || c.core != "" {
		t.Fatalf("NeoForge 安装器不应成为启动候选：%+v", c)
	}
	c = candFromJarBytes("forge.jar", map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\r\nMain-Class: net.minecraftforge.fml.relauncher.ServerLaunchWrapper\r\n\r\n"),
	})
	if c.launch != "jar:forge.jar" || c.core != mcsrc.CoreForge {
		t.Fatalf("老 Forge 服务端应仍按 Forge 认：%+v", c)
	}
}
