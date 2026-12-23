package worldimport

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/worldimport/nbt"
)

// LauncherRoot 启动器扫描根目录（官方默认或用户额外添加的 HMCL / PCL 目录）。
type LauncherRoot struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Custom bool   `json:"custom"`
	Exists bool   `json:"exists"`
	Count  int    `json:"count"`
}

// LauncherSave 从本机启动器发现的一张单人世界存档（B3-11）。
type LauncherSave struct {
	Name           string `json:"name"`
	Folder         string `json:"folder"`
	Path           string `json:"path"`
	Source         string `json:"source"`
	SourceDir      string `json:"sourceDir"`
	MCVersion      string `json:"mcVersion,omitempty"`
	VersionOrder   int    `json:"versionOrder,omitempty"`
	DataVersion    int32  `json:"dataVersion,omitempty"`
	GameType       int    `json:"gameType"`
	HasGameType    bool   `json:"hasGameType"`
	Difficulty     int    `json:"difficulty"`
	HasDifficulty  bool   `json:"hasDifficulty"`
	Hardcore       bool   `json:"hardcore,omitempty"`
	AllowCommands  bool   `json:"allowCommands,omitempty"`
	LastPlayed     int64  `json:"lastPlayed,omitempty"`
	SizeBytes      int64  `json:"sizeBytes"`
	Icon           string `json:"icon,omitempty"`
	DisabledReason string `json:"disabledReason,omitempty"` // "" | "locked" | "newer" | "broken"
	DisabledNote   string `json:"disabledNote,omitempty"`
}

// LaunchersResp GET /api/world/launchers 返回结构。
type LaunchersResp struct {
	Roots []LauncherRoot `json:"roots"`
	Saves []LauncherSave `json:"saves"`
}

const (
	worldIconMaxBytes = 512 * 1024
	launcherWalkLimit = 20_000 // 单张存档计算大小的遍历上限，避免超大存档卡顿
)

// encodeWorldIconPNG 校验 PNG 字节并编码为 data URL（尺寸 <= 512×512、体积 <= 512 KB）。
func encodeWorldIconPNG(raw []byte) string {
	if len(raw) == 0 || len(raw) > worldIconMaxBytes {
		return ""
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 512 || cfg.Height > 512 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}

// defaultMinecraftDir 供测试覆盖官方启动器默认目录。
var defaultMinecraftDir = systemMinecraftDir

func systemMinecraftDir() string {
	switch runtime.GOOS {
	case "windows":
		if appdata := strings.TrimSpace(os.Getenv("APPDATA")); appdata != "" {
			return filepath.Join(appdata, ".minecraft")
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "AppData", "Roaming", ".minecraft")
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Application Support", "minecraft")
		}
	default:
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".minecraft")
		}
	}
	return ""
}

// NormalizeLauncherDir 校验并规范化用户添加的启动器根目录（接受 .minecraft 或其下的 saves 目录）。
func NormalizeLauncherDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", fmt.Errorf("请先选择启动器或 .minecraft 文件夹")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("请填写完整的文件夹路径")
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("找不到这个文件夹：%s", p)
	}
	return p, nil
}

