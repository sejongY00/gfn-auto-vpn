//go:build windows

package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	modShell32          = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteExW = modShell32.NewProc("ShellExecuteExW")

	modOle32           = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize = modOle32.NewProc("CoUninitialize")
)

const (
	swHide       = 0
	swShowNormal = 1

	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	sOK                     = 0
	sFalse                  = 1

	errCancelledErrno = syscall.Errno(1223) // ERROR_CANCELLED
)

var (
	// errShellExecuteCancelled indicates the user cancelled a UAC elevation prompt.
	errShellExecuteCancelled = errors.New("사용자가 권한 승인을 취소했습니다")

	mainWindowHWND atomic.Uintptr
)

// setAppWindowHWND registers the main application window HWND so ShellExecuteExW
// attaches UAC prompts to it instead of spawning them behind the frameless window.
func setAppWindowHWND(hwnd uintptr) {
	mainWindowHWND.Store(hwnd)
}

type shellExecuteInfoW struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIconMonitor uintptr
	hProcess     uintptr
}

func shellExecute(verb, file, params, dir string, showCmd int) error {
	var verbPtr, filePtr, paramsPtr, dirPtr *uint16
	var err error

	if verb != "" {
		verbPtr, err = syscall.UTF16PtrFromString(verb)
		if err != nil {
			return err
		}
	}
	filePtr, err = syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	if params != "" {
		paramsPtr, err = syscall.UTF16PtrFromString(params)
		if err != nil {
			return err
		}
	}
	if dir != "" {
		dirPtr, err = syscall.UTF16PtrFromString(dir)
		if err != nil {
			return err
		}
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, uintptr(coinitApartmentThreaded|coinitDisableOLE1DDE))
	if hr == sOK || hr == sFalse {
		defer procCoUninitialize.Call()
	}

	sei := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		hwnd:         mainWindowHWND.Load(),
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        int32(showCmd),
	}

	ret, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ret == 0 {
		if callErr == errCancelledErrno {
			return fmt.Errorf("%w: ShellExecuteExW(%s) 취소됨", errShellExecuteCancelled, verb)
		}
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("ShellExecuteExW(%s) 실패: %w", verb, callErr)
		}
		return fmt.Errorf("ShellExecuteExW(%s) 실패", verb)
	}
	return nil
}

func openBrowserURL(url string) error {
	return shellExecute("open", url, "", "", swShowNormal)
}
