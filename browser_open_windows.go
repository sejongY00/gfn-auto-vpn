//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modShell32        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = modShell32.NewProc("ShellExecuteW")
)

const (
	swHide       = 0
	swShowNormal = 1
)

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

	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(showCmd),
	)
	if ret <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("ShellExecuteW(%s) 실패 (code=%d): %w", verb, ret, callErr)
		}
		return fmt.Errorf("ShellExecuteW(%s) 실패 (code=%d)", verb, ret)
	}
	return nil
}

func openBrowserURL(url string) error {
	return shellExecute("open", url, "", "", swShowNormal)
}
