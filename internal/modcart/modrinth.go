package modcart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

// ---- Modrinth 的接口（公开，不需要 Key）----
//
// 用到的：/search 搜索（关键词留空 + 按下载量排 = 热门清单；offset 翻页，类别走 facets）、/projects?ids=[…] 批量查项目（ID、slug 都认，查不到的直接略过）、
// /project/{id}/version 按加载器和 MC 版本列版本、/version/{id} 查单个版本、
// POST /version_files 按 SHA-1 认出服务器目录里已有的 jar 属于哪个项目。
// 字段名按 2026-11 实际返回的核对过（测试里的假服务照这个形状回）。

// mrProject /projects 返回的项目里用到的字段。
type mrProject struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	IconURL     string `json:"icon_url"`
	ProjectType string `json:"project_type"` // mod / plugin / modpack …
	ServerSide  string `json:"server_side"`  // required / optional / unsupported / unknown
	ClientSide  string `json:"client_side"`  // 同上；只用在导出整合包时标客户端要不要装
	License     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"license"`
	// Loaders、GameVersions 这个项目所有版本合起来支持的加载器和 Minecraft 版本：关键词对上了项目、它却没列出来时
	// 拿来说为什么（见 lookup.go）。两样各自都有、合起来没有的（有 NeoForge 版、有 1.20.1 版，却没有 NeoForge 1.20.1 版）看不出来
	Loaders      []string `json:"loaders"`
	GameVersions []string `json:"game_versions"`
	Downloads    int64    `json:"downloads"` // 这两样只给资讯页看（见 fit.go）
	Updated      string   `json:"updated"`   // 最近一次更新，RFC 3339
}

type projectSet []mrProject

// find 按项目 ID 或 slug（不分大小写）找。
func (ps projectSet) find(id string) (mrProject, bool) {
	for _, p := range ps {
		if p.ID == id || strings.EqualFold(p.Slug, id) {
			return p, true
		}
	}
	return mrProject{}, false
}

// mrVersion 版本里用到的字段。
type mrVersion struct {
	ID            string   `json:"id"`
	ProjectID     string   `json:"project_id"`
	VersionNumber string   `json:"version_number"`
	VersionType   string   `json:"version_type"` // release / beta / alpha
	DatePublished string   `json:"date_published"`
	Loaders       []string `json:"loaders"`
	GameVersions  []string `json:"game_versions"`
	Files         []mrFile `json:"files"`
	Dependencies  []mrDep  `json:"dependencies"`
}

type mrFile struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Primary  bool   `json:"primary"`
	Size     int64  `json:"size"`
	Hashes   struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
}

// mrDep 版本的依赖。version_id、project_id、file_name 都可能是 null（解成空串）。
type mrDep struct {
	VersionID      string `json:"version_id"`
	ProjectID      string `json:"project_id"`
	FileName       string `json:"file_name"`
	DependencyType string `json:"dependency_type"` // required / optional / incompatible / embedded
}

// Hit 搜索结果的一项（字段名同 Modrinth，界面和资源页一样直接用）。
type Hit struct {
	ProjectID   string `json:"project_id"`
	Slug        string `json:"slug"`
	ProjectType string `json:"project_type,omitempty"` // mod / plugin / …；仅保留接口返回的值，空的不拿来编网址
	ProjectURL  string `json:"project_url,omitempty"`  // 由 ProjectPageURL 按接口返回的类型和 slug 生成；不合规则为空
	Title       string `json:"title"`
	Description string `json:"description"`
	Downloads   int64  `json:"downloads"`
	IconURL     string `json:"icon_url"`
	License     string `json:"license"`               // 搜索结果里是许可证的 ID（字符串），项目详情里才是对象
	ServerSide  string `json:"server_side,omitempty"` // 只用来筛掉只在客户端用的模组
	ClientSide  string `json:"client_side,omitempty"` // 供向导卡片与工具箱标注「仅客户端」「仅服务端」（B3-01 / C7）
}

// getJSON GET s.api+path，解进 out。404 报成 404，其余失败报成 502（上游的问题）。网络错误重试一次。
// 用真实 Modrinth 时按全局 modSource 设置选择镜像（MCIM）或官方源，自动模式下镜像失败或 404 会回退官方。
func getJSON[T any](ctx context.Context, s *Service, path string, q url.Values, out *T) error {
	sub := path
	if len(q) > 0 {
		sub += "?" + q.Encode()
	}
	return doJSONSub(ctx, s, http.MethodGet, sub, nil, out)
}

// postJSON POST 一个 JSON 请求体。
func postJSON[T any](ctx context.Context, s *Service, path string, body any, out *T) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return doJSONSub(ctx, s, http.MethodPost, path, b, out)
}

// 自动线路只有镜像和官方两个地址。带时限时，到一半仍未收到镜像结果就同时问官方。
// 两个请求各自解码，避免较晚的响应覆盖已选中的结果。POST 仅用于只读的文件版本查询。
func doJSONSub[T any](ctx context.Context, s *Service, method, sub string, body []byte, out *T) error {
	urls := []string{s.api + sub}
	if s.official {
		urls = app.ModrinthAPIURLs(sub)
	}
	deadline, timed := ctx.Deadline()
	if !timed || len(urls) != 2 {
		var last error
		for _, u := range urls {
			var value T
			last = s.doJSON(ctx, method, u, body, &value)
			if last == nil {
				*out = value
				return nil
			}
			if ctx.Err() != nil {
				break
			}
		}
		return last
	}
	return timedSources(ctx, time.Until(deadline)/2, out, func(ctx context.Context, index int, dst *T) error {
		return s.doJSON(ctx, method, urls[index], body, dst)
	})
}

// timedSources 在镜像失败或等待到期时再尝试官方。返回前取消并收回尚未结束的请求。
func timedSources[T any](ctx context.Context, delay time.Duration, out *T, query func(context.Context, int, *T) error) error {
	if ctx.Err() != nil {
		return ctxErr(ctx)
	}
	type answer struct {
		value    T
		err      error
		official bool
	}
	requestCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	results := make(chan answer, 2)
	ask := func(i int) {
		wg.Go(func() {
			r := answer{official: i == 1}
			r.err = query(requestCtx, i, &r.value)
			results <- r
		})
	}
	ask(0)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	startOfficial := timer.C
	var officialErr error
	// 到时限时，官方已经给过原因（没有这个、额度要等多久）的就用它的，不笼统说成连不上
	ended := func() error {
		if officialErr != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return officialErr
		}
		return ctxErr(ctx)
	}
	for pending := 1; pending > 0; {
		select {
		case <-ctx.Done():
			return ended()
		case <-startOfficial:
		case r := <-results:
			pending--
			if r.err == nil && ctx.Err() == nil {
				*out = r.value
				return nil
			}
			if r.official {
				if IsNotFound(r.err) {
					return r.err // 官方说没有就是没有，不等镜像
				}
				officialErr = r.err
			}
		}
		if ctx.Err() != nil {
			return ended()
		}
		// 镜像在前半段失败也立即回退，官方只发起一次。
		if startOfficial != nil {
			startOfficial = nil
			ask(1)
			pending++
		}
	}
	// 两边都失败时仍按官方源的状态区分未找到和上游故障。
	return officialErr
}

// doJSON 发一个请求、解开回复。按限流头排队（见 ratelimit.go）：撞上带着重置时间的 429 等到重置再试（最多 rateRetries 次）；
// 网络错误、5xx、没说等多久的 429 等 retryWait 再试一次。
func (s *Service) doJSON(ctx context.Context, method, u string, body []byte, out any) error {
	host := ""
	if pu, err := url.Parse(u); err == nil {
		host = pu.Host
	}
	var last error
	retried, rateWaits := false, 0
	for {
		if err := s.acquire(ctx, host); err != nil {
			return err
		}
		code, wait, b, err := s.roundTrip(ctx, method, u, host, body)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return ctxErr(ctx)
			}
			last = errorf(502, "连不上 Modrinth：%v", err)
		case code == http.StatusNotFound:
			return errorf(404, "Modrinth 上没有这个（HTTP 404）")
		case code == http.StatusTooManyRequests && wait > 0 && rateWaits < rateRetries:
			rateWaits++ // 等到重置（acquire 里等）再试，不算一次「重试」
			continue
		case code == http.StatusTooManyRequests || code >= 500:
			last = errorf(502, "Modrinth 暂时不可用（HTTP %d），稍后再试", code)
		case code != http.StatusOK:
			return errorf(502, "Modrinth 返回了 HTTP %d", code)
		default:
			if err := json.Unmarshal(b, out); err != nil {
				return errorf(502, "Modrinth 的回复看不懂：%v", err)
			}
			return nil
		}
		if retried {
			return last
		}
		retried = true
		select { // 5xx、网络错误多半一会儿就好：等一下再试，别马上又撞上
		case <-ctx.Done():
			return ctxErr(ctx)
		case <-time.After(retryWait):
		}
	}
}

// ctxErr 调用方的 ctx 结束了：取消（比如任务被停）原样返回，不算 Modrinth 的问题；
// 到时间了（操作自己给的时限）是 Modrinth 太慢，报 502。
func ctxErr(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	return errorf(502, "连不上 Modrinth：等了太久没有回应")
}

// retryWait 重试前等多久（测试里改短）。
var retryWait = 1500 * time.Millisecond

// ProjectPageURL 用 Modrinth 返回的项目类型和 slug 拼官方项目页。
// 类型或 slug 缺失、不是 Modrinth 认的那几种、slug 里有别的字符时返回空串，不拿标题或别的字段现编。
func ProjectPageURL(projectType, slug string) string {
	switch projectType {
	case "mod", "plugin", "datapack", "shader", "resourcepack", "modpack":
	default:
		return ""
	}
	if !validID(slug) {
		return ""
	}
	return "https://modrinth.com/" + projectType + "/" + slug
}

// validID 能不能拼进接口路径：项目 ID、slug、版本 ID 都只有字母数字和 - _ .，不会是 . 或 ..。
func validID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 100 {
		return false
	}
	return !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
	})
}

func (s *Service) roundTrip(ctx context.Context, method, u, host string, body []byte) (int, time.Duration, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, 0, nil, err
	}
	req.Header.Set("User-Agent", dl.UA)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	sentAt := s.now()
	resp, err := dl.Client.Do(req)
	if err != nil {
		return 0, 0, nil, err
	}
	defer resp.Body.Close()
	wait := s.observe(host, resp.Header, resp.StatusCode, sentAt)
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return resp.StatusCode, wait, b, err
}

func jsonList(ss []string) string {
	b, _ := json.Marshal(ss)
	return string(b)
}

// ProjectsPerRequest 是一次 /projects 查询能核对的项目数，待装清单据此分配总时限。
const ProjectsPerRequest = 100

// projects 批量查项目（每次最多 100 个）。查不到的不在结果里。查到过的记几分钟（按 ID 和 slug，见 cache.go），只问没记着的。
func (s *Service) projects(ctx context.Context, ids []string) (projectSet, error) {
	var out projectSet
	var need []string
	for _, id := range ids {
		if !isFresh(ctx) {
			if v, ok := s.cacheGet(projectKeyID(id)); ok {
				out = append(out, v.(mrProject))
				continue
			}
			if v, ok := s.cacheGet(projectKeySlug(id)); ok {
				out = append(out, v.(mrProject))
				continue
			}
		}
		if !slices.Contains(need, id) {
			need = append(need, id)
		}
	}
	for len(need) > 0 {
		n := min(len(need), ProjectsPerRequest)
		var ps []mrProject
		if err := getJSON(ctx, s, "/projects", url.Values{"ids": {jsonList(need[:n])}}, &ps); err != nil {
			return nil, err
		}
		for _, p := range ps {
			s.cachePut(projectKeyID(p.ID), p)
			if p.Slug != "" {
				s.cachePut(projectKeySlug(p.Slug), p)
			}
		}
		out = append(out, ps...)
		need = need[n:]
	}
	return out, nil
}

// PageSize 搜索一页几条；MaxOffset 最多从第几条开始取（第 5 页）：热门清单往后翻到这里为止，再往后的该用关键词找了。
const (
	PageSize  = 20
	MaxOffset = 80
)

// 类别筛选的白名单（Modrinth 的 category slug，2026-11 对照 /v2/tag/category 核对过：Modrinth 上插件和模组共用 mod 这一套类别）。
// 界面上的筛选片按这个顺序排；别的 slug 一律不认，不拿调用方给的字符串去拼 facets。
var (
	modCategories    = []string{"optimization", "utility", "management", "worldgen", "adventure", "technology", "magic", "mobs", "equipment", "storage", "library"}
	pluginCategories = []string{"management", "utility", "optimization", "economy", "social", "minigame", "game-mechanics", "worldgen", "library"}
)

// Categories 这种项目类型（mod / plugin）能按哪些类别筛。
func Categories(rtype string) []string {
	if rtype == "plugin" {
		return slices.Clone(pluginCategories)
	}
	return slices.Clone(modCategories)
}

// AllCategories 两种类型的类别合在一起（去重），给参数说明用。
func AllCategories() []string {
	out := slices.Clone(modCategories)
	for _, c := range pluginCategories {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// SearchQuery 一次搜索。Q 留空就是「最热门的」：结果始终按下载量排。
type SearchQuery struct {
	Q        string
	Type     string   // mod / plugin
	Loaders  []string // Modrinth 的加载器
	MC       string   // 空串不按版本过滤（插件兼容面广，现有的资源页也不卡版本）
	Category string   // 空串不按类别筛；否则必须在 Categories(Type) 里
	Offset   int      // 从第几条开始，0 到 MaxOffset；按 PageSize 对齐（Modrinth 自己也是按页取的）
	ClientOK bool     // 只在客户端用的模组也列出来（工具箱给客户端挑模组时用；装进服务器的清单不要）
	Dep      bool     // Q 是缺的前置（模组 ID、插件名或文件名）：第一页里没有同名的也要说明（见 lookup.go）
}

// SearchResult 一页结果。Hits 最多 PageSize 条（关键词对上的项目不在第一页、另外排上去时多一条），不会是 nil。
type SearchResult struct {
	Hits   []Hit  `json:"hits"`
	Offset int    `json:"offset"`          // 这一页实际从第几条开始
	Total  int    `json:"total"`           // Modrinth 上一共有多少条符合
	More   bool   `json:"more"`            // 还能不能往后翻（没到头，也没到 MaxOffset）
	Exact  *Exact `json:"exact,omitempty"` // 关键词就是某个项目时（见 lookup.go）
	Note   *Note  `json:"note,omitempty"`  // 要说明的时候才有：对上的项目没列出来，或者搜不到
}

// Search 在 Modrinth 搜索，按下载量排序，一页 PageSize 条。只在客户端用的模组不列出来：装到服务器上没用
// （让 Modrinth 那边就筛掉，这样每页条数是齐的、翻页不会重复或漏；回来以后再筛一遍兜底）。
// 带关键词时模组 ID、文件名也搜得到，关键词对上的项目排第一个，没列出来时说明原因（见 lookup.go）。
func (s *Service) Search(ctx context.Context, q SearchQuery) (*SearchResult, error) {
	if q.Category != "" && !slices.Contains(Categories(q.Type), q.Category) {
		return nil, errorf(400, "没有「%s」这个类别", q.Category)
	}
	offset := min(max(q.Offset, 0), MaxOffset) / PageSize * PageSize
	loaderFacet := make([]string, 0, len(q.Loaders))
	for _, l := range q.Loaders {
		loaderFacet = append(loaderFacet, "categories:"+l)
	}
	facets := []any{[]string{"project_type:" + q.Type}, loaderFacet}
	if q.MC != "" {
		facets = append(facets, []string{"versions:" + q.MC})
	}
	if q.Type == "mod" && !q.ClientOK {
		facets = append(facets, []string{"server_side!=unsupported"})
	}
	if q.Category != "" {
		facets = append(facets, []string{"categories:" + q.Category})
	}
	text, look := q.Q, false
	var name parsedName
	var cands []string
	var aliased map[string]bool
	if strings.TrimSpace(q.Q) != "" {
		name = parseName(q.Q)
		text = name.text
		look = offset == 0 && q.Category == ""
		if look {
			cands, aliased = slugCandidates(name)
		}
	}
	// 推出来的 slug 和全文搜索同时问：多等的只是两个请求里慢的那个
	var ps projectSet
	done := make(chan struct{})
	go func() {
		defer close(done)
		if len(cands) > 0 {
			if got, err := s.projects(ctx, cands); err == nil {
				ps = got
			}
		}
	}()
	raw, total, err := s.searchRaw(ctx, text, facets, offset, PageSize)
	<-done
	if err != nil {
		return nil, err
	}
	hits := s.keepHits(raw, q)
	if len(hits) > PageSize {
		hits = hits[:PageSize]
	}
	res := &SearchResult{Hits: hits, Offset: offset, Total: total,
		More: len(raw) > 0 && offset+PageSize < total && offset < MaxOffset}
	if look {
		s.lookup(ctx, q, name, facets, cands, aliased, ps, res)
	}
	return res, nil
}

// searchRaw 问一次 Modrinth 的 /search（按下载量排），原样返回这一页和一共多少条。facets 为空不带筛选。
func (s *Service) searchRaw(ctx context.Context, text string, facets []any, offset, limit int) ([]Hit, int, error) {
	v := url.Values{"query": {text}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}, "index": {"downloads"}}
	if len(facets) > 0 {
		fb, _ := json.Marshal(facets)
		v.Set("facets", string(fb))
	}
	var resp struct {
		Hits      []Hit `json:"hits"`
		TotalHits int   `json:"total_hits"`
	}
	if err := getJSON(ctx, s, "/search", v, &resp); err != nil {
		return nil, 0, err
	}
	return resp.Hits, resp.TotalHits, nil
}

// keepHits 回来以后再筛一遍只在客户端用的模组（兜底），补上项目页地址、拿掉 server_side。返回新的切片，不会是 nil。
func (s *Service) keepHits(raw []Hit, q SearchQuery) []Hit {
	hits := slices.DeleteFunc(slices.Clone(raw), func(h Hit) bool { return q.Type == "mod" && !q.ClientOK && h.ServerSide == "unsupported" })
	for i := range hits {
		hits[i].ProjectURL = ProjectPageURL(hits[i].ProjectType, hits[i].Slug)
		hits[i].ServerSide = ""
	}
	if hits == nil {
		hits = []Hit{}
	}
	return hits
}

// versions 一个项目在这些加载器（和 MC 版本）下的全部版本。记几分钟（见 cache.go）；几处同时问同一个项目时只发一个请求。
func (s *Service) versions(ctx context.Context, project string, loaders []string, mc string) ([]mrVersion, error) {
	if !validID(project) {
		return nil, errorf(404, "项目 ID「%s」不对", project)
	}
	v, err := s.cached(ctx, versionsKey(project, loaders, mc), func() (any, error) {
		q := url.Values{"loaders": {jsonList(loaders)}}
		if mc != "" {
			q.Set("game_versions", jsonList([]string{mc}))
		}
		var vs []mrVersion
		err := getJSON(ctx, s, "/project/"+url.PathEscape(project)+"/version", q, &vs)
		return vs, err
	})
	if err != nil {
		return nil, err
	}
	return slices.Clone(v.([]mrVersion)), nil
}

// version 查单个版本（依赖只写了版本 ID 时用）。记几分钟。
func (s *Service) version(ctx context.Context, id string) (mrVersion, error) {
	if !validID(id) {
		return mrVersion{}, errorf(404, "版本 ID「%s」不对", id)
	}
	v, err := s.cached(ctx, versionKey(id), func() (any, error) {
		var v mrVersion
		err := getJSON(ctx, s, "/version/"+url.PathEscape(id), nil, &v)
		return v, err
	})
	if err != nil {
		return mrVersion{}, err
	}
	return v.(mrVersion), nil
}

// versionsBatch 一次查几个版本（/versions?ids=[…]，每次最多 100 个），查到的记进缓存，返回版本 ID → 版本。
// 查不到的不在结果里；出错时返回错误，调用方退回一个一个查（version）。
func (s *Service) versionsBatch(ctx context.Context, ids []string) (map[string]mrVersion, error) {
	out := map[string]mrVersion{}
	var need []string
	for _, id := range ids {
		if !validID(id) || slices.Contains(need, id) {
			continue
		}
		if !isFresh(ctx) {
			if v, ok := s.cacheGet(versionKey(id)); ok {
				out[id] = v.(mrVersion)
				continue
			}
		}
		need = append(need, id)
	}
	for len(need) > 0 {
		n := min(len(need), 100)
		var vs []mrVersion
		if err := getJSON(ctx, s, "/versions", url.Values{"ids": {jsonList(need[:n])}}, &vs); err != nil {
			return out, err
		}
		for _, v := range vs {
			if v.ID != "" {
				s.cachePut(versionKey(v.ID), v)
				out[v.ID] = v
			}
		}
		need = need[n:]
	}
	return out, nil
}

// versionFiles 按 SHA-1 查文件属于哪个版本（Modrinth 上没有的不在结果里）。每次最多问 100 个；查过的（连查不到的）记几分钟。
func (s *Service) versionFiles(ctx context.Context, sha1s []string) (map[string]mrVersion, error) {
	out := map[string]mrVersion{}
	var need []string
	for _, h := range sha1s {
		h = strings.ToLower(h)
		if h == "" || slices.Contains(need, h) {
			continue
		}
		if !isFresh(ctx) {
			if v, ok := s.cacheGet(hashKey(h)); ok {
				if hit := v.(hashHit); hit.ok {
					out[h] = hit.v
				}
				continue
			}
		}
		need = append(need, h)
	}
	for len(need) > 0 {
		n := min(len(need), 100)
		part := map[string]mrVersion{}
		if err := postJSON(ctx, s, "/version_files", map[string]any{"hashes": need[:n], "algorithm": "sha1"}, &part); err != nil {
			return nil, err
		}
		got := map[string]mrVersion{}
		for k, v := range part {
			got[strings.ToLower(k)] = v
		}
		for _, h := range need[:n] {
			v, ok := got[h]
			s.cachePut(hashKey(h), hashHit{v: v, ok: ok})
			if ok {
				out[h] = v
			}
		}
		need = need[n:]
	}
	return out, nil
}

// SHA1Match 按文件 SHA-1 在 Modrinth 查到的版本、下载文件与项目客户端/服务端兼容性信息。
type SHA1Match struct {
	ProjectID     string
	Slug          string
	Title         string
	ServerSide    string
	ClientSide    string
	VersionID     string
	VersionNumber string
	FileName      string
	URL           string
	SHA1          string
	SHA512        string
	Size          int64
}

// LookupSHA1 批量按 SHA-1 查询 Modrinth 版本与项目详情（供整合包导出等只读功能复用现有客户端与重试逻辑）。
func (s *Service) LookupSHA1(ctx context.Context, sha1s []string) (map[string]SHA1Match, error) {
	out := map[string]SHA1Match{}
	uniq := make([]string, 0, len(sha1s))
	seen := make(map[string]bool, len(sha1s))
	for _, h := range sha1s {
		h = strings.ToLower(strings.TrimSpace(h))
		if len(h) != 40 || seen[h] {
			continue
		}
		seen[h] = true
		uniq = append(uniq, h)
	}
	if len(uniq) == 0 {
		return out, nil
	}
	vers := map[string]mrVersion{}
	for len(uniq) > 0 {
		n := min(len(uniq), 100)
		part, err := s.versionFiles(ctx, uniq[:n])
		if err != nil {
			return nil, err
		}
		for k, v := range part {
			vers[strings.ToLower(k)] = v
		}
		uniq = uniq[n:]
	}
	if len(vers) == 0 {
		return out, nil
	}
	var pids []string
	pidSeen := map[string]bool{}
	for _, v := range vers {
		if v.ProjectID != "" && !pidSeen[v.ProjectID] {
			pidSeen[v.ProjectID] = true
			pids = append(pids, v.ProjectID)
		}
	}
	ps, err := s.projects(ctx, pids)
	if err != nil {
		return nil, err
	}
	for h, v := range vers {
		if len(v.Files) == 0 {
			continue
		}
		mf := primaryFile(v)
		for _, f := range v.Files {
			if strings.EqualFold(f.Hashes.SHA1, h) {
				mf = f
				break
			}
		}
		m := SHA1Match{
			ProjectID:     v.ProjectID,
			VersionID:     v.ID,
			VersionNumber: v.VersionNumber,
			FileName:      mf.Filename,
			URL:           app.CanonicalModrinthCDN(mf.URL),
			SHA1:          strings.ToLower(mf.Hashes.SHA1),
			SHA512:        strings.ToLower(mf.Hashes.SHA512),
			Size:          mf.Size,
		}
		if p, ok := ps.find(v.ProjectID); ok {
			m.Slug = p.Slug
			m.Title = p.Title
			m.ServerSide = p.ServerSide
			m.ClientSide = p.ClientSide
		}
		out[h] = m
	}
	return out, nil
}

// compatible 版本能不能用在这些加载器、这个 MC 版本上（mc 空串不看版本），且有文件。
func compatible(v mrVersion, loaders []string, mc string) bool {
	if len(v.Files) == 0 || !slices.ContainsFunc(v.Loaders, func(l string) bool { return slices.Contains(loaders, l) }) {
		return false
	}
	return mc == "" || slices.Contains(v.GameVersions, mc)
}

// pickVersion 挑要装的版本：加载器、MC 版本对得上、有文件；正式版优先，同一种里取发布最晚的（同 musicshare 的 pickSVC）。
func pickVersion(vs []mrVersion, loaders []string, mc string) (mrVersion, bool) {
	rank := func(t string) int {
		switch t {
		case "release":
			return 0
		case "beta":
			return 1
		}
		return 2
	}
	var best *mrVersion
	var bestAt time.Time
	for i := range vs {
		v := &vs[i]
		if !compatible(*v, loaders, mc) {
			continue
		}
		at, _ := time.Parse(time.RFC3339, v.DatePublished)
		if best == nil || rank(v.VersionType) < rank(best.VersionType) ||
			(rank(v.VersionType) == rank(best.VersionType) && at.After(bestAt)) {
			best, bestAt = v, at
		}
	}
	if best == nil {
		return mrVersion{}, false
	}
	return *best, true
}

// primaryFile 版本的主文件；没标主文件的取第一个。
func primaryFile(v mrVersion) mrFile {
	for _, f := range v.Files {
		if f.Primary {
			return f
		}
	}
	return v.Files[0]
}

// describe 「fabric 1.20.1」这样的说法，报「没有能用的版本」时用。
func describe(loaders []string, mc string) string {
	s := strings.Join(loaders, "/")
	if mc != "" {
		s += " " + mc
	}
	return s
}
