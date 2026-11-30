package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"minedeck/internal/app"
)

func TestMemCapRoute(t *testing.T) {
	old := app.Base
	t.Cleanup(func() { app.Base = old })
	app.Base = t.TempDir()
	h := bareServer()

	req := httptest.NewRequest("GET", "/api/memcap?inst=demo", nil)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52001"
	req.Header.Set("X-Token", Token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/memcap: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			CapMB int `json:"capMb"`
			RAMMB int `json:"ramMb"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (%s)", err, rec.Body.String())
	}
	if !resp.OK || resp.Data.CapMB < 512 || resp.Data.CapMB%512 != 0 || resp.Data.RAMMB < 512 {
		t.Fatalf("unexpected /api/memcap payload: %+v", resp)
	}
}
