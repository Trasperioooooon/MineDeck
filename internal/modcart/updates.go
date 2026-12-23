package modcart

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/modinfo"
	"minedeck/internal/winname"
)

// ---- 已安装插件 / 模组的检查、更新与联动闭包（B4-11） ----

// UpdateInfo 一项在 Modrinth 上发现的可用更新。
type UpdateInfo struct {
	From      string `json:"from"`
	To        string `json:"to"`
	VersionID string `json:"versionId"`
	FileName  string `json:"fileName"` // Modrinth 新版本主文件名（.jar，不含 .disabled）
	URL       string `json:"url"`
	SHA1      string `json:"sha1"`
	Size      int64  `json:"size"`
}

// InstalledAddon 已安装列表里的一项（含 .jar 与停用的 .jar.disabled）。
type InstalledAddon struct {
	File        string   `json:"file"`
	ID          string   `json:"id,omitempty"`
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Disabled    bool     `json:"disabled,omitempty"`
	Size        int64    `json:"size"`
	Err         string   `json:"err,omitempty"`
	Recognized  bool     `json:"recognized,omitempty"`
	ProjectID   string   `json:"projectId,omitempty"`
	Slug        string   `json:"slug,omitempty"`
	ProjectURL  string   `json:"projectUrl,omitempty"`
	IconURL     string   `json:"iconUrl,omitempty"`
	Needs       []string `json:"needs,omitempty"`       // 依赖的本机已安装文件（file 名）
	MissingDeps []string `json:"missingDeps,omitempty"` // 缺失的必需前置名称或模组 ID（仅启用项检查）
	// MissingSlugs MissingDeps 里在 Modrinth 上知道是哪个项目的：名称或模组 ID → 项目的 slug。界面点「缺前置」时拿 slug 去搜，
	// 一定搜得到（模组 ID 和 Modrinth 上的名字常常不一样，见 lookup.go）；不在这里的拿名字本身去搜
	MissingSlugs map[string]string `json:"missingSlugs,omitempty"`
	Update       *UpdateInfo       `json:"update,omitempty"`
}

// AddonUpdateItem 计划更新的一项（含联动拉入的前置或被依赖项）。
type AddonUpdateItem struct {
	OldFile   string     `json:"oldFile"`
	DestFile  string     `json:"destFile"` // 停用项自动保留 .disabled 后缀
	Disabled  bool       `json:"disabled,omitempty"`
	Name      string     `json:"name"`
	ProjectID string     `json:"projectId,omitempty"`
	Reason    string     `json:"reason,omitempty"` // "" = 直接点更新；"pre" = 前置联动；"dep" = 依赖方联动
	ViaName   string     `json:"viaName,omitempty"`
	Update    UpdateInfo `json:"update"`
}

