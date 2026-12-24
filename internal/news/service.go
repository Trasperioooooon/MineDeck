package news

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
)

// URLs 内容从哪取，按先后试。GitHub 那一份给连不上官网的海外机器兜底，和官网那一份是同一个文件。
var URLs = []string{
	"https://minedeck.cn/data/news.json",
	"https://raw.githubusercontent.com/" + app.DefaultUpdateRepo + "/main/website/news/feed.json",
}

const (
	// maxAge 缓存超过这么久才自动去取（程序启动后、打开资讯页时）。
	maxAge = 6 * time.Hour
	// minGap 取成功以后这么久之内，点「刷新」也不再取；自动去取失败以后隔这么久再自动试。点「重试」不受它限制。
	minGap = 10 * time.Minute
)

// tryTimeout 一个地址从连接到下完最多多久。做成变量是为了测试能调小。
var tryTimeout = 10 * time.Second

// Options 建服务要用到的。
type Options struct {
	Dir     string           // 缓存放在哪个文件夹
	Version string           // 程序版本，比条目的 minVersion 用
	Ready   func() bool      // 现在能不能联网取、往程序目录写（第一次运行、还没同意协议时不能）；nil 当作能
	URLs    []string         // 空 = URLs
	Client  *http.Client     // 空 = dl.Client
	Now     func() time.Time // 空 = time.Now
}

// Service 取资讯、存缓存。并发安全。
type Service struct {
	o Options

	mu     sync.Mutex
	loaded bool // 读过本机缓存了
	items  []Item
	saved  saved
	failed error     // 最近一次没取到的原因；取到了是 nil
	tried  time.Time // 最近一次取完（不管成没成）的时刻。只在内存里：重开程序多半是网络恢复了，可以马上再试
	run    *round    // 正在取的那一轮
}

// saved 存在本机的那一份：取到的原文，和它是从哪取的、什么时候确认过是最新的。存原文不存校验完的结果，
// 读回来按现在的程序再校验一遍：文件可能被改过，程序升级以后能显示的条目也会变。
type saved struct {
	V       int             `json:"v"`
	Checked time.Time       `json:"checkedAt"`
	Source  string          `json:"source"`
	ETag    string          `json:"etag,omitempty"` // Source 那个地址给的，只能拿去问同一个地址
	Feed    json.RawMessage `json:"feed"`
}

const savedVersion = 1

type round struct{ done chan struct{} }

// State 给界面看的样子。
type State struct {
	Items    []Item `json:"items"`             // 没有内容时是空数组
	Checked  string `json:"checkedAt"`         // 上一次取到（包括内容没有变化）的时刻，从没取到过是空串
	Fetching bool   `json:"fetching"`          // 正在取。带 wait 再问一次可以等到这一轮的结果
	Failed   string `json:"failed,omitempty"`  // 最近一次没取到的原因。Items 不空时显示的是本机缓存
	Offline  bool   `json:"offline,omitempty"` // 没取到是因为每个地址都连不上（不是连上了但内容不能用）
}