// ScanLaunchers 扫描官方启动器（含 launcher_profiles.json 的 gameDir）与用户添加的启动器目录（含版本隔离 versions/<ver>/saves）。
// compareMC(a, b) > 0 表示版本 a 新于 b（nil 时退回 mcsrc.VersionOrderCached 比较）。
func ScanLaunchers(customDirs []string, maxSupportedMC string, compareMC func(a, b string) int) *LaunchersResp {
	resp := &LaunchersResp{
		Roots: []LauncherRoot{},
		Saves: []LauncherSave{},
	}
	if compareMC == nil {
		compareMC = defaultCompareMC
	}
	seenRoots, seenPaths := map[string]bool{}, map[string]bool{} // 按真实落点、按写法
	seenSaves := map[string]bool{}

	type rootSpec struct {
		path   string
		label  string
		custom bool
	}
	var queue []rootSpec
	addRoot := func(p, label string, custom bool) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		// 用户自己加的，只要写法不同就照样列出来，哪怕经目录联接和前面的是同一个文件夹：配置里记着它，
		// 列表里没有就没处移除。里面的存档按真实落点去重，不会列两遍
		key, text := pathFoldKey(clean), foldAbs(clean)
		if seenPaths[text] || seenRoots[key] && !custom {
			return
		}
		seenRoots[key], seenPaths[text] = true, true
		queue = append(queue, rootSpec{path: clean, label: label, custom: custom})
	}

	if def := defaultMinecraftDir(); def != "" {
		addRoot(def, "官方启动器", false)
		// 读取官方 launcher_profiles.json 里的自定义 gameDir
		for _, prof := range readLauncherProfileDirs(def) {
			lbl := "官方启动器"
			if prof.name != "" {
				lbl = "官方启动器 · " + prof.name
			}
			addRoot(prof.gameDir, lbl, false)
		}
	}
	for _, dir := range customDirs {
		clean := filepath.Clean(strings.TrimSpace(dir))
		if clean == "" {
			continue
		}
		base := filepath.Base(clean)
		if strings.EqualFold(base, ".minecraft") || strings.EqualFold(base, "saves") {
			parent := filepath.Base(filepath.Dir(clean))
			if parent != "" && parent != "." && parent != string(os.PathSeparator) {
				base = parent + "/" + base
			}
		}
		addRoot(clean, base, true)
	}

	for _, r := range queue {
		st, err := os.Stat(r.path)
		exists := err == nil && st.IsDir()
		rootItem := LauncherRoot{
			Path:   r.path,
			Label:  r.label,
			Custom: r.custom,
			Exists: exists,
		}
		if exists {
			saveDirs := collectSavesDirs(r.path, r.label)
			for _, sd := range saveDirs {
				ents, rerr := os.ReadDir(sd.dir)
				if rerr != nil {
					continue
				}
				for _, e := range ents {
					if !e.IsDir() {
						continue
					}
					savePath := filepath.Join(sd.dir, e.Name())
					key := pathFoldKey(savePath)
					if seenSaves[key] {
						continue
					}
					seenSaves[key] = true
					sv := inspectLauncherSave(savePath, e.Name(), sd.label, r.path, maxSupportedMC, compareMC)
					resp.Saves = append(resp.Saves, sv)
					rootItem.Count++
				}
			}
		}
		// 官方默认目录即使不存在也保留到 roots 便于前端提示，或自定义目录始终保留便于移除
		if r.custom || exists || r.label == "官方启动器" {
			resp.Roots = append(resp.Roots, rootItem)
		}
	}

	sort.SliceStable(resp.Saves, func(i, j int) bool {
		di, dj := resp.Saves[i].DisabledReason != "", resp.Saves[j].DisabledReason != ""
		if di != dj {
			return !di // 可选的在前
		}
		if resp.Saves[i].LastPlayed != resp.Saves[j].LastPlayed {
			return resp.Saves[i].LastPlayed > resp.Saves[j].LastPlayed
		}
		return strings.ToLower(resp.Saves[i].Name) < strings.ToLower(resp.Saves[j].Name)
	})
	return resp
}

type profileGameDir struct {
	name    string
	gameDir string
}

