//go:build darwin && cgo

#import "window_darwin.h"

static NSMenu *section(NSString *title) {
    NSMenu *menu = [[NSMenu alloc] initWithTitle:title];
    [NSApp.mainMenu addItemWithTitle:title action:NULL keyEquivalent:@""].submenu = menu;
    return menu;
}

static void item(NSMenu *menu, NSString *title, NSString *key, SEL action, id target) {
    [menu addItemWithTitle:title action:action keyEquivalent:key].target = target;
}

@implementation MDHost (Menus)
- (void)openSettings:(id)sender {
    if (self.ending) return;
    [self show];
    // 使用正常路由，离开前仍有机会询问未保存的修改。
    [self.page evaluateJavaScript:@"location.hash = '#/settings'" completionHandler:nil];
}
- (void)restore:(id)sender { [self show]; }
- (void)stopServers:(id)sender { [self requestQuit]; }

- (void)trackMenu:(NSNotification *)note {
    if ([note.object isKindOfClass:NSMenu.class]) [self.tracking addObject:note.object];
}
- (void)untrackMenu:(NSNotification *)note {
    if ([note.object isKindOfClass:NSMenu.class]) [self.tracking removeObject:note.object];
}

- (void)installMenus {
    NSApp.mainMenu = [NSMenu new];
    NSMenu *app = section(@"MineDeck");
    item(app, @"关于 MineDeck", @"", @selector(orderFrontStandardAboutPanel:), NSApp);
    [app addItem:NSMenuItem.separatorItem];
    item(app, @"设置…", @",", @selector(openSettings:), self);
    [app addItem:NSMenuItem.separatorItem];
    item(app, @"隐藏 MineDeck", @"h", @selector(hide:), NSApp);
    item(app, @"隐藏其他", @"h", @selector(hideOtherApplications:), NSApp);
    app.itemArray.lastObject.keyEquivalentModifierMask = NSEventModifierFlagOption | NSEventModifierFlagCommand;
    item(app, @"全部显示", @"", @selector(unhideAllApplications:), NSApp);
    [app addItem:NSMenuItem.separatorItem];
    item(app, @"退出 MineDeck", @"q", @selector(terminate:), NSApp);

    NSMenu *edit = section(@"编辑");
    item(edit, @"撤销", @"z", @selector(undo:), nil);
    item(edit, @"重做", @"Z", @selector(redo:), nil);
    [edit addItem:NSMenuItem.separatorItem];
    item(edit, @"剪切", @"x", @selector(cut:), nil);
    item(edit, @"拷贝", @"c", @selector(copy:), nil);
    item(edit, @"粘贴", @"v", @selector(paste:), nil);
    item(edit, @"全选", @"a", @selector(selectAll:), nil);

    NSMenu *window = section(@"窗口");
    NSApp.windowsMenu = window;
    self.window.excludedFromWindowsMenu = YES;
    item(window, @"最小化", @"m", @selector(performMiniaturize:), nil);
    item(window, @"缩放", @"", @selector(performZoom:), nil);
    item(window, @"关闭", @"w", @selector(performClose:), nil);
    [window addItem:NSMenuItem.separatorItem];
    item(window, @"MineDeck", @"", @selector(restore:), self);

    self.status = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
    // 图标在应用包的 Resources 里。直接运行的裸程序没有这个文件夹，沿用系统提供的图标。
    NSImage *image = [NSImage imageNamed:@"StatusTemplate"];
    if (!image) {
        image = NSApp.applicationIconImage.copy;
        image.size = NSMakeSize(18,18);
    }
    self.status.button.image = image;
    self.status.button.toolTip = @"MineDeck";
    NSMenu *menu = [NSMenu new];
    item(menu, @"打开 MineDeck", @"", @selector(restore:), self);
    item(menu, @"全部停止并退出", @"", @selector(stopServers:), self);
    self.status.menu = menu;

    self.tracking = [NSMutableSet set];
    NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
    [center addObserver:self selector:@selector(trackMenu:) name:NSMenuDidBeginTrackingNotification object:nil];
    [center addObserver:self selector:@selector(untrackMenu:) name:NSMenuDidEndTrackingNotification object:nil];
}

- (void)cancelMenus {
    for (NSMenu *menu in self.tracking.copy) [menu cancelTracking];
    [self.page.context cancelTracking];
    [self.status.menu cancelTracking];
    [NSApp.mainMenu cancelTracking];
}

- (void)removeMenus {
    [NSNotificationCenter.defaultCenter removeObserver:self];
    if (self.status) [NSStatusBar.systemStatusBar removeStatusItem:self.status];
    self.status = nil;
    NSApp.windowsMenu = nil;
    NSApp.mainMenu = nil;
}
@end

@implementation MDPage (Context)
- (void)willOpenMenu:(NSMenu *)menu withEvent:(NSEvent *)event {
    [super willOpenMenu:menu withEvent:event];
    self.context = menu;
    NSArray<NSMenuItem *> *items = menu.itemArray;
    [menu removeAllItems];
    for (NSUInteger i = 0; i < items.count; i++) {
        NSMenuItem *entry = items[i];
        BOOL copyItem = [entry.identifier isEqual:@"WKMenuItemIdentifierCopy"];
        BOOL pasteItem = [entry.identifier isEqual:@"WKMenuItemIdentifierPaste"];
        // WebKit 的「剪切」与多项命令共用转发标识。只在可编辑菜单里用标准剪切动作替代它。
        if (copyItem && i > 0 && i+1 < items.count &&
            [items[i+1].identifier isEqual:@"WKMenuItemIdentifierPaste"] &&
            [items[i-1].identifier isEqual:@"forwardContextMenuAction:"]) {
            item(menu, items[i-1].title, @"", @selector(cut:), nil);
        }
        if (copyItem || pasteItem) [menu addItem:entry];
    }
    if (menu.numberOfItems == 0) {
        [menu cancelTracking];
        dispatch_async(dispatch_get_main_queue(), ^{ [menu cancelTracking]; });
    }
}
- (void)didCloseMenu:(NSMenu *)menu withEvent:(NSEvent *)event {
    if (self.context == menu) self.context = nil;
    [super didCloseMenu:menu withEvent:event];
}
@end
