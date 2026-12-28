//go:build darwin && cgo

#import "window_darwin.h"

static NSInteger port(NSString *scheme, NSInteger value) {
    if (value) return value;
    return [scheme isEqual:@"https"] ? 443 : 80;
}

@implementation MDHost (Bridge)
- (void)installBridge:(NSDictionary *)config {
    WKWebViewConfiguration *settings = [WKWebViewConfiguration new];
    WKUserContentController *controller = settings.userContentController;
    [controller addScriptMessageHandlerWithReply:self contentWorld:WKContentWorld.pageWorld name:@"mineDeck"];
    MDWindow *w = self.window;
    CGFloat height = w.titleHeight;
    NSButton *green = [w standardWindowButton:NSWindowZoomButton];
    NSRect button = [green convertRect:green.bounds toView:nil];
    NSDictionary *data = @{@"platform":@"darwin", @"trafficWidth":@(NSMaxX(button)),
        @"titleHeight":@(height), @"fullscreen":@NO, @"boot":MDString(config[@"Boot"]),
        @"season":MDString(config[@"Season"]), @"splash":MDBool(self.splash != nil)};
    NSData *json = [NSJSONSerialization dataWithJSONObject:data options:0 error:NULL];
    NSString *payload = [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
    NSString *script = [NSString stringWithFormat:
        @"(() => {const host = %@; window.__MD_HOST = host; window.__MD_BOOT = host.boot; window.__MD_SEASON = host.season;"
         "const send = (fn,args) => window.webkit.messageHandlers.mineDeck.postMessage({fn,args});"
         "for(const fn of ['hostReady','hostWinDrag','hostWinMin','hostWinMaxToggle','hostWinClose','hostWinIsMax',"
         "'hostOpenURL','hostDblClickTime','hostPageHeld','hostCloseAck','hostWinHide','hostWinQuit']) window[fn]=(...args)=>send(fn,args);"
         "const observe=()=>{const root = document.documentElement, update=()=>send('appearance',[root.dataset.themePref || 'auto']);"
         "if(root){new MutationObserver(update).observe(root,{attributes:true,attributeFilter:['data-theme-pref']});update();}};"
         "if(document.documentElement)observe();else document.addEventListener('DOMContentLoaded',observe,{once:true});"
         "})();",payload];
    [controller addUserScript:[[WKUserScript alloc] initWithSource:script
        injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES]];
    self.page = [[MDPage alloc] initWithFrame:w.contentView.bounds configuration:settings];
    if (!self.page) return;
    self.page.titleHeight = height;
    self.page.navigationDelegate = self;
    self.page.UIDelegate = self;
    self.page.allowsMagnification = NO;
    self.page.allowsBackForwardNavigationGestures = NO;
    if (self.splash) {
        // WebKit 按窗口遮挡状态和视图及其祖先的隐藏状态判断可见性。
        // 在同一内容视图中叠放，网页仍能收到首屏就绪所需的动画帧。
        self.page.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        [w.contentView addSubview:self.page positioned:NSWindowBelow relativeTo:self.splash];
    } else {
        w.contentView = self.page;
        [w makeFirstResponder:self.page];
    }
}

- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message
                  replyHandler:(void (^)(id, NSString *))reply {
    WKFrameInfo *frame = message.frameInfo;
    WKSecurityOrigin *origin = frame.securityOrigin;
    NSURL *base = self.base;
    if (!frame.isMainFrame || message.webView != self.page || ![origin.protocol isEqual:base.scheme] ||
        ![origin.host isEqual:base.host] || port(origin.protocol, origin.port) != port(base.scheme,base.port.integerValue)) {
        reply(nil,@"只允许本机界面的主页面调用");
        return;
    }
    NSDictionary *response = MDEvent(@{@"Kind":@"bridge", @"Main":MDBool(frame.isMainFrame),
        @"Scheme":origin.protocol, @"Host":origin.host, @"Port":@(origin.port),
        @"Zoomed":MDBool(self.window.zoomed), @"Millis":@(lround(NSEvent.doubleClickInterval * 1000)),
        @"Body":MDObject(message.body)});
    if (!response[@"value"]) {
        reply(nil,MDString(response[@"error"]).length ? response[@"error"] : @"无效的窗口调用");
        return;
    }
    reply(response[@"value"],nil);
}

- (void)webView:(WKWebView *)view decidePolicyForNavigationAction:(WKNavigationAction *)action
 decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    if (action.targetFrame && !action.targetFrame.mainFrame) { decide(WKNavigationActionPolicyAllow); return; }
    NSString *result = MDString(MDEvent(@{@"Kind":@"policy", @"URL":MDString(action.request.URL.absoluteString),
        @"Popup":MDBool(!action.targetFrame), @"Download":MDBool(action.shouldPerformDownload)})[@"value"]);
    decide([result isEqual:@"download"] ? WKNavigationActionPolicyDownload :
        [result isEqual:@"allow"] ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)view decidePolicyForNavigationResponse:(WKNavigationResponse *)response
 decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
    if (!response.isForMainFrame) { decide(WKNavigationResponsePolicyAllow); return; }
    NSURLResponse *res = response.response;
    NSString *header = [res isKindOfClass:NSHTTPURLResponse.class] ?
        [(NSHTTPURLResponse *)res valueForHTTPHeaderField:@"Content-Disposition"] : nil;
    BOOL attachment = [header.lowercaseString hasPrefix:@"attachment"];
    NSString *result = MDString(MDEvent(@{@"Kind":@"policy", @"URL":MDString(res.URL.absoluteString),
        @"Response":@YES, @"Download":MDBool(attachment || !response.canShowMIMEType)})[@"value"]);
    decide([result isEqual:@"download"] ? WKNavigationResponsePolicyDownload :
        [result isEqual:@"allow"] ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)view {
    if (self.ending) return;
    NSURL *url = view.URL;
    if (![MDEvent(@{@"Kind":@"navigate",@"URL":MDString(url.absoluteString)})[@"value"] isEqual:@YES]) url = self.base;
    // reload 会尝试恢复上个进程选择的文件，新进程没有读取权限。
    NSURLRequest *request = [NSURLRequest requestWithURL:url];
    NSString *action = MDString(MDEvent(@{@"Kind":@"crash"})[@"value"]);
    if ([action isEqual:@"reload"]) {
        [view loadRequest:request];
        return;
    }
    [self show];
    NSAlert *alert = [NSAlert new];
    alert.messageText = @"界面多次意外退出";
    [alert addButtonWithTitle:@"重新载入"];
    [alert addButtonWithTitle:[action isEqual:@"stopAndQuit"] ? @"停止服务器并退出" : @"退出"];
    [alert beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
        if (self.ending) return;
        if (result == NSAlertFirstButtonReturn) [view loadRequest:request];
        else if (result == NSAlertSecondButtonReturn) MDEvent(@{@"Kind":@"quitAfterCrash"});
    }];
}
@end
