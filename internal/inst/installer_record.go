package inst

import (
	"encoding/json"
	"io"
	"log"
	"path/filepath"
	"strings"

	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/zipguard"
)

// 旧版可能把改过名的 NeoForge 安装器当作 Forge 服务端接管。主类可能仍在
// net.minecraftforge 下，只在安装配置、游戏版本和构建系列一致时更正。
func recordedNeoInstaller(s Settings, dir string) bool {
	// 旧版复制接管和导入的记录可能既没有 CoreForeign，也没有 Adopted。
	// 仍需核实安装器本身。明确由 MineDeck 安装过的记录不更正。
	if s.Core != mcsrc.CoreForge || (s.CoreForeign != nil && !*s.CoreForeign) || s.Build != "" || s.MC == "" || versionLess(s.MC, mcsrc.NeoFloor) {
		return false
	}
	jar := rootLaunchJar(s.LaunchTarget)
	p := filepath.Join(dir, jar)
	if jar == "" || !regularFile(p) {
		return false
	}
	zr, err := zipguard.Open(p, zipguard.Default)
	if err != nil {
		return false
	}
	defer zr.Close()
	var main string
	var profile struct{ Profile, Minecraft, Version string }
	for _, f := range zr.File {
		switch f.Name {
		case "META-INF/MANIFEST.MF":
			b, ok := readJarManifest(f)
			if !ok || main != "" {
				return false
			}
			main = parseManifest(b)["Main-Class"]
			if !modpack.LoaderInstallerMain(main) {
				return false
			}
		case "install_profile.json":
			const limit = 4 << 20
			if profile.Profile != "" || f.UncompressedSize64 > limit {
				return false
			}
			rc, err := f.Open()
			if err != nil {
				return false
			}
			b, err := io.ReadAll(io.LimitReader(rc, limit+1))
			rc.Close()
			if err != nil || len(b) > limit || json.Unmarshal(b, &profile) != nil || !strings.EqualFold(profile.Profile, "NeoForge") {
				return false
			}
		}
	}
	build, ok := strings.CutPrefix(profile.Version, "neoforge-")
	return main != "" && profile.Minecraft == s.MC &&
		ok && mcsrc.NeoBuildMatches(s.MC, build)
}

// 仅在加载旧记录时调用。安装器的构建尚未安装，不能记成正在使用的构建。
// 启动目标不变，继续由启动前检查提示用户在正确的核心下选择构建。
func (m *Manager) fixRecordedInstaller(i *Instance) {
	if !recordedNeoInstaller(i.Settings, i.Dir) {
		return
	}
	i.Core = mcsrc.CoreNeoForge
	if err := m.saveInstance(i); err != nil {
		i.Core = mcsrc.CoreForge
		log.Printf("「%s」的 NeoForge 安装器识别记录未能保存：%v", i.Name, err)
		return
	}
	log.Printf("「%s」的启动文件为 NeoForge 安装器，已将核心记录从 Forge 更正为 NeoForge", i.Name)
}
