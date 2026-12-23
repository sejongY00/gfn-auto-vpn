//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

@interface GFNAppDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKScriptMessageHandler>
@property (strong) NSWindow *window;
@property (strong) WKWebView *webView;
@property (strong) NSEvent *lastMouseDownEvent;
@property (strong) id mouseDownMonitor;
@property (assign) BOOL stopping;
@property (copy) NSString *initialURL;
@property (copy) NSString *windowTitle;
@property (assign) int winWidth;
@property (assign) int winHeight;
- (void)stopEventLoop;
- (void)cleanup;
@end

static GFNAppDelegate *gActiveDelegate = nil;

@implementation GFNAppDelegate

- (void)setupMainMenu {
    NSMenu *mainMenu = [[NSMenu alloc] init];

    // Application menu (Cmd+Q) — stop the NSApp run loop cleanly so Go defer engine.Shutdown() runs.
    NSMenuItem *appMenuItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:appMenuItem];
    NSMenu *appMenu = [[NSMenu alloc] init];
    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"GFN Auto VPN 종료"
                                                      action:@selector(requestQuit:)
                                               keyEquivalent:@"q"];
    [quitItem setTarget:self];
    [appMenu addItem:quitItem];
    [appMenuItem setSubmenu:appMenu];

    // Edit menu (Cmd+C / Cmd+V / Cmd+X / Cmd+A / Cmd+Z) so inputs in Settings work natively
    NSMenuItem *editMenuItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:editMenuItem];
    NSMenu *editMenu = [[NSMenu alloc] initWithTitle:@"편집"];
    [editMenu addItemWithTitle:@"실행 취소" action:@selector(undo:) keyEquivalent:@"z"];
    [editMenu addItemWithTitle:@"오려두기" action:@selector(cut:) keyEquivalent:@"x"];
    [editMenu addItemWithTitle:@"복사" action:@selector(copy:) keyEquivalent:@"c"];
    [editMenu addItemWithTitle:@"붙여넣기" action:@selector(paste:) keyEquivalent:@"v"];
    [editMenu addItemWithTitle:@"모두 선택" action:@selector(selectAll:) keyEquivalent:@"a"];
    [editMenuItem setSubmenu:editMenu];

    [NSApp setMainMenu:mainMenu];
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    [self setupMainMenu];

    NSRect frame = NSMakeRect(0, 0, self.winWidth, self.winHeight);
    NSWindowStyleMask style = NSWindowStyleMaskTitled |
                              NSWindowStyleMaskClosable |
                              NSWindowStyleMaskMiniaturizable |
                              NSWindowStyleMaskFullSizeContentView;

    self.window = [[NSWindow alloc] initWithContentRect:frame
                                              styleMask:style
                                                backing:NSBackingStoreBuffered
                                                  defer:NO];
    [self.window setTitle:self.windowTitle];
    [self.window setTitleVisibility:NSWindowTitleHidden];
    [self.window setTitlebarAppearsTransparent:YES];
    [self.window setMovableByWindowBackground:YES];
    [self.window setAppearance:[NSAppearance appearanceNamed:NSAppearanceNameDarkAqua]];
    [self.window setBackgroundColor:[NSColor colorWithRed:8.0/255.0 green:10.0/255.0 blue:13.0/255.0 alpha:1.0]];
    [self.window center];
    [self.window setReleasedWhenClosed:NO];
    [self.window setDelegate:self];

    WKUserContentController *contentController = [[WKUserContentController alloc] init];
    [contentController addScriptMessageHandler:self name:@"gfnWindowDrag"];
    NSString *dragBridgeJS =
        @"window.__gfnWindowDrag = function() {"
        @"  try { window.webkit.messageHandlers.gfnWindowDrag.postMessage(null); } catch (e) {}"
        @"  return Promise.resolve();"
        @"};";
    WKUserScript *dragScript = [[WKUserScript alloc] initWithSource:dragBridgeJS
                                                      injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                                   forMainFrameOnly:YES];
    [contentController addUserScript:dragScript];

    WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
    config.userContentController = contentController;
    self.webView = [[WKWebView alloc] initWithFrame:[[self.window contentView] bounds] configuration:config];
    [self.webView setAutoresizingMask:NSViewWidthSizable | NSViewHeightSizable];
    [self.webView setUIDelegate:self];
    if ([self.webView respondsToSelector:@selector(setValue:forKey:)]) {
        @try {
            [self.webView setValue:@NO forKey:@"drawsBackground"];
        } @catch (NSException *e) {}
    }

    __weak typeof(self) weakSelf = self;
    self.mouseDownMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown
                                                                  handler:^NSEvent *(NSEvent *event) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf != nil && event.window == strongSelf.window) {
            strongSelf.lastMouseDownEvent = event;
        }
        return event;
    }];

    [[self.window contentView] addSubview:self.webView];

    NSURL *url = [NSURL URLWithString:self.initialURL];
    NSURLRequest *req = [NSURLRequest requestWithURL:url];
    [self.webView loadRequest:req];

    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}

- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    if ([message.name isEqualToString:@"gfnWindowDrag"] && self.window != nil) {
        NSEvent *ev = self.lastMouseDownEvent;
        if (ev == nil || ev.window != self.window) {
            ev = [NSApp currentEvent];
        }
        if (ev != nil && ([NSEvent pressedMouseButtons] & 1) != 0) {
            [self.window performWindowDragWithEvent:ev];
        }
    }
}

- (void)requestQuitPromptOrStop {
    if (self.stopping) {
        return;
    }
    if (self.window != nil) {
        [self.window makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
    }
    if (self.webView == nil) {
        [self stopEventLoop];
        return;
    }
    __weak typeof(self) weakSelf = self;
    NSString *js = @"(function(){ if (typeof window.__gfnRequestQuitPrompt === 'function') { window.__gfnRequestQuitPrompt(); return true; } return false; })()";
    [self.webView evaluateJavaScript:js completionHandler:^(id result, NSError *error) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf == nil || strongSelf.stopping) {
            return;
        }
        BOOL handled = (error == nil && [result respondsToSelector:@selector(boolValue)] && [result boolValue]);
        if (!handled) {
            [strongSelf stopEventLoop];
        }
    }];
}

- (void)requestQuit:(id)sender {
    [self requestQuitPromptOrStop];
}

- (void)stopEventLoop {
    if (self.stopping) {
        return;
    }
    self.stopping = YES;
    if (self.window != nil) {
        [self.window orderOut:nil];
    }
    // Defer [NSApp stop:] to the next main-queue turn so it exits the outer
    // [NSApp run] loop rather than getting swallowed by an active button/menu
    // tracking loop (e.g., clicking the red close button or Cmd+Q).
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp stop:nil];
        NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                            location:NSMakePoint(0, 0)
                                       modifierFlags:0
                                           timestamp:0
                                        windowNumber:0
                                             context:nil
                                             subtype:0
                                               data1:0
                                               data2:0];
        if (event != nil) {
            [NSApp postEvent:event atStart:YES];
        }
    });
}

- (void)cleanup {
    if (self.mouseDownMonitor != nil) {
        [NSEvent removeMonitor:self.mouseDownMonitor];
        self.mouseDownMonitor = nil;
    }
    if (self.webView != nil) {
        [self.webView.configuration.userContentController removeScriptMessageHandlerForName:@"gfnWindowDrag"];
    }
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
    [self requestQuitPromptOrStop];
    return NO;
}

- (void)windowWillClose:(NSNotification *)notification {
    [self stopEventLoop];
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    [self requestQuitPromptOrStop];
    return NSTerminateCancel;
}

- (void)applicationWillTerminate:(NSNotification *)notification {
    [self cleanup];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    return NO;
}

// Open target="_blank" / window.open() URLs (like Mudfish 127.0.0.1:8282) in default browser
- (WKWebView *)webView:(WKWebView *)webView
createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
   forNavigationAction:(WKNavigationAction *)navigationAction
        windowFeatures:(WKWindowFeatures *)windowFeatures {
    if (navigationAction.request.URL != nil) {
        [[NSWorkspace sharedWorkspace] openURL:navigationAction.request.URL];
    }
    return nil;
}

- (void)webView:(WKWebView *)webView
runJavaScriptAlertPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(void))completionHandler {
    NSAlert *alert = [[NSAlert alloc] init];
    [alert setMessageText:@"GFN Auto VPN"];
    [alert setInformativeText:message];
    [alert addButtonWithTitle:@"확인"];
    [alert runModal];
    completionHandler();
}

- (void)webView:(WKWebView *)webView
runJavaScriptConfirmPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(BOOL result))completionHandler {
    NSAlert *alert = [[NSAlert alloc] init];
    [alert setMessageText:@"GFN Auto VPN"];
    [alert setInformativeText:message];
    [alert addButtonWithTitle:@"확인"];
    [alert addButtonWithTitle:@"취소"];
    NSModalResponse resp = [alert runModal];
    completionHandler(resp == NSAlertFirstButtonReturn);
}

@end

static void runMacNativeWindow(const char *title, const char *url, int width, int height) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];

        GFNAppDelegate *delegate = [[GFNAppDelegate alloc] init];
        delegate.windowTitle = [NSString stringWithUTF8String:title];
        delegate.initialURL = [NSString stringWithUTF8String:url];
        delegate.winWidth = width;
        delegate.winHeight = height;

        gActiveDelegate = delegate;
        [app setDelegate:delegate];
        [app run];
        [delegate cleanup];
        gActiveDelegate = nil;
    }
}

static void terminateMacNativeWindow(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gActiveDelegate != nil) {
            [gActiveDelegate stopEventLoop];
        } else {
            [NSApp stop:nil];
        }
    });
}
*/
import "C"

import (
	"context"
	"unsafe"
)

func runNativeWindow(ctx context.Context, title, url string, width, height int) error {
	go func() {
		<-ctx.Done()
		C.terminateMacNativeWindow()
	}()

	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cURL))

	C.runMacNativeWindow(cTitle, cURL, C.int(width), C.int(height))
	return nil
}
