package sidecheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"minedeck/internal/modinfo"
	"minedeck/internal/zipguard"
)

// AnalyzeJar 看一个 jar：声明、名单、class 和 mixin。打不开的 jar 留着（结论是「拿不准」），同时返回错误。
func AnalyzeJar(ctx context.Context, path string, relPath string, hint *IndexHint) (ModReport, error) {
	return AnalyzeOptions{}.analyzeJar(ctx, path, relPath, hint)
}

func (opts AnalyzeOptions) analyzeJar(ctx context.Context, path string, relPath string, hint *IndexHint) (ModReport, error) {
	if err := ctx.Err(); err != nil {
		return ModReport{}, err
	}
	base := filepath.Base(path)
	if relPath == "" {
		relPath = base
	}
	var size int64
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
	}
	zr, err := zipguard.OpenContext(ctx, path, zipguard.Default)
	if err != nil {
		rep := ModReport{
			Meta: ModMetadata{
				File: base, RelPath: relPath, Size: size,
				Disabled: strings.HasSuffix(strings.ToLower(base), ".disabled"),
				Loader:   "unknown",
				Err:      openErrText(err),
			},
			Disposition: DispositionKeep,
			Confidence:  "low",
			Layer:       LayerDefaultKeep,
			Reasons:     []string{"jar 读不了，按原样留着"},
		}
		return rep, err
	}
	defer zr.Close()
	meta, sig := opts.parseJar(zr.File, base, relPath, size, 0)
	return classifySingle(meta, sig, hint), nil
}

// AnalyzeDir 看 modsDir 里的全部 jar（含 .jar.disabled），再按依赖图收尾。文件夹不存在时返回空结果、不报错。
func AnalyzeDir(ctx context.Context, modsDir string, opts AnalyzeOptions) (*PackReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(modsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &PackReport{Mods: []ModReport{}}, nil
		}
		return nil, err
	}
	var inputs []ModInput
	for _, e := range ents {
		if e.IsDir() || !modinfo.IsJar(e.Name()) {
			continue
		}
		rel := "mods/" + e.Name()
		hint := lookupHint(opts.IndexHints, rel, e.Name())
		inputs = append(inputs, ModInput{
			Path:    filepath.Join(modsDir, e.Name()),
			RelPath: rel,
			Hint:    hint,
		})
	}
	return AnalyzeFiles(ctx, inputs, opts)
}

// AnalyzeFiles 并发看一组 jar，再按依赖图收尾。结果按路径排好（不分大小写）。
func AnalyzeFiles(ctx context.Context, files []ModInput, opts AnalyzeOptions) (*PackReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sorted := make([]ModInput, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Path) < strings.ToLower(sorted[j].Path)
	})

	reports := make([]ModReport, len(sorted))
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers < 2 {
			workers = 2
		}
		if workers > 8 {
			workers = 8
		}
	}
	if len(sorted) < workers {
		workers = len(sorted)
	}

	if len(sorted) > 0 {
		jobs := make(chan int, len(sorted))
		for i := range sorted {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if ctx.Err() != nil {
						return
					}
					in := sorted[i]
					hint := in.Hint
					if hint == nil {
						hint = lookupHint(opts.IndexHints, in.RelPath, filepath.Base(in.Path))
					}
					rep, _ := opts.analyzeJar(ctx, in.Path, in.RelPath, hint)
					reports[i] = rep
				}
			}()
		}
		wg.Wait()
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	resolveDependencyGraph(reports)

	out := &PackReport{Mods: reports}
	for i := range reports {
		if reports[i].Disposition == DispositionClientOnly {
			reports[i].SidednessRisk = false
			reports[i].SidednessEvidence = nil
			out.ClientOnlyCount++
		} else {
			out.KeptCount++
		}
		if reports[i].Disposition == DispositionKeep && reports[i].SidednessRisk {
			out.SidednessRiskCount++
		}
	}
	out.Warnings = buildPackWarnings(reports)
	return out, nil
}

