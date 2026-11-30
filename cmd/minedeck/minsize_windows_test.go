package main

import (
	"testing"
	"unsafe"
)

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
	if _, ok := pageZoom(1280, 0, 96); ok {
		t.Error("客户区高是 0 时不该改缩放")
	}
	if _, ok := pageZoom(-1, 800, 96); ok {
		t.Error("客户区宽是负的时不该改缩放")
	}
	if z, ok := pageZoom(1280, 800, 0); !ok || z != 1 {
		t.Errorf("取不到 DPI 按 96 算，1280×800 应不缩：%v %v", z, ok)
	}
	// 下限用字面量钉住：100×100 按比例只有 0.078，拉到 0.25
	if z, ok := pageZoom(100, 100, 96); !ok || z != 0.25 {
		t.Errorf("客户区 100×100 的缩放应拉到下限 0.25，实际 %v（ok=%v）", z, ok)
	}
}

// 窗口该怎么摆（fitWindowRect）：大小收进「最小客户区到工作区」；大小改了，或者 place 为真（拖动的路上换过 DPI），再挪进工作区；
// place 为假、大小合适的不动。包括非 96 的 DPI，和工作区左上角不在 (0, 0) 的：左边副屏的负坐标、顶上的任务栏、上面的副屏。
func TestFitWindowRect(t *testing.T) {
	in8, in10, in12 := frameInsets{8, 8, 8}, frameInsets{10, 10, 10}, frameInsets{12, 12, 12}
	big := nccRect{0, 0, 1920, 1032}
	small := nccRect{0, 0, 1366, 720}
	cases := []struct {
		name    string
		dpi     uint32
		in      frameInsets
		win     nccRect
		work    nccRect
		place   bool
		want    nccRect
		changed bool
	}{
		{"大小在范围里：不动", 96, in8, windowForClient(100, 50, 1400, 900, in8), big, false, windowForClient(100, 50, 1400, 900, in8), false},
		{"大小在范围里、一半拖出了屏幕：也不动", 96, in8, windowForClient(1800, 900, 1280, 800, in8), big, false, windowForClient(1800, 900, 1280, 800, in8), false},
		{"同上，但这一路换过 DPI：挪回来", 96, in8, windowForClient(1800, 900, 1280, 800, in8), big, true, windowForClient(640, 232, 1280, 800, in8), true},
		{"换过 DPI、本来就在工作区里：不动", 96, in8, windowForClient(100, 50, 1400, 900, in8), big, true, windowForClient(100, 50, 1400, 900, in8), false},
		{"工作区变矮了：收到工作区那么高，挪进工作区", 96, in8, windowForClient(40, 100, 1280, 800, in8), small, false, windowForClient(40, 0, 1280, 720, in8), true},
		{"工作区又变大了：放大到最小客户区", 96, in8, windowForClient(0, 0, 1366, 720, in8), big, false, windowForClient(0, 0, 1366, 800, in8), true},
		{"比工作区还宽：收到工作区那么宽，挪进来", 96, in8, windowForClient(-100, 50, 2000, 900, in8), big, false, windowForClient(0, 50, 1920, 900, in8), true},
		{"挪到右下角放不下的地方：大小改了顺带挪回来", 96, in8, windowForClient(1700, 700, 1280, 700, in8), big, false, windowForClient(640, 232, 1280, 800, in8), true},
		{"工作区取不到：不动", 96, in8, windowForClient(0, 0, 800, 600, in8), nccRect{}, true, windowForClient(0, 0, 800, 600, in8), false},
		{"150% 的笔记本：1920×1200 的客户区收到工作区那么高", 144, in12, windowForClient(0, 0, 1920, 1200, in12), nccRect{0, 0, 1920, 1008}, false,
			windowForClient(0, 0, 1920, 1008, in12), true},
		{"150% 的 2560×1440：从小屏来的 1920×1008 长回 1920×1200", 144, in12, windowForClient(100, 100, 1920, 1008, in12), nccRect{0, 0, 2560, 1368}, false,
			windowForClient(100, 100, 1920, 1200, in12), true},
		{"任务栏在顶上、窗口压着它，换过 DPI：挪到任务栏下面", 96, in8, windowForClient(100, 10, 1280, 800, in8), nccRect{0, 48, 1920, 1080}, true,
			windowForClient(100, 48, 1280, 800, in8), true},
		{"任务栏在顶上、窗口压着它，大小合适没换 DPI：不动", 96, in8, windowForClient(100, 10, 1280, 800, in8), nccRect{0, 48, 1920, 1080}, false,
			windowForClient(100, 10, 1280, 800, in8), false},
		{"任务栏在顶上的 1366×768：收矮，贴着任务栏下沿", 96, in8, windowForClient(50, 60, 1280, 800, in8), nccRect{0, 48, 1366, 768}, false,
			windowForClient(50, 48, 1280, 720, in8), true},
		{"左边的副屏（负坐标）、1366×768 的 100%", 96, in8, windowForClient(-1300, 20, 1280, 800, in8), nccRect{-1366, 0, 0, 728}, false,
			windowForClient(-1300, 0, 1280, 728, in8), true},
		{"左边的副屏（负坐标）、150%：宽高都收到工作区、贴左上", 144, in12, windowForClient(-1900, 30, 1920, 1200, in12), nccRect{-1920, 0, 0, 1008}, false,
			windowForClient(-1920, 0, 1920, 1008, in12), true},
		{"上面的副屏（负坐标）、125%，换过 DPI：挪进来", 120, in10, windowForClient(100, -50, 1600, 1000, in10), nccRect{0, -1080, 1920, 0}, true,
			windowForClient(100, -1000, 1600, 1000, in10), true},
	}
	for _, c := range cases {
		got, changed := fitWindowRect(c.win, c.dpi, c.work, c.in, c.place)
		if got != c.want || changed != c.changed {
			t.Errorf("%s：得到 %+v（changed=%v），应为 %+v（changed=%v）", c.name, got, changed, c.want, c.changed)
		}
	}
}