// InspectInstalled 扫描目录里所有 .jar 与 .jar.disabled，结合 modinfo 与（可选）Modrinth 查询识别项目、依赖与可用更新。
// Modrinth 不可达或报错时优雅降级，不中断列表返回（仍完整返回本地信息与本地缺失前置）。
func (s *Service) InspectInstalled(ctx context.Context, dir, rtype string, loaders []string, mc string, checkUpdates bool) ([]InstalledAddon, int, error) {
	mods, err := modinfo.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []InstalledAddon{}, 0, nil
		}
		return nil, 0, err
	}
	items := make([]InstalledAddon, 0, len(mods))
	needJava := 0
	hashOfFile := make(map[string]string, len(mods))
	hashes := make([]string, 0, len(mods))
	hashSeen := map[string]bool{}
	idToFile := map[string]string{} // 小写模组 ID（含 provides）-> 文件名

	for _, m := range mods {
		if j := modinfo.JavaMajorOf(m); j > needJava {
			needJava = j
		}
		full := filepath.Join(dir, m.File)
		var size int64
		if st, serr := os.Stat(full); serr == nil {
			size = st.Size()
		}
		displayName := strings.TrimSpace(m.Name)
		if displayName == "" {
			displayName = strings.TrimSpace(m.ID)
		}
		if displayName == "" {
			displayName = stripJarSuffix(m.File)
		}
		items = append(items, InstalledAddon{
			File:     m.File,
			ID:       m.ID,
			Name:     displayName,
			Version:  m.Version,
			Disabled: m.Disabled,
			Size:     size,
			Err:      m.Err,
		})
		if m.ID != "" {
			low := strings.ToLower(m.ID)
			if _, ok := idToFile[low]; !ok {
				idToFile[low] = m.File
			}
		}
		for _, a := range m.Also {
			low := strings.ToLower(a)
			if low != "" {
				if _, ok := idToFile[low]; !ok {
					idToFile[low] = m.File
				}
			}
		}
		if s != nil && rtype != "" {
			if h, herr := cachedFileSHA1(full); herr == nil && h != "" {
				hashOfFile[m.File] = h
				if !hashSeen[h] {
					hashSeen[h] = true
					hashes = append(hashes, h)
				}
			}
		}
	}

	// 本地依赖与缺失前置（不联网）
	localMissingByFile := map[string][]string{}
	if missing, _, _, cerr := CheckLocal(dir); cerr == nil {
		for _, mm := range missing {
			if !slices.Contains(localMissingByFile[mm.File], mm.ID) {
				localMissingByFile[mm.File] = append(localMissingByFile[mm.File], mm.ID)
			}
		}
	}
	localNeedsByFile := map[string][]string{}
	for _, m := range mods {
		for _, d := range m.Deps {
			if !mustHave(d) {
				continue
			}
			if tf := idToFile[strings.ToLower(d.ID)]; tf != "" && tf != m.File && !slices.Contains(localNeedsByFile[m.File], tf) {
				localNeedsByFile[m.File] = append(localNeedsByFile[m.File], tf)
			}
		}
	}

	// Modrinth 识别与更新检查（网络错误时静默降级）
	versByHash := map[string]mrVersion{}
	if s != nil && rtype != "" && len(hashes) > 0 {
		for i := 0; i < len(hashes); i += 100 {
			end := min(i+100, len(hashes))
			if part, verr := s.versionFiles(ctx, hashes[i:end]); verr == nil {
				for h, v := range part {
					versByHash[strings.ToLower(h)] = v
				}
			}
		}
	}

	pidToFile := map[string]string{}
	var pids []string
	pidSeen := map[string]bool{}
	curVerByFile := map[string]mrVersion{}

	for idx := range items {
		it := &items[idx]
		h := hashOfFile[it.File]
		if v, ok := versByHash[strings.ToLower(h)]; ok && validID(v.ProjectID) {
			it.Recognized = true
			it.ProjectID = v.ProjectID
			curVerByFile[it.File] = v
			if v.VersionNumber != "" {
				it.Version = v.VersionNumber
			}
			if _, ok := pidToFile[v.ProjectID]; !ok {
				pidToFile[v.ProjectID] = it.File
			}
			if !pidSeen[v.ProjectID] {
				pidSeen[v.ProjectID] = true
				pids = append(pids, v.ProjectID)
			}
		}
	}

	projByID := map[string]mrProject{}
	if s != nil && len(pids) > 0 {
		if ps, perr := s.projects(ctx, pids); perr == nil {
			for _, p := range ps {
				projByID[p.ID] = p
			}
		}
	}
	for idx := range items {
		it := &items[idx]
		if p, ok := projByID[it.ProjectID]; ok {
			if p.Title != "" {
				it.Name = p.Title
			}
			it.Slug = p.Slug
			it.IconURL = p.IconURL
			pt := p.ProjectType
			if pt == "" {
				pt = rtype
			}
			it.ProjectURL = ProjectPageURL(pt, p.Slug)
		}
	}

	// 检查可用更新（并发上限 4）
	latestByPID := map[string]mrVersion{}
	if s != nil && checkUpdates && rtype != "" && len(pids) > 0 && len(loaders) > 0 {
		verMC := mc
		if rtype == "plugin" {
			verMC = "" // Modrinth 的 game_versions 查精确串，插件拉回后在本地按 MC 大版本过滤
		}
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for _, pid := range pids {
			wg.Add(1)
			sem <- struct{}{}
			go func(projectID string) {
				defer func() { <-sem; wg.Done() }()
				vs, verr := s.versions(ctx, projectID, loaders, verMC)
				if verr != nil {
					return
				}
				cands := vs
				if rtype == "plugin" && strings.TrimSpace(mc) != "" {
					cands = make([]mrVersion, 0, len(vs))
					for _, v := range vs {
						if pluginMatchesMC(v.GameVersions, mc) {
							cands = append(cands, v)
						}
					}
				}
				if best, ok := pickVersion(cands, loaders, verMC); ok {
					mu.Lock()
					latestByPID[projectID] = best
					mu.Unlock()
				}
			}(pid)
		}
		wg.Wait()
	}

	// 汇总 Needs（含 Modrinth required 依赖）与未知缺失依赖的项目名
	var missingDepPIDs []string
	missingPIDsByFile := map[string][]string{}
	for idx := range items {
		it := &items[idx]
		needs := slices.Clone(localNeedsByFile[it.File])
		var depSrc []mrDep
		if best, ok := latestByPID[it.ProjectID]; ok {
			cur := curVerByFile[it.File]
			pf := primaryFile(best)
			curHash := strings.ToLower(hashOfFile[it.File])
			newHash := strings.ToLower(pf.Hashes.SHA1)
			fromVer := it.Version
			if fromVer == "" {
				fromVer = cur.VersionNumber
			}
			if best.ID != cur.ID && newHash != "" && newHash != curHash && validJarName(pf.Filename) && candidateIsNewer(fromVer, best, &cur) {
				it.Update = &UpdateInfo{
					From:      fromVer,
					To:        best.VersionNumber,
					VersionID: best.ID,
					FileName:  pf.Filename,
					URL:       pf.URL,
					SHA1:      newHash,
					Size:      pf.Size,
				}
				depSrc = append(depSrc, best.Dependencies...)
			}
		}
		if cur, ok := curVerByFile[it.File]; ok {
			depSrc = append(depSrc, cur.Dependencies...)
		}
		for _, d := range depSrc {
			if d.DependencyType != "required" || d.ProjectID == "" || d.ProjectID == it.ProjectID {
				continue
			}
			if tf := pidToFile[d.ProjectID]; tf != "" {
				if tf != it.File && !slices.Contains(needs, tf) {
					needs = append(needs, tf)
				}
			} else if !it.Disabled && !clientOnly(mods[idx]) { // 专用服务器不加载只在客户端用的模组，它在 Modrinth 上写的前置也不算服务器缺的
				if !slices.Contains(missingPIDsByFile[it.File], d.ProjectID) {
					missingPIDsByFile[it.File] = append(missingPIDsByFile[it.File], d.ProjectID)
				}
				if !slices.Contains(missingDepPIDs, d.ProjectID) {
					missingDepPIDs = append(missingDepPIDs, d.ProjectID)
				}
			}
		}
		if len(needs) > 0 {
			it.Needs = needs
		}
	}

	missingProj := map[string]mrProject{}
	if s != nil && len(missingDepPIDs) > 0 {
		if ps, perr := s.projects(ctx, missingDepPIDs); perr == nil {
			for _, p := range ps {
				missingProj[p.ID] = p
			}
		}
	}
	for idx := range items {
		it := &items[idx]
		if it.Disabled {
			continue
		}
		var miss []string
		slugs := map[string]string{}
		for _, id := range localMissingByFile[it.File] {
			if !slices.Contains(miss, id) {
				miss = append(miss, id)
			}
		}
		for _, pid := range missingPIDsByFile[it.File] {
			p := missingProj[pid]
			label := orID(orID(p.Title, p.Slug), pid)
			// 和本地 modinfo 已报出的同名前置合成一条：留模组 ID（和服务器日志里报的一样），记上 Modrinth 的 slug
			dup := ""
			for _, ex := range miss {
				if strictKey(ex) == strictKey(label) || looseKey(ex) == looseKey(label) || (p.Slug != "" && sameName(ex, p.Slug)) {
					dup = ex
					break
				}
			}
			if dup == "" {
				miss = append(miss, label)
				dup = label
			}
			if p.Slug != "" && slugs[dup] == "" {
				slugs[dup] = p.Slug
			}
		}
		if len(miss) > 0 {
			it.MissingDeps = miss
		}
		if len(slugs) > 0 {
			it.MissingSlugs = slugs
		}
	}

	return items, needJava, nil
}

