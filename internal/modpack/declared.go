package modpack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"minedeck/internal/mcsrc"
)

// 只带启动脚本、没装加载器的服务端包（ServerPackCreator 打的最常见，照它的格式出包的工具也一样）：核心不在包里，
// 第一次运行 start 脚本才去下载安装器。以前这种包只能提示「先解压、跑一遍脚本、再接管」。
// 但要哪个加载器、哪个版本，包里是写明了的：
//   - variables.txt：启动脚本读的那份（MINECRAFT_VERSION、MODLOADER、MODLOADER_VERSION）；
//   - manifest.json：ServerPackCreator 自己的清单（minecraftVersion、modloader、modloaderVersion）。
//
// 认出来以后按现成服务端收下、记上 InstallCore，导入时由 MineDeck 照写明的版本下载安装加载器
// （见 inst 的 importServerPackAsync），用户不用先跑脚本。包里已经装好核心的不走这里（见 recognizeServer）。

// Declared 包里写明要用的加载器。
type Declared struct {
	Core   mcsrc.Core
	MC     string
	Loader string // 加载器版本。Fabric 可以空着（导入时用推荐版本），Forge、NeoForge 一定有
	Quilt  bool   // 写的是 Quilt：认出来了，但还不支持
	OldNeo bool   // 写的是 1.20.1 那一代 NeoForge（47.1.x）：认出来了，但 MineDeck 装不了（见 mcsrc.NeoFloor）
}

// Unsupported 认出来了、但 MineDeck 装不了的（Quilt、1.20.1 那一代 NeoForge）说明为什么；能装的是 nil。
func (d Declared) Unsupported() error {
	switch {
	case d.Quilt:
		return quiltPackUnsupported()
	case d.OldNeo:
		return oldNeoUnsupported(d.MC, d.Loader)
	}
	return nil
}

// 这两个值要拼进下载地址和文件名（forge-<mc>-<loader>-installer.jar），只收像版本号的写法：不带分隔符、不带连着的点。
var (
	reDeclaredMC     = regexp.MustCompile(`^[0-9][0-9A-Za-z._-]{0,31}$`)
	reDeclaredLoader = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,47}$`)
)

// 读这两份文件的上限。ServerPackCreator 的 manifest.json 把包里每个文件都列一遍，几千个文件的包有几百 KB。
const (
	declaredVarsMax     = 256 << 10
	declaredManifestMax = 16 << 20
)

// DeclaredCore 从 variables.txt 和 ServerPackCreator 的 manifest.json 的内容里读写明的加载器，两份都可以是 nil。
// variables.txt 优先：启动脚本真正照着装的是它，服主要换版本也是改它；它没写全再看 manifest.json，不把两份拼起来。
// 版本号写得不像样、加载器不认识（LegacyFabric 这些）的都算没写。认得出、装不了的（Quilt、1.20.1 那一代 NeoForge）
// 算写了，用的人要先看 Unsupported：这样不会拿 manifest.json 里的另一种写法顶上，也能说清为什么装不了。
func DeclaredCore(variables, manifest []byte) (Declared, bool) {
	if d, ok := declaredOf(variablesFields(variables)); ok {
		return d, true
	}
	return declaredOf(spcManifestFields(manifest))
}

func declaredOf(mc, loader, version string) (Declared, bool) {
	mc, version = strings.TrimSpace(mc), strings.TrimSpace(version)
	if !reDeclaredMC.MatchString(mc) || strings.Contains(mc, "..") {
		return Declared{}, false
	}
	if version != "" && (!reDeclaredLoader.MatchString(version) || strings.Contains(version, "..")) {
		return Declared{}, false
	}
	d := Declared{MC: mc, Loader: version}
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "forge":
		d.Core = mcsrc.CoreForge
	case "neoforge":
		if version == "" {
			return Declared{}, false // 和 Forge 一样没写全：DeclaredCore 再看 manifest.json
		}
		// 1.20.1 那一代装出来的是 net/neoforged/forge，下载和找启动文件都对不上，收下的话要等下载、跑安装器几分钟以后才失败
		if versionLess(mc, mcsrc.NeoFloor) {
			d.OldNeo = true
			return d, true
		}
		d.Core = mcsrc.CoreNeoForge
	case "fabric":
		d.Core = mcsrc.CoreFabric
		return d, true
	case "quilt":
		d.Quilt = true
		return d, true
	default:
		return Declared{}, false
	}
	return d, version != "" // Forge、NeoForge 的安装器是按版本下载的，没写版本装不了
}

// variablesFields 读 variables.txt 里的三项。
func variablesFields(b []byte) (mc, loader, version string) {
	return VariableOf(b, "MINECRAFT_VERSION"), VariableOf(b, "MODLOADER"), VariableOf(b, "MODLOADER_VERSION")
}

// VariableOf 读 variables.txt 里的一项（比如 JAVA_ARGS）。它是给 sh 和 PowerShell 读的「键=值」：值可以带一对引号，
// # 开头的是注释。同一项写了几行时以后面的为准（脚本也是这么读的）。没有这一项是空串。
func VariableOf(b []byte, key string) string {
	out := ""
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out = v
	}
	return out
}

// spcManifestFields 读 ServerPackCreator 的 manifest.json 里的三项；不是 JSON、没有这几项的都是空串。
func spcManifestFields(b []byte) (mc, loader, version string) {
	var m struct {
		MC      string `json:"minecraftVersion"`
		Loader  string `json:"modloader"`
		Version string `json:"modloaderVersion"`
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &m) != nil {
		return "", "", ""
	}
	return m.MC, m.Loader, m.Version
}

// declaredAt 读压缩包里 root 那一层的 variables.txt 和 manifest.json（名字不分大小写，重名的用前面那个），认写明的加载器。
func declaredAt(files []*zip.File, root string) (Declared, bool) {
	var vars, manifest []byte
	var seenVars, seenManifest bool
	for _, f := range files {
		rel, ok := relUnder(zipNameOf(f), root)
		if !ok || strings.Contains(rel, "/") || !f.Mode().IsRegular() {
			continue
		}
		switch strings.ToLower(rel) {
		case "variables.txt":
			if !seenVars {
				seenVars = true
				vars, _ = readZipEntry(f, declaredVarsMax)
			}
		case "manifest.json":
			if !seenManifest {
				seenManifest = true
				manifest, _ = readZipEntry(f, declaredManifestMax)
			}
		}
	}
	return DeclaredCore(vars, manifest)
}

// declaredOr 现成服务端里没认出装好的核心时（fallback 就是那句认不出的说明）：包里写明了加载器的，按「导入时安装」收下。
func declaredOr(zipPath string, files []*zip.File, root string, fallback error) (*Pack, error) {
	d, ok := declaredAt(files, root)
	if !ok {
		return nil, fallback
	}
	if err := d.Unsupported(); err != nil {
		return nil, err
	}
	p := serverPack(zipPath, root, srvCand{core: d.Core, mc: d.MC, build: d.Loader})
	p.InstallCore = true
	return p, nil
}
