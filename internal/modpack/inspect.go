package modpack

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"image/png"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"minedeck/internal/zipguard"
)

// ScanExtra 两步扫描整合包（B3-09 / A6）附带的预览元数据：覆盖文件数、图标预览、现成服务端压缩包的配置与文件列表。
type ScanExtra struct {
	OverridesCount int      `json:"overridesCount"`
	Icon           string   `json:"icon,omitempty"`
	HasServerProps bool     `json:"hasServerProps,omitempty"`
	EULA           bool     `json:"eula,omitempty"`
	Port           int      `json:"port,omitempty"`
	MOTD           string   `json:"motd,omitempty"`
	Files          []string `json:"files,omitempty"`
}

const scanIconMaxBytes = 512 * 1024

// InspectScan 从已解析的压缩包里提取两步扫描向导需要的额外预览信息（只读，不影响 Parse 行为）。
func InspectScan(p *Pack) ScanExtra {
	var extra ScanExtra
	if p == nil || p.ZipPath == "" {
		return extra
	}
	zr, err := zipguard.Open(p.ZipPath, zipguard.Default)
	if err != nil {
		return extra
	}
	defer zr.Close()

	// 准备候选图标路径（越靠前优先级越高）
	iconCandidates := []string{
		joinRoot(p.Root, "server-icon.png"),
		joinRoot(p.Root, "icon.png"),
	}
	for _, ov := range p.OverrideDirs {
		iconCandidates = append(iconCandidates, joinRoot(ov, "server-icon.png"))
	}
	iconRank := map[string]int{}
	for idx, cand := range iconCandidates {
		iconRank[strings.ToLower(cand)] = idx
	}
	bestIconRank := len(iconCandidates) + 1
	var bestIconFile *zip.File

	// 覆盖目录前缀集合
	ovPrefixes := make([]string, 0, len(p.OverrideDirs))
	for _, ov := range p.OverrideDirs {
		if ov != "" {
			ovPrefixes = append(ovPrefixes, strings.ToLower(ov)+"/")
		}
	}

	rootPrefix := ""
	if p.Root != "" {
		rootPrefix = p.Root + "/"
	}
	dirCounts := map[string]int{}
	var rootFiles []string
	seenRootFile := map[string]bool{}

	for _, f := range zr.File {
		name := zipNameOf(f)
		if name == "" || isZipDir(f, name) {
			continue
		}
		low := strings.ToLower(name)
		if r, ok := iconRank[low]; ok && r < bestIconRank {
			bestIconRank = r
			bestIconFile = f
		}
		for _, pref := range ovPrefixes {
			if strings.HasPrefix(low, pref) {
				extra.OverridesCount++
				break
			}
		}
		if p.Format != FormatServer {
			continue
		}
		rel := name
		if rootPrefix != "" {
			if !strings.HasPrefix(name, rootPrefix) {
				continue
			}
			rel = strings.TrimPrefix(name, rootPrefix)
		}
		if rel == "" {
			continue
		}
		lowRel := strings.ToLower(rel)
		switch lowRel {
		case "server.properties":
			extra.HasServerProps = true
			if b, rerr := readLimitedZip(f, 512*1024); rerr == nil {
				port, motd := parseSimpleProps(b)
				if port > 0 {
					extra.Port = port
				}
				if motd != "" {
					extra.MOTD = motd
				}
			}
		case "eula.txt":
			if b, rerr := readLimitedZip(f, 64*1024); rerr == nil {
				extra.EULA = parseEULATrue(b)
			}
		}
		if idx := strings.IndexByte(rel, '/'); idx > 0 {
			topDir := rel[:idx]
			dirCounts[topDir]++
		} else {
			base := path.Base(rel)
			if !seenRootFile[strings.ToLower(base)] {
				seenRootFile[strings.ToLower(base)] = true
				rootFiles = append(rootFiles, base)
			}
		}
	}

	if bestIconFile != nil {
		if b, rerr := readLimitedZip(bestIconFile, scanIconMaxBytes); rerr == nil {
			if cfg, derr := png.DecodeConfig(bytes.NewReader(b)); derr == nil &&
				cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 512 && cfg.Height <= 512 {
				extra.Icon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			}
		}
	}

	if p.Format == FormatServer {
		dirs := make([]string, 0, len(dirCounts))
		for d := range dirCounts {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		sort.Strings(rootFiles)
		out := make([]string, 0, len(dirs)+len(rootFiles))
		for _, d := range dirs {
			out = append(out, fmt.Sprintf("%s/（%d 个文件）", d, dirCounts[d]))
		}
		out = append(out, rootFiles...)
		if len(out) > 24 {
			rest := len(out) - 24
			out = append(out[:24], fmt.Sprintf("… 等其余 %d 项", rest))
		}
		extra.Files = out
	}

	return extra
}

func readLimitedZip(f *zip.File, limit int64) ([]byte, error) {
	if int64(f.UncompressedSize64) > limit {
		return nil, fmt.Errorf("文件超过大小上限")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("文件超过大小上限")
	}
	return b, nil
}

func parseSimpleProps(raw []byte) (port int, motd string) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "server-port":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
				port = n
			}
		case "motd":
			motd = v
		}
	}
	return port, motd
}

func parseEULATrue(raw []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "eula") {
			return strings.EqualFold(strings.TrimSpace(v), "true")
		}
	}
	return false
}
