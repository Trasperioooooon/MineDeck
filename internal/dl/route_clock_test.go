package dl

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"
)

// 真实套接字不跟随 synctest 的时钟。复用原来的分块响应与 Range 处理，
// 只把网络换成内存管道，避免 CI 上调度延迟被当成线路吞吐量。
type routeWriter struct {
	*io.PipeWriter
	header http.Header
}

func (w routeWriter) Header() http.Header { return w.header }
func (w routeWriter) WriteHeader(int)     {} // slowHandler 总是返回 200

type testRoute struct {
	log   *reqLog
	chunk int
	every time.Duration
	hang  bool
}

const (
	firstRoute  = "https://first.example/f"
	secondRoute = "https://second.example/f"
)

func routeClient(data []byte, first, second testRoute) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var site testRoute
		switch r.URL.String() {
		case firstRoute:
			site = first
		case secondRoute:
			site = second
		default:
			return nil, fmt.Errorf("未配置的测试线路：%s", r.URL)
		}
		if site.hang {
			site.log.add(r)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		if site.every == 0 {
			site.log.add(r)
			w := httptest.NewRecorder()
			http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(data))
			return w.Result(), nil
		}
		reader, writer := io.Pipe()
		go func() {
			slowHandler(site.log, data, site.chunk, site.every, "")(routeWriter{writer, make(http.Header)}, r)
			_ = writer.CloseWithError(r.Context().Err())
		}()
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Length": {strconv.Itoa(len(data))}},
			Body: reader, ContentLength: int64(len(data)), Request: r,
		}, nil
	})}
}
