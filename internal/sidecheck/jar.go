package sidecheck

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"minedeck/internal/modinfo"
	"minedeck/internal/zipguard"
)

const (
	maxMetadataFileBytes = 4 << 20  // 描述文件、mixin 配置
	maxNestedJarBytes    = 64 << 20 // jar 里套的 jar 读进内存的上限
	maxNestedJarsPerJar  = 64
	maxNestedDepth       = 2
)

var errEntryTooLarge = errors.New("条目太大")

// readEntry 读 jar 里的一个条目，超过 max 的不读（按写的大小先挡一次，读的时候再兜一次）。
func readEntry(f *zip.File, max int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(max) {
		return nil, errEntryTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errEntryTooLarge
	}
	return b, nil
}

type jarFileIndex struct {
	files map[string]*zip.File
	list  []*zip.File
}

func indexZipFiles(list []*zip.File) jarFileIndex {
	idx := jarFileIndex{files: make(map[string]*zip.File, len(list)), list: list}
	for _, f := range list {
		idx.files[f.Name] = f
	}
	return idx
}

func (idx jarFileIndex) readText(name string) (string, bool) {
	f := idx.files[name]
	if f == nil {
		return "", false
	}
	b, err := readEntry(f, maxMetadataFileBytes)
	if err != nil {
		return "", false
	}
	return strings.TrimPrefix(string(b), "\xef\xbb\xbf"), true
}

// modInfo 按目标加载器取模组身份和依赖，分类时仍看整个 jar，避免丢掉另一份声明中的客户端线索。
func (idx jarFileIndex) modInfo(loader, fileName string, size int64) (identity, clues modinfo.Mod) {
	fabric := idx.files["fabric.mod.json"]
	forge := idx.files["META-INF/mods.toml"]
	neo := idx.files["META-INF/neoforge.mods.toml"]
	var desc *zip.File
	switch loader {
	case "fabric":
		desc = fabric
	case "forge":
		desc = forge
	case "neoforge":
		desc = neo
		if desc == nil {
			desc = forge
		}
	}
	if desc == nil {
		// 没有对应声明时仍按原规则识别，供复查提示装错加载器。
		all := modinfo.FromZip(idx.list, fileName, size)
		return all, all
	}
	files := []*zip.File{desc}
	if mf := idx.files["META-INF/MANIFEST.MF"]; mf != nil {
		files = append(files, mf)
	}
	identity = modinfo.FromZip(files, fileName, size)
	for _, other := range []*zip.File{fabric, forge, neo} {
		if other != nil && other != desc {
			return identity, modinfo.FromZip(idx.list, fileName, size)
		}
	}
	return identity, identity
}

