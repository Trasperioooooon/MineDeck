//go:build darwin && cgo

#import "window_darwin.h"

static NSString *transferID(WKDownload *download) {
    return [NSString stringWithFormat:@"%p",download];
}

@implementation MDHost (Files)
- (void)panel:(NSDictionary *)config {
    if (self.window.attachedSheet || self.ending) {
        MDEvent(@{@"Kind":@"panel", @"Path":@""});
        return;
    }
    NSSavePanel *panel;
    if ([config[@"save"] isEqual:@YES]) {
        panel = NSSavePanel.savePanel;
        panel.nameFieldStringValue = MDString(config[@"name"]);
    } else {
        NSOpenPanel *picker = NSOpenPanel.openPanel;
        picker.canChooseDirectories = YES;
        picker.canChooseFiles = NO;
        picker.canCreateDirectories = YES;
        panel = picker;
    }
    panel.title = MDString(config[@"title"]);
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse answer) {
        NSString *path = answer == NSModalResponseOK ? MDString(panel.URL.path) : @"";
        MDEvent(@{@"Kind":@"panel", @"Path":path});
    }];
}

- (void)webView:(WKWebView *)view runOpenPanelWithParameters:(WKOpenPanelParameters *)params
 initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))complete {
    if (!frame.isMainFrame || self.window.attachedSheet || self.ending) { complete(nil); return; }
    NSOpenPanel *picker = NSOpenPanel.openPanel;
    picker.canChooseDirectories = params.allowsDirectories;
    picker.canChooseFiles = !params.allowsDirectories;
    picker.allowsMultipleSelection = params.allowsMultipleSelection;
    [picker beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
        complete(result == NSModalResponseOK ? picker.URLs : nil);
    }];
}

- (void)webView:(WKWebView *)view navigationAction:(WKNavigationAction *)action didBecomeDownload:(WKDownload *)download {
    download.delegate = self;
}
- (void)webView:(WKWebView *)view navigationResponse:(WKNavigationResponse *)response didBecomeDownload:(WKDownload *)download {
    download.delegate = self;
}
- (void)download:(WKDownload *)download decideDestinationUsingResponse:(NSURLResponse *)response
 suggestedFilename:(NSString *)suggested completionHandler:(void (^)(NSURL *))complete {
    NSString *decision = MDString(MDEvent(@{@"Kind":@"policy", @"Download":@YES, @"Response":@YES,
        @"URL":MDString(response.URL.absoluteString)})[@"value"]);
    if (self.ending || self.window.attachedSheet || ![decision isEqual:@"download"]) { complete(nil); return; }
    NSSavePanel *panel = NSSavePanel.savePanel;
    panel.nameFieldStringValue = MDString(MDEvent(@{@"Kind":@"suggest", @"Name":MDString(suggested)})[@"value"]);
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse answer) {
        if (answer != NSModalResponseOK || self.ending) { complete(nil); return; }
        NSDictionary *result = MDEvent(@{@"Kind":@"destination", @"ID":transferID(download), @"Path":MDString(panel.URL.path)});
        NSString *path = MDString(result[@"value"]);
        complete(path.length ? [NSURL fileURLWithPath:path] : nil);
    }];
}
- (void)downloadDidFinish:(WKDownload *)download {
    MDEvent(@{@"Kind":@"complete", @"ID":transferID(download), @"Success":@YES});
}
- (void)download:(WKDownload *)download didFailWithError:(NSError *)error resumeData:(NSData *)data {
    MDEvent(@{@"Kind":@"complete", @"ID":transferID(download), @"Success":@NO});
}
@end