// PlanAddonUpdates 按选定的 targetFiles（为空表示全部可更新项）计算双向联动更新集合（前置 pre + 依赖方 dep）。
// 停用项自动在目标文件名末尾保留 .disabled。
func PlanAddonUpdates(installed []InstalledAddon, targetFiles []string) []AddonUpdateItem {
	byFile := make(map[string]InstalledAddon, len(installed))
	for _, it := range installed {
		byFile[it.File] = it
	}
	// 反向索引：某文件被哪些已安装文件依赖
	dependents := map[string][]string{}
	for _, it := range installed {
		for _, req := range it.Needs {
			dependents[req] = append(dependents[req], it.File)
		}
	}

	type pick struct {
		reason  string
		viaName string
	}
	picked := map[string]pick{}
	var queue []string

	if len(targetFiles) == 0 {
		for _, it := range installed {
			if it.Update != nil {
				picked[it.File] = pick{}
				queue = append(queue, it.File)
			}
		}
	} else {
		for _, f := range targetFiles {
			it, ok := byFile[f]
			if !ok || it.Update == nil {
				continue
			}
			if _, seen := picked[it.File]; !seen {
				picked[it.File] = pick{}
				queue = append(queue, it.File)
			}
		}
	}

	for head := 0; head < len(queue); head++ {
		curFile := queue[head]
		cur := byFile[curFile]
		// 1. 正向：它需要的前置（若有更新，一起升级）
		for _, preFile := range cur.Needs {
			pre, ok := byFile[preFile]
			if !ok || pre.Update == nil {
				continue
			}
			if _, seen := picked[preFile]; !seen {
				picked[preFile] = pick{reason: "pre", viaName: cur.Name}
				queue = append(queue, preFile)
			}
		}
		// 2. 反向：依赖它的其它已安装项（若有更新，一起升级保持配套）
		for _, depFile := range dependents[curFile] {
			dep, ok := byFile[depFile]
			if !ok || dep.Update == nil {
				continue
			}
			if _, seen := picked[depFile]; !seen {
				picked[depFile] = pick{reason: "dep", viaName: cur.Name}
				queue = append(queue, depFile)
			}
		}
	}

	out := make([]AddonUpdateItem, 0, len(picked))
	for _, it := range installed {
		pk, ok := picked[it.File]
		if !ok || it.Update == nil {
			continue
		}
		dest := it.Update.FileName
		if it.Disabled {
			dest += ".disabled"
		}
		out = append(out, AddonUpdateItem{
			OldFile:   it.File,
			DestFile:  dest,
			Disabled:  it.Disabled,
			Name:      it.Name,
			ProjectID: it.ProjectID,
			Reason:    pk.reason,
			ViaName:   pk.viaName,
			Update:    *it.Update,
		})
	}
	return out
}

