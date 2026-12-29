package mcsrc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

const (
	officialManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	bmclapiHost         = "bmclapi2.bangbang93.com"
	// FloorVersion 为本工具支持的最老 MC 版本
	FloorVersion = "1.12.2"
)

// MirrorSwap 将 Mojang 官方域名替换为 BMCLAPI 镜像域名。
func MirrorSwap(u string) string {
	for _, h := range []string{
		"piston-meta.mojang.com",
		"piston-data.mojang.com",
		"launchermeta.mojang.com",
		"launcher.mojang.com",
	} {
		u = strings.Replace(u, h, bmclapiHost, 1)
	}
	return u
}

// URLPair 依据下载源策略给出官方 URL 与其镜像的尝试顺序。
func URLPair(official string) []string {
	mirror := MirrorSwap(official)
	if mirror == official {
		return []string{official}
	}
	return Order2(mirror, official)
}

// Order2 依据下载源策略排序（mirror 为镜像地址，official 为官方地址）。
func Order2(mirror, official string) []string {
	switch {
	case app.OfficialOnly():
		return []string{official}
	case app.MirrorOnly():
		return []string{mirror}
	case app.MirrorFirst():
		return []string{mirror, official}
	default:
		return []string{official, mirror}
	}
}

type ManifestVersion struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	URL         string `json:"url"`
	SHA1        string `json:"sha1"`
	ReleaseTime string `json:"releaseTime"` // 如 "2023-06-12T13:25:51+00:00"（另有 time 字段是清单条目的修改时间，勿混用）
}

type manifest struct {
	Latest struct {
		Release  string `json:"release"`
		Snapshot string `json:"snapshot"`
	} `json:"latest"`
	Versions []ManifestVersion `json:"versions"`
}

var (
	maniMu   sync.Mutex
	maniData *manifest
	maniIdx  map[string]int
	maniAt   time.Time
	// maniSnap 为最近一次加载的清单索引（建成后只读），供 NewerOrEqualCached 无锁读取：
	// getManifest 联网刷新期间一直持有 maniMu，离线判定不应排在它后面
	maniSnap atomic.Pointer[map[string]int]
)

func manifestCachePath() string { return filepath.Join(app.CacheDir, "version_manifest_v2.json") }

// indexVersions 建立 版本号 → 清单位置 的索引（清单新版本在前）。
func indexVersions(m *manifest) map[string]int {
	idx := make(map[string]int, len(m.Versions))
	for i, v := range m.Versions {
		idx[v.ID] = i
	}
	return idx
}

// getManifest 获取版本清单（内存缓存 10 分钟；网络全挂时回退磁盘缓存）。
func getManifest(ctx context.Context) (*manifest, map[string]int, error) {
	maniMu.Lock()
	defer maniMu.Unlock()
	if maniData != nil && time.Since(maniAt) < 10*time.Minute {
		return maniData, maniIdx, nil
	}
	var m manifest
	cachePath := manifestCachePath()
	// 每个源取回来先看解析得了吗：镜像的几个节点给过截断的清单（2026-12-22，固定少最后 295 字节），状态码照样是 200。
	// 不看内容的话官方源就轮不到了，没有旧缓存的新安装一台服务器都建不了
	b, err := dl.FetchBytesChecked(ctx, URLPair(officialManifestURL), func(b []byte) error {
		var got manifest
		if json.Unmarshal(b, &got) != nil || len(got.Versions) == 0 {
			return msg.Errorf("versions.parse", nil, "清单解析失败")
		}
		m = got
		return nil
	})
	if err == nil {
		_ = os.WriteFile(cachePath, b, 0o644)
	}
	if err != nil {
		if cb, cerr := os.ReadFile(cachePath); cerr == nil &&
			json.Unmarshal(cb, &m) == nil && len(m.Versions) > 0 {
			err = nil
		}
	}
	if err != nil {
		return nil, nil, errhint.WrapMessage(msg.Errorf("versions.fetch", msg.Args{"error": msg.Cause(err)}, "获取 Minecraft 版本清单失败: %w", err), mcsrcFetchHint())
	}
	idx := indexVersions(&m)
	maniData, maniIdx, maniAt = &m, idx, time.Now()
	maniSnap.Store(&idx)
	return maniData, maniIdx, nil
}

// newerOrEqualIdx 基于清单顺序（新版本在前）判断 a 是否不老于 b；未知版本视为较旧。
func newerOrEqualIdx(idx map[string]int, a, b string) bool {
	ia, oka := idx[a]
	ib, okb := idx[b]
	if !oka || !okb {
		return false
	}
	return ia <= ib
}

// NewerOrEqual 判断版本 a 是否不老于版本 b（依据官方清单发布顺序，兼容 26.x 新版本号）。
func NewerOrEqual(ctx context.Context, a, b string) (bool, error) {
	_, idx, err := getManifest(ctx)
	if err != nil {
		return false, err
	}
	return newerOrEqualIdx(idx, a, b), nil
}

