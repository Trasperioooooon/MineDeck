package web

import (
	"context"
	"net"
	"sync"
)

type uploadGroupKey struct{}

// UploadGroup 供同一进程的管理端口共用。只等上传请求收尾，不能等控制台等长期连接。
type UploadGroup struct {
	mu      sync.Mutex
	active  map[*uploadBody]struct{}
	drained chan struct{}
}

// BaseContext 用作 http.Server.BaseContext。回环管理端口的 ConnContext 在此之上标记访问来源。
func (g *UploadGroup) BaseContext(net.Listener) context.Context {
	return context.WithValue(context.Background(), uploadGroupKey{}, g)
}

func (g *UploadGroup) add(b *uploadBody) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.drained != nil {
		return false
	}
	if g.active == nil {
		g.active = make(map[*uploadBody]struct{})
	}
	g.active[b] = struct{}{}
	return true
}

func (g *UploadGroup) finished(b *uploadBody) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.active, b)
	if g.drained != nil && len(g.active) == 0 {
		close(g.drained)
	}
}

// Shutdown 停止接收新上传，打断正在等请求体的读取，等处理函数关闭并清除各自的临时文件。
func (g *UploadGroup) Shutdown(ctx context.Context) error {
	g.mu.Lock()
	if g.drained == nil {
		g.drained = make(chan struct{})
		if len(g.active) == 0 {
			close(g.drained)
		}
		for b := range g.active {
			b.cancel()
		}
	}
	done := g.drained
	g.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
