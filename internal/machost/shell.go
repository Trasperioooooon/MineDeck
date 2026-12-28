// Package machost 只负责 AppKit 事件循环及主线程派发。窗口策略由调用方提供。
package machost

import (
	_ "embed"
	"encoding/json"
)

type Config struct {
	URL, Boot, Season, Color, Light, Dark string
	Width, Height                         int
	Minimized                             bool
}

// Event 的元数据由原生委托填写，页面只能提供 Body。
type Event struct {
	Width, Height                      float64
	Path, Name, ID, Folder, Error      string
	Popup, Download, Response, Success bool
	Kind, Scheme, Host, URL, Reason    string
	Main, Zoomed, Splash               bool
	Port, Millis, Status               int
	Body                               json.RawMessage
}

type Handler func(Event) (any, error)

// 由 tools/mac-splash/generate.mjs 从网页图标和字标生成。
//
//go:embed splash.png
var splashPNG []byte

// Splash 的方法均由启动线程调用。Run 接管窗口后，Close 不再关闭它。
type Splash interface {
	Show(Config, Handler) bool
	Pump()
	Close()
}

type Shell interface {
	Run(Config, Handler) bool
	// Post 可从任意 goroutine 调用，执行时窗口可能已关闭。
	Post(action, value string)
}

type Native struct{}
