//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const defaultGFNProcessName = "GeForceNOW.exe"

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

type enumWindowCtx struct {
	pidSet    map[uint32]struct{}
	foundHWND uintptr
}

var (
	enumWindowsMu        sync.Mutex
	enumWindowsActive    *enumWindowCtx
	enumBringToFrontOnce sync.Once
	enumBringToFrontCB   uintptr
	enumCloseWindowsOnce sync.Once
	enumCloseWindowsCB   uintptr
)

func enumBringToFrontProc(hwnd uintptr, lparam uintptr) uintptr {
	ctx := enumWindowsActive
	if ctx == nil {
		return 0
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return 1
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if _, ok := ctx.pidSet[pid]; ok {
		ctx.foundHWND = hwnd
		return 0
	}
	return 1
}

func enumCloseWindowsProc(hwnd uintptr, lparam uintptr) uintptr {
	ctx := enumWindowsActive
	if ctx == nil {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if _, ok := ctx.pidSet[pid]; ok {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	return 1
}

func gfnProcessName(cfg Config) string {
	if p := strings.TrimSpace(cfg.GFNAppPath); p != "" {
		base := filepath.Base(p)
		if strings.EqualFold(filepath.Ext(base), ".exe") {
			return base
		}
	}
	return defaultGFNProcessName
}

func launchGFNApp(cfg Config) error {
	targetExe := gfnProcessName(cfg)
	if pids := findProcessIDsByName(targetExe); len(pids) > 0 {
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
	return len(findProcessIDsByName(defaultGFNProcessName)) > 0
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

	enumBringToFrontOnce.Do(func() {
		enumBringToFrontCB = syscall.NewCallback(enumBringToFrontProc)
	})

	ctx := &enumWindowCtx{pidSet: pidSet}
	enumWindowsMu.Lock()
	enumWindowsActive = ctx
	procEnumWindows.Call(enumBringToFrontCB, 0)
	enumWindowsActive = nil
	enumWindowsMu.Unlock()

	foundHWND := ctx.foundHWND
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
	targetExe := gfnProcessName(cfg)
	pids := findProcessIDsByName(targetExe)
	if len(pids) == 0 {
		return nil
	}

	pidSet := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		pidSet[pid] = struct{}{}
	}

	enumCloseWindowsOnce.Do(func() {
		enumCloseWindowsCB = syscall.NewCallback(enumCloseWindowsProc)
	})

	// Politely ask visible GeForce NOW windows to close first.
	ctx := &enumWindowCtx{pidSet: pidSet}
	enumWindowsMu.Lock()
	enumWindowsActive = ctx
	procEnumWindows.Call(enumCloseWindowsCB, 0)
	enumWindowsActive = nil
	enumWindowsMu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(findProcessIDsByName(targetExe)) == 0 {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Fallback if GFN is still open (e.g., showing an in-game quit dialog).
	cmd := exec.Command("taskkill", "/IM", targetExe, "/T", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		if len(findProcessIDsByName(targetExe)) > 0 {
			return fmt.Errorf("taskkill %s 실패: %w (%s)", targetExe, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}
