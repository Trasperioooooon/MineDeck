package frpacct

// OpenFrp 远程授权（api.markdown「方式二：Access 密钥协商登录」、README「Remote Login 远程安全登录」）：
// MineDeck 临时生成一对 Curve25519 密钥，把公钥交给 requestLogin，拿回授权地址交给系统浏览器；用户在官方控制台上点同意以后，
// 轮询 pollLogin 拿到用 NaCl box（Curve25519XSalsa20Poly1305）加密的 Authorization，用私钥和响应头里服务器的公钥解开。
// 密文的排列（前 24 字节是 nonce）照文档点名引用的 cloudflared token/encrypt.go。MineDeck 不经手账号和密码。

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/nacl/box"

	"minedeck/internal/msg"
)

// authRequest 一次在等的授权。同一时间最多一个（account.pending）。
type authRequest struct {
	cancel context.CancelFunc
	until  time.Time
}

// AuthStart 发起授权的结果：authorizationUrl 交给系统浏览器打开（只回给本机的调用方，不写进操作记录和日志）。
type AuthStart struct {
	AuthorizationURL string `json:"authorizationUrl"`
	ExpiresAt        string `json:"expiresAt"`
}

var reRequestUUID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// AuthorizeOpenFrp 发起 OpenFrp 远程授权，后台每 pollEvery 轮询一次、最多等 authTimeout。
// 已经连着时回 409（要换账户先断开）；还在等上一次时，上一次作废、重新发起。
func (s *Service) AuthorizeOpenFrp(ctx context.Context) (*AuthStart, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errClosed
	}
	a := s.acct[OpenFrp]
	if v, _, _ := s.currentLocked(OpenFrp); v != "" && a.pending == nil {
		s.mu.Unlock()
		return nil, messageError(409, msg.New("network.open.pending", nil, "OpenFrp 账户已连接，要换账户请先断开"), nil)
	}
	if a.pending != nil {
		a.pending.cancel()
		a.pending = nil
	}
	a.gen++ // 之前那次（包括还没装上的）一律作废
	gen := a.gen
	a.setLast("", nil)
	s.mu.Unlock()

	pub, priv, err := s.hooks.newAuthKey()
	if err != nil {
		return nil, messageError(500, msg.New("network.open.generate", nil, "生成授权用的临时密钥失败"), err)
	}
	handed := false // 私钥交给了轮询（由它用完清零）；没交出去就返回的路，返回前清零
	defer func() {
		if !handed {
			clear(priv[:])
		}
	}()
	r, err := s.send(ctx, OpenFrp, http.MethodPost, openfrpAccess+"requestLogin", nil,
		map[string]string{"public_key": base64.URLEncoding.EncodeToString(pub[:])})
	if err != nil {
		return nil, err
	}
	var rep struct {
		Code flexInt `json:"code"`
		Msg  string  `json:"msg"`
		Data struct {
			URL  string `json:"authorization_url"`
			UUID string `json:"request_uuid"`
		} `json:"data"`
	}
	if json.Unmarshal(r.body, &rep) != nil {
		return nil, platformBroken(OpenFrp, r.status)
	}
	if r.status != http.StatusOK || (rep.Code != 0 && rep.Code != 200) {
		if r.status >= 500 {
			return nil, platformBroken(OpenFrp, r.status)
		}
		return nil, platformRejected(OpenFrp, rep.Msg, s.secretsOf(cred{provider: OpenFrp})...)
	}
	if !reRequestUUID.MatchString(rep.Data.UUID) {
		return nil, messageError(502, msg.New("network.open.unavailable", nil, "OpenFrp 没有给出可用的授权编号"), nil).withHint(hintPlatformBadMsg)
	}
	authURL, err := officialURL(rep.Data.URL, pageDomains[OpenFrp])
	if err != nil {
		return nil, messageError(502, msg.New("network.open.start", nil, "OpenFrp 给的授权地址不是官方网址，没有打开"), nil).withHint(hintPlatformBadMsg)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	a = s.acct[OpenFrp]
	if s.closed || a.gen != gen { // 这期间被取消、断开，或者又发起了一次
		return nil, messageError(409, msg.New("network.open.expired", nil, "这次授权已被取消"), nil)
	}
	pctx, cancel := context.WithTimeout(context.Background(), s.authTimeout)
	req := &authRequest{cancel: cancel, until: s.now().Add(s.authTimeout)}
	a.pending = req
	s.polls.Add(1)
	handed = true
	go s.pollAuth(pctx, req, rep.Data.UUID, priv)
	return &AuthStart{AuthorizationURL: authURL.String(), ExpiresAt: req.until.Format(time.RFC3339)}, nil
}

// newAuthKey 生成授权用的临时 Curve25519 密钥对。
func newAuthKey() (pub, priv *[32]byte, err error) { return box.GenerateKey(rand.Reader) }

// CancelOpenFrpAuth 取消在等的授权：轮询停下，之后晚到的结果不存。没有在等的也照样作废正在发起的那一次。
func (s *Service) CancelOpenFrpAuth() PlatformStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.acct[OpenFrp]
	if a.pending != nil {
		a.pending.cancel()
		a.pending = nil
		a.gen++
	} else if v, _, _ := s.currentLocked(OpenFrp); v == "" {
		a.gen++ // 没连着：可能有一次正在发起（还在等 requestLogin），让它装不上
	}
	return s.statusLocked(OpenFrp)
}

// 轮询放慢到多久一次为止（平台回 429 时翻倍）。
const maxPollEvery = 30 * time.Second