// KnownVersion 官方清单里有没有这个版本号。接管已有服务器时版本是从文件里认出来或用户填的，
// 不一定在清单里（NewerOrEqual 会把不认识的版本当成较旧，不能拿它判断）。
// 本地已有的清单认得就不联网：官方清单只增不减，联网刷新在网很差时要等约两分钟。不认得的可能是新出的版本，仍去问。
func KnownVersion(ctx context.Context, id string) (bool, error) {
	if VersionOrderCached(id) > 0 {
		return true, nil
	}
	_, idx, err := getManifest(ctx)
	if err != nil {
		return false, err
	}
	_, ok := idx[id]
	return ok, nil
}

// cachedManifestIndex 返回本地已有的版本清单索引（内存快照或磁盘缓存），绝不联网。
func cachedManifestIndex() (map[string]int, bool) {
	if p := maniSnap.Load(); p != nil {
		return *p, true
	}
	var m manifest
	cb, err := os.ReadFile(manifestCachePath())
	if err != nil || json.Unmarshal(cb, &m) != nil || len(m.Versions) == 0 {
		return nil, false
	}
	idx := indexVersions(&m)
	maniSnap.CompareAndSwap(nil, &idx) // 仅省去后续调用重复解析；不碰 maniData，联网刷新节奏不受影响
	return idx, true
}

// NewerOrEqualCached 同 NewerOrEqual，但只用本地已有的清单（本次运行已加载的，否则读磁盘缓存）、绝不联网，
// 供保存设置等须即时返回的路径——联网刷新最坏要等约两分钟，而历史版本的先后顺序不会变，旧清单足以判定。
// 无本地清单或任一版本不在其中时 ok=false（不像 NewerOrEqual 那样把未知版本当作较旧），由调用方兜底。
func NewerOrEqualCached(a, b string) (newer, ok bool) {
	idx, ok := cachedManifestIndex()
	if !ok {
		return false, false
	}
	_, oka := idx[a]
	_, okb := idx[b]
	if !oka || !okb {
		return false, false
	}
	return newerOrEqualIdx(idx, a, b), true
}

// VersionOrderCached 返回版本在 Mojang 官方清单中的顺序号（从 1 起，数字越小越新），只读本地缓存、不联网；未知返回 0。
func VersionOrderCached(id string) int {
	if id == "" {
		return 0
	}
	idx, ok := cachedManifestIndex()
	if !ok {
		return 0
	}
	if i, exists := idx[id]; exists {
		return i + 1
	}
	return 0
}

// VersionOrder 返回版本在 Mojang 官方清单中的顺序号（从 1 起，数字越小越新）；联网失败时回退本地缓存，未知返回 0。
func VersionOrder(ctx context.Context, id string) int {
	if id == "" {
		return 0
	}
	if _, idx, err := getManifest(ctx); err == nil {
		if i, exists := idx[id]; exists {
			return i + 1
		}
		return 0
	}
	return VersionOrderCached(id)
}

// MinJavaCached 返回指定核心与 MC 版本的最低 Java 大版本（不联网，供 GET /api/instances 等即时路径）。
// 代理端见 ProxyJavaCached；其余核心优先按本地清单索引推算，无缓存或自定义版本按版本号规则兜底。
func MinJavaCached(core Core, mc string) int {
	if major := ProxyJavaCached(core, mc); major > 0 {
		return major
	}
	mc = strings.TrimSpace(mc)
	if mc == "" {
		return 8
	}
	if idx, ok := cachedManifestIndex(); ok {
		if _, exists := idx[mc]; exists {
			return staticJavaFor(idx, mc)
		}
	}
	return fallbackJavaForVersion(mc)
}

// fallbackJavaForVersion 本地尚无 Mojang 清单缓存（或未知版本号）时的兜底推算。
func fallbackJavaForVersion(mc string) int {
	// 去掉快照/构型后缀，按点分数字解析主次修订号
	s := mc
	if cut := strings.IndexAny(s, "-+ "); cut >= 0 {
		s = s[:cut]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return 8
	}
	var nums [3]int
	for k := 0; k < len(parts) && k < 3; k++ {
		if _, err := fmt.Sscanf(parts[k], "%d", &nums[k]); err != nil {
			return 8
		}
	}
	major, minor, patch := nums[0], nums[1], nums[2]
	switch {
	case major >= 26:
		return 25
	case major > 1:
		return 21
	case major == 1 && (minor >= 21 || (minor == 20 && patch >= 5)):
		return 21
	case major == 1 && minor >= 18:
		return 17
	case major == 1 && minor == 17:
		return ServerJavaMajor(16)
	default:
		return 8
	}
}

