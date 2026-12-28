//go:build darwin && cgo

#import "shell_darwin.h"
#import <CoreServices/CoreServices.h>
#import "window_darwin.h"
#import "_cgo_export.h"

// 仅由主队列访问。异步派发时不捕获窗口，以免退出后再触碰已销毁的页面。
static MDHost *active;
static void closeHost(void);

static NSDictionary *decode(const char *s) {
    if (!s) return @{};
    NSData *data = [NSData dataWithBytes:s length:strlen(s)];
    return MDObject([NSJSONSerialization JSONObjectWithData:data options:0 error:NULL]);
}

NSDictionary *MDEvent(NSDictionary *event) {
    if (![NSJSONSerialization isValidJSONObject:event]) return @{};
    NSData *data = [NSJSONSerialization dataWithJSONObject:event options:0 error:NULL];
    NSString *text = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    if (!text) return @{};
    char *result = MDHandle((char *)text.UTF8String);
    NSDictionary *response = decode(result);
    free(result);
    return response;
}

void MDPost(const char *op, const char *arg) {
    @autoreleasepool {
        NSString *action = [NSString stringWithUTF8String:op];
        NSString *value = [NSString stringWithUTF8String:arg];
        dispatch_async(dispatch_get_main_queue(), ^{
            @try { [active command:MDString(action) value:MDString(value)]; }
            @catch (NSException *ex) { NSLog(@"MineDeck 窗口命令失败 %@", ex.name); }
        });
    }
}

int MDHandlesScheme(const char *scheme) {
    @autoreleasepool {
        NSString *name = [NSString stringWithUTF8String:scheme];
        NSURL *url = [NSURL URLWithString:[name stringByAppendingString:@"://minedeck"]];
        return url && [NSWorkspace.sharedWorkspace URLForApplicationToOpenURL:url] != nil;
    }
}

static void regularPolicy(void) {
    if (NSApp.activationPolicy != NSApplicationActivationPolicyRegular)
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
}

void MDAlert(const char *message) {
    @autoreleasepool {
        if (!NSThread.isMainThread || !NSScreen.mainScreen) return;
        [NSApplication sharedApplication];
        regularPolicy();
        [NSApp activateIgnoringOtherApps:YES];
        NSAlert *alert = [NSAlert new];
        alert.messageText = @"MineDeck 启动失败";
        alert.informativeText = MDString([NSString stringWithUTF8String:message]);
        [alert runModal];
    }
}

@implementation MDWindow
- (CGFloat)titleHeight {
    [self.contentView.superview layoutSubtreeIfNeeded];
    return NSHeight(self.frame) - NSHeight(self.contentLayoutRect);
}
- (void)setButtonsEnabled:(BOOL)enabled {
    for (NSInteger i = NSWindowCloseButton; i <= NSWindowZoomButton; i++)
        [self standardWindowButton:i].enabled = enabled;
}
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if (active.splash && (event.modifierFlags & NSEventModifierFlagCommand)) {
        NSString *key = event.charactersIgnoringModifiers.lowercaseString;
        if ([key isEqual:@"q"] || [key isEqual:@"w"]) return YES;
    }
    return [super performKeyEquivalent:event];
}
- (void)keyDown:(NSEvent *)event {} // 未处理的按键不触发系统提示音。
@end

@implementation MDPage
- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    NSPoint p = [self convertPoint:event.locationInWindow fromView:nil];
    CGFloat y = self.isFlipped ? p.y : NSHeight(self.bounds) - p.y;
    return y < self.titleHeight * self.pageZoom || [super acceptsFirstMouse:event];
}
@end

@implementation MDHost
- (BOOL)prepareWindow:(NSDictionary *)cfg hidden:(BOOL)hidden {
    if (!NSScreen.mainScreen) return NO;
    NSNumber *width = cfg[@"Width"], *height = cfg[@"Height"];
    if (![width isKindOfClass:NSNumber.class] || ![height isKindOfClass:NSNumber.class]) return NO;
    NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
        NSWindowStyleMaskResizable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskFullSizeContentView;
    MDWindow *w = [[MDWindow alloc] initWithContentRect:NSMakeRect(0,0,width.doubleValue,height.doubleValue)
        styleMask:style backing:NSBackingStoreBuffered defer:NO];
    if (!w) return NO;
    self.window = w;
    w.title = @"MineDeck";
    w.titleVisibility = NSWindowTitleHidden;
    w.titlebarAppearsTransparent = YES;
    w.toolbarStyle = NSWindowToolbarStyleUnifiedCompact;
    w.toolbar = [[NSToolbar alloc] initWithIdentifier:@"MineDeck.Window"];
    w.titlebarSeparatorStyle = NSTitlebarSeparatorStyleNone;
    w.collectionBehavior = NSWindowCollectionBehaviorFullScreenNone;
    w.tabbingMode = NSWindowTabbingModeDisallowed;
    w.releasedWhenClosed = NO;
    w.restorable = NO;
    w.delegate = self;
    if (hidden) {
        w.alphaValue = 0;
        w.ignoresMouseEvents = YES;
    }
    self.design = NSMakeSize(width.doubleValue,height.doubleValue);
    [w center];
    return YES;
}

