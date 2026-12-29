//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

extern void goDesktopOpenBrowser(void);
extern void goDesktopQuit(void);
extern int goDesktopTerminalInput(const char *termID, const void *data, int length);

// In-process NSTextInputClient for zero-latency hardware keys & third-party IMEs -> Go PTY.
@interface TunnoTermInputView : NSView <NSTextInputClient>
@property (copy) NSString *activeTermID;
@property (weak) WKWebView *webView;
@property (copy) NSString *markedStr;
@property (assign) NSRange markedSelRange;
@end

@implementation TunnoTermInputView

- (BOOL)acceptsFirstResponder { return YES; }
- (NSView *)hitTest:(NSPoint)point { return nil; }

- (void)sendBytes:(const void *)bytes length:(int)len {
    if (self.activeTermID.length > 0 && len > 0) {
        goDesktopTerminalInput([self.activeTermID UTF8String], bytes, len);
    }
}

- (void)sendUTF8String:(NSString *)str {
    NSData *data = [str dataUsingEncoding:NSUTF8StringEncoding];
    if (data.length > 0) [self sendBytes:data.bytes length:(int)data.length];
}

- (void)keyDown:(NSEvent *)event {
    if (self.activeTermID.length == 0) { [super keyDown:event]; return; }
    NSEventModifierFlags mods = event.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagOption | NSEventModifierFlagControl);
    if ((mods & NSEventModifierFlagControl) && !(mods & NSEventModifierFlagCommand)) {
        NSString *raw = [event charactersIgnoringModifiers];
        if (raw.length == 1) {
            unichar ch = [raw characterAtIndex:0];
            unsigned char b = 0;
            if (ch >= 'a' && ch <= 'z') b = (unsigned char)(ch - 'a' + 1);
            else if (ch >= 'A' && ch <= 'Z') b = (unsigned char)(ch - 'A' + 1);
            else if (ch == '[') b = 0x1b;
            else if (ch == '\\') b = 0x1c;
            else if (ch == ']') b = 0x1d;
            else if (ch == '^' || ch == '6') b = 0x1e;
            else if (ch == '_' || ch == '-') b = 0x1f;
            if (b != 0 || ch == ' ' || ch == '@') { [self sendBytes:&b length:1]; return; }
        }
    }
    [self interpretKeyEvents:@[event]];
}

- (void)copy:(id)sender {
    NSString *js = @"(window.__tunnoGetTerminalSelection && window.__tunnoGetTerminalSelection()) || (window.getSelection ? window.getSelection().toString() : '')";
    [self.webView evaluateJavaScript:js completionHandler:^(id res, NSError *err) {
        if (!err && [res isKindOfClass:[NSString class]] && [(NSString *)res length] > 0) {
            NSPasteboard *pb = [NSPasteboard generalPasteboard];
            [pb clearContents];
            [pb setString:(NSString *)res forType:NSPasteboardTypeString];
        }
    }];
}

- (void)paste:(id)sender {
    NSString *str = [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString];
    if (str.length > 0) {
        NSString *norm = [[str stringByReplacingOccurrencesOfString:@"\r\n" withString:@"\r"] stringByReplacingOccurrencesOfString:@"\n" withString:@"\r"];
        [self sendUTF8String:norm];
    }
}

- (void)selectAll:(id)sender {
    if (self.activeTermID.length > 0 && self.webView) {
        [self.webView evaluateJavaScript:@"window.__tunnoSelectAllTerminal && window.__tunnoSelectAllTerminal()" completionHandler:nil];
        return;
    }
    if (self.webView) [NSApp sendAction:@selector(selectAll:) to:self.webView from:sender];
}

- (void)insertText:(id)string replacementRange:(NSRange)r {
    NSString *text = [string isKindOfClass:[NSAttributedString class]] ? [(NSAttributedString *)string string] : (NSString *)string;
    self.markedStr = nil;
    self.markedSelRange = NSMakeRange(NSNotFound, 0);
    if (text.length > 0) [self sendUTF8String:text];
}

