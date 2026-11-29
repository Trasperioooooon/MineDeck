package frpacct

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/errhint"
)

// Error 这个包报的错：Code 沿用 HTTP 状态码的含义（操作层原样用作响应码，见 ops.Error）。
// 原文 msg 是拼好的、遮蔽过的话；cause 只用来认网络错误这一类（errhint 给提示、errors.Is 认取消），它的原文不往外说。
type Error struct {
	Code   int
	msg    string
	hint   string
	reason string
	cause  error
	// uncertain 请求发出去了，但不知道平台那边做成了没有（连不上、超时、平台没有正常响应）
	uncertain bool
	// said 平台拒绝时说的那句话（已遮蔽、限长），新建隧道时靠它认出「端口被占」
	said string
}

func (e *Error) Error() string { return e.msg }
func (e *Error) Unwrap() error { return e.cause }

// Hint 界面报错正文接的那句话：有给定的用给定的，没有时按底层的网络错误补（超时、连不上……）。
func (e *Error) Hint() string {
	if e.hint != "" {
		return e.hint
	}
	if e.cause != nil {
		return errhint.FromError(e.cause)
	}
	return ""
}

// Reason 机器认的短代码（见 Reason*），没有时为空。
func (e *Error) Reason() string { return e.reason }

// ErrorFields 报错响应里多带的一项：有机器认的原因（凭据失效）时带上 reason。
func (e *Error) ErrorFields() map[string]any {
	if e.reason == "" {
		return nil
	}
	return map[string]any{"reason": e.reason}
}

func (e *Error) withReason(r string) *Error { e.reason = r; return e }

func newErr(code int, msg string, cause error) *Error {
	return &Error{Code: code, msg: msg, cause: cause}
}

func newErrHint(code int, msg, hint string, cause error) *Error {
	return &Error{Code: code, msg: msg, hint: hint, cause: cause}
}

// StatusCode 错误该用的状态码；不是这个包报的按 400。
func StatusCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	var op *OnPlatformError
	if errors.As(err, &op) {
		return op.Code
	}
	var pd *PartialDeleteError
	if errors.As(err, &pd) {
		return pd.Code
	}
	return 400
}

// 给界面的提示（errhint 的规矩：60 字以内，不带路径、网址和英文句子）。
const (
	hintReconnect       = "请在「设置 → 内网穿透」里重新连接账户"
	hintUnreadable      = "保存的凭据解不开，可能换了电脑或系统账户，请重新连接"
	hintPlatformBad     = "平台暂时没有正常响应，请稍后再试"
	hintOnPlatform      = "平台上已经建好，可在「已有隧道」里选用，不要再新建一条"
	hintMaybeOnPlatform = "平台上可能已经建好，请先到「已有隧道」里查看，不要直接再建"
)

var errClosed = newErr(503, "MineDeck 正在退出", nil)

func errUnknownProvider(p string) error {
	return newErr(400, fmt.Sprintf("未知的穿透平台：%q（可选 openfrp、natfrp）", clipText(p, 20)), nil)
}

// OnPlatformError 新建隧道时平台上已经有了（或者可能有了），却没能落进本机的隧道列表。界面靠响应里的
// alreadyOnPlatform 分辨出来，提示用户到「已有隧道」里选它，不要再点一次又建一条。三种（Kind）各有确定的状态码：
//   - created：确定建好了、也知道编号，是本机没存上（tunnels.json 写不进去 500、读不出来 503、途中账户被断开或换了 409）；
//   - createdNoId：平台说建好了，但没能从平台取回它的编号（列表取不出来，或里面暂时找不到它）：502；
//   - maybe：新建的请求没有确定的回音（超时、连不上、平台没有正常响应），回头去列也没列出来：平台上可能已经有了，504。
type OnPlatformError struct {
	Code     int
	Kind     string
	Provider string
	ProxyID  string
	Name     string
	NodeID   int
	msg      string
	cause    error
}

// OnPlatformError 的三种。
const (
	OnPlatformCreated     = "created"
	OnPlatformCreatedNoID = "createdNoId"
	OnPlatformMaybe       = "maybe"
)

func (e *OnPlatformError) Error() string { return e.msg }
func (e *OnPlatformError) Unwrap() error { return e.cause }
func (e *OnPlatformError) Hint() string {
	if e.Kind == OnPlatformMaybe {
		return hintMaybeOnPlatform
	}
	return hintOnPlatform
}

