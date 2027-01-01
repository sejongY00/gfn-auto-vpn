//go:build windows

package main

import (
	"context"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
)

var (
	modDwmapi            = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttr = modDwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrame   = modDwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procGetDpiForWindow  = modUser32.NewProc("GetDpiForWindow")
	procGetWindowRect    = modUser32.NewProc("GetWindowRect")
	procMonitorFromWindow = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW  = modUser32.NewProc("GetMonitorInfoW")
	procSetWindowPos     = modUser32.NewProc("SetWindowPos")
	procGetWindowLongPtrW = modUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = modUser32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW  = modUser32.NewProc("CallWindowProcW")
	procDefWindowProcW   = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow    = modUser32.NewProc("DestroyWindow")
	procReleaseCapture   = modUser32.NewProc("ReleaseCapture")
	procSendMessageW     = modUser32.NewProc("SendMessageW")
	procPostMessageW     = modUser32.NewProc("PostMessageW")
)

const (
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaWindowCornerPreference  = 33
	dwmwaCaptionColor            = 35
	dwmwcpRound                  = 2

	gwlWndProc = ^uintptr(3)  // -4 as uintptr
	gwlStyle   = ^uintptr(15) // -16 as uintptr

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

	swMinimize        = 6
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmNCLButtonDown   = 0x00A1
	htCaption         = 2

	quitPromptFallbackTimeout = 1200 * time.Millisecond
)

type winWindowState struct {
	hwnd          uintptr
	prevWndProc   uintptr
	allowClose    atomic.Bool
	closing       atomic.Bool
	closed        atomic.Bool
	promptSeq     atomic.Uint64
	promptAckSeq  atomic.Uint64
	onClosePrompt func()
}

var (
	activeWinStateMu      sync.RWMutex
	activeWinState        *winWindowState
	subclassedWndProcOnce sync.Once
	subclassedWndProcCB   uintptr
)

func winSubclassedWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeWinStateMu.RLock()
	st := activeWinState
	activeWinStateMu.RUnlock()

	callPrev := func() uintptr {
		if st != nil && st.hwnd == hwnd && st.prevWndProc != 0 {
			r, _, _ := procCallWindowProcW.Call(st.prevWndProc, hwnd, msg, wParam, lParam)
			return r
		}
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}

	if st == nil || st.hwnd != hwnd {
		return callPrev()
	}

	switch msg {
	case wmClose:
		if st.allowClose.Load() {
			return callPrev()
		}
		if st.onClosePrompt != nil {
			st.onClosePrompt()
		}
		return 0

	case wmQueryEndSession:
		// Never block Windows shutdown/logoff.
		return 1

	case wmEndSession:
		if wParam != 0 {
			st.allowClose.Store(true)
			st.closing.Store(true)
			procShowWindow.Call(hwnd, swHide)
			procDestroyWindow.Call(hwnd)
			return 0
		}
		return callPrev()
	}

	return callPrev()
}

func installWindowSubclass(hwnd uintptr, st *winWindowState) {
	if hwnd == 0 || st == nil {
		return
	}
	subclassedWndProcOnce.Do(func() {
		subclassedWndProcCB = syscall.NewCallback(winSubclassedWndProc)
	})

	activeWinStateMu.Lock()
	activeWinState = st
	activeWinStateMu.Unlock()

	prev, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlWndProc, subclassedWndProcCB)
	if prev == 0 {
		log.Printf("[UI] 창 프로시저 서브클래싱에 실패하여 기본 닫기 동작을 유지합니다.")
		activeWinStateMu.Lock()
		if activeWinState == st {
			activeWinState = nil
		}
		activeWinStateMu.Unlock()
		return
	}
	st.prevWndProc = prev
}

func uninstallWindowSubclass(st *winWindowState) {
	activeWinStateMu.Lock()
	if activeWinState == st {
		activeWinState = nil
	}
	activeWinStateMu.Unlock()
}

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
	hwnd := uintptr(w.Window())
	// TODO: wire setAppWindowHWND(hwnd) after fix-mudfish merges.
	applyFramelessWindowStyle(hwnd, width, height)

	st := &winWindowState{hwnd: hwnd}
	runDone := make(chan struct{})
	var runDoneOnce sync.Once
	finishRun := func() {
		st.closed.Store(true)
		runDoneOnce.Do(func() { close(runDone) })
		uninstallWindowSubclass(st)
	}
	defer func() {
		if !st.closed.Load() {
			st.allowClose.Store(true)
			finishRun()
			w.Destroy()
		}
	}()

	closeNow := func() {
		if st.closed.Load() {
			return
		}
		if !st.closing.CompareAndSwap(false, true) {
			return
		}
		st.allowClose.Store(true)
		w.Dispatch(func() {
			if st.closed.Load() {
				return
			}
			procShowWindow.Call(hwnd, swHide)
			procDestroyWindow.Call(hwnd)
		})
	}

	requestQuitPrompt := func() {
		if st.closed.Load() || st.closing.Load() {
			return
		}
		seq := st.promptSeq.Add(1)
		w.Dispatch(func() {
			if st.closed.Load() || st.closing.Load() {
				return
			}
			w.Eval(`(function(){
				try {
					if (typeof window.__gfnRequestQuitPrompt === 'function') {
						window.__gfnRequestQuitPrompt();
						if (typeof window.__gfnQuitPromptAck === 'function') {
							void window.__gfnQuitPromptAck();
						}
						return;
					}
				} catch (e) {}
				if (typeof window.__gfnWindowConfirmClose === 'function') {
					void window.__gfnWindowConfirmClose();
				}
			})()`)
		})

		go func(expected uint64) {
			timer := time.NewTimer(quitPromptFallbackTimeout)
			defer timer.Stop()
			select {
			case <-runDone:
				return
			case <-timer.C:
				if !st.closed.Load() && !st.closing.Load() && st.promptAckSeq.Load() < expected {
					log.Printf("[UI] 종료 확인 대화상자 응답이 없어 창을 바로 닫습니다.")
					closeNow()
				}
			}
		}(seq)
	}

	st.onClosePrompt = requestQuitPrompt
	installWindowSubclass(hwnd, st)

	// Bind native frameless window controls directly into WebView2 JS.
	_ = w.Bind("__gfnWindowDrag", func() {
		if st.closed.Load() {
			return
		}
		w.Dispatch(func() {
			procReleaseCapture.Call()
			procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
		})
	})
	_ = w.Bind("__gfnWindowMinimize", func() {
		if st.closed.Load() {
			return
		}
		w.Dispatch(func() {
			procShowWindow.Call(hwnd, swMinimize)
		})
	})
	_ = w.Bind("__gfnWindowClose", func() {
		requestQuitPrompt()
	})
	_ = w.Bind("__gfnWindowConfirmClose", func() {
		closeNow()
	})
	_ = w.Bind("__gfnQuitPromptAck", func() {
		st.promptAckSeq.Store(st.promptSeq.Load())
	})

	w.Navigate(url)

	go func() {
		select {
		case <-ctx.Done():
			closeNow()
		case <-runDone:
		}
	}()

	w.Run()
	finishRun()
	return nil
}
