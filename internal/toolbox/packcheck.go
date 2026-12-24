package toolbox

import (
	"fmt"
	"strings"

	"minedeck/internal/mcsrc"
	"minedeck/internal/modcart"
	"minedeck/internal/modinfo"
	"minedeck/internal/serverpack"
	"minedeck/internal/sidecheck"
)

// 复用初次分析的声明，在用户改动开关时只重算启用集合，不再打开几百个 JAR。
func planWarnings(info serverpack.PackInfo, mods []SPMod, choices map[string]bool, base []sidecheck.PackWarning) []sidecheck.PackWarning {
	out := []sidecheck.PackWarning{}
	enabled := make([]modinfo.Mod, 0, len(mods))
	active := map[string]bool{}
	ids := map[string]string{}
	versions := map[string]string{}
	java := mcsrc.MinJavaCached(info.Core, info.MC)
	warn := func(file, code, msg string) {
		if len(out) < 500 {
			out = append(out, sidecheck.PackWarning{File: file, Severity: "high", Code: code, Message: msg})
		}
	}
	for _, m := range mods {
		off, ok := choices[m.File]
		if !ok {
			off = m.Disable
		}
		if off {
			continue
		}
		active[m.File] = true
		id := strings.ToLower(m.ID)
		if id != "" {
			if other := ids[id]; other != "" {
				warn(m.File, "duplicate-id", fmt.Sprintf("%s 和 %s 的模组 ID 都是 %s", other, m.File, id))
			}
			ids[id], versions[id] = m.File, m.Version
		}
		enabled = append(enabled, modinfo.Mod{File: m.File, ID: m.ID, Version: m.Version, Name: m.Name, Also: m.Also, Deps: m.Deps, Env: m.Env})
		if m.Java > java && java > 0 {
			warn(m.File, "java-version", fmt.Sprintf("%s 可能需要 Java %d，当前游戏推荐 Java %d", m.File, m.Java, java))
		}
		switch m.Loader {
		case "forge", "fabric", "neoforge", "quilt":
			if m.Loader != string(info.Core) && !(m.Loader == "forge" && info.Core == mcsrc.CoreNeoForge) {
				warn(m.File, "loader-mismatch", fmt.Sprintf("%s 声明使用 %s，当前加载器为 %s", m.File, m.Loader, info.Core))
			}
		}
	}
	for _, m := range enabled {
		for _, d := range m.Deps {
			if strings.EqualFold(d.Side, "CLIENT") {
				continue
			}
			host := ""
			id := strings.ToLower(d.ID)
			switch id {
			case "minecraft":
				host = info.MC
			case "forge", "neoforge":
				if id == string(info.Core) {
					host = info.Loader
				}
			case "fabricloader", "fabric-loader":
				if info.Core == mcsrc.CoreFabric {
					host = info.Loader
				}
			}
			if d.Required && d.Kind == "" && host != "" && !modcart.InRange(host, d.Range) {
				warn(m.File, "host-version", fmt.Sprintf("%s 要求 %s %s，当前为 %s", m.File, d.ID, d.Range, host))
			}
			if d.Kind == "incompatible" {
				if v, ok := versions[id]; ok && (d.Range == "" || d.Range == "*" || v == d.Range || v != "" && (strings.HasPrefix(d.Range, "[") || strings.HasPrefix(d.Range, ">") || strings.HasPrefix(d.Range, "<")) && modcart.InRange(v, d.Range)) {
					warn(m.File, "incompatible", fmt.Sprintf("%s 声明与 %s %s 不兼容", m.File, d.ID, v))
				}
			}
		}
	}
	missing, stale, _ := modcart.CheckMods(enabled)
	for _, d := range missing {
		// 分类时 fabric 可指加载器类型，依赖声明中的 fabric 则由 Fabric API 提供。
		if sidecheck.IsBuiltinLoaderID(d.ID) && !strings.EqualFold(strings.TrimSpace(d.ID), "fabric") {
			continue
		}
		warn(d.File, "missing-dependency", fmt.Sprintf("%s 缺少必需前置 %s", d.RequiredBy, d.ID))
	}
	for _, d := range stale {
		warn(d.File, "dependency-version", fmt.Sprintf("%s 要求 %s %s，当前为 %s", d.RequiredBy, d.ID, d.Range, d.Have))
	}
	for _, w := range base {
		if w.Code != "missing-dependency" && (w.File == "" || active[w.File]) {
			out = append(out, w)
		}
	}
	return out
}

func (s *Service) CheckServerPack(req SPPlanReq) ([]sidecheck.PackWarning, error) {
	ss, err := s.spGet(req.Session)
	if err != nil {
		return nil, err
	}
	if ss.State != "ready" {
		return nil, ErrBadRequest("整合包尚未分析完成")
	}
	if _, err = choicesOf(ss, req.Choices); err != nil {
		return nil, err
	}
	return planWarnings(ss.Info, ss.Mods, req.Choices, ss.Warnings), nil
}