// DownloadToTemp 将更新包下载到 destDir 内的 .download 临时文件并校验 SHA-1，返回临时文件路径。
// 调用方负责后续原子落盘或失败清理。下载线路和待装清单（Download）一样：真的 Modrinth 时展开成镜像和官方两个候选、
// 「自动」时先测速，onSwitch 同 Download 的（复审 5-2）。
func (s *Service) DownloadToTemp(ctx context.Context, u UpdateInfo, destDir string, prog func(done, total int64), onSwitch func(from, to string, bytesPerSec int64)) (string, error) {
	fn := u.FileName
	if !validJarName(fn) {
		return "", errorf(502, "Modrinth 给的文件名不对：%q", fn)
	}
	if len(u.SHA1) != 40 {
		return "", errorf(502, "Modrinth 没给 %s 的 SHA-1，不下载", fn)
	}
	pu, perr := url.Parse(u.URL)
	if perr != nil || (s.official && (pu.Scheme != "https" || !app.IsModrinthCDNHost(pu.Hostname()))) {
		return "", errorf(502, "Modrinth 给的 %s 的下载地址不对", fn)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", errorf(500, "创建 %s 文件夹失败：%v", filepath.Base(destDir), err)
	}
	tf, err := os.CreateTemp(destDir, ".minedeck-update-*.download")
	if err != nil {
		return "", err
	}
	tmp := tf.Name()
	if err := tf.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	minSize := min(int64(1024), max(u.Size, 1))
	urls := []string{u.URL}
	if s.official {
		urls = app.ModrinthCDNURLs(u.URL)
	}
	if err := dl.Fetch(ctx, dl.Request{URLs: urls, Dest: tmp, SHA1: u.SHA1, MinSize: minSize, Probe: app.ProbeMods(), OnSwitch: onSwitch}, prog); err != nil {
		dl.RemoveDownload(tmp) // 连续传用的 .part 一起删：下次又是新的随机名字，留着用不上
		return "", errorf(502, "下载 %s 失败：%v", fn, err)
	}
	return tmp, nil
}

func validJarName(fn string) bool {
	return fn != "" && fn == filepath.Base(fn) && !badName.MatchString(fn) && !strings.HasPrefix(fn, ".") &&
		strings.HasSuffix(strings.ToLower(fn), ".jar") && filepath.IsLocal(fn) && winname.OK(fn)
}

