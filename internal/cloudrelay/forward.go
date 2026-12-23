package cloudrelay

import (
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// 按远端界面用到的头重建请求和响应。Cookie、Authorization、本机令牌、
// 代理头、连接选项及尾部字段都不会从浏览器带到远端。
func copyFields(dst, src http.Header, names ...string) {
	for _, name := range names {
		for _, value := range src.Values(name) {
			dst.Add(name, value)
		}
	}
}

func (r *Relay) forward(w http.ResponseWriter, in *http.Request) {
	u := *r.remote
	u.Path, u.RawPath = in.URL.Path, in.URL.RawPath
	u.RawQuery, u.ForceQuery = in.URL.RawQuery, in.URL.ForceQuery
	req := (&http.Request{
		Method: in.Method, URL: &u, Header: make(http.Header),
		Body: in.Body, ContentLength: in.ContentLength,
	}).WithContext(in.Context())
	copyFields(req.Header, in.Header,
		"Accept", "Accept-Language", "Content-Type", "Content-Encoding", "Content-Range",
		"Range", "If-Range", "If-Modified-Since", "If-Unmodified-Since", "If-None-Match", "If-Match",
		"Last-Event-ID", "User-Agent", "Sec-Fetch-Site", "X-CSRF-Token", "X-Draft-Client", "X-Draft-Seq")
	var generation uint64
	if r.session != nil {
		r.session.target.setOrigin(req)
		generation = r.session.addCookies(req, r.opts.OnUnauthorized)
	} else {
		req.Host = r.remote.Host
		req.Header.Set("Origin", r.remote.String())
		req.Header.Set("Referer", r.remote.String())
		req.Header.Set("X-Token", r.token)
	}

	// RoundTrip 只处理本次响应，绝不代浏览器跟随跳转。
	res, err := r.transport.RoundTrip(req)
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	// 响应体可能很久才结束，收齐响应头就处理会话变化。
	if r.session != nil {
		r.session.receive(generation, &u, res, r.opts.OnUnauthorized)
	} else if res.StatusCode == http.StatusUnauthorized && r.opts.OnUnauthorized != nil {
		r.unauthorized.Do(r.opts.OnUnauthorized)
	}

	h := w.Header()
	if locations := res.Header.Values("Location"); res.StatusCode >= 300 && res.StatusCode < 400 && len(locations) != 0 {
		location, ok := localLocation(&u, locations[0])
		if len(locations) != 1 || !ok {
			http.Error(w, "invalid upstream redirect", http.StatusBadGateway)
			return
		}
		h.Set("Location", location)
	}
	if res.StatusCode == http.StatusSwitchingProtocols {
		http.Error(w, "unsupported protocol switch", http.StatusBadGateway)
		return
	}
	copyFields(h, res.Header,
		"Content-Type", "Content-Encoding", "Content-Length", "Content-Disposition", "Content-Range",
		"Accept-Ranges", "ETag", "Last-Modified", "Retry-After", "X-Content-Type-Options")
	copyPolicies(h, res.Header, r.opts.ParentOrigin)
	w.WriteHeader(res.StatusCode)
	var dst io.Writer = w
	if typ, _, _ := mime.ParseMediaType(h.Get("Content-Type")); typ == "text/event-stream" {
		rc := http.NewResponseController(w)
		if err := rc.Flush(); err != nil {
			return
		}
		dst = eventWriter{w, rc}
	}
	if _, err := io.Copy(dst, res.Body); err != nil {
		// 已发出响应头，不能把截断的文件当成成功的响应。
		panic(http.ErrAbortHandler)
	}
}

type eventWriter struct {
	io.Writer
	controller *http.ResponseController
}

func (w eventWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err == nil {
		err = w.controller.Flush()
	}
	return n, err
}

func effectivePort(u *url.URL) int {
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		return n
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

func localLocation(base *url.URL, raw string) (string, bool) {
	// 浏览器可能会把反斜杠当作 /，把 // 开头的相对路径重新解释为另一个主机。
	if raw == "" || strings.ContainsAny(raw, "\\\t\r\n") {
		return "", false
	}
	u, err := base.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Scheme != base.Scheme ||
		!strings.EqualFold(u.Hostname(), base.Hostname()) || effectivePort(u) != effectivePort(base) {
		return "", false
	}
	path := u.RequestURI()
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return "", false
	}
	if u.Fragment != "" {
		path += "#" + u.EscapedFragment()
	}
	return path, true
}

// 一个头可含多个逗号分隔的策略，多个头也会同时生效。只替换 frame-ancestors，
// 没有这条指令时补一条独立策略，避免影响其他指令。
func copyPolicies(dst, src http.Header, parent string) {
	for _, name := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
		replaced := false
		dst.Del(name)
		for _, value := range src.Values(name) {
			policies := strings.Split(value, ",")
			for i, policy := range policies {
				directives := strings.Split(policy, ";")
				for j, directive := range directives {
					d := strings.TrimLeft(directive, " \t")
					if fields := strings.Fields(d); len(fields) > 0 && strings.EqualFold(fields[0], "frame-ancestors") {
						replaced = true
						directives[j] = directive[:len(directive)-len(d)] + "frame-ancestors " + parent
					}
				}
				policies[i] = strings.Join(directives, ";")
			}
			dst.Add(name, strings.Join(policies, ","))
		}
		if !replaced && name == "Content-Security-Policy" {
			dst.Add(name, "frame-ancestors "+parent)
		}
	}
}
