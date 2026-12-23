//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>

static int requestTerminateMacAppByBundleID(const char *bundleID, int force) {
    @autoreleasepool {
        if (bundleID == NULL) {
            return 0;
        }
        NSString *bid = [NSString stringWithUTF8String:bundleID];
        NSArray<NSRunningApplication *> *apps = [NSRunningApplication runningApplicationsWithBundleIdentifier:bid];
        int count = 0;
        for (NSRunningApplication *app in apps) {
            if (!app.terminated) {
                if (force) {
                    [app forceTerminate];
                } else {
                    [app terminate];
                }
                count++;
            }
        }
        return count;
    }
}

static int isMacAppRunningByBundleID(const char *bundleID) {
    @autoreleasepool {
        if (bundleID == NULL) {
            return 0;
        }
        NSString *bid = [NSString stringWithUTF8String:bundleID];
        NSArray<NSRunningApplication *> *apps = [NSRunningApplication runningApplicationsWithBundleIdentifier:bid];
        for (NSRunningApplication *app in apps) {
            if (!app.terminated) {
                return 1;
            }
        }
        return 0;
    }
}
*/
import "C"

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unsafe"
)

const defaultMacMudfishBundleID = "net.mudfish.vpn.osx.mudrun"

var macPlistBundleIDRe = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)

func detectMacAppBundleID(appPath, fallback string) string {
	if appPath != "" && strings.HasSuffix(appPath, ".app") {
		plistPath := filepath.Join(appPath, "Contents", "Info.plist")
		if data, err := os.ReadFile(plistPath); err == nil {
			if m := macPlistBundleIDRe.FindSubmatch(data); len(m) == 2 {
				if bid := strings.TrimSpace(string(m[1])); bid != "" {
					return bid
				}
			}
		}
	}
	return fallback
}

func terminateMacAppByBundleID(bundleID string, waitTimeout time.Duration, forceAfterTimeout bool) {
	cBid := C.CString(bundleID)
	defer C.free(unsafe.Pointer(cBid))

	if C.requestTerminateMacAppByBundleID(cBid, 0) == 0 {
		return
	}

	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		if C.isMacAppRunningByBundleID(cBid) == 0 {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}

	if forceAfterTimeout && C.isMacAppRunningByBundleID(cBid) != 0 {
		C.requestTerminateMacAppByBundleID(cBid, 1)
		forceDeadline := time.Now().Add(1500 * time.Millisecond)
		for time.Now().Before(forceDeadline) {
			if C.isMacAppRunningByBundleID(cBid) == 0 {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}

func stopMudfishDaemon(cfg Config) error {
	appPath := cfg.MudfishBinaryPath
	if appPath == "" {
		appPath = detectMudfishBinary()
	}
	bundleID := detectMacAppBundleID(appPath, defaultMacMudfishBundleID)
	terminateMacAppByBundleID(bundleID, 3*time.Second, false)
	return nil
}
