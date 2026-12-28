package mobile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const responseLimit = 8 << 20

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\r\n\x00")
}

func (c *client) call(parent context.Context, r request) reply {
	timeout := 35 * time.Second
	if r.Op == "restart" || r.Op == "stop" {
		timeout = 75 * time.Second
	}
	if r.Op == "backup" {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var data json.RawMessage
	switch r.Op {
	case "instances":
		return c.json(ctx, http.MethodGet, "/api/instances", nil, &data)
	case "addresses":
		return c.addresses(ctx)
	case "logout":
		if c.ssh != nil {
			return ok(nil)
		}
		return c.json(ctx, http.MethodPost, "/api/logout", nil, nil)
	}
	if !validName(r.Server) {
		return fail("invalid")
	}
	base := "/api/instances/" + r.Server + "/"
	switch r.Op {
	case "players", "backups":
		return c.json(ctx, http.MethodGet, base+r.Op, nil, &data)
	case "start", "stop", "restart":
		return c.json(ctx, http.MethodPost, base+r.Op, nil, nil)
	case "command":
		if strings.TrimSpace(r.Value) == "" || len(r.Value) > 32767 || strings.ContainsAny(r.Value, "\r\n\x00") {
			return fail("invalid")
		}
		return c.json(ctx, http.MethodPost, base+"command", map[string]string{"cmd": r.Value}, nil)
	case "whitelist":
		return c.json(ctx, http.MethodPost, base+"players", map[string]string{"player": r.Value, "action": "whitelist-add"}, nil)
	case "backup":
		return c.json(ctx, http.MethodPost, base+"backups", map[string]string{"label": r.Value}, nil)
	}
	return fail("invalid")
}

func (c *client) json(ctx context.Context, method, path string, args map[string]string, dst any) reply {
	var data []byte
	if args != nil {
		data, _ = json.Marshal(args)
	}
	res, err := c.api.Request(ctx, method, path, data, c.csrf)
	if err != nil {
		if ctx.Err() == nil && c.lost() {
			return fail("expired")
		}
		return failure(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return fail("redirect")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, responseLimit+1))
	if err != nil {
		return failure(err)
	}
	if len(raw) > responseLimit {
		return fail("tooLarge")
	}
	var body struct {
		OK    *bool           `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
		Hint  string          `json:"hint"`
	}
	decode := json.Unmarshal(raw, &body)
	if res.StatusCode != http.StatusOK || body.OK != nil && !*body.OK {
		r := statusError(res)
		// 原文只发给详情框，登录及会话异常不转发任何响应文本。
		if r.Code == "failed" && decode == nil && body.OK != nil && !*body.OK {
			r.Detail = body.Error
			if body.Hint != "" {
				r.Detail = body.Hint
			}
			if len(r.Detail) > 4096 {
				r.Detail = strings.ToValidUTF8(r.Detail[:4096], "") + "…"
			}
		}
		return r
	}
	if decode != nil || body.OK == nil || !utf8.Valid(raw) {
		return fail("notMineDeck")
	}
	if dst != nil {
		if err := json.Unmarshal(body.Data, dst); err != nil {
			return fail("notMineDeck")
		}
	}
	return ok(dst)
}
