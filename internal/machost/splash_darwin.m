//go:build darwin && cgo

#import "shell_darwin.h"
#import "window_darwin.h"

@implementation MDSplashView
- (void)drawRect:(NSRect)dirty {
    // 网页在下方加载，图标和字标以外的区域也要盖住。
    [self.window.backgroundColor setFill];
    NSRectFill(dirty);
    // 网页用宿主测得的标题栏高度作为 CSS 高度，和启动画面一起按页面比例缩放。
    CGFloat zoom = self.pageZoom;
    NSSize size = self.image.size;
    CGFloat width = size.width * zoom, height = size.height * zoom;
    NSRect rect = NSMakeRect(NSMidX(self.bounds) - width / 2,
        NSMidY(self.bounds) - (self.titleHeight * zoom + height) / 2, width, height);
    rect = [self backingAlignedRect:rect options:NSAlignAllEdgesNearest];
    [self.image drawInRect:rect fromRect:NSZeroRect operation:NSCompositingOperationSourceOver
        fraction:1 respectFlipped:YES hints:@{NSImageHintInterpolation:@(NSImageInterpolationNone)}];
}
@end

@implementation MDHost (Splash)
- (BOOL)showSplash:(NSData *)png config:(NSDictionary *)config {
    NSImage *image = [[NSImage alloc] initWithData:png];
    if (!image) return NO;
    image.cacheMode = NSImageCacheNever;
    MDWindow *w = self.window;
    w.excludedFromWindowsMenu = YES;
    NSView *content = w.contentView;
    content.wantsLayer = YES;
    MDSplashView *view = [[MDSplashView alloc] initWithFrame:content.bounds];
    view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    view.titleHeight = w.titleHeight;
    view.pageZoom = 1;
    view.image = image;
    view.accessibilityElement = YES;
    view.accessibilityRole = NSAccessibilityImageRole;
    view.accessibilityLabel = @"MineDeck";
    self.splash = view;
    [content addSubview:view];
    [self applyBackground:config];
    [self fitScreen];
    [self show];
    [w setButtonsEnabled:NO];
    [w displayIfNeeded];
    return YES;
}

- (void)removeSplash {
    [self.splash removeFromSuperview];
    self.splash = nil;
    if (!self.ending) {
        [self.window setButtonsEnabled:YES];
        [self.window makeFirstResponder:self.page];
    }
}
@end

void MDPumpSplash(void) {
    @autoreleasepool {
        // run 会调用 finishLaunching。等待时只派发事件，不提前执行应用启动流程。
        NSEvent *event = [NSApp nextEventMatchingMask:NSEventMaskAny
            untilDate:[NSDate dateWithTimeIntervalSinceNow:0.03] inMode:NSDefaultRunLoopMode dequeue:YES];
        if (event) [NSApp sendEvent:event];
        [NSApp updateWindows];
    }
}