- (void)setMarkedText:(id)string selectedRange:(NSRange)sel replacementRange:(NSRange)r {
    NSString *text = [string isKindOfClass:[NSAttributedString class]] ? [(NSAttributedString *)string string] : (NSString *)string;
    self.markedStr = text.length > 0 ? text : nil;
    self.markedSelRange = sel;
}

- (void)unmarkText { self.markedStr = nil; self.markedSelRange = NSMakeRange(NSNotFound, 0); }
- (BOOL)hasMarkedText { return self.markedStr.length > 0; }
- (NSRange)markedRange { return self.markedStr.length > 0 ? NSMakeRange(0, self.markedStr.length) : NSMakeRange(NSNotFound, 0); }
- (NSRange)selectedRange { return (self.markedStr.length > 0 && self.markedSelRange.location != NSNotFound) ? self.markedSelRange : NSMakeRange(0, 0); }
- (NSArray<NSAttributedStringKey> *)validAttributesForMarkedText { return @[]; }
- (NSAttributedString *)attributedSubstringForProposedRange:(NSRange)r actualRange:(NSRangePointer)a { return nil; }
- (NSUInteger)characterIndexForPoint:(NSPoint)p { return 0; }
- (NSRect)firstRectForCharacterRange:(NSRange)r actualRange:(NSRangePointer)a {
    if (!self.window) return NSZeroRect;
    NSRect wf = self.window.frame;
    return NSMakeRect(wf.origin.x + 80, wf.origin.y + 80, 0, 20);
}

- (void)doCommandBySelector:(SEL)s {
    if (s == @selector(insertNewline:) || s == @selector(insertNewlineIgnoringFieldEditor:)) [self sendBytes:"\r" length:1];
    else if (s == @selector(deleteBackward:) || s == @selector(deleteBackwardByDecomposingPreviousCharacter:)) [self sendBytes:"\x7f" length:1];
    else if (s == @selector(deleteForward:)) [self sendBytes:"\x1b[3~" length:4];
    else if (s == @selector(insertTab:) || s == @selector(insertTabIgnoringFieldEditor:)) [self sendBytes:"\t" length:1];
    else if (s == @selector(insertBacktab:)) [self sendBytes:"\x1b[Z" length:3];
    else if (s == @selector(cancelOperation:)) [self sendBytes:"\x1b" length:1];
    else if (s == @selector(moveUp:)) [self sendBytes:"\x1b[A" length:3];
    else if (s == @selector(moveDown:)) [self sendBytes:"\x1b[B" length:3];
    else if (s == @selector(moveRight:)) [self sendBytes:"\x1b[C" length:3];
    else if (s == @selector(moveLeft:)) [self sendBytes:"\x1b[D" length:3];
    else if (s == @selector(moveToBeginningOfLine:) || s == @selector(scrollToBeginningOfDocument:)) [self sendBytes:"\x1b[H" length:3];
    else if (s == @selector(moveToEndOfLine:) || s == @selector(scrollToEndOfDocument:)) [self sendBytes:"\x1b[F" length:3];
    else if (s == @selector(pageUp:) || s == @selector(scrollPageUp:)) [self sendBytes:"\x1b[5~" length:4];
    else if (s == @selector(pageDown:) || s == @selector(scrollPageDown:)) [self sendBytes:"\x1b[6~" length:4];
}

@end

@interface TunnoAppDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, WKScriptMessageHandler>
@property (strong) NSStatusItem *statusItem;
@property (strong) NSMenuItem *statusMenuItem, *openMenuItem, *browserMenuItem, *promptMenuItem, *quitMenuItem;
@property (strong) NSWindow *window;
@property (strong) WKWebView *webView;
@property (strong) TunnoTermInputView *termInputView;
@property (strong) NSImage *appIcon, *trayIcon;
@property (copy) NSString *uiURL, *promptText;
@end

