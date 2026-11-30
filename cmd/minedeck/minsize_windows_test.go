package main

import "testing"

// 工作区、DPI → 最小客户区（也是默认窗口的客户区）、最小可拖动的窗口、默认窗口、最小窗口下的页面缩放。
// 工作区按常见的任务栏估（Windows 11 的任务栏 48 逻辑像素高，在底边）；三条缩放边框按 4+4 逻辑像素随 DPI 放大，
// 只是给纯函数的输入，真窗口上量的见 TestFramelessNCCalcSize。尺寸都是物理像素。
func TestWindowSizing(t *testing.T) {
	ins := func(v int32) frameInsets { return frameInsets{Left: v, Right: v, Bottom: v} }
	cases := []struct {
		name             string
		dpi              uint32
		work             nccRect
		in               frameInsets
		clientW, clientH int32   // 最小客户区
		zoom             float64 // 客户区是最小客户区时的页面缩放（工作区放不下时也就是最大化以后的缩放）
	}{
		{"大屏：1920×1080 的 100%，不缩", 96, nccRect{0, 0, 1920, 1032}, ins(8), 1280, 800, 1},
		{"工作区刚好 1280×800：不缩", 96, nccRect{0, 0, 1280, 800}, ins(8), 1280, 800, 1},
		{"1366×768 的 100%：高放不下", 96, nccRect{0, 0, 1366, 720}, ins(8), 1280, 720, 0.899},
		{"1920×1080 的 150%：逻辑上只有 1280×672", 144, nccRect{0, 0, 1920, 1008}, ins(12), 1920, 1008, 0.839},
		{"1280×720 的 125%：宽高都放不下", 120, nccRect{0, 0, 1280, 660}, ins(10), 1280, 660, 0.659},
		{"4K 的 200%：不缩", 192, nccRect{0, 0, 3840, 2064}, ins(16), 2560, 1600, 1},
		{"左边的副屏，坐标是负的，1366×768 的 100%", 96, nccRect{-1366, 0, 0, 728}, ins(8), 1280, 728, 0.909},
	}
	for _, c := range cases {
		workW, workH := c.work.Right-c.work.Left, c.work.Bottom-c.work.Top
		w, h := minClientSize(c.dpi, workW, workH)
		if w != c.clientW || h != c.clientH {
			t.Errorf("%s：最小客户区 %d×%d，应为 %d×%d", c.name, w, h, c.clientW, c.clientH)
			continue
		}
		if tw, th := minTrackSize(c.dpi, workW, workH, c.in); tw != w+c.in.Left+c.in.Right || th != h+c.in.Bottom {
			t.Errorf("%s：最小窗口 %d×%d，应为最小客户区加三条边框 %d×%d", c.name, tw, th, w+c.in.Left+c.in.Right, h+c.in.Bottom)
		}

		// 默认窗口：客户区就是最小客户区，落在工作区里、居中
		r := defaultWindowRect(c.dpi, c.work, c.in)
		cl, ct, cr, cb := r.Left+c.in.Left, r.Top, r.Right-c.in.Right, r.Bottom-c.in.Bottom
		if cr-cl != w || cb-ct != h {
			t.Errorf("%s：默认窗口 %+v 的客户区是 %d×%d，应为 %d×%d", c.name, r, cr-cl, cb-ct, w, h)
		}
		if cl < c.work.Left || ct < c.work.Top || cr > c.work.Right || cb > c.work.Bottom {
			t.Errorf("%s：默认窗口 %+v 的客户区出了工作区 %+v", c.name, r, c.work)
		}
		if d := (cl - c.work.Left) - (c.work.Right - cr); d < -1 || d > 1 {
			t.Errorf("%s：默认窗口 %+v 没在工作区 %+v 里左右居中", c.name, r, c.work)
		}
		if d := (ct - c.work.Top) - (c.work.Bottom - cb); d < -1 || d > 1 {
			t.Errorf("%s：默认窗口 %+v 没在工作区 %+v 里上下居中", c.name, r, c.work)
		}

		// 页面缩放：不缩时是 1；缩的时候网页量到的视口（CSS 像素）不小于 1280×800，比例和 min(可用宽 ÷ 1280, 可用高 ÷ 800) 差不过千分之二
		z, ok := pageZoom(w, h, c.dpi)
		if !ok || z != c.zoom {
			t.Errorf("%s：页面缩放 %v（ok=%v），应为 %v", c.name, z, ok, c.zoom)
			continue
		}
		lw, lh := float64(w)*96/float64(c.dpi), float64(h)*96/float64(c.dpi) // 逻辑像素
		if lw/z < designW || lh/z < designH {
			t.Errorf("%s：缩放 %v 以后视口只有 %.2f×%.2f", c.name, z, lw/z, lh/z)
		}
		if spec := min(lw/designW, lh/designH, 1); z > spec || spec-z > 0.002 {
			t.Errorf("%s：缩放 %v 和规格的比例 %v 差太多", c.name, z, spec)
		}
	}

	// 工作区取不到就不收
	if w, h := minClientSize(144, 0, 0); w != 1920 || h != 1200 {
		t.Errorf("取不到工作区时最小客户区应为 1920×1200，实际 %d×%d", w, h)
	}
	// DPI 取不到按 96 算
	if w, h := minClientSize(0, 1920, 1032); w != 1280 || h != 800 {
		t.Errorf("取不到 DPI 时最小客户区应为 1280×800，实际 %d×%d", w, h)
	}
}