func stripJarSuffix(name string) string {
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".jar.disabled") {
		return name[:len(name)-len(".jar.disabled")]
	}
	if strings.HasSuffix(low, ".jar") {
		return name[:len(name)-len(".jar")]
	}
	return name
}

// mcMajorLine 提取 Minecraft 版本的大版本线（前两段纯数字，如 1.16.5 -> 1.16、1.21-pre1 -> 1.21、26.1-snapshot-2 -> 26.1）。
// 快照等非数字格式返回去空白原文与 numeric=false。
func mcMajorLine(mc string) (string, bool) {
	s := strings.TrimSpace(mc)
	if s == "" {
		return "", false
	}
	parts := strings.Split(s, ".")
	if len(parts) >= 2 && isAllDigits(parts[0]) {
		minor := parts[1]
		if i := strings.IndexAny(minor, "-+"); i >= 0 {
			minor = minor[:i]
		}
		if isAllDigits(minor) {
			return parts[0] + "." + minor, true
		}
	}
	return s, false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// pluginMatchesMC 判断插件候选版本声明的 game_versions 是否覆盖当前服务器的 MC 大版本线。
func pluginMatchesMC(gvs []string, serverMC string) bool {
	serverMC = strings.TrimSpace(serverMC)
	if serverMC == "" {
		return true
	}
	wantLine, wantNum := mcMajorLine(serverMC)
	for _, raw := range gvs {
		gv := strings.TrimSpace(raw)
		if gv == "" {
			continue
		}
		if strings.EqualFold(gv, serverMC) {
			return true
		}
		if wantNum {
			if gl, gn := mcMajorLine(gv); gn && gl == wantLine {
				return true
			}
		}
	}
	return false
}

// candidateIsNewer 判断候选版本是否确实比已装版本新（已装更新的测试版或高版本时不提示回退更新）。
func candidateIsNewer(installedVer string, cand mrVersion, fromVer *mrVersion) bool {
	curStr := strings.TrimSpace(installedVer)
	if curStr == "" && fromVer != nil {
		curStr = strings.TrimSpace(fromVer.VersionNumber)
	}
	candStr := strings.TrimSpace(cand.VersionNumber)
	if curStr != "" && candStr != "" {
		if cmp, ok := compareAddonVersion(candStr, curStr); ok {
			if cmp != 0 {
				return cmp > 0
			}
			// 版本号相同（如重新构建覆盖）时，只有发布时间明确更晚才提示更新
			if fromVer != nil {
				ct, cerr := time.Parse(time.RFC3339, cand.DatePublished)
				ft, ferr := time.Parse(time.RFC3339, fromVer.DatePublished)
				if cerr == nil && ferr == nil {
					return ct.After(ft)
				}
			}
			return false
		}
	}
	if fromVer != nil {
		ct, cerr := time.Parse(time.RFC3339, cand.DatePublished)
		ft, ferr := time.Parse(time.RFC3339, fromVer.DatePublished)
		if cerr == nil && ferr == nil {
			return ct.After(ft)
		}
	}
	return true
}

type addonVerToken struct {
	isNum bool
	num   int
	rank  int
	text  string
}

type parsedAddonVer struct {
	nums []int
	pre  []addonVerToken
}

var addonPrefixTags = []string{
	"neoforge-", "fabric-", "forge-", "paper-", "purpur-", "spigot-", "bukkit-", "velocity-", "bungee-", "quilt-",
}

var addonIgnoreSuffixTags = map[string]bool{
	"paper": true, "purpur": true, "spigot": true, "bukkit": true,
	"fabric": true, "forge": true, "neoforge": true, "quilt": true,
	"velocity": true, "bungee": true, "universal": true, "all": true, "shaded": true,
}

var addonReleaseTags = map[string]bool{
	"release": true, "final": true, "ga": true,
}

func preQualifierRank(tok string) int {
	switch tok {
	case "dev", "snapshot", "nightly", "canary":
		return 1
	case "alpha", "a":
		return 2
	case "beta", "b":
		return 3
	case "milestone", "m":
		return 4
	case "rc", "cr", "pre", "preview":
		return 5
	default:
		return 6
	}
}

func parseAddonVersion(raw string) (parsedAddonVer, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return parsedAddonVer{}, false
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	low := strings.ToLower(s)
	// 剥离常见加载器或 mc1.x.y- 前缀（前提是后方仍有数字版本号）
	for _, pfx := range addonPrefixTags {
		if strings.HasPrefix(low, pfx) && len(s) > len(pfx) {
			s = s[len(pfx):]
			low = strings.ToLower(s)
			break
		}
	}
	if strings.HasPrefix(low, "mc") && len(s) > 2 && s[2] >= '0' && s[2] <= '9' {
		if dash := strings.IndexAny(s, "-_"); dash > 2 && dash+1 < len(s) {
			rest := s[dash+1:]
			if (rest[0] >= '0' && rest[0] <= '9') || ((rest[0] == 'v' || rest[0] == 'V') && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9') {
				s = rest
			}
		}
	}
	if (s[0] == 'v' || s[0] == 'V') && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
		s = s[1:]
	}
	if len(s) == 0 || s[0] < '0' || s[0] > '9' {
		return parsedAddonVer{}, false
	}

	// 将数字段与字母段拆为记号，分隔符 . - _ 不保留
	var rawToks []addonVerToken
	for i := 0; i < len(s); {
		c := s[i]
		if c == '.' || c == '-' || c == '_' {
			i++
			continue
		}
		if c >= '0' && c <= '9' {
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			n, err := strconv.Atoi(s[i:j])
			if err != nil {
				return parsedAddonVer{}, false
			}
			rawToks = append(rawToks, addonVerToken{isNum: true, num: n})
			i = j
			continue
		}
		j := i
		for j < len(s) && s[j] != '.' && s[j] != '-' && s[j] != '_' && !(s[j] >= '0' && s[j] <= '9') {
			j++
		}
		word := strings.ToLower(s[i:j])
		rawToks = append(rawToks, addonVerToken{isNum: false, text: word, rank: preQualifierRank(word)})
		i = j
	}
	if len(rawToks) == 0 || !rawToks[0].isNum {
		return parsedAddonVer{}, false
	}

	// 去掉末尾纯平台/正式版装饰后缀（如 -paper、-universal、-final）
	for len(rawToks) > 1 && !rawToks[len(rawToks)-1].isNum {
		last := rawToks[len(rawToks)-1].text
		if addonIgnoreSuffixTags[last] || addonReleaseTags[last] {
			rawToks = rawToks[:len(rawToks)-1]
			continue
		}
		break
	}

	var out parsedAddonVer
	splitAt := len(rawToks)
	for i, tk := range rawToks {
		if !tk.isNum {
			splitAt = i
			break
		}
		out.nums = append(out.nums, tk.num)
	}
	if splitAt < len(rawToks) {
		out.pre = rawToks[splitAt:]
	}
	return out, len(out.nums) > 0
}