- (BOOL)prepare:(NSDictionary *)cfg {
    self.base = [NSURL URLWithString:MDString(cfg[@"URL"])];
    if (!self.base) return NO;
    if (!self.window && ![self prepareWindow:cfg hidden:YES]) return NO;
    self.minimized = [cfg[@"Minimized"] isEqual:@YES];
    [self installBridge:cfg];
    if (!self.page) return NO;
    [self applyBackground:cfg];
    [self fitScreen];
    __weak MDHost *host = self;
    self.monitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskLeftMouseUp
        handler:^NSEvent *(NSEvent *e) {
            host.down = e.type == NSEventTypeLeftMouseDown && e.window == host.window ? e : nil;
            return e;
        }];
    return YES;
}

- (void)start {
    [self installMenus];
    if (self.minimized) [self.window orderBack:nil];
    else if (!self.splash) {
        [self.window makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
    }
    [self.page loadRequest:[NSURLRequest requestWithURL:self.base]];
    MDEvent(@{@"Kind":@"started"});
}

- (void)show {
    self.minimized = NO;
    [NSApp unhide:nil];
    if (self.window.miniaturized) [self.window deminiaturize:nil];
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
    [self show];
    return NO;
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
    if (!self.ending && !self.splash) [sender orderOut:nil];
    return NO;
}
- (void)requestQuit { MDEvent(@{@"Kind":@"quit", @"Splash":MDBool(self.splash != nil)}); }
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app {
    NSAppleEventDescriptor *event = NSAppleEventManager.sharedAppleEventManager.currentAppleEvent;
    NSAppleEventDescriptor *reason = [event paramDescriptorForKeyword:kAEQuitReason] ?:
        [event attributeDescriptorForKeyword:kAEQuitReason];
    OSType code = 0;
    switch (reason.descriptorType) {
        case typeEnumerated: code = reason.enumCodeValue; break;
        case typeType: code = reason.typeCodeValue; break;
        case typeSInt32:
        case typeUInt32: code = (OSType)reason.int32Value; break;
    }
    // 等待监护期间尚未创建服务器管理器，也没有能回复 NSTerminateLater 的退出协程。
    if (!self.page) {
        if (code == kAEReallyLogOut || code == kAERestart || code == kAEShutDown) return NSTerminateNow;
        return NSTerminateCancel;
    }
    uint32_t bytes = CFSwapInt32HostToBig(code);
    NSString *value = code ? [[NSString alloc] initWithBytes:&bytes length:4 encoding:NSISOLatin1StringEncoding] : @"";
    if (![MDEvent(@{@"Kind":@"quit", @"Reason":value, @"Splash":MDBool(self.splash != nil)})[@"value"] isEqual:@YES])
        return NSTerminateCancel;
    self.systemExit = YES;
    __weak MDHost *host = self;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 40 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        if (host.systemExit) [NSApp replyToApplicationShouldTerminate:YES];
    });
    return NSTerminateLater;
}

- (void)applicationWillTerminate:(NSNotification *)note {
    // 系统退出时 terminate: 不返回到 runWindow 的清理代码。
    closeHost();
}