// ErrorFields 报错响应里多带的一项（网页层合进 {ok:false,error,hint}）。
func (e *OnPlatformError) ErrorFields() map[string]any {
	return map[string]any{"alreadyOnPlatform": map[string]any{
		"kind": e.Kind, "provider": e.Provider, "proxyId": e.ProxyID, "name": e.Name, "nodeId": e.NodeID,
	}}
}

// PartialDeleteError 平台上的那条已经删了，本机的记录却没删掉（cause 是本机删除报的错）。
// 这时再删本机记录不用连平台（DELETE /api/tunnels/{id}）。
type PartialDeleteError struct {
	Code  int
	msg   string
	cause error
}

func (e *PartialDeleteError) Error() string { return e.msg }
func (e *PartialDeleteError) Unwrap() error { return e.cause }

// ErrorFields 见 OnPlatformError.ErrorFields。
func (e *PartialDeleteError) ErrorFields() map[string]any {
	return map[string]any{"platformDeleted": true}
}

// ---------- 遮蔽 ----------

// 平台给的话（msg）、本包拼进报错的文字最多多长（按字符）。
const (
	maxPlatformMsg = 80
	maxLastErr     = 120
)

var reURL = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`)

// scrub 把凭据遮成 ***：原样的、放进网址查询串里转义过的、JSON 里转义过的都算。太短的（不到 4 个字符）不当作凭据，
// 免得把正文里的普通字遮掉。
func scrub(s string, secrets ...string) string {
	for _, v := range secrets {
		if len(v) < 4 {
			continue
		}
		forms := []string{v, url.QueryEscape(v), url.PathEscape(v)}
		if b, err := json.Marshal(v); err == nil {
			forms = append(forms, strings.Trim(string(b), `"`))
		}
		for _, f := range forms {
			if f != "" {
				s = strings.ReplaceAll(s, f, "***")
			}
		}
	}
	return s
}

// platformSays 平台给的一句话（msg）拼进报错之前的整理：遮掉凭据、去掉网址（平台回显的地址里可能带着授权编号）、
// 控制字符换成空格、连续空白合成一个、限长；空的返回空串。
func platformSays(msg string, secrets ...string) string {
	msg = scrub(msg, secrets...)
	msg = reURL.ReplaceAllString(msg, "（网址已略去）")
	msg = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return ' '
		}
		return r
	}, msg)
	msg = strings.Join(strings.Fields(msg), " ")
	return clipText(msg, maxPlatformMsg)
}

// clipText 按字符截到 n 个，截了的补「…」。
func clipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// platformRejected 平台以业务原因拒绝了这次请求（flag 为 false、或樱花回了 code）。
func platformRejected(p, msg string, secrets ...string) *Error {
	text := platformName(p) + " 拒绝了这次请求"
	m := platformSays(msg, secrets...)
	if m != "" {
		text += "：" + m
	}
	e := newErr(502, text, nil)
	e.said = m
	return e
}

// platformBroken 平台没有正常响应（5xx、看不懂的返回、跳转）。不当作凭据失效。
func platformBroken(p string, status int) *Error {
	e := newErrHint(502, fmt.Sprintf("%s 没有正常响应（HTTP %d）", platformName(p), status), hintPlatformBad, nil)
	e.uncertain = true
	return e
}

// unreachable 连不上平台（网络、超时）。原文不往外说（里面有请求地址），提示按网络错误的种类给。
func unreachable(p string, cause error) *Error {
	e := newErr(502, "连不上 "+platformName(p)+"，请检查网络后重试", cause)
	e.uncertain = !isCanceled(cause)
	return e
}

// uncertainErr 请求发出去了、结果不明（见 Error.uncertain）。
func uncertainErr(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.uncertain
}

// portTaken 平台拒绝新建的原因像是远程端口被占了（平台没有单独的错误码，只能看它说的话里有没有「端口」）。
func portTaken(err error) bool {
	var e *Error
	return errors.As(err, &e) && strings.Contains(e.said, "端口")
}

func errAccountChanged(p string) error {
	return newErr(409, platformName(p)+" 账户在这期间被断开或更换了，这次的结果没有采用，请重试", nil)
}