// parseJar 读一个 jar 的声明：模组描述交给 modinfo，这里补上老式 coremod、mixin 配置的内容和 jar 里套的 jar。
func (opts AnalyzeOptions) parseJar(list []*zip.File, fileName, relPath string, size int64, depth int) (ModMetadata, ScanSignals) {
	idx := indexZipFiles(list)
	mi, clues := idx.modInfo(opts.Loader, fileName, size)
	env := clues.Env
	if env == "" {
		env = clues.ExtraEnv
	}
	m := ModMetadata{
		File: fileName, RelPath: relPath, Size: size, Disabled: mi.Disabled,
		Loader: mi.Loader, ID: mi.ID, Name: mi.Name, Version: mi.Version, Err: mi.Err,
		Also: append([]string(nil), mi.Also...),
		Deps: append(append([]Dep(nil), mi.Deps...), mi.ExtraDeps...),

		Env:            strings.ToLower(strings.TrimSpace(env)),
		ClientSideOnly: clues.ClientSideOnly,
		DisplayTest:    clues.DisplayTest,
		Entrypoints:    clues.Entrypoints,
		Mixins:         append([]string(nil), clues.Mixins...),
	}
	for _, a := range mi.ExtraAlso {
		m.Also = appendUnique(m.Also, a)
	}
	for _, c := range clues.ExtraMixins {
		m.Mixins = appendUnique(m.Mixins, c)
	}
	manifest, _ := idx.readText("META-INF/MANIFEST.MF")
	specTitle := strings.TrimSpace(modinfo.ManifestValue(manifest, "Specification-Title"))
	implVersion := strings.TrimSpace(modinfo.ManifestValue(manifest, "Implementation-Version"))
	if m.Loader == "unknown" || m.Loader == "plugin" {
		// 没有新式描述文件：老式 coremod（coremods.json、清单里的 FMLCorePlugin / TweakClass / FMLModType）、mcmod.info
		cm, hasCM := idx.readText("META-INF/coremods.json")
		switch {
		case (hasCM && strings.TrimSpace(cm) != "") || modinfo.ManifestValue(manifest, "FMLCorePlugin") != "" ||
			modinfo.ManifestValue(manifest, "TweakClass") != "" || modinfo.ManifestValue(manifest, "FMLModType") != "":
			m.Loader, m.Err = "coremod", ""
			m.ID = fallbackModID(specTitle, fileName)
			m.Name, m.Version = m.ID, implVersion
		default:
			if s, ok := idx.readText("mcmod.info"); ok {
				if parseMcmodInfo(&m, s) {
					m.Loader, m.Err = "forge", ""
				}
			} else if m.Loader == "unknown" {
				m.Err = "jar 里没有模组描述文件（mods.toml、fabric.mod.json、quilt.mod.json，也不是 coremod）"
			}
		}
	}
	if mc := modinfo.ManifestValue(manifest, "MixinConfigs"); mc != "" {
		for _, c := range strings.Split(mc, ",") {
			if c = strings.TrimSpace(c); c != "" {
				m.Mixins = appendUnique(m.Mixins, c)
			}
		}
	}
	if m.ID == "" && specTitle != "" && m.Loader != "unknown" {
		m.ID = specTitle
	}
	if m.Version == "" || m.Version == "${file.jarVersion}" {
		m.Version = implVersion
	}
	// 清单和描述文件没写、但放在 jar 根上的 mixin 配置也算（*.mixins.json、mixin(s).*.json）
	for _, f := range idx.list {
		name := f.Name
		if f.FileInfo().IsDir() || strings.Contains(name, "/") {
			continue
		}
		if strings.HasSuffix(name, ".mixins.json") || ((strings.HasPrefix(name, "mixin.") || strings.HasPrefix(name, "mixins.")) && strings.HasSuffix(name, ".json")) {
			m.Mixins = appendUnique(m.Mixins, name)
		}
	}
	for _, cfgPath := range m.Mixins {
		clean := strings.TrimPrefix(strings.TrimSpace(cfgPath), "/")
		if clean == "" {
			continue
		}
		raw, ok := idx.readText(clean)
		if !ok {
			continue
		}
		mc := parseMixinConfigJSON(clean, raw)
		if env := clues.MixinEnv[clean]; env != "" && mc.Env == "" {
			mc.Env = env
		}
		m.MixinConfigs = append(m.MixinConfigs, mc)
	}
	if depth < maxNestedDepth {
		opts.parseNestedJars(&m, idx, depth)
	}
	sig := scanJarSignals(idx, m)
	// 有的模组同时支持新旧 Forge。旧版可能只有 @Mod(modid=...)，有旧版声明才排除新版的依赖。
	if opts.LegacyForge && mi.Loader != "unknown" && mi.Loader != "plugin" {
		legacy := ModMetadata{ID: sig.legacyModID}
		if s, ok := idx.readText("mcmod.info"); ok {
			parseMcmodInfo(&legacy, s)
		}
		if legacy.ID != "" {
			m.ID, m.Name, m.Version = legacy.ID, legacy.Name, legacy.Version
			m.Deps, m.Loader, m.Err = nil, "forge", ""
			if m.Version == "" {
				m.Version = implVersion
			}
		}
	}
	return m, sig
}

func fallbackModID(specTitle, fileName string) string {
	if s := strings.TrimSpace(specTitle); s != "" {
		return s
	}
	base := strings.TrimSuffix(fileName, ".disabled")
	return strings.TrimSuffix(base, ".jar")
}

