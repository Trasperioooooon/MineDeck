//go:build darwin && cgo

#import "window_darwin.h"

@implementation MDHost (Sizing)
- (void)fitScreen {
    NSWindow *w = self.window;
    // 最小化时 screen 可能为空，恢复后按实际所在的显示器计算。
    if (!w || w.miniaturized || (w.styleMask & NSWindowStyleMaskFullScreen)) return;
    NSScreen *screen = w.screen ?: NSScreen.mainScreen;
    if (!screen || self.fitting || (!self.page && !self.splash)) return;
    self.fitting = YES;
    NSRect area = screen.visibleFrame;
    // FullSizeContentView 让内容区覆盖标题栏，窗口和页面共用同一组逻辑尺寸。
    w.contentMinSize = NSMakeSize(MIN(self.design.width, NSWidth(area)), MIN(self.design.height, NSHeight(area)));
    NSRect frame = w.frame;
    frame.size.width = MIN(MAX(frame.size.width, w.contentMinSize.width), NSWidth(area));
    frame.size.height = MIN(MAX(frame.size.height, w.contentMinSize.height), NSHeight(area));
    frame.origin.x = MIN(MAX(NSMinX(area), frame.origin.x), NSMaxX(area) - NSWidth(frame));
    frame.origin.y = MIN(MAX(NSMinY(area), frame.origin.y), NSMaxY(area) - NSHeight(frame));
    if (!NSEqualRects(frame,w.frame)) [w setFrame:frame display:YES];
    self.fitting = NO;
    [self updateZoom];
}

- (void)updateZoom {
    if ((!self.page && !self.splash) || self.fitting || self.window.miniaturized) return;
    NSSize size = self.window.contentView.bounds.size;
    id value = MDEvent(@{@"Kind":@"zoom", @"Width":@(size.width), @"Height":@(size.height)})[@"value"];
    if (![value isKindOfClass:NSNumber.class]) return;
    double zoom = [value doubleValue];
    if (zoom <= 0) return;
    if (self.splash) {
        self.splash.pageZoom = zoom;
        self.splash.needsDisplay = YES;
    }
    if (self.page && zoom != self.page.pageZoom) self.page.pageZoom = zoom;
}

- (void)windowDidResize:(NSNotification *)note { [self updateZoom]; }
- (void)windowDidDeminiaturize:(NSNotification *)note { [self fitScreen]; }
- (void)windowDidChangeScreen:(NSNotification *)note { [self fitScreen]; }
- (void)applicationDidChangeScreenParameters:(NSNotification *)note { [self fitScreen]; }
- (NSRect)windowWillUseStandardFrame:(NSWindow *)window defaultFrame:(NSRect)frame {
    return window.screen ? window.screen.visibleFrame : frame;
}

- (void)applyBackground:(NSDictionary *)config {
    NSString *mode = [NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    NSString *hex = MDString(config[@"Color"]);
    if (!hex.length) hex = MDString(config[[mode isEqual:NSAppearanceNameDarkAqua] ? @"Dark" : @"Light"]);
    if (hex.length != 7 || ![hex hasPrefix:@"#"]) return;
    unsigned rgb;
    NSScanner *scanner = [NSScanner scannerWithString:[hex substringFromIndex:1]];
    if (![scanner scanHexInt:&rgb] || !scanner.atEnd) return;
    self.window.backgroundColor = [NSColor colorWithSRGBRed:(rgb>>16)/255.0 green:((rgb>>8)&255)/255.0
        blue:(rgb&255)/255.0 alpha:1];
    self.page.underPageBackgroundColor = self.window.backgroundColor;
}
@end