// 换 DPI 时（dpiChangeRect）：大小收进建议矩形所在那块屏的「最小客户区到工作区」；用户正拖着时只改大小、不挪，别的时候挪进工作区。
// 场景是笔记本 1920×1080、150%（主屏，工作区 1920×1008）在左，外接屏 1920×1080、100%（工作区 1920×1032）在右。
func TestDPIChangeRect(t *testing.T) {
	in8, in10, in12 := frameInsets{8, 8, 8}, frameInsets{10, 10, 10}, frameInsets{12, 12, 12}
	laptop := nccRect{0, 0, 1920, 1008}
	external := nccRect{1920, 0, 3840, 1032}
	cases := []struct {
		name      string
		suggested nccRect
		dpi       uint32
		work      nccRect
		in        frameInsets
		moving    bool
		want      nccRect
	}{
		{"外接屏拖到笔记本上（拖着）：逻辑 1280×800 是 1920×1200 物理像素，只收高、不挪", windowForClient(200, 50, 1920, 1200, in12), 144, laptop, in12, true,
			windowForClient(200, 50, 1920, 1008, in12)},
		{"同上但没在拖（Win+Shift+方向键、改了缩放）：收高再挪进工作区", windowForClient(200, 50, 1920, 1200, in12), 144, laptop, in12, false,
			windowForClient(0, 0, 1920, 1008, in12)},
		{"笔记本拖回外接屏（拖着）：逻辑 1280×672 长回 1280×800、不挪", windowForClient(2000, 100, 1280, 672, in8), 96, external, in8, true,
			windowForClient(2000, 100, 1280, 800, in8)},
		{"放得下、在工作区里：照建议矩形", windowForClient(2100, 100, 1280, 800, in8), 96, external, in8, false,
			windowForClient(2100, 100, 1280, 800, in8)},
		{"建议矩形按比例缩、舍入少了一像素：拉回最小客户区", windowForClient(10, 10, 1599, 999, in10), 120, nccRect{0, 0, 2400, 1400}, in10, false,
			windowForClient(10, 10, 1600, 1000, in10)},
		{"工作区取不到：照建议矩形", windowForClient(200, 50, 1920, 1200, in12), 144, nccRect{}, in12, false,
			windowForClient(200, 50, 1920, 1200, in12)},
	}
	for _, c := range cases {
		if got := dpiChangeRect(c.suggested, c.dpi, c.work, c.in, c.moving); got != c.want {
			t.Errorf("%s：得到 %+v，应为 %+v", c.name, got, c.want)
		}
	}
}

