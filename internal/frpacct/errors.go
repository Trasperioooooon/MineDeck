package frpacct

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
	"minedeck/internal/secret"
)

// Error 这个包报的错：Code 沿用 HTTP 状态码的含义（操作层原样用作响应码，见 ops.Error）。
// 原文 msg 是拼好的、遮蔽过的话；cause 只用来认网络错误这一类（errhint 给提示、errors.Is 认取消），它的原文不往外说。
type Error struct {
	message, hintMsg *msg.Message
	Code             int
	msg              string
	hint             string
	reason           string
	cause            error
	// uncertain 请求发出去了，但不知道平台那边做成了没有（连不上、超时、平台没有正常响应）
	uncertain bool
	// said 平台拒绝时说的那句话（已遮蔽、限长），新建隧道时靠它认出「端口被占」
	said string
}

// 只传入已经限长、遮蔽的显示文本。cause 仅保留给原有错误链。
func messageError(code int, m *msg.Message, cause error) *Error {
	return &Error{Code: code, msg: m.Text, message: m, cause: cause}
}
func (e *Error) withHint(m *msg.Message) *Error { e.hint, e.hintMsg = m.Text, m; return e }
func (e *Error) ErrorMessage() *msg.Message     { return e.message }
func (e *Error) Error() string                  { return e.msg }
func (e *Error) Unwrap() error                  { return e.cause }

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

// HintMessage 与 Hint 取自同一处。按底层错误补的提示只能从 cause 认：
// 有的种类（TLS 警报）要看底层原文，而 Error() 已经换成不带底层细节的一句。
func (e *Error) HintMessage() *msg.Message {
	if e.hint == "" && e.cause != nil {
		return errhint.MessageFor(e.cause, errhint.FromError(e.cause))
	}
	return e.hintMsg
}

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
var (
	hintReconnectMsg       = msg.New("network.failure.reconnect", nil, "请在「设置 → 内网穿透」里重新连接账户")
	hintReconnect          = hintReconnectMsg.Text
	hintPlatformBadMsg     = msg.New("network.failure.retry", nil, "平台暂时没有正常响应，请稍后再试")
	hintPlatformBad        = hintPlatformBadMsg.Text
	hintOnPlatformMsg      = msg.New("network.failure.exists", nil, "平台上已经建好，可在「已有隧道」里选用，不要再新建一条")
	hintOnPlatform         = hintOnPlatformMsg.Text
	hintMaybeOnPlatformMsg = msg.New("network.failure.limit", nil, "平台上可能已经建好，请稍后到「已有隧道」里查看，没有再重建")
	hintMaybeOnPlatform    = hintMaybeOnPlatformMsg.Text
	hintMaybeDeletedMsg    = msg.New("network.failure.missing", nil, "平台上那条可能已经删了；再点一次删除，平台上没有时只删本机记录")
	hintMaybeDeleted       = hintMaybeDeletedMsg.Text
	hintUnreadableMsg      = msg.Sprintf("network.failure.saved", msg.Args{"reason": secret.UnreadableHintReasonMessage()}, "保存的凭据解不开，%s，请重新连接", secret.UnreadableHintReasonMessage())
	hintUnreadable         = hintUnreadableMsg.Text
)

var errClosed = messageError(503, msg.New("network.failure.unreadable", nil, "MineDeck 正在退出"), nil)

func errUnknownProvider(p string) error {
	return messageError(400, msg.Sprintf("network.failure.provider", msg.Args{"provider": clipText(p, 20)}, "未知的穿透平台：%q（可选 openfrp、natfrp）", clipText(p, 20)), nil)
}