static TunnoAppDelegate *gDelegate = nil;
static BOOL gPendingShow = NO;
static int gLangMode = -1; // -1=auto, 0=zh-CN, 1=en-US

static BOOL isEnglishMode(void) {
    if (gLangMode >= 0) return gLangMode == 1;
    NSArray<NSString *> *langs = [NSLocale preferredLanguages];
    return langs.count > 0 && ![[langs.firstObject lowercaseString] hasPrefix:@"zh"];
}

@implementation TunnoAppDelegate

- (void)applicationDidFinishLaunching:(NSNotification *)n {
    [[NSUserDefaults standardUserDefaults] registerDefaults:@{
        @"WebAutomaticTextReplacementEnabled": @NO, @"WebContinuousSpellCheckingEnabled": @NO,
        @"WebAutomaticSpellingCorrectionEnabled": @NO, @"WebAutomaticQuoteSubstitutionEnabled": @NO,
        @"WebAutomaticDashSubstitutionEnabled": @NO, @"WebGrammarCheckingEnabled": @NO,
    }];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    if (self.appIcon) [NSApp setApplicationIconImage:self.appIcon];
    [self setupMainMenu];
    [self setupStatusBar];
    if (gPendingShow) { gPendingShow = NO; [self showWindowAction:nil]; }
}

- (NSMenu *)addSubmenu:(NSMenu *)parent title:(NSString *)title {
    NSMenuItem *item = [[NSMenuItem alloc] init];
    NSMenu *sub = [[NSMenu alloc] initWithTitle:title];
    [item setSubmenu:sub];
    [parent addItem:item];
    return sub;
}

- (void)setupMainMenu {
    BOOL en = isEnglishMode();
    NSMenu *mainMenu = [[NSMenu alloc] init];
    NSMenu *appMenu = [self addSubmenu:mainMenu title:@"Tunno"];
    [appMenu addItemWithTitle:(en ? @"Hide Window" : @"隐藏窗口") action:@selector(hideWindowAction:) keyEquivalent:@"w"];
    [appMenu addItem:[NSMenuItem separatorItem]];
    [appMenu addItemWithTitle:(en ? @"Quit Tunno" : @"退出 Tunno") action:@selector(quitAction:) keyEquivalent:@"q"];

    NSMenu *editMenu = [self addSubmenu:mainMenu title:(en ? @"Edit" : @"编辑")];
    [editMenu addItemWithTitle:(en ? @"Undo" : @"撤销") action:@selector(undo:) keyEquivalent:@"z"];
    [editMenu addItemWithTitle:(en ? @"Redo" : @"重做") action:@selector(redo:) keyEquivalent:@"Z"];
    [editMenu addItem:[NSMenuItem separatorItem]];
    [editMenu addItemWithTitle:(en ? @"Cut" : @"剪切") action:@selector(cut:) keyEquivalent:@"x"];
    [editMenu addItemWithTitle:(en ? @"Copy" : @"拷贝") action:@selector(copy:) keyEquivalent:@"c"];
    [editMenu addItemWithTitle:(en ? @"Paste" : @"粘贴") action:@selector(paste:) keyEquivalent:@"v"];
    [editMenu addItemWithTitle:(en ? @"Select All" : @"全选") action:@selector(selectAll:) keyEquivalent:@"a"];

    NSMenu *viewMenu = [self addSubmenu:mainMenu title:(en ? @"View" : @"视图")];
    [viewMenu addItemWithTitle:(en ? @"Reload" : @"刷新页面") action:@selector(reloadWindowAction:) keyEquivalent:@"r"];
    [NSApp setMainMenu:mainMenu];
}

- (NSMenuItem *)addTrayItem:(NSMenu *)menu action:(SEL)action {
    NSMenuItem *it = [[NSMenuItem alloc] initWithTitle:@"" action:action keyEquivalent:@""];
    if (action) [it setTarget:self]; else [it setEnabled:NO];
    [menu addItem:it];
    return it;
}

