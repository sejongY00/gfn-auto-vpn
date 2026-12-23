//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32                    = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = modUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procIsIconic                 = modUser32.NewProc("IsIconic")
	procShowWindow               = modUser32.NewProc("ShowWindow")
	procSetForegroundWindow      = modUser32.NewProc("SetForegroundWindow")
)

const swRestore = 9

func detectWindowsGFNPath() string {
	home, _ := resolveRealUserHome()
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	candidates := []string{
		filepath.Join(localAppData, "NVIDIA Corporation", "GeForceNOW", "CEF", "GeForceNOW.exe"),
		filepath.Join(localAppData, "NVIDIA Corporation", "GeForceNOW", "GeForceNOW.exe"),
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return candidates[0]
}

func detectGFNApp(cfg Config) (string, bool) {
	exePath := cfg.GFNAppPath
	if exePath == "" {
		exePath = detectWindowsGFNPath()
	}
	fi, err := os.Stat(exePath)
	return exePath, err == nil && !fi.IsDir()
}

func launchGFNApp(cfg Config) error {
	if pids := findProcessIDsByName("GeForceNOW.exe"); len(pids) > 0 {
		if bringProcessWindowToFront(pids) {
			return nil
		}
	}

	exePath, _ := detectGFNApp(cfg)
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("GeForce NOW 실행 실패 (%s): %w", exePath, err)
	}
	return nil
}

// isGFNRunning uses the native Win32 Toolhelp snapshot API instead of spawning tasklist.exe,
// avoiding any console window flashes in GUI builds and running in <1ms.
func isGFNRunning() bool {
	return len(findProcessIDsByName("GeForceNOW.exe")) > 0
}

func findProcessIDsByName(targetExe string) []uint32 {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)

	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := syscall.Process32First(snap, &pe); err != nil {
		return nil
	}

	var pids []uint32
	for {
		name := syscall.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, targetExe) {
			pids = append(pids, pe.ProcessID)
		}
		if err := syscall.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return pids
}

func bringProcessWindowToFront(pids []uint32) bool {
	pidSet := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		pidSet[pid] = struct{}{}
	}

	var foundHWND uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if _, ok := pidSet[pid]; ok {
			foundHWND = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)

	if foundHWND == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(foundHWND)
	if iconic != 0 {
		procShowWindow.Call(foundHWND, swRestore)
	}
	procSetForegroundWindow.Call(foundHWND)
	return true
}

func quitGFNApp(cfg Config) error {
	pids := findProcessIDsByName("GeForceNOW.exe")
	if len(pids) == 0 {
		return nil
	}

	pidSet := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		pidSet[pid] = struct{}{}
	}

	// Politely ask visible GeForce NOW windows to close first.
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if _, ok := pidSet[pid]; ok {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !isGFNRunning() {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Fallback if GFN is still open (e.g., showing an in-game quit dialog).
	cmd := exec.Command("taskkill", "/IM", "GeForceNOW.exe", "/T", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
	return nil
}