func lookupHint(hints map[string]IndexHint, relPath, baseName string) *IndexHint {
	if len(hints) == 0 {
		return nil
	}
	normRel := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(relPath, "/"), "\\", "/"))
	normBase := strings.ToLower(baseName)
	for _, key := range []string{relPath, normRel, baseName, normBase, "mods/" + baseName, "mods/" + normBase} {
		if h, ok := hints[key]; ok {
			hc := h
			return &hc
		}
	}
	for k, h := range hints {
		lk := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(k, "/"), "\\", "/"))
		if lk == normRel || lk == normBase || strings.HasSuffix(lk, "/"+normBase) {
			hc := h
			return &hc
		}
	}
	return nil
}

func classifySingle(meta ModMetadata, sig ScanSignals, hint *IndexHint) ModReport {
	rep := classifySingleCore(meta, sig, hint)
	if rep.Disposition == DispositionClientOnly {
		rep.SidednessRisk = false
		rep.SidednessEvidence = nil
	}
	return rep
}

func classifySingleCore(meta ModMetadata, sig ScanSignals, hint *IndexHint) ModReport {
	rep := ModReport{
		Meta:        meta,
		Signals:     sig,
		Disposition: DispositionKeep,
		Confidence:  "medium",
		Layer:       LayerDefaultKeep,
	}

	// 这是入口声明决定的加载失败。其他入口的服务端内容或整包依赖不能使该类重新可用。
	if sig.legacyClientEntry {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "旧版 Forge 需要加载标有 @SideOnly(CLIENT) 的模组入口")
		return rep
	}

	// Effective server data check: ignore nested-only tag data (e.g. embedded client API tags)
	// when the outer jar has zero data/, zero gameplay registrations, and signals client-only behavior
	// (such as displayTest=IGNORE_ALL_VERSION + common mixins crashing on client classes).
	hasOuterServerData := sig.OuterDataFileCount > 0
	hasEffectiveServerData := hasOuterServerData || sig.HasNonTagServerData
	if !hasEffectiveServerData && len(sig.ServerDataDirs) > 0 && len(sig.GameplayRegs) == 0 {
		if meta.DisplayTest != "IGNORE_ALL_VERSION" && len(sig.CommonMixinClientTargets) == 0 && !sig.HasOnlyClientMixins {
			hasEffectiveServerData = true
		}
	}

	hasServerData := hasEffectiveServerData
	hasGameplayRegs := len(sig.GameplayRegs) > 0
	hasCoremodServer := sig.HasCoremod && !sig.HasUnguardedModClientRef && len(sig.UnguardedClientRefs) == 0 && sig.ClientClassCount == 0
	hasServerSignal := sig.ServerClassCount > 0 || sig.HasServerEntrypoint || hasCoremodServer
	hasServerExplicit := strings.EqualFold(meta.Env, "server")
	hasDualSideContent := hasServerData || hasGameplayRegs || hasServerSignal || hasServerExplicit

	_, isProtected := isProtectedDualSide(meta)
	_, isKnownClient := isKnownClientOnly(meta)
	_, isClientLib := isClientSupportLibrary(meta)

	// Sidedness risk check: dual-side / protected mod referencing client-only code in common mixins or unguarded classes.
	if (hasDualSideContent || isProtected) && (len(sig.CommonMixinClientTargets) > 0 || len(sig.UnguardedClientRefs) > 0) {
		rep.SidednessRisk = true
		for _, t := range sig.CommonMixinClientTargets {
			rep.SidednessEvidence = appendUnique(rep.SidednessEvidence, "common-mixin: "+t)
		}
		for i, c := range sig.UnguardedClientRefs {
			if i >= 16 {
				rep.SidednessEvidence = append(rep.SidednessEvidence, fmt.Sprintf("……另有 %d 个类", len(sig.UnguardedClientRefs)-16))
				break
			}
			rep.SidednessEvidence = appendUnique(rep.SidednessEvidence, "unguarded-class: "+c)
		}
	}

	// L3 Protected Dual-Side Whitelist ALWAYS overrides client-only heuristics.
	if wlID, ok := isProtectedDualSide(meta); ok {
		rep.Disposition = DispositionKeep
		rep.Confidence = "high"
		if rep.SidednessRisk {
			rep.Layer = LayerSidednessRisk
			rep.Reasons = append(rep.Reasons, "在双端必留名单里（"+wlID+"），但有没加保护的客户端引用")
		} else {
			rep.Layer = LayerWhitelist
			rep.Reasons = append(rep.Reasons, "在双端必留名单里（"+wlID+"）")
		}
		return rep
	}

	// L1 — Explicit pack index & loader metadata signals.
	if hint != nil && strings.EqualFold(strings.TrimSpace(hint.EnvServer), "unsupported") {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "整合包清单写明服务端不需要（env.server=unsupported）")
		return rep
	}
	if meta.ClientSideOnly {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "mods.toml 声明只在客户端用（clientSideOnly）")
		return rep
	}
	if strings.EqualFold(meta.Env, "client") {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "模组描述写明只在客户端用（environment=client）")
		return rep
	}

	// L1 required CLIENT-side dependency check (when zero server-side entries exist).
	var clientLoaderDeps []string
	var clientModDeps []string
	for _, d := range meta.Deps {
		if !d.Required || d.Kind != "" || d.Side != "CLIENT" {
			continue
		}
		lid := strings.ToLower(strings.TrimSpace(d.ID))
		if lid == "minecraft" || lid == "forge" || lid == "neoforge" || lid == "fabric" || lid == "fabricloader" {
			clientLoaderDeps = append(clientLoaderDeps, d.ID)
		} else {
			clientModDeps = append(clientModDeps, d.ID)
		}
	}
	if len(clientLoaderDeps) > 0 && !sig.HasNonTagServerData {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "必需依赖 "+strings.Join(clientLoaderDeps, "、")+" 写明只在客户端（side=CLIENT）")
		return rep
	}
	if len(clientModDeps) > 0 && !hasDualSideContent && (sig.HasOnlyClientMixins || sig.ClientClassCount > 0) {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL1
		rep.Reasons = append(rep.Reasons, "只在客户端的必需依赖（"+strings.Join(clientModDeps, "、")+"），代码也只有客户端的")
		return rep
	}

	// L3 — Known pure client-only ModIDs (guarded against non-tag server data/ like recipes or loot_tables).
	if isKnownClient && !sig.HasNonTagServerData {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL3
		rep.Reasons = append(rep.Reasons, "公认只在客户端用的模组（"+meta.ID+"）")
		return rep
	}

	// MANDATORY ANTI-FALSE-POSITIVE GUARD:
	// Any mod with dual-side gameplay content (data/ assets or gameplay/registry/network/server hooks)
	// MUST NEVER be classified as client-only, even if it also leaks client references!
	if hasDualSideContent {
		rep.Disposition = DispositionKeep
		rep.Confidence = "high"
		if rep.SidednessRisk {
			rep.Layer = LayerSidednessRisk
			rep.Reasons = append(rep.Reasons, "有服务端内容，但也有没加保护的客户端引用，留着并提醒")
		} else {
			rep.Layer = LayerL2
			if hasServerData {
				rep.Reasons = append(rep.Reasons, fmt.Sprintf("带 %d 个服务端数据文件（%s）", sig.DataFileCount, summarizeSlice(sig.ServerDataDirs, 3)))
			}
			if hasGameplayRegs {
				rep.Reasons = append(rep.Reasons, "注册了游戏内容或网络包："+summarizeSlice(sig.GameplayRegs, 4))
			}
			if hasServerSignal && !hasServerData && !hasGameplayRegs {
				rep.Reasons = append(rep.Reasons, "有服务端入口、coremod 或服务端的类")
			}
		}
		return rep
	}

	// Client-support / GUI libraries (e.g., konkrete, melody, searchables):
	// defer pruning to Pack-level dep-chain closure so kept server mods retain them!
	if isClientLib {
		rep.Disposition = DispositionKeep
		rep.Confidence = "medium"
		rep.Layer = LayerDefaultKeep
		rep.Reasons = append(rep.Reasons, "给客户端界面用的库，留不留看谁依赖它")
		return rep
	}

	// L2 — Pure client signals with zero server/gameplay signals.
	if sig.HasOnlyClientMixins {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL2
		reason := "只有客户端的 mixin，没有服务端数据和游戏内容"
		if meta.DisplayTest == "IGNORE_ALL_VERSION" || meta.DisplayTest == "IGNORE_SERVER_VERSION" {
			reason = "displayTest=" + meta.DisplayTest + "，只有客户端的 mixin，没有服务端内容"
		}
		rep.Reasons = append(rep.Reasons, reason)
		return rep
	}

	if sig.HasClientEntrypointOnly {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL2
		rep.Reasons = append(rep.Reasons, "只有客户端入口，没有服务端内容")
		return rep
	}

	// L2 — Client-only mod with common mixins directly referencing client-only classes (fatal on dedicated server)
	// combined with IGNORE_ALL_VERSION and zero server data/gameplay.
	if meta.DisplayTest == "IGNORE_ALL_VERSION" && len(sig.CommonMixinClientTargets) > 0 && !hasDualSideContent {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL2
		rep.Reasons = append(rep.Reasons, fmt.Sprintf("displayTest=IGNORE_ALL_VERSION，公共段有 %d 个 mixin 打的是客户端类，没有服务端内容", len(sig.CommonMixinClientTargets)))
		return rep
	}

	// L2 — @Mod entrypoint directly references net/minecraft/client/* unguarded (crashes FML CONSTRUCT on server)
	// with zero server data or gameplay registrations.
	if sig.HasUnguardedModClientRef && !hasDualSideContent {
		rep.Disposition = DispositionClientOnly
		rep.Confidence = "high"
		rep.Layer = LayerL2
		rep.Reasons = append(rep.Reasons, "@Mod 入口直接引用客户端类，没有服务端数据和游戏内容")
		return rep
	}

	// Fabric 的 main、Quilt 的 init 两端都跑，有它的不按占比判：发布包里原版的类是 Intermediary 名，注册方块物品的写法
	// 不一定都认得出来，一个入口类加一个客户端入口类就已经「客户端类占一半」了（宁可多留）。只看按 fabric.mod.json、
	// quilt.mod.json 加载的 jar：同时带 mods.toml 的多加载器 jar 在 Forge、NeoForge 上按 mods.toml 加载，那个 main 不跑
	runsCommon := (meta.Loader == "fabric" || meta.Loader == "quilt") && hasCommonEntrypoint(meta)
	if sig.ClassCount > 0 && sig.ClientClassCount > 0 && !hasStaticNonClientMixins(meta) && !runsCommon {
		// Pure client mods without static common/server mixins (including plugin-only client mixin configs
		// such as IMBlocker) where majority of classes reference client-only APIs and zero server/gameplay/data signals exist.
		if sig.ClientClassCount == sig.ClassCount || sig.ClientClassCount*2 >= sig.ClassCount {
			rep.Disposition = DispositionClientOnly
			rep.Confidence = "high"
			if sig.ClientClassCount < sig.ClassCount {
				rep.Confidence = "medium"
			}
			rep.Layer = LayerL2
			reason := fmt.Sprintf("%d/%d 个 class 引用客户端的包，没有服务端数据和游戏内容", sig.ClientClassCount, sig.ClassCount)
			if meta.DisplayTest == "IGNORE_ALL_VERSION" || meta.DisplayTest == "IGNORE_SERVER_VERSION" {
				reason = "displayTest=" + meta.DisplayTest + "；" + reason
			}
			rep.Reasons = append(rep.Reasons, reason)
			return rep
		}
	}

	// Default: Keep!
	rep.Disposition = DispositionKeep
	rep.Confidence = "medium"
	rep.Layer = LayerDefaultKeep
	rep.Reasons = append(rep.Reasons, "没有确凿证据只在客户端用，按宁可多留的规矩留着")
	return rep
}