- (void)command:(NSString *)op value:(NSString *)value {
    MDWindow *w = self.window;
    if ([op isEqual:@"panel"]) {
        [self panel:decode(value.UTF8String)];
    } else if ([op isEqual:@"active"] && !self.activity) {
        self.activity = [NSProcessInfo.processInfo beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep
            reason:@"服务器正在运行"];
    } else if ([op isEqual:@"idle"] && self.activity) {
        [NSProcessInfo.processInfo endActivity:self.activity];
        self.activity = nil;
    } else if ([op isEqual:@"ask"] && !self.ending) {
        [self show];
        [self.page evaluateJavaScript:value completionHandler:nil];
        if (!NSApp.active) [NSApp requestUserAttention:NSInformationalRequest];
    } else if ([op isEqual:@"reveal"] && !self.revealed) {
        [self updateZoom];
        self.revealed = YES;
        if (self.splash) [self removeSplash];
        else {
            if (self.minimized) [w orderOut:nil];
            w.ignoresMouseEvents = NO;
            w.alphaValue = 1;
        }
    } else if ([op isEqual:@"ending"]) {
        self.ending = YES;
        [self.page evaluateJavaScript:@"window.__mdQuitting?.()" completionHandler:nil];
        [w setButtonsEnabled:NO];
    } else if ([op isEqual:@"stop"]) {
        [self cancelMenus];
        if (self.systemExit) {
            self.systemExit = NO;
            [NSApp replyToApplicationShouldTerminate:YES];
            return;
        }
        if (w.attachedSheet) [w endSheet:w.attachedSheet];
        // stop: 必须在外层事件循环中执行，否则只退出菜单或面板。
        CFRunLoopPerformBlock(CFRunLoopGetMain(), kCFRunLoopDefaultMode, ^{
            [NSApp stop:nil];
            NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint
                modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
            [NSApp postEvent:wake atStart:YES];
        });
        CFRunLoopWakeUp(CFRunLoopGetMain());
    } else if ([op isEqual:@"eval"]) {
        [self.page evaluateJavaScript:value completionHandler:nil];
    } else if ([op isEqual:@"appearance"]) {
        w.appearance = [value isEqual:@"dark"] ? [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua] :
            [value isEqual:@"light"] ? [NSAppearance appearanceNamed:NSAppearanceNameAqua] : nil;
    } else if (self.ending) return;
    else if ([op isEqual:@"show"]) [self show];
    else if ([op isEqual:@"hostWinHide"]) [w orderOut:nil];
    else if ([op isEqual:@"hostWinClose"]) [w performClose:nil];
    else if ([op isEqual:@"hostWinMin"]) [w miniaturize:nil];
    else if ([op isEqual:@"hostWinDrag"]) {
        if (self.down && (NSEvent.pressedMouseButtons & 1)) [w performWindowDragWithEvent:self.down];
    } else if ([op isEqual:@"hostWinMaxToggle"]) {
        NSString *action = MDString([NSUserDefaults.standardUserDefaults persistentDomainForName:NSGlobalDomain][@"AppleActionOnDoubleClick"]).lowercaseString;
        if ([action isEqual:@"minimize"]) [w miniaturize:nil];
        else if (![action isEqual:@"none"]) [w performZoom:nil];
    }
}

- (void)detach {
    [self removeMenus];
    if (self.activity) [NSProcessInfo.processInfo endActivity:self.activity];
    if (self.monitor) [NSEvent removeMonitor:self.monitor];
    [self.page.configuration.userContentController removeScriptMessageHandlerForName:@"mineDeck"];
    self.page.navigationDelegate = nil;
    self.page.UIDelegate = nil;
    self.window.delegate = nil;
    [self.window orderOut:nil];
    [self.window close];
    NSApp.delegate = nil;
}
@end

// 启动画面和网页共用同一个宿主，网页就绪时只移除覆盖视图。
static void prepareHost(void) {
    if (active) return;
    [NSApplication sharedApplication];
    active = [MDHost new];
    NSApp.delegate = active;
}

static void closeHost(void) {
    [active detach];
    active = nil;
}

int MDShowSplash(const char *config, const void *png, size_t length) {
    @autoreleasepool {
        if (!NSThread.isMainThread || active) return 0;
        @try {
            prepareHost();
            NSDictionary *cfg = decode(config);
            if ([active prepareWindow:cfg hidden:NO]) {
                regularPolicy();
                if ([active showSplash:[NSData dataWithBytes:png length:length] config:cfg]) return 1;
            }
        } @catch (NSException *ex) {
            NSLog(@"MineDeck 无法显示启动画面 %@", ex.name);
        }
        closeHost();
        return 0;
    }
}

void MDCloseSplash(void) {
    @autoreleasepool {
        if (active.splash && !active.page) closeHost();
    }
}

static BOOL runWindow(const char *config) {
    @autoreleasepool {
        BOOL started = NO;
        @try {
            [NSUserDefaults.standardUserDefaults registerDefaults:@{
                @"WebAutomaticQuoteSubstitutionEnabled":@NO, @"WebAutomaticDashSubstitutionEnabled":@NO,
                @"WebAutomaticTextReplacementEnabled":@NO, @"WebAutomaticSpellingCorrectionEnabled":@NO,
                @"WebContinuousSpellCheckingEnabled":@NO }];
            prepareHost();
            if (![active prepare:decode(config)]) return 0;
            regularPolicy();
            [active start];
            started = YES;
            [NSApp run];
        } @catch (NSException *ex) {
            NSLog(@"MineDeck 窗口异常 %@", ex.name);
        } @finally {
            closeHost();
        }
        return started;
    }
}

int MDRun(const char *config) {
    if (runWindow(config)) return 1;
    // 先释放窗口及其自动释放池，再撤掉程序坞入口。浏览器回退模式没有 AppKit 循环。
    @autoreleasepool {
        if (![NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited] &&
            ![NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory]) {
            NSLog(@"MineDeck 无法切换到后台模式");
        }
    }
    return 0;
}