- (void)setupStatusBar {
    self.statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
    if (self.trayIcon) {
        [self.trayIcon setTemplate:YES];
        [self.trayIcon setSize:NSMakeSize(18, 18)];
        self.statusItem.button.image = self.trayIcon;
    } else {
        self.statusItem.button.title = @">_";
    }
    NSMenu *menu = [[NSMenu alloc] init];
    self.statusMenuItem = [self addTrayItem:menu action:nil];
    [menu addItem:[NSMenuItem separatorItem]];
    self.openMenuItem = [self addTrayItem:menu action:@selector(showWindowAction:)];
    self.browserMenuItem = [self addTrayItem:menu action:@selector(openBrowserAction:)];
    self.promptMenuItem = [self addTrayItem:menu action:@selector(copyPromptAction:)];
    [menu addItem:[NSMenuItem separatorItem]];
    self.quitMenuItem = [self addTrayItem:menu action:@selector(quitAction:)];
    self.statusItem.menu = menu;
    [self applyLanguage];
}

- (void)applyLanguage {
    BOOL en = isEnglishMode();
    [self setupMainMenu];
    if (self.statusItem.button) self.statusItem.button.toolTip = en ? @"Tunno — AI Security Proxy" : @"Tunno — AI 安全代理";
    if (self.statusMenuItem && (self.statusMenuItem.title.length == 0 ||
        [self.statusMenuItem.title isEqualToString:@"Tunno · 运行中"] ||
        [self.statusMenuItem.title isEqualToString:@"Tunno · Running"])) {
        self.statusMenuItem.title = en ? @"Tunno · Running" : @"Tunno · 运行中";
    }
    self.openMenuItem.title = en ? @"Open Tunno Window" : @"打开 Tunno 窗口";
    self.browserMenuItem.title = en ? @"Open in Browser" : @"在浏览器中打开";
    self.promptMenuItem.title = en ? @"Copy AI Connect Prompt" : @"复制 AI 接入提示词";
    self.quitMenuItem.title = en ? @"Stop & Quit Service" : @"停止并退出服务";
}

- (void)ensureWindow {
    if (self.window) return;
    NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
    self.window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 1260, 820) styleMask:style backing:NSBackingStoreBuffered defer:NO];
    [self.window setTitle:@"Tunno"];
    [self.window setMinSize:NSMakeSize(860, 560)];
    [self.window center];
    [self.window setReleasedWhenClosed:NO];
    [self.window setDelegate:self];
    [self.window setAppearance:[NSAppearance appearanceNamed:NSAppearanceNameDarkAqua]];
    [self.window setBackgroundColor:[NSColor colorWithSRGBRed:0.086 green:0.086 blue:0.094 alpha:1.0]];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.preferences.javaScriptCanOpenWindowsAutomatically = YES;
    [cfg.userContentController addScriptMessageHandler:self name:@"terminalFocus"];
    self.webView = [[WKWebView alloc] initWithFrame:self.window.contentView.bounds configuration:cfg];
    self.webView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.webView.UIDelegate = self;
    self.webView.navigationDelegate = self;
    [self.window.contentView addSubview:self.webView];

    self.termInputView = [[TunnoTermInputView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1)];
    self.termInputView.webView = self.webView;
    [self.window.contentView addSubview:self.termInputView];

    if (self.uiURL.length > 0) {
        NSURL *url = [NSURL URLWithString:self.uiURL];
        if (url) [self.webView loadRequest:[NSURLRequest requestWithURL:url]];
    }
}

- (void)showWindowAction:(id)sender {
    [self ensureWindow];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
    if (self.appIcon) [NSApp setApplicationIconImage:self.appIcon];
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}