func hasStaticNonClientMixins(meta ModMetadata) bool {
	for _, cfg := range meta.MixinConfigs {
		if strings.EqualFold(cfg.Env, "client") {
			continue
		}
		if len(cfg.Common) > 0 || len(cfg.Server) > 0 {
			return true
		}
	}
	return false
}

func resolveDependencyGraph(reports []ModReport) {
	if len(reports) == 0 {
		return
	}
	providers := buildProviderMap(reports)

	// Pass A: If any kept mod requires a dependency that wasn't hard L1/L3 client-only,
	// rescue it (fixes shared libraries like athena, jamlib, konkrete when depended on by kept mods).
	for changed := true; changed; {
		changed = false
		for i := range reports {
			if reports[i].Disposition != DispositionKeep {
				continue
			}
			for _, d := range reports[i].Meta.Deps {
				if !d.Required || d.Kind != "" || d.Side == "CLIENT" || IsBuiltinLoaderID(d.ID) {
					continue
				}
				for _, pIdx := range lookupProviders(providers, d.ID) {
					if pIdx == i || reports[pIdx].Disposition != DispositionClientOnly {
						continue
					}
					if reports[pIdx].Layer == LayerL1 || reports[pIdx].Layer == LayerL3 {
						continue
					}
					reports[pIdx].Disposition = DispositionKeep
					reports[pIdx].Layer = LayerDepChain
					reports[pIdx].Confidence = "high"
					reports[pIdx].Reasons = append(reports[pIdx].Reasons, "被留下的模组 "+displayID(reports[i].Meta)+" 依赖")
					changed = true
				}
			}
		}
	}

	// Pass B: Fixed-point pruning of (1) addons whose required non-CLIENT parent was removed as client-only,
	// and (2) client-support libraries depended on ONLY by client-only mods and ZERO kept mods.
	for changed := true; changed; {
		changed = false

		// B1: Addons whose required parent is client-only.
		for i := range reports {
			if reports[i].Disposition != DispositionKeep {
				continue
			}
			if _, ok := isProtectedDualSide(reports[i].Meta); ok {
				continue
			}
			if len(reports[i].Signals.ServerDataDirs) > 0 || len(reports[i].Signals.GameplayRegs) > 0 {
				continue
			}
			for _, d := range reports[i].Meta.Deps {
				if !d.Required || d.Kind != "" || d.Side == "CLIENT" || IsBuiltinLoaderID(d.ID) {
					continue
				}
				provs := lookupProviders(providers, d.ID)
				if len(provs) == 0 {
					continue
				}
				allClient := true
				var parentNames []string
				for _, pIdx := range provs {
					if reports[pIdx].Disposition != DispositionClientOnly {
						allClient = false
						break
					}
					parentNames = appendUnique(parentNames, displayID(reports[pIdx].Meta))
				}
				if allClient {
					reports[i].Disposition = DispositionClientOnly
					reports[i].Layer = LayerDepChain
					reports[i].Confidence = "high"
					reports[i].DepChainRemovedBy = append(reports[i].DepChainRemovedBy, parentNames...)
					reports[i].Reasons = append(reports[i].Reasons, "它必需的模组只在客户端用："+strings.Join(parentNames, "、"))
					changed = true
					break
				}
			}
		}

		// B2: Libraries only depended on by client-only mods and NOT by any kept mod.
		keptConsumers := make(map[int][]string)
		clientConsumers := make(map[int][]string)
		for i := range reports {
			consumerName := displayID(reports[i].Meta)
			for _, d := range reports[i].Meta.Deps {
				if d.Kind != "" || IsBuiltinLoaderID(d.ID) {
					continue
				}
				for _, pIdx := range lookupProviders(providers, d.ID) {
					if pIdx == i {
						continue
					}
					if reports[i].Disposition == DispositionKeep {
						keptConsumers[pIdx] = appendUnique(keptConsumers[pIdx], consumerName)
					} else {
						clientConsumers[pIdx] = appendUnique(clientConsumers[pIdx], consumerName)
					}
				}
			}
		}

		for pIdx := range reports {
			if reports[pIdx].Disposition != DispositionKeep {
				continue
			}
			if _, ok := isProtectedDualSide(reports[pIdx].Meta); ok {
				continue
			}
			if len(reports[pIdx].Signals.ServerDataDirs) > 0 || len(reports[pIdx].Signals.GameplayRegs) > 0 {
				continue
			}
			_, isLib := isClientSupportLibrary(reports[pIdx].Meta)
			if !isLib {
				// Only auto-prune non-listed libraries if they have client-only mixins AND majority client classes.
				if !reports[pIdx].Signals.HasOnlyClientMixins || reports[pIdx].Signals.ClassCount == 0 ||
					reports[pIdx].Signals.ClientClassCount*2 < reports[pIdx].Signals.ClassCount {
					continue
				}
			}
			if len(keptConsumers[pIdx]) == 0 && len(clientConsumers[pIdx]) > 0 {
				sort.Strings(clientConsumers[pIdx])
				reports[pIdx].Disposition = DispositionClientOnly
				reports[pIdx].Layer = LayerDepChain
				reports[pIdx].Confidence = "high"
				reports[pIdx].DepChainRemovedBy = append(reports[pIdx].DepChainRemovedBy, clientConsumers[pIdx]...)
				reports[pIdx].Reasons = append(reports[pIdx].Reasons, "只有客户端模组依赖它："+strings.Join(clientConsumers[pIdx], "、"))
				changed = true
			}
		}
	}
}