// vanillaVersions 返回不老于 FloorVersion 的版本（正式版，可选快照），附官方发布时间与清单顺序号。
func vanillaVersions(ctx context.Context, snapshots bool) ([]MCVersion, error) {
	m, idx, err := getManifest(ctx)
	if err != nil {
		return nil, err
	}
	floor, hasFloor := idx[FloorVersion]
	var out []MCVersion
	for i, v := range m.Versions {
		if hasFloor && i > floor {
			break // 清单新版本在前，之后全是更老的版本
		}
		if v.Type == "release" || (snapshots && v.Type == "snapshot") {
			out = append(out, MCVersion{
				ID:          v.ID,
				Type:        v.Type,
				Latest:      v.ID == m.Latest.Release || v.ID == m.Latest.Snapshot,
				ReleaseTime: v.ReleaseTime,
				Order:       i + 1,
			})
		}
	}
	return out, nil
}

// orderAndFloor 将任意来源的版本号集合按官方清单顺序排序（新在前），
// 并过滤掉低于支持下限或清单中不存在的版本。
func orderAndFloor(ctx context.Context, ids []string) ([]string, error) {
	_, idx, err := getManifest(ctx)
	if err != nil {
		return nil, err
	}
	floor, hasFloor := idx[FloorVersion]
	type pair struct {
		id string
		i  int
	}
	var ps []pair
	seen := map[string]bool{}
	for _, id := range ids {
		i, ok := idx[id]
		if !ok || seen[id] {
			continue
		}
		if hasFloor && i > floor {
			continue
		}
		seen[id] = true
		ps = append(ps, pair{id, i})
	}
	sort.Slice(ps, func(a, b int) bool { return ps[a].i < ps[b].i })
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.id
	}
	return out, nil
}

// VersionMeta 单个 MC 版本的关键元数据。
type VersionMeta struct {
	ID         string
	JavaMajor  int // 来自官方 javaVersion.majorVersion 字段（权威）
	ServerURL  string
	ServerSHA1 string
}

// GetVersionMeta 获取指定版本的 Java 需求与官方服务端下载信息。
func GetVersionMeta(ctx context.Context, id string) (*VersionMeta, error) {
	m, idx, err := getManifest(ctx)
	if err != nil {
		return nil, err
	}
	i, ok := idx[id]
	if !ok {
		return nil, msg.Errorf("versions.unknown", msg.Args{"version": msg.ID(id)}, "未知的 Minecraft 版本: %s", id)
	}
	entry := m.Versions[i]
	var vj struct {
		JavaVersion struct {
			MajorVersion int `json:"majorVersion"`
		} `json:"javaVersion"`
		Downloads struct {
			Server struct {
				SHA1 string `json:"sha1"`
				URL  string `json:"url"`
			} `json:"server"`
		} `json:"downloads"`
	}
	if err := dl.FetchJSON(ctx, URLPair(entry.URL), &vj); err != nil {
		return nil, errhint.WrapMessage(msg.Errorf("versions.metadata", msg.Args{"version": msg.ID(id), "error": msg.Cause(err)}, "获取版本 %s 元数据失败: %w", id, err), mcsrcFetchHint())
	}
	major := vj.JavaVersion.MajorVersion
	if major == 0 {
		major = staticJavaFor(idx, id)
	}
	if vj.Downloads.Server.URL == "" {
		return nil, msg.Errorf("versions.unavailable", msg.Args{"version": msg.ID(id)}, "版本 %s 没有官方服务端", id)
	}
	return &VersionMeta{
		ID:         id,
		JavaMajor:  ServerJavaMajor(major),
		ServerURL:  vj.Downloads.Server.URL,
		ServerSHA1: vj.Downloads.Server.SHA1,
	}, nil
}

// staticJavaFor 静态兜底映射（仅在官方元数据缺失 javaVersion 字段时使用）。
func staticJavaFor(idx map[string]int, id string) int {
	after := func(b string) bool { return newerOrEqualIdx(idx, id, b) }
	switch {
	case after("26.1"):
		return 25
	case after("1.20.5"):
		return 21
	case after("1.18"):
		return 17
	case after("1.17"):
		return ServerJavaMajor(16)
	default:
		return 8
	}
}

// VanillaServerArtifact 原版服务端下载描述。
func VanillaServerArtifact(meta *VersionMeta) Artifact {
	return Artifact{
		URLs:     URLPair(meta.ServerURL),
		SHA1:     meta.ServerSHA1,
		FileName: "server.jar",
		MinSize:  1 << 20,
	}
}

// LatestRelease 返回当前最新正式版号。
func LatestRelease(ctx context.Context) (string, error) {
	m, _, err := getManifest(ctx)
	if err != nil {
		return "", err
	}
	return m.Latest.Release, nil
}

// ServerJavaMajor 为需要 Java 16 的 1.17 系列选择可在 Mac 上获取的运行时。
func ServerJavaMajor(major int) int {
	if runtime.GOOS == "darwin" && major == 16 {
		return 17
	}
	return major
}