func compareAddonVersion(a, b string) (int, bool) {
	va, okA := parseAddonVersion(a)
	vb, okB := parseAddonVersion(b)
	if !okA || !okB {
		return 0, false
	}
	n := max(len(va.nums), len(vb.nums))
	for i := 0; i < n; i++ {
		na, nb := 0, 0
		if i < len(va.nums) {
			na = va.nums[i]
		}
		if i < len(vb.nums) {
			nb = vb.nums[i]
		}
		if na != nb {
			if na < nb {
				return -1, true
			}
			return 1, true
		}
	}
	// 主版本号相等：无预发布后缀（正式版）大于任意预发布版
	if len(va.pre) == 0 && len(vb.pre) == 0 {
		return 0, true
	}
	if len(va.pre) == 0 {
		return 1, true
	}
	if len(vb.pre) == 0 {
		return -1, true
	}
	m := min(len(va.pre), len(vb.pre))
	for i := 0; i < m; i++ {
		ta, tb := va.pre[i], vb.pre[i]
		if ta.isNum && tb.isNum {
			if ta.num != tb.num {
				if ta.num < tb.num {
					return -1, true
				}
				return 1, true
			}
			continue
		}
		if !ta.isNum && !tb.isNum {
			if ta.rank != tb.rank {
				if ta.rank < tb.rank {
					return -1, true
				}
				return 1, true
			}
			if ta.text != tb.text {
				if ta.text < tb.text {
					return -1, true
				}
				return 1, true
			}
			continue
		}
		// 同位数字与字母比较时，按 SemVer 规则数字小于字母
		if ta.isNum {
			return -1, true
		}
		return 1, true
	}
	if len(va.pre) != len(vb.pre) {
		if len(va.pre) < len(vb.pre) {
			return -1, true
		}
		return 1, true
	}
	return 0, true
}
