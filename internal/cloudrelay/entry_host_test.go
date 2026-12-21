package cloudrelay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 一次性入口带上本机保存的主机名（只用来在远端联机页显示公网地址）：写进脚本的只能是一个 JSON 字符串，
// 主机名里不该有的字符整个丢掉，不会拼出别的脚本或标签。
func TestEntryPageDisplayHost(t *testing.T) {
	for _, tc := range []struct{ host, want string }{
		{"", `location.replace("/?embed=cloud")`},
		{"  ", `location.replace("/?embed=cloud")`},
		{"mc.example.com", `location.replace("/?embed=cloud\u0026addr=mc.example.com")`},
		{"203.0.113.10", `location.replace("/?embed=cloud\u0026addr=203.0.113.10")`},
		{"[2001:db8::1]", `location.replace("/?embed=cloud\u0026addr=2001%3Adb8%3A%3A1")`},
		{`a");alert(1);//`, `location.replace("/?embed=cloud")`},
		{"</script><script>alert(1)</script>", `location.replace("/?embed=cloud")`},
		{"a b", `location.replace("/?embed=cloud")`},
		{"x.com/path", `location.replace("/?embed=cloud")`},
		{"user@x.com", `location.replace("/?embed=cloud")`},
		{strings.Repeat("a", 254), `location.replace("/?embed=cloud")`},
	} {
		got := entryPage(tc.host)
		if got != `<!doctype html><script>`+tc.want+`</script>` {
			t.Errorf("entryPage(%q) = %s", tc.host, got)
		}
	}
}

// 走一遍真的入口：DisplayHost 填了时跳转带 addr，其余（Cookie、CSP、只能用一次）照旧。
func TestEntryCarriesDisplayHost(t *testing.T) {
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) { t.Error("entry forwarded") }))
	t.Cleanup(srv.Close)
	target := Target{BaseURL: srv.URL}
	r, err := Start(target, login(t, target), Options{ParentOrigin: parent, DisplayHost: "mc.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	entry := newEntry(t, r)
	w := serve(r, request("GET", entry, "same-site", "", nil))
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || w.Header().Get("Content-Security-Policy") != "frame-ancestors "+parent ||
		!strings.Contains(w.Body.String(), `location.replace("/?embed=cloud\u0026addr=mc.example.com")`) {
		t.Fatalf("entry = %d %q", w.Code, w.Body.String())
	}
	if w := serve(r, request("GET", entry, "same-site", "", nil)); w.Code != http.StatusForbidden {
		t.Fatalf("second use = %d", w.Code)
	}
}