func buildProviderMap(reports []ModReport) map[string][]int {
	providers := make(map[string][]int, len(reports)*2)
	add := func(id string, idx int) {
		if id == "" {
			return
		}
		for _, k := range []string{canonicalModID(id), canonicalCompactID(id)} {
			if k == "" {
				continue
			}
			list := providers[k]
			exists := false
			for _, x := range list {
				if x == idx {
					exists = true
					break
				}
			}
			if !exists {
				providers[k] = append(list, idx)
			}
		}
	}
	for i, r := range reports {
		add(r.Meta.ID, i)
		for _, a := range r.Meta.Also {
			add(a, i)
		}
	}
	return providers
}

func lookupProviders(providers map[string][]int, id string) []int {
	if list := providers[canonicalModID(id)]; len(list) > 0 {
		return list
	}
	return providers[canonicalCompactID(id)]
}

func buildPackWarnings(reports []ModReport) []PackWarning {
	var warnings []PackWarning
	providers := buildProviderMap(reports)

	for _, r := range reports {
		if r.Meta.Err != "" {
			warnings = append(warnings, PackWarning{
				Severity: "medium",
				Code:     "parse-error",
				ModID:    r.Meta.ID,
				File:     r.Meta.File,
				Message:  r.Meta.File + "：" + r.Meta.Err,
			})
		}
		if r.Disposition == DispositionKeep && r.SidednessRisk {
			warnings = append(warnings, PackWarning{
				Severity: "high",
				Code:     "sidedness-risk",
				ModID:    r.Meta.ID,
				File:     r.Meta.File,
				Message:  fmt.Sprintf("%s（%s）有服务端内容，也有没加保护的客户端引用：留着，但服务端可能因此起不来", displayID(r.Meta), r.Meta.File),
				Evidence: r.SidednessEvidence,
			})
		}
		if r.Disposition == DispositionKeep {
			for _, d := range r.Meta.Deps {
				if !d.Required || d.Kind != "" || d.Side == "CLIENT" || IsBuiltinLoaderID(d.ID) {
					continue
				}
				provs := lookupProviders(providers, d.ID)
				if len(provs) == 0 {
					warnings = append(warnings, PackWarning{
						Severity: "medium",
						Code:     "missing-dependency",
						ModID:    r.Meta.ID,
						File:     r.Meta.File,
						Message:  fmt.Sprintf("留下的 %s 必需的 %s 不在整合包里", displayID(r.Meta), d.ID),
					})
					continue
				}
				allRemoved := true
				for _, pIdx := range provs {
					if reports[pIdx].Disposition == DispositionKeep {
						allRemoved = false
						break
					}
				}
				if allRemoved {
					warnings = append(warnings, PackWarning{
						Severity: "high",
						Code:     "missing-dependency",
						ModID:    r.Meta.ID,
						File:     r.Meta.File,
						Message:  fmt.Sprintf("留下的 %s 必需的 %s 被判成了只在客户端用", displayID(r.Meta), d.ID),
					})
				}
			}
		}
	}
	return warnings
}

func displayID(m ModMetadata) string {
	if m.ID != "" {
		return m.ID
	}
	return m.File
}

func summarizeSlice(ss []string, max int) string {
	if len(ss) == 0 {
		return ""
	}
	if len(ss) <= max {
		return strings.Join(ss, "、")
	}
	return fmt.Sprintf("%s 等 %d 项", strings.Join(ss[:max], "、"), len(ss))
}