// 大屏上最小客户区按哪个 DPI 换成物理像素，换回逻辑像素都不小于 1280×800：页面缩放一定是 1，不会因为舍入缩一丁点。
// 包括 110%、130% 这种自定义缩放。
func TestMinClientNotZoomed(t *testing.T) {
	for dpi := uint32(96); dpi <= 480; dpi++ {
		w, h := minClientSize(dpi, 0, 0)
		if z, ok := pageZoom(w, h, dpi); !ok || z != 1 {
			t.Errorf("DPI %d：最小客户区 %d×%d 的页面缩放是 %v，应为 1", dpi, w, h, z)
		}
	}
}

// 页面缩放的几条性质，按一大片客户区大小和 DPI 扫：在 0.25 到 1 之间；客户区（逻辑像素）不小于 1280×800 时是 1；
// 缩的时候视口至少 1280.5×800.5（CSS 像素），又不比能缩到的最大比例小出千分之一以上。
func TestPageZoomViewport(t *testing.T) {
	for _, dpi := range []uint32{96, 100, 110, 120, 132, 144, 168, 192, 216, 240, 288} {
		for cw := int32(300); cw <= 4200; cw += 31 {
			for ch := int32(200); ch <= 2700; ch += 19 {
				z, ok := pageZoom(cw, ch, dpi)
				if !ok || z < minPageZoom || z > 1 {
					t.Fatalf("DPI %d、客户区 %d×%d：缩放 %v（ok=%v）不在 0.25～1 之间", dpi, cw, ch, z, ok)
				}
				lw, lh := float64(cw)*96/float64(dpi), float64(ch)*96/float64(dpi)
				if lw >= designW && lh >= designH {
					if z != 1 {
						t.Fatalf("DPI %d、客户区 %d×%d（逻辑 %.1f×%.1f）放得下，缩放应为 1，实际 %v", dpi, cw, ch, lw, lh, z)
					}
					continue
				}
				if z == minPageZoom {
					continue // 小到下限了，视口顾不上
				}
				if lw/z < designW+0.5-1e-9 || lh/z < designH+0.5-1e-9 {
					t.Fatalf("DPI %d、客户区 %d×%d：缩放 %v 以后视口只有 %.3f×%.3f", dpi, cw, ch, z, lw/z, lh/z)
				}
				if best := min(lw/(designW+0.5), lh/(designH+0.5)); best-z > 0.001 {
					t.Fatalf("DPI %d、客户区 %d×%d：缩放 %v 比能用的 %v 小太多", dpi, cw, ch, z, best)
				}
			}
		}
	}
	if _, ok := pageZoom(0, 800, 96); ok {
		t.Error("客户区是空的（最小化）时不该改缩放")
	}
	if _, ok := pageZoom(1280, -1, 96); ok {
		t.Error("客户区高是负的时不该改缩放")
	}
	if z, ok := pageZoom(1280, 800, 0); !ok || z != 1 {
		t.Errorf("取不到 DPI 按 96 算，1280×800 应不缩：%v %v", z, ok)
	}
}

// 工作区变了以后：大小在「最小客户区到工作区」之间的窗口不动（用户摆的位置不改）；不在的收进范围、挪进工作区。
func TestFitWindowRect(t *testing.T) {
	in := frameInsets{Left: 8, Right: 8, Bottom: 8}
	big := nccRect{0, 0, 1920, 1032}
	small := nccRect{0, 0, 1366, 720}
	cases := []struct {
		name    string
		win     nccRect
		work    nccRect
		want    nccRect
		changed bool
	}{
		{"大小在范围里：不动", windowForClient(100, 50, 1400, 900, in), big, windowForClient(100, 50, 1400, 900, in), false},
		{"大小在范围里、一半拖出了屏幕：也不动", windowForClient(1800, 900, 1280, 800, in), big, windowForClient(1800, 900, 1280, 800, in), false},
		{"工作区变矮了：收到工作区那么高，挪进工作区", windowForClient(40, 100, 1280, 800, in), small, windowForClient(40, 0, 1280, 720, in), true},
		{"工作区又变大了：放大到最小客户区", windowForClient(0, 0, 1366, 720, in), big, windowForClient(0, 0, 1366, 800, in), true},
		{"比工作区还宽：收到工作区那么宽，挪进来", windowForClient(-100, 50, 2000, 900, in), big, windowForClient(0, 50, 1920, 900, in), true},
		{"挪到右下角放不下的地方：大小改了顺带挪回来", windowForClient(1700, 700, 1280, 700, in), big, windowForClient(640, 232, 1280, 800, in), true},
		{"工作区取不到：不动", windowForClient(0, 0, 800, 600, in), nccRect{}, windowForClient(0, 0, 800, 600, in), false},
	}
	for _, c := range cases {
		got, changed := fitWindowRect(c.win, 96, c.work, in)
		if got != c.want || changed != c.changed {
			t.Errorf("%s：得到 %+v（changed=%v），应为 %+v（changed=%v）", c.name, got, changed, c.want, c.changed)
		}
	}
}
