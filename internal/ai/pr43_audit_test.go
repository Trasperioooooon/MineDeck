package ai

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"minedeck/internal/app"
)

func TestPR43Audit_Verified_AILoopbackAndRedirect(t *testing.T) {
	old := testBypassSSRFForLocalTests
	testBypassSSRFForLocalTests = false
	t.Cleanup(func() { testBypassSSRFForLocalTests = old; app.ResetAllowLocalAIURL() })
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/first" {
			http.Redirect(w, r, "/second", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()
	c := newDefaultHTTPClient()
	c.Timeout = 3 * time.Second
	defer c.CloseIdleConnections()
	for _, enable := range []bool{false, true, false} {
		app.SetAllowLocalAIURL(enable)
		before := hits.Load()
		resp, err := c.Get(ts.URL + "/first")
		if resp != nil {
			resp.Body.Close()
		}
		if enable {
			if err != nil || resp.StatusCode != 204 || hits.Load()-before != 2 {
				t.Fatalf("loopback redirect err=%v requests=%d", err, hits.Load()-before)
			}
		} else if err == nil || hits.Load() != before {
			t.Error("strict transport allowed loopback")
		}
	}
}

type pr43ErrorTransport struct{ body *strings.Reader }

func (x pr43ErrorTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 400, Request: r, Body: io.NopCloser(x.body), Header: make(http.Header)}, nil
}

func TestPR43Audit_Verified_AIErrorBounds(t *testing.T) {
	const key = "test-sentinel"
	body := strings.NewReader(key + strings.Repeat("x", 70<<10))
	before := body.Len()
	client := Client{cfg: Config{HTTP: &http.Client{Transport: pr43ErrorTransport{body}}, Key: key}}
	req, err := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.do(req)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 {
		t.Fatalf("unexpected error type: %T", err)
	}
	if consumed := before - body.Len(); consumed != 64<<10 {
		t.Fatalf("consumed %d bytes", consumed)
	}
	if utf8.RuneCountInString(apiErr.Message) != 501 || !strings.HasSuffix(apiErr.Message, "…") || strings.Contains(apiErr.Message, key) {
		t.Fatal("upstream message was not scrubbed and clipped to 500 runes plus ellipsis")
	}
	jsonErr := client.apiError(400, nil, []byte(`{"error":{"type":"`+strings.Repeat("字", 150)+`","message":"test-sentinel"}}`))
	if utf8.RuneCountInString(jsonErr.Type) != 101 || strings.Contains(jsonErr.Message, key) {
		t.Fatal("structured upstream error not clipped or scrubbed")
	}
}
