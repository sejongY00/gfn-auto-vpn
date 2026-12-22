//go:build windows

package main

import (
	"context"
	"log"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
)

var (
	modDwmapi                  = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttr       = modDwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrame         = modDwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procGetDpiForWindow        = modUser32.NewProc("GetDpiForWindow")
	procGetWindowRect          = modUser32.NewProc("GetWindowRect")
	procMonitorFromWindow      = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW        = modUser32.NewProc("GetMonitorInfoW")
	procSetWindowPos           = modUser32.NewProc("SetWindowPos")
	procGetWindowLongPtrW      = modUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW      = modUser32.NewProc("SetWindowLongPtrW")
	procReleaseCapture         = modUser32.NewProc("ReleaseCapture")
	procSendMessageW           = modUser32.NewProc("SendMessageW")
	procPostMessageW           = modUser32.NewProc("PostMessageW")
)

const (
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaWindowCornerPreference  = 33
	dwmwaCaptionColor            = 35
	dwmwcpRound                  = 2

	gwlStyle = ^uintptr(15) // -16 as uintptr

	wsPopup       = 0x80000000
	wsCaption     = 0x00C00000
	wsBorder      = 0x00800000
	wsDlgFrame    = 0x00400000
	wsSysMenu     = 0x00080000
	wsThickFrame  = 0x00040000
	wsMinimizeBox = 0x00020000
	wsMaximizeBox = 0x00010000

	monitorDefaultToNearest = 2
	swpNoSize               = 0x0001
	swpNoMove               = 0x0002
	swpNoZOrder             = 0x0004
	swpNoActivate           = 0x0010
	swpFrameChanged         = 0x0020

	swMinimize      = 6
	wmClose         = 0x0010
	wmNCLButtonDown = 0x00A1
	htCaption       = 2
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winMargins struct {
	Left, Right, Top, Bottom int32
}

type winMonitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

func webviewDataPath() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		home, _ := resolveRealUserHome()
		base = filepath.Join(home, "AppData", "Local")
	}
	dir := filepath.Join(base, "gfn-auto-vpn", "WebView2")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

func applyFramelessWindowStyle(hwnd uintptr, width, height int) {
	if hwnd == 0 {
		return
	}

	// Strip standard OS titlebar & frame while preserving taskbar minimize/system menu.
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	style &^= (wsCaption | wsThickFrame | wsMaximizeBox | wsBorder | wsDlgFrame)
	style |= (wsPopup | wsMinimizeBox | wsSysMenu)
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, style)

	// Enable dark mode & native Windows 11 rounded corners + subtle DWM drop shadow.
	dark := int32(1)
	if hr, _, _ := procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&dark)),
		unsafe.Sizeof(dark),
	); hr != 0 {
		procDwmSetWindowAttr.Call(
			hwnd,
			dwmwaUseImmersiveDarkModeOld,
			uintptr(unsafe.Pointer(&dark)),
			unsafe.Sizeof(dark),
		)
	}

	cornerPref := uint32(dwmwcpRound)
	procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	captionBGR := uint32(0x000d0a08)
	procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaCaptionColor,
		uintptr(unsafe.Pointer(&captionBGR)),
		unsafe.Sizeof(captionBGR),
	)

	margins := winMargins{0, 0, 0, 1}
	procDwmExtendFrame.Call(hwnd, uintptr(unsafe.Pointer(&margins)))

	dpi := windowDPI(hwnd)
	scaledW := int(math.Round(float64(width) * float64(dpi) / 96.0))
	scaledH := int(math.Round(float64(height) * float64(dpi) / 96.0))

	procSetWindowPos.Call(
		hwnd,
		0,
		0, 0,
		uintptr(scaledW), uintptr(scaledH),
		swpNoMove|swpNoZOrder|swpFrameChanged,
	)
	centerWindowOnMonitor(hwnd)
}

func windowDPI(hwnd uintptr) int {
	if hwnd == 0 || procGetDpiForWindow.Find() != nil {
		return 96
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 96
	}
	return int(dpi)
}

func centerWindowOnMonitor(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var rc winRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return
	}
	hmon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hmon == 0 {
		return
	}
	var mi winMonitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	winW := rc.Right - rc.Left
	winH := rc.Bottom - rc.Top
	workW := mi.Work.Right - mi.Work.Left
	workH := mi.Work.Bottom - mi.Work.Top
	x := mi.Work.Left + (workW-winW)/2
	y := mi.Work.Top + (workH-winH)/2
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

func runNativeWindow(ctx context.Context, title, url string, width, height int) error {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  webviewDataPath(),
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  uint(width),
			Height: uint(height),
			IconId: 2,
			Center: true,
		},
	})
	if w == nil {
		log.Printf("[UI] WebView2 런타임을 열 수 없어 기본 브라우저로 전환합니다: %s", url)
		_ = openBrowserURL(url)
		<-ctx.Done()
		return nil
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	applyFramelessWindowStyle(hwnd, width, height)

	// Bind native frameless window controls (drag, minimize, close) directly into WebView2 JS.
	_ = w.Bind("__gfnWindowDrag", func() {
		w.Dispatch(func() {
			procReleaseCapture.Call()
			procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
		})
	})
	_ = w.Bind("__gfnWindowMinimize", func() {
		w.Dispatch(func() {
			procShowWindow.Call(hwnd, swMinimize)
		})
	})
	_ = w.Bind("__gfnWindowClose", func() {
		w.Dispatch(func() {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		})
	})

	w.Navigate(url)

	go func() {
		<-ctx.Done()
		w.Dispatch(func() {
			w.Terminate()
		})
	}()

	w.Run()
	return nil
}
