package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/news"
)

// 资讯的四个接口：本机和登录过的局域网设备都能用，没登录的不行；回答包一层 {ok, data}。
func TestNewsRoutes(t *testing.T) {
	e := newFullEnv(t)
	dir := filepath.Join(app.Base, "data", "news")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := func(at time.Time) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"v": 1, "checkedAt": at, "source": "https://minedeck.cn/data/news.json", "feed": json.RawMessage(
			`{"schema":1,"items":[{"id":"guide","kind":"guide","title":"教程","summary":"说明","updated":"2026-12-23","url":"https://minedeck.cn/docs/","lang":"zh","body":"正文"}]}`)})
		if err := os.WriteFile(filepath.Join(dir, "cache.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cache(time.Now())
	get := func(method, path string, opts ...reqOpt) news.State {
		t.Helper()
		var v struct {
			OK   bool       `json:"ok"`
			Data news.State `json:"data"`
		}
		body := ""
		if method == "POST" {
			body = "{}"
		}
		if err := json.Unmarshal(e.call(t, method, path, body, 200, opts...).Body.Bytes(), &v); err != nil || !v.OK {
			t.Fatalf("%s %s：%v", method, path, err)
		}
		return v.Data
	}
	for _, opts := range [][]reqOpt{{fromUI}, {fromLAN}} {
		if st := get("GET", "/api/news", opts...); len(st.Items) != 1 || st.Items[0].ID != "guide" || st.Fetching || st.Checked == "" {
			t.Errorf("应给出缓存里的：%+v", st)
		}
		if st := get("POST", "/api/news/refresh", opts...); len(st.Items) != 1 || st.Failed != "" {
			t.Errorf("刚取过，刷新不重复取：%+v", st)
		}
	}
	e.call(t, "GET", "/api/news", "", 401, fromLAN, noToken)
	e.call(t, "POST", "/api/news/refresh", "{}", 401, fromLAN, noToken)
	e.call(t, "GET", "/api/news/fit?id=guide", "", 404)
	e.call(t, "GET", "/api/news/fit", "", 400)
	e.call(t, "GET", "/api/news/projects", "", 200) // 没有 Modrinth 项目，不用联网

	// 缓存过期、又连不上：带 wait 等到这一轮结束，内容还在，说明是连不上
	stale := newFullEnv(t)
	dir = filepath.Join(app.Base, "data", "news")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache(time.Now().Add(-7 * time.Hour))
	e = stale
	if st := get("GET", "/api/news?wait=1"); len(st.Items) != 1 || !st.Offline || st.Failed == "" || st.Fetching {
		t.Errorf("没取到时应留着缓存、说明原因：%+v", st)
	}
}