- (void)hideWindowAction:(id)sender {
    [self.window orderOut:nil];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

- (void)reloadWindowAction:(id)sender { [self.webView reload]; }
- (void)openBrowserAction:(id)sender { goDesktopOpenBrowser(); }
- (void)quitAction:(id)sender { goDesktopQuit(); [NSApp terminate:nil]; }
- (void)updateStatusTitle:(NSString *)title { if (title) self.statusMenuItem.title = title; }

- (void)copyPromptAction:(id)sender {
    if (self.promptText.length > 0) {
        NSPasteboard *pb = [NSPasteboard generalPasteboard];
        [pb clearContents];
        [pb setString:self.promptText forType:NSPasteboardTypeString];
    }
}

- (void)userContentController:(WKUserContentController *)ucc didReceiveScriptMessage:(WKScriptMessage *)msg {
    if (![msg.name isEqualToString:@"terminalFocus"]) return;
    NSString *tid = [msg.body isKindOfClass:[NSString class]] ? (NSString *)msg.body : @"";
    self.termInputView.activeTermID = tid;
    if (tid.length > 0 && self.window) [self.window makeFirstResponder:self.termInputView];
    else if (self.window && self.window.firstResponder == self.termInputView) [self.window makeFirstResponder:self.webView];
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
    self.termInputView.activeTermID = @"";
    [sender orderOut:nil];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    return NO;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag {
    [self showWindowAction:nil];
    return YES;
}

- (void)webView:(WKWebView *)wv runOpenPanelWithParameters:(WKOpenPanelParameters *)params
    initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> * _Nullable))done {
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    panel.canChooseFiles = YES;
    panel.canChooseDirectories = NO;
    panel.allowsMultipleSelection = params.allowsMultipleSelection;
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse r) {
        done(r == NSModalResponseOK ? panel.URLs : nil);
    }];
}

- (void)webView:(WKWebView *)wv decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    NSURL *url = action.request.URL;
    if (url && [url.path containsString:@"/files/download"]) {
        [[NSWorkspace sharedWorkspace] openURL:url];
        decide(WKNavigationActionPolicyCancel);
        return;
    }
    decide(WKNavigationActionPolicyAllow);
}

@end

void desktopInitAndRun(const char *uiURL, const char *promptText, const void *appIconBytes, int appIconLen, const void *trayIconBytes, int trayIconLen) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        gDelegate = [[TunnoAppDelegate alloc] init];
        gDelegate.uiURL = [NSString stringWithUTF8String:uiURL];
        gDelegate.promptText = [NSString stringWithUTF8String:promptText];
        if (appIconBytes && appIconLen > 0) gDelegate.appIcon = [[NSImage alloc] initWithData:[NSData dataWithBytes:appIconBytes length:appIconLen]];
        if (trayIconBytes && trayIconLen > 0) gDelegate.trayIcon = [[NSImage alloc] initWithData:[NSData dataWithBytes:trayIconBytes length:trayIconLen]];
        [NSApp setDelegate:gDelegate];
        [NSApp run];
    }
}

void desktopShowWindow(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gDelegate && gDelegate.statusItem) [gDelegate showWindowAction:nil];
        else gPendingShow = YES;
    });
}

void desktopUpdateStatus(const char *title) {
    NSString *str = [NSString stringWithUTF8String:title];
    dispatch_async(dispatch_get_main_queue(), ^{ [gDelegate updateStatusTitle:str]; });
}

void desktopSetTheme(int isDark) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gDelegate.window) return;
        [gDelegate.window setAppearance:[NSAppearance appearanceNamed:(isDark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua)]];
        [gDelegate.window setBackgroundColor:(isDark
            ? [NSColor colorWithSRGBRed:0.086 green:0.086 blue:0.094 alpha:1.0]
            : [NSColor colorWithSRGBRed:0.945 green:0.941 blue:0.925 alpha:1.0])];
    });
}

void desktopSetLanguage(int mode) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gLangMode = mode;
        if (gDelegate && gDelegate.statusItem) [gDelegate applyLanguage];
    });
}

void desktopQuit(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ [NSApp terminate:nil]; });
}
