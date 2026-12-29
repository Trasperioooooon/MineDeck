package cloudrelay

import (
	"net/http"
	"testing"
	"time"
)

// 缩短普通响应头的等待时间，模拟停服未结束、普通中转请求已经超时。
func TestApplyUpdateWaitsForShutdown(t *testing.T) {
	const normal = 100 * time.Millisecond
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * normal):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	})
	s.transport.ResponseHeaderTimeout = normal
	c := enter(t, s)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/update/apply", http.StatusNoContent},
		{"POST", "/api/update/check", http.StatusBadGateway},
		{"GET", "/api/update/apply", http.StatusBadGateway},
	} {
		origin := "http://" + s.host
		r := request(tc.method, origin+tc.path, "same-origin", origin, c)
		if w := serve(s, r); w.Code != tc.want {
			t.Errorf("%s %s 应返回 %d，实际 %d", tc.method, tc.path, tc.want, w.Code)
		}
		if s.transport.ResponseHeaderTimeout != normal {
			t.Fatal("不能修改共享传输配置")
		}
	}
}
