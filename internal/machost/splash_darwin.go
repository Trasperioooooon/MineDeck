//go:build darwin && cgo

package machost

/*
#include "shell_darwin.h"
#import "window_darwin.h"

typedef struct {
    int windows, visible, disabled, enabled, splash, page, covered;
    NSInteger number;
    double width, height, screenWidth, screenHeight;
} MDSplashState;

static MDSplashState splashState(void) {
    @autoreleasepool {
        MDSplashState state = {0};
        NSWindow *w = nil;
        for (NSWindow *candidate in NSApp.windows) {
            if (![candidate isKindOfClass:MDWindow.class]) continue;
            state.windows++;
            w = candidate;
        }
        if (!w.delegate) return state;
        MDHost *host = (MDHost *)w.delegate;
        state.number = w.windowNumber;
        state.visible = w.visible && w.alphaValue == 1;
        NSArray *views = w.contentView.subviews;
        for (NSView *view in views)
            if ([view isKindOfClass:MDSplashView.class]) state.splash++;
        state.page = host.page.window == w && !host.page.hiddenOrHasHiddenAncestor;
        if (state.splash == 1 && state.page && host.splash.superview == w.contentView) {
            state.covered = [views indexOfObjectIdenticalTo:host.page] < [views indexOfObjectIdenticalTo:host.splash]
                && !host.splash.hiddenOrHasHiddenAncestor && NSEqualRects(host.splash.frame, host.page.frame);
        }
        state.width = NSWidth(w.frame);
        state.height = NSHeight(w.frame);
        state.screenWidth = NSWidth(w.screen.visibleFrame);
        state.screenHeight = NSHeight(w.screen.visibleFrame);
        for (NSInteger i = NSWindowCloseButton; i <= NSWindowZoomButton; i++) {
            NSButton *button = [w standardWindowButton:i];
            if (button.enabled) state.enabled++;
            else if (button) state.disabled++;
        }
        return state;
    }
}
*/
import "C"
import "unsafe"

type nativeSplash struct{ zoom Handler }

func NewSplash() Splash { return &nativeSplash{} }

func (s *nativeSplash) Show(cfg Config, zoom Handler) bool {
	p := encodeConfig(cfg)
	if p == nil {
		return false
	}
	defer C.free(unsafe.Pointer(p))
	s.zoom = zoom
	handle = zoom
	defer func() { handle = nil }()
	return C.MDShowSplash(p, unsafe.Pointer(unsafe.SliceData(splashPNG)), C.size_t(len(splashPNG))) != 0
}

func (s *nativeSplash) Pump() {
	handle = s.zoom
	defer func() { handle = nil }()
	C.MDPumpSplash()
}

// 只有 Run 接管前中止启动才需要在这里关闭窗口。
func (*nativeSplash) Close() { C.MDCloseSplash() }

// 真窗口用例枚举 AppKit 中的所有 MDWindow，也包括已经移出屏幕的窗口。
func splashState() C.MDSplashState { return C.splashState() }
