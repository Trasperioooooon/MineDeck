package toolbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/clientpack"
	"minedeck/internal/mcsrc"
	"minedeck/internal/serverpack"
)

// AnalyzeImport 只接收导入操作已暂存的压缩包。转换接手后由原有会话清理副本。
func (s *Service) AnalyzeImport(file, name string) (SPStart, error) {
	if filepath.Dir(filepath.Clean(file)) != filepath.Join(app.CacheDir, "import") {
		return SPStart{}, ErrBadRequest("整合包不在导入文件夹里")
	}
	return s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: file, FileName: name, fromImport: true})
}

type SPSelection struct {
	Session   string     `json:"session"`
	Candidate string     `json:"candidate"`
	Core      mcsrc.Core `json:"core"`
	MC        string     `json:"mc"`
	Loader    string     `json:"loader"`
}

// 只能补充缺失的字段。调用方送入的版本不能覆盖已识别的声明。
func selectionInfo(ctx context.Context, c clientpack.Candidate, choice SPSelection, folder bool) (serverpack.PackInfo, error) {
	if c.Conflict != "" {
		return serverpack.PackInfo{}, errors.New(c.Conflict)
	}
	if choice.Core != "" && c.Core != "" && c.Core != choice.Core || choice.MC != "" && c.MC != "" && choice.MC != c.MC || choice.Loader != "" && c.Loader != "" && choice.Loader != c.Loader {
		return serverpack.PackInfo{}, errors.New("选择的版本与客户端声明不一致")
	}
	manual := false
	if c.Core == "" {
		c.Core = choice.Core
		manual = true
	}
	if c.MC == "" {
		c.MC = choice.MC
		manual = true
	}
	if c.Loader == "" && choice.Loader != "" {
		c.Loader = choice.Loader
		manual = true
	}
	info, err := serverpack.ClientInfo(c, folder)
	if err != nil || !manual {
		return info, err
	}
	versions, err := mcsrc.ListVersions(ctx, c.Core, false)
	if err != nil {
		return info, fmt.Errorf("无法核对游戏版本：%w", err)
	}
	if !slices.ContainsFunc(versions, func(v mcsrc.MCVersion) bool { return v.ID == c.MC }) {
		return info, errors.New("请选择支持的游戏版本")
	}
	if c.Loader != "" {
		builds, err := mcsrc.ListBuilds(ctx, c.Core, c.MC)
		if err != nil {
			return info, fmt.Errorf("无法核对加载器版本：%w", err)
		}
		if !slices.ContainsFunc(builds, func(b mcsrc.BuildInfo) bool { return b.ID == c.Loader }) {
			return info, errors.New("请选择该游戏版本支持的加载器版本")
		}
	}
	info.Evidence = append(slices.Clone(c.Evidence), "已手动补充版本")
	return info, nil
}

func (s *Service) SelectServerPack(ctx context.Context, choice SPSelection, local bool) (SPStart, error) {
	ss, err := s.spGet(choice.Session)
	if err != nil {
		return SPStart{}, err
	}
	if ss.Source != "upload" && !local {
		return SPStart{}, &Error{Code: 403, Err: errors.New("读取本机游戏文件夹仅限本机操作")}
	}
	if ss.State != "select" || ss.Busy != "" {
		return SPStart{}, ErrBadRequest("本次转换无需选择版本")
	}
	for _, c := range ss.Candidates {
		if c.ID != strings.TrimSpace(choice.Candidate) {
			continue
		}
		folder := ss.Source == "folder"
		info, err := selectionInfo(ctx, c, choice, folder)
		if err != nil {
			return SPStart{}, ErrBadRequest(err.Error())
		}
		c.Core, c.MC, c.Loader = info.Core, info.MC, info.Loader
		ss.Info = info
		ss.Candidates = nil
		return s.startAnalysis(ss, nil, &serverpack.ClientSource{Path: ss.SourcePath, Folder: folder, Candidate: c}, true)
	}
	return SPStart{}, ErrBadRequest("请选择本次扫描列出的版本")
}
