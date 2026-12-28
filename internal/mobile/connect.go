package mobile

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh"
)

type connection struct {
	Kind       string `json:"kind"`
	Address    string `json:"address"`
	Pin        string `json:"pin"`
	Password   string `json:"password"`
	Cleartext  bool   `json:"cleartext"`
	Keep       bool   `json:"keep"`
	Session    []byte `json:"session"`
	User       string `json:"user"`
	Port       int    `json:"port"`
	KeyData    []byte `json:"key"`
	Passphrase string `json:"passphrase"`
	LocalURL   string `json:"localURL"`
}

func connect(parent context.Context, p connection) (*client, reply) {
	ctx, cancel := context.WithTimeout(parent, 55*time.Second)
	defer cancel()
	switch p.Kind {
	case "lan", "https":
		return direct(ctx, p)
	case "ssh":
		return sshConnect(ctx, p)
	default:
		return nil, fail("invalid")
	}
}

// 域名解析结果可能随网络改变，明文登录和恢复都只接受私网 IP 字面量。
func origin(p connection) (cloudrelay.Target, reply) {
	raw := strings.TrimSuffix(strings.TrimSpace(p.Address), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme+"://"+u.Host != raw ||
		strings.HasSuffix(u.Host, ":") || strings.ContainsAny(raw, "%\\") {
		return cloudrelay.Target{}, fail("badAddress")
	}
	if u.Scheme == "http" {
		addr, err := netip.ParseAddr(u.Hostname())
		if err != nil || !addr.IsPrivate() || p.Kind != "lan" || p.Pin != "" || len(p.Session) > 0 && !p.Keep {
			return cloudrelay.Target{}, fail("insecure")
		}
		if !p.Cleartext {
			return cloudrelay.Target{}, fail("plainHTTP")
		}
	} else if u.Scheme != "https" {
		return cloudrelay.Target{}, fail("badAddress")
	}
	return cloudrelay.Target{BaseURL: raw, Fingerprint: p.Pin}, ok(nil)
}

func direct(ctx context.Context, p connection) (*client, reply) {
	target, result := origin(p)
	if !result.OK {
		return nil, result
	}
	return openDirect(ctx, target, p)
}

func openDirect(ctx context.Context, target cloudrelay.Target, p connection) (*client, reply) {
	// 同一个私网地址在新网络上可能属于别的设备。先无凭据探测，再导入会话。
	probe, err := cloudrelay.Probe(ctx, target)
	if err != nil {
		return nil, failure(err)
	}
	secure := strings.HasPrefix(target.BaseURL, "https://")
	if probe.HTTPS != secure {
		return nil, fail("notMineDeck")
	}
	var session *cloudrelay.Session
	if len(p.Session) > 0 {
		session, err = cloudrelay.ImportSession(target, p.Session)
		if err != nil {
			return nil, fail("expired")
		}
	} else {
		if p.Password == "" {
			return nil, fail("badPassword")
		}
		session, err = cloudrelay.Login(ctx, target, p.Password)
		if err != nil {
			return nil, failure(err)
		}
	}
	api, err := cloudrelay.OpenAPI(target, session)
	if err != nil {
		return nil, failure(err)
	}
	c := &client{api: api}
	var me struct {
		AuthMode string `json:"authMode"`
		Local    bool   `json:"local"`
		CSRF     string `json:"csrfToken"`
	}
	if result := c.json(ctx, http.MethodGet, "/api/auth/me", nil, &me); !result.OK {
		c.close()
		// 登录期间只向界面返回错误分类，避免展示对端回显的请求内容。
		result.Detail = ""
		return nil, result
	}
	if me.AuthMode != "session" || me.Local || me.CSRF == "" {
		c.close()
		return nil, fail("notMineDeck")
	}
	c.csrf = me.CSRF
	var saved []byte
	if p.Keep {
		saved, err = session.Export()
		if err != nil {
			c.close()
			return nil, failure(err)
		}
	}
	return c, ok(map[string]any{"session": saved})
}

func sshConnect(ctx context.Context, p connection) (*client, reply) {
	if p.Port < 1 || p.Port > 65535 || !validHost(p.Address) || strings.TrimSpace(p.User) == "" ||
		strings.ContainsAny(p.User, " \r\n\t\x00") || len(p.Session) > 0 {
		return nil, fail("badAddress")
	}
	cfg := cloudssh.Config{Host: p.Address, Port: p.Port, User: p.User, HostKey: p.Pin, Auth: "password"}
	if p.KeyData != nil {
		cfg.Auth = "key"
	} else if p.Password == "" {
		return nil, fail("sshAuth")
	}
	ssh, err := cloudssh.Dial(ctx, cfg, cloudssh.Secret{Password: p.Password, Passphrase: p.Passphrase, KeyData: p.KeyData})
	if err != nil {
		return nil, failure(err)
	}
	c := &client{ssh: ssh}
	var local cloudssh.LocalURL
	for attempt := 0; attempt < 2; attempt++ {
		if p.LocalURL != "" {
			local, err = cloudssh.ParseLocalURL(p.LocalURL)
		} else {
			local, err = ssh.ReadLocalURL(ctx)
		}
		if err != nil {
			break
		}
		err = ssh.Check(ctx, local)
		var rejected *cloudssh.TokenRejectedError
		if p.LocalURL != "" || !errors.As(err, &rejected) {
			break
		}
	}
	if err == nil {
		c.api, err = cloudrelay.OpenTunnelAPI(local.Scheme, local.Port, local.Token, ssh.DialLocal)
	}
	if err != nil {
		c.close()
		return nil, failure(err)
	}
	return c, ok(nil)
}

func validHost(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Zone() == ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// 仅向手机返回联机所需的信息，不桥接整份应用配置或穿透账户。
func (c *client) addresses(ctx context.Context) reply {
	var app struct {
		Headless bool     `json:"headless"`
		LAN      []string `json:"lanIps"`
		Config   struct {
			PublicHost string `json:"publicHost"`
		} `json:"config"`
	}
	r := c.json(ctx, http.MethodGet, "/api/app", nil, &app)
	if !r.OK {
		return r
	}
	var tunnels []struct {
		Online  bool   `json:"online"`
		Bound   string `json:"boundInstance"`
		Purpose string `json:"purpose"`
		Addr    string `json:"publicAddr"`
	}
	r = c.json(ctx, http.MethodGet, "/api/tunnels", nil, &tunnels)
	if !r.OK && r.Code != "forbidden" {
		return r
	}
	game := map[string]string{}
	for _, t := range tunnels {
		if t.Online && (t.Purpose == "" || t.Purpose == "game") && t.Bound != "" && t.Addr != "" && game[t.Bound] == "" {
			game[t.Bound] = t.Addr
		}
	}
	return ok(map[string]any{"publicHost": app.Config.PublicHost, "lanIps": app.LAN, "headless": app.Headless, "tunnels": game})
}