// New 建服务。不联网、不读盘。
func New(o Options) *Service {
	if len(o.URLs) == 0 {
		o.URLs = URLs
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Start 程序启动后在后台取一次，缓存没过期就不取。
func (s *Service) Start() { s.begin(false) }

// Get 现在的内容。缓存过期了就顺带在后台取，不等它；wait 时等正在取的那一轮结束再返回。
func (s *Service) Get(ctx context.Context, wait bool) State {
	r := s.begin(false)
	if wait {
		r.wait(ctx)
	}
	return s.state()
}

// Refresh 人点了「刷新」「重试」：马上取，等到结果再返回。刚取成功过的不重复取。
func (s *Service) Refresh(ctx context.Context) State {
	s.begin(true).wait(ctx)
	return s.state()
}

// Items 手上有的全部条目，不去取。返回的切片别改。还不能联网时当作没有：拿它去问 Modrinth 的地方不用再各查一遍。
func (s *Service) Items() []Item {
	if !s.ready() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.items
}

func (s *Service) ready() bool { return s.o.Ready == nil || s.o.Ready() }

func (s *Service) state() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	st := State{Items: s.items, Fetching: s.run != nil}
	if st.Items == nil {
		st.Items = []Item{}
	}
	if !s.saved.Checked.IsZero() {
		st.Checked = s.saved.Checked.Format(time.RFC3339)
	}
	if s.failed != nil && s.run == nil {
		st.Failed = s.failed.Error()
		var f *fetchError
		st.Offline = errors.As(s.failed, &f) && f.offline
	}
	return st
}

// wait 等这一轮结束，或者等的人先走了。
func (r *round) wait(ctx context.Context) {
	if r == nil {
		return
	}
	select {
	case <-r.done:
	case <-ctx.Done():
	}
}

// begin 该取就在后台起一轮，返回正在取的那一轮（没有是 nil）。同时只有一轮；它不跟着哪个请求走，
// 发起的页面离开了照样取完存下。
func (s *Service) begin(force bool) *round {
	if !s.ready() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.run != nil {
		return s.run
	}
	if !s.dueLocked(force) {
		return nil
	}
	r := &round{done: make(chan struct{})}
	s.run = r
	go s.fetch(r, s.saved)
	return r
}

func (s *Service) dueLocked(force bool) bool {
	now := s.o.Now()
	// 时刻比现在还晚（电脑的时间往回调过）的不作数
	within := func(at time.Time, d time.Duration) bool { return !at.IsZero() && !at.After(now) && now.Sub(at) < d }
	if force {
		return s.failed != nil || !within(s.saved.Checked, minGap)
	}
	return !within(s.saved.Checked, maxAge) && !within(s.tried, minGap)
}

// fetch 取一轮：取到了换上新内容并存下，没取到留着原来的。
func (s *Service) fetch(r *round, prev saved) {
	got, items, err := s.fetchAny(prev)
	if err == nil {
		if werr := s.save(got); werr != nil { // 存不下不影响这一次显示，下次打开程序重新取
			log.Printf("资讯的缓存没存上：%v", werr)
		}
	}
	s.mu.Lock()
	if err == nil {
		s.saved = got
		if items != nil {
			s.items = items
		}
	}
	s.failed, s.tried, s.run = err, s.o.Now(), nil
	s.mu.Unlock()
	close(r.done)
}

// fetchAny 依次试各个地址，第一份合格的就用。items 为 nil 表示内容没有变化。
func (s *Service) fetchAny(prev saved) (got saved, items []Item, err error) {
	fail := &fetchError{offline: true}
	for _, u := range s.o.URLs {
		etag := ""
		if u == prev.Source {
			etag = prev.ETag
		}
		raw, tag, err := s.download(u, etag)
		if errors.Is(err, errSame) {
			prev.Checked = s.o.Now()
			return prev, nil, nil
		}
		if err == nil {
			var items []Item
			if items, err = Parse(raw, s.o.Version); err == nil {
				return saved{V: savedVersion, Checked: s.o.Now(), Source: u, ETag: tag, Feed: raw}, items, nil
			}
		}
		fail.add(u, err)
	}
	return saved{}, nil, fail
}

// errSame 服务器说内容和上次一样（304）。
var errSame = errors.New("内容没有变化")

// download 取一个地址。dl 包里现成的取小文件不带 ETag、上限 64 MB，这里两样都要，所以自己发请求；
// 客户端和跳转的规矩（只跟 https、不跟带账号的）仍用它的。
func (s *Service) download(u, etag string) (body []byte, tag string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), tryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", dl.UA)
	req.Header.Set("Accept", "application/json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	base := s.o.Client
	if base == nil {
		base = dl.Client
	}
	c := *base
	c.CheckRedirect = dl.HTTPSRedirect
	resp, err := c.Do(req)
	if err != nil {
		return nil, "", &connError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && etag != "" {
		return nil, "", errSame
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxFeed+1)) // 多读一个字节：超没超上限由 Parse 看
	if err != nil {
		return nil, "", &connError{err}
	}
	return body, resp.Header.Get("ETag"), nil
}

// connError 没连上，或者传到一半断了。
type connError struct{ err error }

func (e *connError) Error() string { return e.err.Error() }
func (e *connError) Unwrap() error { return e.err }

// fetchError 每个地址都没取到。offline：全都是连不上，没有一个回了话。
type fetchError struct {
	msgs    []string
	offline bool
}

func (f *fetchError) add(u string, err error) {
	host := u
	if p, perr := url.Parse(u); perr == nil && p.Host != "" {
		host = p.Host
	}
	f.msgs = append(f.msgs, host+"："+err.Error())
	var c *connError
	f.offline = f.offline && errors.As(err, &c)
}

func (f *fetchError) Error() string { return strings.Join(f.msgs, "；") }

// ---------- 本机缓存 ----------

func (s *Service) path() string { return filepath.Join(s.o.Dir, "cache.json") }

// loadLocked 第一次用到时读回本机那一份。读不出来、内容不合格都当作没有缓存：它随时能重新取。
func (s *Service) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	f, err := os.Open(s.path())
	if err != nil {
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFeed+4<<10)) // 原文之外只有几个短字段
	if err != nil {
		return
	}
	var c saved
	if json.Unmarshal(b, &c) != nil || c.V != savedVersion {
		return
	}
	items, err := Parse(c.Feed, s.o.Version)
	if err != nil {
		return
	}
	s.saved, s.items = c, items
}

func (s *Service) save(c saved) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // 不把 < > & 写成 \u003c 这种：原文会变长，读回来可能超过上限
	if err := enc.Encode(c); err != nil {
		return err
	}
	if err := os.MkdirAll(s.o.Dir, 0o755); err != nil {
		return err
	}
	return atomicfile.Write(s.path(), b.Bytes(), 0o644)
}
