package main

import "math"

const (
	// 页面的设计尺寸，也是默认和最小的客户区（逻辑像素）。
	designW = 1280
	designH = 800

	// minPageZoom 缩放的下限。ICoreWebView2Controller 的文档只说内部有一个支持的范围、超出的会被拉回范围，没写数；
	// 0.25 是这里自己定的，要工作区小到 320×200 逻辑像素以下才会碰到。
	minPageZoom = 0.25
)

// logicalPageZoom 按逻辑尺寸计算，最小化期间保留上一次的比例。
func logicalPageZoom(w, h float64) (z float64, ok bool) {
	if w <= 0 || h <= 0 {
		return 0, false
	}
	if w >= designW && h >= designH {
		return 1, true
	}
	// 按比设计尺寸多半个像素算，再往下取到千分之一。照「CSS 像素 = 逻辑像素 ÷ 缩放」推算，缩小以后视口至少是 1280.5×800.5，
	// 网页量到的 innerWidth、innerHeight 往下取整也还有 1280×800（真 WebView2 上是往下取整的，见 pagezoom_windows.go），不会因为浮点误差
	// 变成 1279、让网页自己那份缩放再缩一点。碰到下面 minPageZoom 的下限时这一条不成立。
	z = min(w/(designW+0.5), h/(designH+0.5), 1)
	z = math.Floor(z*1000) / 1000
	return max(z, minPageZoom), true
}
