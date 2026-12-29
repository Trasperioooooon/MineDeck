package dl

import (
	"encoding/json"
	"errors"
	"minedeck/internal/msg"
	"net/url"
	"strings"
	"testing"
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
