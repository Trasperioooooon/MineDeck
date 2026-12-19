package cloudrelay

import (
	"cmp"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Session 只服务于一个固定的源。可以在多个中转口间共享，不能复制。
type Session struct {
	target Target

	mu         sync.Mutex
	cookies    []http.Cookie
	generation uint64 // 只区分当前进程内在途的请求，快照只需保存 notified。
	notified   bool
}

// ErrNoSession 表示没有可恢复的登录会话（例如已注销或 Cookie 过期）。
var ErrNoSession = errors.New("没有可用的云服务器会话")

type snapshot struct {
	Version  int
	Target   Target
	Cookies  []http.Cookie
	Notified bool
}

// Export 返回明文凭据，只能交给受保护的存储。Max-Age 在收到时即转为绝对过期时间。
func (s *Session) Export() ([]byte, error) {
	if _, err := s.target.validate(false); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpired(time.Now())
	if s.sessionToken() == "" {
		return nil, ErrNoSession
	}
	return json.Marshal(snapshot{Version: 1, Target: s.target, Cookies: s.cookies, Notified: s.notified})
}

// ImportSession 不联网。只允许原地址、原指纹使用这份会话。
func ImportSession(t Target, data []byte) (*Session, error) {
	u, err := t.validate(false)
	if err != nil {
		return nil, err
	}
	var saved snapshot
	if json.Unmarshal(data, &saved) != nil || saved.Version != 1 || saved.Target != t {
		return nil, errors.New("云服务器会话格式或目标不匹配")
	}
	s := &Session{target: t, notified: saved.Notified}
	for _, c := range saved.Cookies {
		if c.MaxAge != 0 || !strings.HasPrefix(c.Path, "/") || !validCookie(u, &c) {
			return nil, errors.New("云服务器会话 Cookie 无效")
		}
	}
	s.cookies = saved.Cookies
	if !s.hasSession() {
		return nil, ErrNoSession
	}
	return s, nil
}

// 标准 cookiejar 取出时丢失 Path、Expires 等属性，无法原样持久化。
// 这里只接收同一个主机发来的 Cookie，也只发回这个主机。
func validCookie(u *url.URL, c *http.Cookie) bool {
	if c.Valid() != nil || c.Secure && u.Scheme != "https" {
		return false
	}
	if strings.HasPrefix(c.Name, "__Host-") && (!c.Secure || c.Path != "/" || c.Domain != "") {
		return false
	}
	if c.Domain == "" {
		return true
	}
	host := strings.ToLower(u.Hostname())
	domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
	return host == domain || net.ParseIP(host) == nil && strings.HasSuffix(host, "."+domain)
}

// 在首次登录构造 Session 时或持锁时调用。
func (s *Session) updateCookies(u *url.URL, cookies []*http.Cookie, now time.Time) {
	if len(cookies) == 0 {
		return
	}
	for _, incoming := range cookies {
		c := *incoming
		if !validCookie(u, &c) {
			continue
		}
		// RFC 6265 的默认路径是请求路径去掉最后一个 / 及其后面的部分。
		if !strings.HasPrefix(c.Path, "/") {
			c.Path = "/"
			if i := strings.LastIndexByte(u.Path, '/'); i > 0 {
				c.Path = u.Path[:i]
			}
		}
		c.Domain = strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		if strings.EqualFold(c.Domain, u.Hostname()) {
			c.Domain = ""
		}
		if c.MaxAge > 0 {
			// 防止超长 Max-Age 乘以 time.Second 时溢出。
			c.Expires = now.Add(time.Duration(min(int64(c.MaxAge), 1<<33)) * time.Second)
		}
		i := slices.IndexFunc(s.cookies, func(old http.Cookie) bool {
			return c.Name == old.Name && c.Domain == old.Domain && c.Path == old.Path
		})
		if c.MaxAge < 0 || expired(c, now) {
			if i >= 0 {
				s.cookies = slices.Delete(s.cookies, i, i+1)
			}
			continue
		}
		c.MaxAge, c.Raw, c.RawExpires, c.Unparsed = 0, "", "", nil
		if i >= 0 {
			s.cookies[i] = c
		} else {
			s.cookies = append(s.cookies, c)
		}
	}
	// 同名时先发更具体的路径，同路径保持创建顺序。
	slices.SortStableFunc(s.cookies, func(a, b http.Cookie) int { return cmp.Compare(len(b.Path), len(a.Path)) })
}

func expired(c http.Cookie, now time.Time) bool {
	return !c.Expires.IsZero() && !c.Expires.After(now)
}

func (s *Session) removeExpired(now time.Time) {
	s.cookies = slices.DeleteFunc(s.cookies, func(c http.Cookie) bool { return expired(c, now) })
}

func (s *Session) hasSession() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpired(time.Now())
	return s.sessionToken() != ""
}

// 登录、恢复和启动都要求根路径可用。局部路径下的同名 Cookie 不能维持会话。
func (s *Session) sessionToken() string {
	for i := range s.cookies {
		c := &s.cookies[i]
		if c.Path == "/" && c.HttpOnly && c.Value != "" && (c.Name == "amh_session" || c.Name == "__Host-minedeck_session") {
			return c.Value
		}
	}
	return ""
}

func (s *Session) addCookies(req *http.Request, callback func()) uint64 {
	s.mu.Lock()
	s.removeExpired(time.Now())
	path := req.URL.Path
	if path == "" {
		path = "/"
	}
	for i := range s.cookies {
		c := &s.cookies[i]
		rest, match := strings.CutPrefix(path, c.Path)
		if !match || rest != "" && !strings.HasSuffix(c.Path, "/") && !strings.HasPrefix(rest, "/") {
			continue
		}
		req.AddCookie(c)
	}
	// Start 已确认有会话。首次发现本机过期就通知，无需等上游响应。
	generation := s.generation
	notify := path != "/api/login" && s.sessionToken() == "" && s.markUnauthorized(callback)
	s.mu.Unlock()
	if notify {
		callback()
	}
	return generation
}

// 忽略重新登录前发出的请求带回的旧 Cookie 和 401。一次响应的所有
// Set-Cookie 一起生效，以免把先删再写的轮换误报成退出登录。
func (s *Session) receive(generation uint64, u *url.URL, res *http.Response, callback func()) {
	cookies := res.Cookies()
	s.mu.Lock()
	if generation != s.generation {
		s.mu.Unlock()
		return
	}
	now := time.Now()
	s.removeExpired(now)
	before := s.sessionToken()
	s.updateCookies(u, cookies, now)
	after := s.sessionToken()
	if res.StatusCode == http.StatusOK && after != "" && after != before {
		s.generation++
		s.notified = false
	}
	// 登录接口的 401 只表示本次密码错误。退出登录或踢掉自己则可能用 200 清 Cookie。
	lost := after == ""
	if res.StatusCode == http.StatusUnauthorized {
		lost = u.Path != "/api/login"
	}
	notify := lost && s.markUnauthorized(callback)
	s.mu.Unlock()
	if notify {
		callback()
	}
}

// 持锁登记，释放锁后再调用，允许回调重入 Export。
func (s *Session) markUnauthorized(callback func()) bool {
	if callback == nil || s.notified {
		return false
	}
	s.notified = true
	return true
}