// OnPlatformError 新建隧道时平台上已经有了（或者可能有了），却没能落进本机的隧道列表。界面靠响应里的
// alreadyOnPlatform 分辨出来，提示用户到「已有隧道」里选它，不要再点一次又建一条。三种（Kind）各有确定的状态码：
//   - created：确定建好了、也知道编号，是本机没存上（tunnels.json 写不进去 500、读不出来 503、途中账户被断开或换了 409）；
//   - createdNoId：平台说建好了，但没能从平台取回它的编号（列表取不出来，或里面暂时找不到它）：502；
//   - maybe：新建的请求发出去了却没有确定的回音（没等到响应、平台回了看不懂的东西），回头去列，列不出来或者列得出来却没有：
//     平台上可能已经有了（平台慢的时候可能稍后才处理完），504。请求确定没发出去的（连不上）不算，照普通的报错。
type OnPlatformError struct {
	message  *msg.Message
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

func (e *OnPlatformError) setMessage(m *msg.Message)  { e.msg, e.message = m.Text, m }
func (e *OnPlatformError) ErrorMessage() *msg.Message { return e.message }
func (e *OnPlatformError) HintMessage() *msg.Message {
	if e.Kind == OnPlatformMaybe {
		return hintMaybeOnPlatformMsg
	}
	return hintOnPlatformMsg
}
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

// reURL 网址：协议名、「://」和后面不带空白的一串。前面紧挨着字母、数字、下划线的也认（url_https://…、redirect2https://…）。
var reURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S+`)

// maskSecrets 把凭据遮成 ***。一份凭据认这几种写法：原样的；放进网址里转义过的（查询串、路径两种写法，
// 以及空格写成 %20、保留字符也都转掉的那种；十六进制大写、小写都算）；
// JSON 里转义过的（只去掉最外面那一对引号；斜杠写成 \/ 的、不转义 <>& 的也算）；HTML 转义过的；
// 以「Bearer 」开头的，再加上去掉这个前缀的那一段。几份凭据之间有包含关系时先遮长的，短的那份遮不出两头的残段。
// 太短的（不到 4 个字符）不当作凭据，免得把正文里的普通字遮掉。
func maskSecrets(s string, secrets ...string) string {
	var forms []string
	add := func(v string) {
		if len(v) >= 4 {
			forms = append(forms, v)
		}
	}
	for _, v := range secrets {
		if len(v) < 4 {
			continue
		}
		vs := []string{v}
		if len(v) > 7 && strings.EqualFold(v[:7], "bearer ") {
			vs = append(vs, v[7:])
		}
		for _, v := range vs {
			add(v)
			for _, e := range []string{url.QueryEscape(v), url.PathEscape(v), percentAll(v)} {
				add(e)
				add(lowerHexEscapes(e))
			}
			for _, j := range jsonForms(v) {
				add(j)
				add(strings.ReplaceAll(j, "/", `\/`))
			}
			h := html.EscapeString(v) // & < > 和 &#34; &#39;
			add(h)
			add(strings.NewReplacer("&#34;", "&quot;", "&#39;", "&apos;").Replace(h))
		}
	}
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	for _, f := range forms {
		s = strings.ReplaceAll(s, f, "***")
	}
	return s
}

// percentAll 除了字母、数字和 -_.~ 以外的字节全转成 %XX（空格是 %20，保留字符也都转）：有的地方回显是这种写法。
func percentAll(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// lowerHexEscapes 把 %2F 这种百分号转义里的十六进制换成小写（%2f）。
func lowerHexEscapes(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' {
			b[i+1], b[i+2] = lowerHex(b[i+1]), lowerHex(b[i+2])
			i += 2
		}
	}
	return string(b)
}

func lowerHex(c byte) byte {
	if c >= 'A' && c <= 'F' {
		return c + ('a' - 'A')
	}
	return c
}

// jsonForms v 编进 JSON 字符串以后引号里面的那一段：转义 <>& 的（Go 默认）和不转义的两种。只去掉最外面那一对引号。
func jsonForms(v string) []string {
	var out []string
	for _, escHTML := range []bool{true, false} {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(escHTML)
		if enc.Encode(v) != nil {
			continue
		}
		j := strings.TrimSuffix(b.String(), "\n")
		if len(j) >= 2 && j[0] == '"' && j[len(j)-1] == '"' {
			out = append(out, j[1:len(j)-1])
		}
	}
	return out
}

// platformSays 平台给的一句话（msg）拼进报错之前的整理：遮掉凭据、去掉网址（平台回显的地址里可能带着授权编号）、
// 控制字符换成空格、连续空白合成一个、限长；空的返回空串。
func platformSays(raw string, secrets ...string) string {
	text, _ := platformDetail(raw, secrets...)
	return text
}

// 先遮蔽和限长。参数只从处理后的正文切出，不带被替换的网址或截掉的内容。
func platformDetail(raw string, secrets ...string) (string, any) {
	masked := maskSecrets(raw, secrets...)
	hidden := msg.New("network.failure.hidden", nil, "（网址已略去）")
	text := reURL.ReplaceAllString(masked, hidden.Text)
	replaced := text != masked
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return ' '
		}
		return r
	}, text)
	text = clipText(strings.Join(strings.Fields(text), " "), maxPlatformMsg)
	if !replaced || strings.Contains(masked, hidden.Text) {
		return text, text
	}
	parts := strings.Split(text, hidden.Text)
	var detail any = parts[len(parts)-1]
	for i := len(parts) - 2; i >= 0; i-- {
		detail = msg.Sprintf("network.failure.removedURL", msg.Args{"before": parts[i], "hidden": hidden, "after": detail}, "%s%s%s", parts[i], hidden, detail)
	}
	return text, detail
}

// clipText 按字符截到 n 个，截了的补「…」。
func clipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// platformRejected 平台以业务原因拒绝了这次请求（flag 为 false、或樱花回了 code）。
func platformRejected(p, raw string, secrets ...string) *Error {
	detail, arg := platformDetail(raw, secrets...)
	m := msg.Sprintf("network.failure.rejected", msg.Args{"provider": providerArg(p)}, "%s 拒绝了这次请求", platformName(p))
	if detail != "" {
		m = msg.Sprintf("network.failure.detail", msg.Args{"provider": providerArg(p), "detail": arg}, "%s 拒绝了这次请求：%s", platformName(p), detail)
	}
	e := messageError(502, m, nil)
	e.said = detail
	return e
}

// platformBroken 平台没有正常响应（5xx、看不懂的返回、跳转）。不当作凭据失效。
func platformBroken(p string, status int) *Error {
	e := messageError(502, msg.Sprintf("network.failure.malformed", msg.Args{"provider": providerArg(p), "status": msg.ID(status)}, "%s 没有正常响应（HTTP %d）", platformName(p), status), nil).withHint(hintPlatformBadMsg)
	e.uncertain = true
	return e
}

// unreachable 连不上平台（网络、超时）。原文不往外说，提示按网络错误的种类给。
// 错误链上也不留带完整请求地址的那一层（见 withoutURL）。sent 为 true 表示请求已经写出去了：这时算结果不明（见 send）。
func unreachable(p string, cause error, sent bool) *Error {
	cause = withoutURL(cause)
	e := messageError(502, msg.Sprintf("network.failure.unreachable", msg.Args{"provider": providerArg(p)}, "连不上 %s，请检查网络后重试", platformName(p)), cause)
	e.uncertain = sent && !isCanceled(cause)
	return e
}

// withoutURL 错误链上的 *url.Error 换成只带协议和主机名的一份：Go 的网络错误把整个请求地址带在里面，
// 授权轮询的地址里有授权编号。Op 和里面的错误不动，按网络错误的种类给提示（errhint）、认取消照常。
// 链上 *url.Error 外面包着的几层一并丢掉（这个包里只有 http.Client.Do 直接返回的那一层）。
func withoutURL(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	base := ""
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		base = u.Scheme + "://" + u.Host
	}
	return &url.Error{Op: ue.Op, URL: base, Err: ue.Err}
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
	return messageError(409, msg.Sprintf("network.failure.expired", msg.Args{"provider": providerArg(p)}, "%s 账户在这期间被断开或更换了，这次的结果没有采用，请重试", platformName(p)), nil)
}
