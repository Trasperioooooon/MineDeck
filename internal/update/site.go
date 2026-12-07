package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

// 官网版本清单与直连 GitHub 校验和的基地址（仅测试覆盖）。
var (
	siteBase            = "https://minedeck.cn"
	githubWebBase       = "https://github.com"
	siteChecksumTimeout = 6 * time.Second
)

var (
	errChecksumMismatch = errors.New("官网给出的校验和与 GitHub 官方 SHA256SUMS 不一致，已取消更新")
	errChecksumMissing  = errors.New("GitHub 上没有这个版本的官方 SHA256SUMS，已取消更新")
)

type siteLatestDoc struct {
	GeneratedAt string           `json:"generated_at"`
	Stable      *siteLatestEntry `json:"stable"`
	Beta        *siteLatestEntry `json:"beta"`
}

type siteAssetEntry struct {
	SHA256   string `json:"sha256,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Download string `json:"download,omitempty"`
	GitHub   string `json:"github,omitempty"`
}

type siteLatestEntry struct {
	Tag        string                     `json:"tag"`
	Date       string                     `json:"date"`
	URL        string                     `json:"url"`
	SHA256     string                     `json:"sha256"`
	Size       int64                      `json:"size"`
	Download   string                     `json:"download"`
	GitHub     string                     `json:"github"`
	Notes      string                     `json:"notes"`
	Summary    string                     `json:"summary"`
	Linux      map[string]*siteAssetEntry `json:"linux,omitempty"`
	LinuxAMD64 *siteAssetEntry            `json:"linux_amd64,omitempty"`
	LinuxARM64 *siteAssetEntry            `json:"linux_arm64,omitempty"`
	Platforms  map[string]*siteAssetEntry `json:"platforms,omitempty"`
	Assets     map[string]*siteAssetEntry `json:"assets,omitempty"`
}

type checksumStatus int

const (
	checksumOK checksumStatus = iota
	checksumMissing
	checksumUnreachable
)

func looksLikeSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// fetchChecksumStrict 直连 GitHub 拉取官方 SHA256SUMS，区分三类结果：
//   - checksumOK：HTTP 200 且找到对应文件名的校验和；
//   - checksumMissing：HTTP 404/410 或 200 文本里没有目标文件（明确缺失，绝不降级）；
//   - checksumUnreachable：网络不可达、超时或 5xx 等（可降级使用官网清单中的 sha256）。
func fetchChecksumStrict(ctx context.Context, rawURL, filename string) (string, checksumStatus) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", checksumUnreachable
	}
	req.Header.Set("User-Agent", dl.UA)
	resp, err := dl.Client.Do(req)
	if err != nil {
		return "", checksumUnreachable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if rerr != nil {
			return "", checksumUnreachable
		}
		if sum := parseChecksumLine(string(body), filename); sum != "" {
			return sum, checksumOK
		}
		return "", checksumMissing
	case http.StatusNotFound, http.StatusGone:
		return "", checksumMissing
	default:
		return "", checksumUnreachable
	}
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func appendUniqueURL(dst []string, u string) []string {
	u = strings.TrimSpace(u)
	if !isValidHTTPURL(u) {
		return dst
	}
	for _, x := range dst {
		if x == u {
			return dst
		}
	}
	return append(dst, u)
}

func deriveSiblingAssetURL(raw, targetFile string) string {
	raw = strings.TrimSpace(raw)
	if !isValidHTTPURL(raw) || targetFile == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if !strings.EqualFold(base, "MineDeck.exe") {
		return ""
	}
	dir := path.Dir(u.Path)
	if dir == "." || dir == "/" {
		u.Path = "/" + targetFile
	} else {
		u.Path = strings.TrimRight(dir, "/") + "/" + targetFile
	}
	return u.String()
}

func findOptionalLinuxEntry(chosen *siteLatestEntry, wantAsset string) *siteAssetEntry {
	if chosen == nil {
		return nil
	}
	for k, v := range chosen.Assets {
		if v != nil && strings.EqualFold(strings.TrimSpace(k), wantAsset) {
			return v
		}
	}
	for k, v := range chosen.Linux {
		if v != nil && strings.EqualFold(strings.TrimSpace(k), runtime.GOARCH) {
			return v
		}
	}
	for k, v := range chosen.Platforms {
		if v == nil {
			continue
		}
		kl := strings.ToLower(strings.TrimSpace(k))
		if kl == "linux-"+runtime.GOARCH || kl == "linux/"+runtime.GOARCH {
			return v
		}
	}
	switch runtime.GOARCH {
	case "amd64":
		return chosen.LinuxAMD64
	case "arm64":
		return chosen.LinuxARM64
	default:
		return nil
	}
}

func resolveSiteAsset(chosen *siteLatestEntry) (downloadURL, githubURL, siteSum string, size int64, wantAsset string) {
	if runtime.GOOS != "linux" {
		return chosen.Download, chosen.GitHub, strings.ToLower(strings.TrimSpace(chosen.SHA256)), chosen.Size, "MineDeck.exe"
	}
	wantAsset = platformAssetName()
	if wantAsset == "" {
		return "", "", "", 0, ""
	}
	if entry := findOptionalLinuxEntry(chosen, wantAsset); entry != nil {
		downloadURL = strings.TrimSpace(entry.Download)
		githubURL = strings.TrimSpace(entry.GitHub)
		siteSum = strings.ToLower(strings.TrimSpace(entry.SHA256))
		size = entry.Size
	}
	if downloadURL == "" {
		downloadURL = deriveSiblingAssetURL(chosen.Download, wantAsset)
	}
	if githubURL == "" {
		githubURL = deriveSiblingAssetURL(chosen.GitHub, wantAsset)
	}
	return downloadURL, githubURL, siteSum, size, wantAsset
}

func checkSite(ctx context.Context, repo, channel, current string) (*Release, bool, error) {
	latestURL := strings.TrimRight(siteBase, "/") + "/data/latest.json"
	var doc siteLatestDoc
	if err := dl.FetchJSON(ctx, []string{latestURL}, &doc); err != nil {
		return nil, false, wrapUpdateFallbackHint(fmt.Errorf("检查更新失败（连不上官网）：%w", err), "请检查网络后重试，或在「设置 → 下载与网络」切换更新源")
	}

	var chosen *siteLatestEntry
	var prerelease bool
	if channel == app.UpdateLatest {
		var cands []*siteLatestEntry
		if doc.Stable != nil && versionTag.MatchString(strings.TrimSpace(doc.Stable.Tag)) {
			cands = append(cands, doc.Stable)
		}
		if doc.Beta != nil && versionTag.MatchString(strings.TrimSpace(doc.Beta.Tag)) {
			cands = append(cands, doc.Beta)
		}
		if len(cands) == 0 {
			return nil, false, fmt.Errorf("官网版本清单里还没有可用版本")
		}
		chosen = cands[0]
		for _, c := range cands[1:] {
			if compare(c.Tag, chosen.Tag) > 0 {
				chosen = c
			}
		}
		prerelease = chosen == doc.Beta || isPre(chosen.Tag)
	} else {
		channel = app.UpdateStable
		if doc.Stable == nil || !versionTag.MatchString(strings.TrimSpace(doc.Stable.Tag)) || isPre(doc.Stable.Tag) {
			return &Release{Channel: app.UpdateStable, Source: "site"}, false, nil
		}
		chosen = doc.Stable
		prerelease = false
	}

	notes := strings.TrimSpace(chosen.Notes)
	if notes == "" {
		notes = strings.TrimSpace(chosen.Summary)
	}

	downloadURL, githubURL, siteSum, assetSize, wantAsset := resolveSiteAsset(chosen)

	var dlURLs []string
	dlURLs = appendUniqueURL(dlURLs, downloadURL)
	if app.UpdateSourceOf() != app.UpdateSourceSite && isValidHTTPURL(githubURL) {
		for _, u := range updateMirrors(strings.TrimSpace(githubURL)) {
			dlURLs = appendUniqueURL(dlURLs, u)
		}
	}
	assetURL := strings.TrimSpace(githubURL)
	if !isValidHTTPURL(assetURL) {
		assetURL = strings.TrimSpace(downloadURL)
	}

	ghSumURL := strings.TrimRight(githubWebBase, "/") + "/" + repo + "/releases/download/" + url.PathEscape(chosen.Tag) + "/SHA256SUMS"
	r := &Release{
		Tag:          strings.TrimSpace(chosen.Tag),
		Notes:        notes,
		AssetURL:     assetURL,
		DownloadURLs: dlURLs,
		Size:         assetSize,
		Prerelease:   prerelease,
		Channel:      channel,
		Source:       "site",
		checksumURL:  ghSumURL,
	}

	var ghSum string
	st := checksumMissing
	if wantAsset != "" {
		sumCtx, cancel := context.WithTimeout(ctx, siteChecksumTimeout)
		ghSum, st = fetchChecksumStrict(sumCtx, ghSumURL, wantAsset)
		cancel()
	}

	switch st {
	case checksumOK:
		if siteSum != "" && !strings.EqualFold(ghSum, siteSum) {
			return nil, false, errChecksumMismatch
		}
		r.SHA256 = strings.ToLower(ghSum)
		r.SHA256Source = "github"
	case checksumMissing:
		// GitHub 明确 404 / 缺该版本校验和：拒绝降级，留待下载/安装阶段明确报错
		r.SHA256 = ""
		r.checksumErr = errChecksumMissing
	case checksumUnreachable:
		// GitHub 不可达（如国内网络超时/阻断）：回退到官网清单自带的 sha256
		if looksLikeSHA256(siteSum) {
			r.SHA256 = siteSum
			r.SHA256Source = "site"
		}
	}
	return r, newer(r.Tag, current), nil
}
