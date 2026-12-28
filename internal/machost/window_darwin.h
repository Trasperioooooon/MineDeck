#pragma once
#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

static inline NSString *MDString(id value) {
    return [value isKindOfClass:NSString.class] ? value : @"";
}
static inline NSDictionary *MDObject(id value) {
    return [value isKindOfClass:NSDictionary.class] ? value : @{};
}
static inline NSNumber *MDBool(BOOL value) { return value ? @YES : @NO; }
NSDictionary *MDEvent(NSDictionary *event);

@interface MDWindow : NSWindow
- (CGFloat)titleHeight;
- (void)setButtonsEnabled:(BOOL)enabled;
@end

@interface MDSplashView : NSView
@property CGFloat pageZoom;
@property CGFloat titleHeight;
@property(strong) NSImage *image;
@end

@interface MDPage : WKWebView
@property CGFloat titleHeight;
@property(strong) NSMenu *context;
@end

@interface MDHost : NSObject <NSApplicationDelegate, NSWindowDelegate>
@property(strong) MDWindow *window;
@property(strong) MDSplashView *splash;
@property(strong) MDPage *page;
@property(strong) NSURL *base;
@property(strong) NSEvent *down;
@property(strong) id monitor;
@property NSSize design;
@property BOOL fitting;
@property BOOL minimized;
@property(strong) NSStatusItem *status;
@property(strong) NSMutableSet<NSMenu *> *tracking;
@property BOOL ending;
@property BOOL systemExit;
@property(strong) id activity;
@property BOOL revealed;
- (void)show;
- (void)command:(NSString *)op value:(NSString *)value;
- (void)requestQuit;
@end

@interface MDHost (Splash)
- (BOOL)showSplash:(NSData *)png config:(NSDictionary *)config;
- (void)removeSplash;
@end

@interface MDHost (Bridge) <WKNavigationDelegate, WKScriptMessageHandlerWithReply, WKUIDelegate>
- (void)installBridge:(NSDictionary *)config;
@end

@interface MDHost (Menus)
- (void)installMenus;
- (void)removeMenus;
- (void)cancelMenus;
@end

@interface MDHost (Files) <WKDownloadDelegate>
- (void)panel:(NSDictionary *)config;
@end

@interface MDHost (Sizing)
- (void)fitScreen;
- (void)applyBackground:(NSDictionary *)config;
- (void)updateZoom;
@end
