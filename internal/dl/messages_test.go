package dl

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"minedeck/internal/msg"
)

func TestDownloadMessages(t *testing.T) {
	const hidden = "private-value"
	check := newHashes().check(Request{SHA256: "bad"})
	if !errors.Is(check, ErrVerify) || errors.Unwrap(check) != ErrVerify {
		t.Fatal(check)
	}
	// 错误与消息都只能看到短主机名和已处理的原因。
	u := "https://demo.example/path?q=" + hidden
	raw := &url.Error{URL: u, Err: errors.New("failed to parse Location header " + hidden)}
	last := &httpStatusError{status: 403}
	fail := newFetchFail([]urlFail{{u, check}, {u, raw}, {u, last}, {u, last}}, nil)
	body, err := json.Marshal(msg.FromError(fail))
	if err != nil || strings.Contains(string(body), hidden) || strings.Contains(fail.Error(), hidden) || !errors.Is(fail, last) {
		t.Fatal(fail, err, string(body))
	}
	for _, k := range []string{"download.hash", "download.sha256", "download.malformed", "download.denied", "download.exhausted"} {
		if strings.Count(string(body), k) != 1 {
			t.Fatalf("%s 未出现一次 %s", k, body)
		}
	}
}

// 停在重定向检查上时，原因是程序自己写的，外面包过网址错误以后消息仍在。
func TestRedirectReasonMessage(t *testing.T) {
	for id, cause := range map[string]error{
		"download.redirect": msg.Errorf("download.redirect", nil, "重定向地址带了账号，已停止"),
		"download.tooMany":  msg.Errorf("download.tooMany", nil, "重定向次数太多"),
		"":                  errors.New("connection refused"),
	} {
		err := sanitizeNetErr(&url.Error{Op: "Get", URL: "https://user:secret@example.test/a?sig=1", Err: cause})
		got := ""
		if m := msg.FromError(err); m != nil {
			got = m.ID
		}
		if got != id || err.Error() != cause.Error() || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q：消息 %q，文字 %q", id, got, err)
		}
	}
}

func TestChecksumFailureMessages(t *testing.T) {
	for id, r := range map[string]Request{"download.sha1": {SHA1: "x"}, "download.sha256": {SHA256: "x"}, "download.md5": {MD5: "x"}} {
		err := newHashes().check(r)
		if m := msg.FromError(err); m == nil || m.ID != id || !errors.Is(err, ErrVerify) {
			t.Errorf("%s：%v", id, err)
		}
	}
}