// pollAuth 后台轮询，直到拿到结果、平台说不行、超时，或者被取消、程序退出。
func (s *Service) pollAuth(ctx context.Context, req *authRequest, uuid string, priv *[32]byte) {
	defer s.polls.Done()
	defer clear(priv[:])
	wait := s.pollEvery
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		// 到点和超时一起来时不再多发一次：两样同时就绪时 select 随便挑一个，所以这里按时间再看一次
		dl, _ := ctx.Deadline()
		if err := ctx.Err(); err != nil || !time.Now().Before(dl) {
			if !errors.Is(err, context.Canceled) {
				s.finishAuth(req, "", ReasonAuthTimeout, msg.New("network.open.timeout", nil, "授权已超时，请重新授权"))
			}
			return
		}
		auth, reason, msg, slow := s.pollOnce(ctx, uuid, priv)
		if auth != "" || reason != "" {
			s.finishAuth(req, auth, reason, msg)
			return
		}
		if slow {
			wait = min(wait*2, maxPollEvery)
		}
		s.hooks.pollWait(wait)
		t.Reset(wait)
	}
}

// pollOnce 轮询一次（GET pollLogin?request_uuid=…；README 写的放请求体，实测平台回「request_uuid参数不能为空」，见接口笔记）。
// 还在等（204）、连不上、平台 5xx 时四项都是零值；429 时 slow 为 true；拿到结果时 auth 不为空；
// 平台说不行（其余 4xx）或结果解不开时 reason 不为空，msg 是给人看的那一句。
func (s *Service) pollOnce(ctx context.Context, uuid string, priv *[32]byte) (auth, reason string, message *msg.Message, slow bool) {
	r, err := s.send(ctx, OpenFrp, http.MethodGet, openfrpAccess+"pollLogin?request_uuid="+url.QueryEscape(uuid), nil, nil)
	if err != nil {
		return "", "", nil, false
	}
	var rep struct {
		Code flexInt `json:"code"`
		Msg  string  `json:"msg"`
		Data struct {
			Data string `json:"authorization_data"`
		} `json:"data"`
	}
	parsed := r.status != http.StatusNoContent && json.Unmarshal(r.body, &rep) == nil
	// HTTP 200、体里的 code 却是 4xx（README 列了 400、404、429）：照 HTTP 4xx 处理
	status := r.status
	if status == http.StatusOK && parsed && rep.Code >= 400 && rep.Code < 500 {
		status = int(rep.Code)
	}
	switch {
	case status == http.StatusNoContent:
		return "", "", nil, false
	case status == http.StatusTooManyRequests:
		return "", "", nil, true
	case status >= 500:
		return "", "", nil, false
	}
	if status != http.StatusOK {
		text := msg.New("network.open.denied", nil, "OpenFrp 没有完成授权，请重新授权")
		if m, arg := platformDetail(rep.Msg, append(s.secretsOf(cred{provider: OpenFrp}), uuid)...); parsed && m != "" {
			text = msg.Sprintf("network.open.retry", msg.Args{"detail": arg}, "OpenFrp 没有完成授权：%s，请重新授权", m)
		}
		return "", ReasonAuthFailed, text, false
	}
	if !parsed || rep.Code == http.StatusNoContent || rep.Data.Data == "" {
		return "", "", nil, false // 200 却没有结果：当作还在等
	}
	a, err := openAuthData(rep.Data.Data, r.header.Get("X-Request-Public-Key"), priv)
	if err != nil {
		return "", ReasonAuthFailed, msg.New("network.open.invalid", nil, "OpenFrp 返回的授权结果解不开，请重新授权"), false
	}
	return a, "", nil, false
}

// finishAuth 一次授权有了结果。只有它还是那个在等的授权（没被取消、断开、重新发起，程序没在退出）才算数；
// 否则拿到的 Authorization 直接丢掉。
func (s *Service) finishAuth(req *authRequest, auth, reason string, message *msg.Message) {
	if auth != "" {
		s.hooks.beforeAuthSave()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.acct[OpenFrp]
	if s.closed || a.pending != req {
		return
	}
	a.pending = nil
	req.cancel()
	if auth == "" {
		a.setLast(reason, message)
		a.gen++
		return
	}
	if err := s.keys.Set(keyOpenFrp, auth); err != nil {
		a.setLast(ReasonAuthFailed, msg.New("network.open.done", nil, "授权已完成，但凭据没能保存到这台电脑，请重新授权"))
		a.gen++
		return
	}
	a.setLast("", nil)
	s.invalidateAccountLocked(OpenFrp)
}

// openAuthData 解开 authorization_data。密文和服务器公钥的 base64 写法文档没明说（示例里密文是标准的、公钥是 URL 安全的），
// 两种都认。解出来的要能放进请求头。
func openAuthData(data, serverPub string, priv *[32]byte) (string, error) {
	blob, err := decodeB64(data)
	if err != nil {
		return "", err
	}
	pk, err := decodeB64(serverPub)
	if err != nil || len(pk) != 32 {
		return "", msg.Errorf("network.open.publicKey", nil, "服务器公钥不对")
	}
	if len(blob) < 24+box.Overhead {
		return "", msg.Errorf("network.open.short", nil, "密文太短")
	}
	var nonce [24]byte
	var peer [32]byte
	copy(nonce[:], blob[:24])
	copy(peer[:], pk)
	out, ok := box.Open(nil, blob[24:], &nonce, &peer, priv)
	if !ok {
		return "", msg.Errorf("network.open.decrypt", nil, "解不开")
	}
	auth := strings.TrimSpace(string(out))
	clear(out)
	if !headerSafe(auth) {
		return "", msg.Errorf("network.open.content", nil, "解出来的不像凭据")
	}
	return auth, nil
}

func decodeB64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return nil, msg.Errorf("network.open.encoding", nil, "不是 base64")
}