func readLauncherProfileDirs(mcDir string) []profileGameDir {
	p := filepath.Join(mcDir, "launcher_profiles.json")
	st, err := os.Stat(p)
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > 2*1024*1024 {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var doc struct {
		Profiles map[string]struct {
			Name    string `json:"name"`
			GameDir string `json:"gameDir"`
		} `json:"profiles"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	keys := make([]string, 0, len(doc.Profiles))
	for k := range doc.Profiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []profileGameDir
	for _, k := range keys {
		pr := doc.Profiles[k]
		gd := strings.TrimSpace(pr.GameDir)
		if gd == "" || !filepath.IsAbs(gd) {
			continue
		}
		if st, err := os.Stat(gd); err == nil && st.IsDir() {
			out = append(out, profileGameDir{name: strings.TrimSpace(pr.Name), gameDir: filepath.Clean(gd)})
		}
	}
	return out
}

type savesDirSpec struct {
	dir   string
	label string
}

func collectSavesDirs(root, rootLabel string) []savesDirSpec {
	var out []savesDirSpec
	if strings.EqualFold(filepath.Base(root), "saves") {
		return []savesDirSpec{{dir: root, label: rootLabel}}
	}
	direct := filepath.Join(root, "saves")
	if st, err := os.Stat(direct); err == nil && st.IsDir() {
		out = append(out, savesDirSpec{dir: direct, label: rootLabel})
	}
	// HMCL / PCL2 版本隔离：<root>/versions/<version>/saves
	verRoot := filepath.Join(root, "versions")
	if ents, err := os.ReadDir(verRoot); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			vs := filepath.Join(verRoot, e.Name(), "saves")
			if st, err := os.Stat(vs); err == nil && st.IsDir() {
				out = append(out, savesDirSpec{
					dir:   vs,
					label: fmt.Sprintf("%s · %s", rootLabel, e.Name()),
				})
			}
		}
	}
	return out
}

func inspectLauncherSave(savePath, folder, sourceLabel, sourceDir, maxSupportedMC string, compareMC func(a, b string) int) LauncherSave {
	sv := LauncherSave{
		Name:      folder,
		Folder:    folder,
		Path:      savePath,
		Source:    sourceLabel,
		SourceDir: sourceDir,
		SizeBytes: quickDirBytes(savePath),
	}
	// 图标预览
	if iconBytes, err := readSmallFile(filepath.Join(savePath, "icon.png"), worldIconMaxBytes); err == nil {
		sv.Icon = encodeWorldIconPNG(iconBytes)
	}
	// 先解析 level.dat
	meta, err := readLevelDatFile(filepath.Join(savePath, "level.dat"))
	if err != nil {
		sv.DisabledReason = "broken"
		sv.DisabledNote = "存档损坏：缺少或无法解析 level.dat"
		return sv
	}
	if meta.LevelName != "" {
		sv.Name = meta.LevelName
	}
	sv.MCVersion = meta.VersionName
	if meta.VersionName != "" {
		sv.VersionOrder = mcsrc.VersionOrderCached(meta.VersionName)
	}
	sv.DataVersion = meta.DataVersion
	sv.GameType, sv.HasGameType = meta.GameType, meta.HasGameType
	sv.Difficulty, sv.HasDifficulty = meta.Difficulty, meta.HasDifficulty
	sv.Hardcore = meta.Hardcore
	sv.AllowCommands = meta.AllowCommands
	sv.LastPlayed = meta.LastPlayed

	// 1. session.lock 是否正被 Minecraft 占用
	if held, lerr := sessionLockHeld(savePath); lerr == nil && held {
		sv.DisabledReason = "locked"
		sv.DisabledNote = "正在单人游戏中游玩（session.lock 被占用），请先退出世界再导入"
		return sv
	}
	// 2. 版本是否高于当前支持的最高服务端版本
	if maxSupportedMC != "" && meta.VersionName != "" && compareMC(meta.VersionName, maxSupportedMC) > 0 {
		sv.DisabledReason = "newer"
		sv.DisabledNote = fmt.Sprintf("存档版本（%s）高于当前可用的最高服务端版本（%s）", meta.VersionName, maxSupportedMC)
		return sv
	}
	return sv
}

func readLevelDatFile(path string) (LevelMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return LevelMeta{}, err
	}
	defer f.Close()
	_, root, _, err := nbt.Read(f, nbt.LevelLimits)
	if err != nil {
		return LevelMeta{}, err
	}
	return parseLevel(root)
}

func readSmallFile(p string, limit int64) ([]byte, error) {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > limit {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(p)
}

func quickDirBytes(root string) int64 {
	var total int64
	seen := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > launcherWalkLimit {
			return filepath.SkipAll
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if linkmode.IsLink(d.Type()) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// pathFoldKey 去重用的键：同一个文件夹经目录联接、短文件名绕一圈得到同一个。查不清落点时按写法。
func pathFoldKey(p string) string {
	clean := filepath.Clean(p)
	if real, err := inst.RealPathStrict(clean); err == nil {
		clean = real
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(clean)
	}
	return clean
}

func defaultCompareMC(a, b string) int {
	oa, ob := mcsrc.VersionOrderCached(a), mcsrc.VersionOrderCached(b)
	if oa > 0 && ob > 0 {
		// order 越小越新
		switch {
		case oa < ob:
			return 1
		case oa > ob:
			return -1
		default:
			return 0
		}
	}
	return compareSemverLoose(a, b)
}

func compareSemverLoose(a, b string) int {
	pa := parseNumericParts(a)
	pb := parseNumericParts(b)
	if len(pa) == 0 || len(pb) == 0 {
		return 0
	}
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return 0
}

func parseNumericParts(s string) []int {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "-_ "); idx > 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return nil
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil
		}
		n := 0
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				return nil
			}
			n = n*10 + int(ch-'0')
		}
		out = append(out, n)
	}
	return out
}
