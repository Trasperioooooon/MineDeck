package modcart

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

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
	File        string      `json:"file"`
	ID          string      `json:"id,omitempty"`
	Name        string      `json:"name"`
	Version     string      `json:"version,omitempty"`
	Disabled    bool        `json:"disabled,omitempty"`
	Size        int64       `json:"size"`
	Err         string      `json:"err,omitempty"`
	Recognized  bool        `json:"recognized,omitempty"`
	ProjectID   string      `json:"projectId,omitempty"`
	Slug        string      `json:"slug,omitempty"`
	ProjectURL  string      `json:"projectUrl,omitempty"`
	IconURL     string      `json:"iconUrl,omitempty"`
	Needs       []string    `json:"needs,omitempty"`       // 依赖的本机已安装文件（file 名）
	MissingDeps []string    `json:"missingDeps,omitempty"` // 缺失的必需前置名称或模组 ID（仅启用项检查）
	Update      *UpdateInfo `json:"update,omitempty"`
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
			verMC = "" // 插件在 Modrinth 不强卡 MC 小版本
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
				if best, ok := pickVersion(vs, loaders, verMC); ok {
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
			if best.ID != cur.ID && newHash != "" && newHash != curHash && validJarName(pf.Filename) {
				fromVer := it.Version
				if fromVer == "" {
					fromVer = cur.VersionNumber
				}
				it.Update = &UpdateInfo{
					From:      fromVer,
					To:        best.VersionNumber,
					VersionID: best.ID,
					FileName:  pf.Filename,
					URL:       pf.URL,
					SHA1:      newHash,
					Size:      pf.Size,
				}
			}
			depSrc = append(depSrc, best.Dependencies...)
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
			} else if !it.Disabled {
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

	missingProjTitle := map[string]string{}
	if s != nil && len(missingDepPIDs) > 0 {
		if ps, perr := s.projects(ctx, missingDepPIDs); perr == nil {
			for _, p := range ps {
				missingProjTitle[p.ID] = orID(p.Title, p.Slug)
			}
		}
	}
	for idx := range items {
		it := &items[idx]
		if it.Disabled {
			continue
		}
		var miss []string
		for _, id := range localMissingByFile[it.File] {
			if !slices.Contains(miss, id) {
				miss = append(miss, id)
			}
		}
		for _, pid := range missingPIDsByFile[it.File] {
			label := orID(missingProjTitle[pid], pid)
			// 避免与本地 modinfo 已报出的同名前置重复
			dup := false
			for _, ex := range miss {
				if strictKey(ex) == strictKey(label) || looseKey(ex) == looseKey(label) {
					dup = true
					break
				}
			}
			if !dup {
				miss = append(miss, label)
			}
		}
		if len(miss) > 0 {
			it.MissingDeps = miss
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
// 调用方负责后续原子落盘或失败清理。
func (s *Service) DownloadToTemp(ctx context.Context, u UpdateInfo, destDir string, prog func(done, total int64)) (string, error) {
	fn := u.FileName
	if !validJarName(fn) {
		return "", errorf(502, "Modrinth 给的文件名不对：%q", fn)
	}
	if len(u.SHA1) != 40 {
		return "", errorf(502, "Modrinth 没给 %s 的 SHA-1，不下载", fn)
	}
	pu, perr := url.Parse(u.URL)
	if perr != nil || (s.official && (pu.Scheme != "https" || pu.Hostname() != "cdn.modrinth.com")) {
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
	if err := dl.Fetch(ctx, dl.Request{URLs: []string{u.URL}, Dest: tmp, SHA1: u.SHA1, MinSize: minSize}, prog); err != nil {
		os.Remove(tmp)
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
