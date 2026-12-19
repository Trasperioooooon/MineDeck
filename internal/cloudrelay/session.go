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

	mu       sync.Mutex
	cookies  []http.Cookie
	notified bool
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
	u, err := s.target.validate(false)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpired(time.Now())
	if !s.apply(u, nil) {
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
	if !s.hasSession(u) {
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

func (s *Session) update(u *url.URL, cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.removeExpired(now)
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

func (s *Session) hasSession(u *url.URL) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpired(time.Now())
	return s.apply(u, nil)
}

func (s *Session) addCookies(req *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpired(time.Now())
	return s.apply(req.URL, req)
}

// 持锁调用。req 为空时只检查登录凭据。是否已登录按发出时的 Cookie 判断，
// 因为 401 本身可能同时清除会话。
func (s *Session) apply(u *url.URL, req *http.Request) bool {
	path := u.Path
	if path == "" {
		path = "/"
	}
	loggedIn := false
	for i := range s.cookies {
		c := &s.cookies[i]
		rest, match := strings.CutPrefix(path, c.Path)
		if !match || rest != "" && !strings.HasSuffix(c.Path, "/") && !strings.HasPrefix(rest, "/") {
			continue
		}
		if req != nil {
			req.AddCookie(c)
		}
		if (c.Name == "amh_session" || c.Name == "__Host-minedeck_session") && c.HttpOnly && c.Value != "" {
			loggedIn = true
		}
	}
	return loggedIn
}

func (s *Session) unauthorized(callback func()) {
	if callback == nil {
		return
	}
	s.mu.Lock()
	notify := !s.notified
	s.notified = true
	s.mu.Unlock()
	if notify {
		callback()
	}
}
