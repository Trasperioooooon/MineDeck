package frpacct

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/errhint"
	"minedeck/internal/tunnel"
)

// 遮凭据：几份之间有包含关系时不管传进来的顺序都遮干净；平台可能回显的几种写法都认。
func TestMaskSecretsForms(t *testing.T) {
	long, short := "abcd-1234-efgh-5678", "1234-efgh"
	for _, order := range [][]string{{short, long}, {long, short}} {
		if got := maskSecrets("x "+long+" y", order...); got != "x *** y" {
			t.Errorf("顺序 %v：%q", order, got)
		}
	}
	// 凭据自己以引号开头、结尾：JSON 里只去最外面那一对引号，转义过的整段正好遮成 ***，不多不少
	if got := maskSecrets(`{"msg":"\"quoted-secret-0001\""}`, `"quoted-secret-0001"`); got != `{"msg":"***"}` {
		t.Errorf("JSON 里转义过的引号：%q", got)
	}
	sec := "a/b+c&d<e>f'g\"h=1"
	for _, form := range []string{
		"a%2Fb%2Bc%26d%3Ce%3Ef%27g%22h%3D1",   // 网址转义（大写）
		"a%2fb%2bc%26d%3ce%3ef%27g%22h%3d1",   // 网址转义（小写）
		`a\/b+c\u0026d\u003ce\u003ef'g\"h=1`,  // JSON：斜杠写成 \/、<>& 转成 \u
		`a/b+c&d<e>f'g\"h=1`,                  // JSON：不转 <>&
		"a/b+c&amp;d&lt;e&gt;f&#39;g&#34;h=1", // HTML
		"a/b+c&amp;d&lt;e&gt;f&apos;g&quot;h=1",
	} {
		if got := maskSecrets("[["+form+"]]", sec); got != "[[***]]" {
			t.Errorf("%s → %q", form, got)
		}
	}
	// 空格写成 %20、保留字符也都转成百分号的那种（大小写十六进制都算）
	for _, form := range []string{"fa%20ke%2Bk%2Fe%3Dy%3A1%40", "fa%20ke%2bk%2fe%3dy%3a1%40"} {
		if got := maskSecrets("[["+form+"]]", "fa ke+k/e=y:1@"); got != "[[***]]" {
			t.Errorf("%s → %q", form, got)
		}
	}
	// Bearer 开头的：去掉前缀以后的那一段也遮
	if got := maskSecrets("token=fake-bearer-value-01", "Bearer fake-bearer-value-01"); strings.Contains(got, "fake-bearer") {
		t.Errorf("Bearer：%q", got)
	}
	// 去网址：前面紧挨着字母、数字、下划线的也认
	for _, in := range []string{"url_https://console.openfrp.net/x?argoaccess=" + fakeUUID, "redirect2https://console.openfrp.net/?a=" + fakeUUID} {
		if got := platformSays(in); strings.Contains(got, fakeUUID) || strings.Contains(got, "openfrp.net") {
			t.Errorf("%s → %q", in, got)
		}
	}
}

// recordRT 记下发出的地址，回一个连不上的错误。
type recordRT struct {
	mu   sync.Mutex
	urls []string
	err  error
}

func (r *recordRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.URL.String())
	r.mu.Unlock()
	return nil, r.err
}

// 连不上平台时：报错原文和错误链上都没有带授权编号的请求地址；按网络错误的种类给提示、认取消照常。
// 发出去的地址是检查过、重新拼出来的那个。
func TestUnreachableDropsRequestURL(t *testing.T) {
	tempBase(t)
	dial := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 443}, Err: errors.New("connection refused")}
	for _, c := range []struct {
		cause    error
		hint     string
		canceled bool
	}{
		{dial, "连不上远端服务器，请检查网络、代理或稍后再试", false},
		{context.Canceled, "", true},
	} {
		rt := &recordRT{err: c.cause}
		s := New(Options{Keys: newMemKeys(), Tun: tunnel.NewManager(), HTTP: &http.Client{Transport: rt}})
		t.Cleanup(s.Close)
		_, err := s.send(context.Background(), OpenFrp, http.MethodGet, "https://ACCESS.openfrp.net:443/argoAccess/pollLogin?request_uuid="+fakeUUID, nil, nil)
		if err == nil {
			t.Fatal("应当报错")
		}
		for e := error(err); e != nil; e = errors.Unwrap(e) {
			if strings.Contains(e.Error(), fakeUUID) || strings.Contains(e.Error(), "pollLogin") {
				t.Errorf("错误链上带出了请求地址：%T %q", e, e.Error())
			}
		}
		if got := errhint.FromError(err); got != c.hint {
			t.Errorf("提示：%q（应为 %q）", got, c.hint)
		}
		if isCanceled(err) != c.canceled {
			t.Errorf("认取消：%v", err)
		}
		if len(rt.urls) != 1 || rt.urls[0] != "https://access.openfrp.net/argoAccess/pollLogin?request_uuid="+fakeUUID {
			t.Errorf("发出去的地址：%v", rt.urls)
		}
	}
}