// parseMcmodInfo 1.12 及更早的 mcmod.info：取第一个模组的 ID、名称、版本。读不懂返回 false。
func parseMcmodInfo(m *ModMetadata, src string) bool {
	type entry struct {
		ModID   string `json:"modid"`
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	var list []entry
	if json.Unmarshal([]byte(src), &list) != nil || len(list) == 0 {
		var wrapped struct {
			ModList []entry `json:"modList"`
		}
		if json.Unmarshal([]byte(src), &wrapped) != nil || len(wrapped.ModList) == 0 {
			return false
		}
		list = wrapped.ModList
	}
	if list[0].ModID == "" {
		return false
	}
	m.ID, m.Name, m.Version = list[0].ModID, list[0].Name, list[0].Version
	return true
}

func parseMixinConfigJSON(path, src string) MixinConfig {
	mc := MixinConfig{Path: path}
	var raw struct {
		Package string   `json:"package"`
		Mixins  []string `json:"mixins"`
		Client  []string `json:"client"`
		Server  []string `json:"server"`
	}
	if json.Unmarshal([]byte(src), &raw) == nil {
		mc.Package = strings.TrimSuffix(strings.TrimSpace(raw.Package), ".")
		mc.Common, mc.Client, mc.Server = raw.Mixins, raw.Client, raw.Server
	}
	return mc
}

// parseNestedJars 读 jar 里套的 jar（层数、个数、大小都有上限），要点记进 NestedJars，模组 ID 记进 Also。
func (opts AnalyzeOptions) parseNestedJars(m *ModMetadata, idx jarFileIndex, depth int) {
	var nestedPaths []string
	seen := map[string]bool{}
	addPath := func(p string) {
		p = strings.TrimPrefix(strings.TrimSpace(p), "/")
		if p != "" && !seen[p] {
			seen[p] = true
			nestedPaths = append(nestedPaths, p)
		}
	}
	// Forge / NeoForge 的 Jar-in-Jar 清单
	if raw, ok := idx.readText("META-INF/jarjar/metadata.json"); ok {
		var jj struct {
			Jars []struct {
				Path string `json:"path"`
			} `json:"jars"`
		}
		if json.Unmarshal([]byte(raw), &jj) == nil {
			for _, j := range jj.Jars {
				addPath(j.Path)
			}
		}
	}
	hasModLocator := idx.files["META-INF/services/net.minecraftforge.forgespi.locating.IModLocator"] != nil
	for _, f := range idx.list {
		if f.FileInfo().IsDir() {
			continue
		}
		lower := strings.ToLower(f.Name)
		if !strings.HasSuffix(lower, ".jar") {
			continue
		}
		if strings.HasPrefix(lower, "meta-inf/jarjar/") || strings.HasPrefix(lower, "meta-inf/jars/") ||
			strings.HasPrefix(lower, "meta-inf/core/") || lower == "mod.jar" || (hasModLocator && !strings.Contains(lower, "/")) {
			// 内嵌库也可能声明模组 ID 和 provides，是否提供前置以描述文件为准。
			addPath(f.Name)
		}
	}
	if len(nestedPaths) > maxNestedJarsPerJar {
		nestedPaths = nestedPaths[:maxNestedJarsPerJar]
	}
	for _, np := range nestedPaths {
		zf := idx.files[np]
		if zf == nil {
			continue
		}
		b, err := readEntry(zf, maxNestedJarBytes)
		if err != nil || len(b) == 0 {
			continue
		}
		nzr, err := zipguard.NewReader(bytes.NewReader(b), int64(len(b)), zipguard.Default)
		if err != nil {
			continue
		}
		nm, nSig := opts.parseJar(nzr.File, filepath.Base(np), np, int64(len(b)), depth+1)
		m.NestedJars = append(m.NestedJars, JarJarEntry{
			Path: np, ModID: nm.ID, Also: nm.Also, Loader: nm.Loader, Env: nm.Env,
			HasServerData:            len(nSig.ServerDataDirs) > 0,
			HasNonTagServerData:      nSig.HasNonTagServerData,
			HasGameplayRegs:          len(nSig.GameplayRegs) > 0,
			HasOnlyClientMixins:      nSig.HasOnlyClientMixins,
			HasClientEntrypointOnly:  nSig.HasClientEntrypointOnly,
			HasServerEntrypoint:      nSig.HasServerEntrypoint,
			CommonMixinClientTargets: nSig.CommonMixinClientTargets,
			ClassCount:               nSig.ClassCount,
			ClientClassCount:         nSig.ClientClassCount,
		})
		if nm.ID != "" && nm.ID != m.ID {
			m.Also = appendUnique(m.Also, nm.ID)
		}
		for _, a := range nm.Also {
			if a != "" && a != m.ID {
				m.Also = appendUnique(m.Also, a)
			}
		}
	}
}

// openErrText jar 打不开时写给人看的原因。
func openErrText(err error) string {
	return fmt.Sprintf("不是有效的 jar（zip）文件：%v", err)
}