var testMinMaxOverride minMaxInfo // 冒充系统给的 MINMAXINFO（放在包级变量里的缘由见 frameless_windows_test.go）

// 换 DPI 那一下摆窗口时（minTrackOverride 设着），最小尺寸按建议矩形那块屏和新 DPI 量，不按窗口眼下所在的屏。
func TestApplyMinTrackSizeOverride(t *testing.T) {
	work := nccRect{0, 0, 1920, 1008}
	minTrackOverride = &minTrackBasis{dpi: 144, work: work}
	defer func() { minTrackOverride = nil }()
	testMinMaxOverride = minMaxInfo{}
	applyMinTrackSize(0, uintptr(unsafe.Pointer(&testMinMaxOverride)))
	w, h := minTrackSize(144, 1920, 1008, windowFrameInsets(144))
	if got := testMinMaxOverride.MinTrackSize; got != (point{X: w, Y: h}) {
		t.Errorf("按 144 DPI、1920×1008 的工作区量，最小尺寸应为 %d×%d，实际 %+v", w, h, got)
	}
	if h != 1008+windowFrameInsets(144).Bottom {
		t.Errorf("1920×1200 的最小客户区应收到工作区那么高：最小窗口高 %d", h)
	}
}

// 最大化或最小化以后还原时要不要把位置也挪进当前工作区（restoreNeedsPlace），以及配合 fitWindowRect 还原到更小或换了任务栏位置的显示器。
func TestRestoreNeedsPlace(t *testing.T) {
	cases := []struct {
		name            string
		dirty           bool
		prevMon, curMon uintptr
		want            bool
	}{
		{"同一块屏且期间没变化：只检查大小，不挪用户原位", false, 1, 1, false},
		{"同一块屏但期间换过 DPI 或工作区变过：挪进工作区", true, 1, 1, true},
		{"最大化期间挪到了另一块屏（如 Win+Shift+方向键）：挪进新屏工作区", false, 1, 2, true},
		{"显示器句柄取不到且没标记变化：不强挪", false, 0, 2, false},
		{"显示器句柄取不到但标记了变化：仍挪进工作区", true, 0, 0, true},
	}
	for _, c := range cases {
		if got := restoreNeedsPlace(c.dirty, c.prevMon, c.curMon); got != c.want {
			t.Errorf("%s：得到 %v，应为 %v", c.name, got, c.want)
		}
	}

	// 外接 100% 屏上最大化后挪到 150% 笔记本屏（工作区 1920×1008），还原出 1920×1200 物理客户区：收高并落在工作区里
	in12 := frameInsets{12, 12, 12}
	laptop := nccRect{0, 0, 1920, 1008}
	got, changed := fitWindowRect(windowForClient(100, 60, 1920, 1200, in12), 144, laptop, in12, restoreNeedsPlace(true, 1, 2))
	want := windowForClient(0, 0, 1920, 1008, in12)
	if !changed || got != want {
		t.Errorf("150%% 笔记本屏还原后应收到 %+v，实际 %+v（changed=%v）", want, got, changed)
	}

	// 同 100% DPI 跨屏（Win+Shift+方向键到任务栏在顶上的副屏），大小未超但顶边压到任务栏：place 为真，挪进工作区
	in8 := frameInsets{8, 8, 8}
	topBarMon := nccRect{1920, 48, 3840, 1080}
	got2, changed2 := fitWindowRect(windowForClient(2020, 10, 1280, 800, in8), 96, topBarMon, in8, restoreNeedsPlace(false, 1, 2))
	want2 := windowForClient(2020, 48, 1280, 800, in8)
	if !changed2 || got2 != want2 {
		t.Errorf("跨到顶任务栏副屏还原后应挪到 %+v，实际 %+v（changed=%v）", want2, got2, changed2)
	}
}
