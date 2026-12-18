package webhook

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
)

func TestPR43Audit_Verified_WebhookPolicySwitch(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	t.Cleanup(app.ResetAllowLocalWebhookURL)
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	for _, enable := range []bool{false, true, false} {
		app.SetAllowLocalWebhookURL(enable)
		before := hits.Load()
		ok := post(s.URL+"/start", []byte(`{"message":"test-sentinel"}`))
		want := int32(0)
		if enable {
			want = 2
		}
		if ok != enable || hits.Load()-before != want {
			t.Fatalf("enabled=%v delivered=%v hits=%d", enable, ok, hits.Load()-before)
		}
	}
}
