//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

@interface GFNAppDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate>
@property (strong) NSWindow *window;
@property (strong) WKWebView *webView;
@property (copy) NSString *initialURL;
@property (copy) NSString *windowTitle;
@property (assign) int winWidth;
@property (assign) int winHeight;
@end

@implementation GFNAppDelegate

- (void)setupMainMenu {
    NSMenu *mainMenu = [[NSMenu alloc] init];

    // Application menu (Cmd+Q)
    NSMenuItem *appMenuItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:appMenuItem];
    NSMenu *appMenu = [[NSMenu alloc] init];
    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"GFN Auto VPN 종료"
                                                      action:@selector(terminate:)
                                               keyEquivalent:@"q"];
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
    [self.window setDelegate:self];

    WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
    self.webView = [[WKWebView alloc] initWithFrame:[[self.window contentView] bounds] configuration:config];
    [self.webView setAutoresizingMask:NSViewWidthSizable | NSViewHeightSizable];
    [self.webView setUIDelegate:self];
    if ([self.webView respondsToSelector:@selector(setValue:forKey:)]) {
        @try {
            [self.webView setValue:@NO forKey:@"drawsBackground"];
        } @catch (NSException *e) {}
    }

    [[self.window contentView] addSubview:self.webView];

    NSURL *url = [NSURL URLWithString:self.initialURL];
    NSURLRequest *req = [NSURLRequest requestWithURL:url];
    [self.webView loadRequest:req];

    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    return YES;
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

        [app setDelegate:delegate];
        [app run];
    }
}

static void terminateMacNativeWindow(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp terminate:nil];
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
