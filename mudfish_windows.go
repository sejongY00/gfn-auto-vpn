//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	mudrunServicePipeName   = `\\.\pipe\mudrun_service`
	mudrunServiceMaxPayload = 4095 // mudrun_service.exe reads max 4096 bytes and null-terminates buf_in[n]
	mudrunServiceReadBuf    = 4096

	th32csSnapProcess = 0x00000002
	keyRead           = 0x20019
	errorNoMoreItems  = syscall.Errno(259)
	errorIOPending    = syscall.Errno(997)
	waitObject0       = 0x00000000
	fileFlagOverlap   = 0x40000000
)

var (
	modKernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procWaitNamedPipeW            = modKernel32.NewProc("WaitNamedPipeW")
	procCreateToolhelp32Snapshot  = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW           = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW            = modKernel32.NewProc("Process32NextW")
	procCreateEventW              = modKernel32.NewProc("CreateEventW")
	procGetOverlappedResult       = modKernel32.NewProc("GetOverlappedResult")
	procCancelIo                  = modKernel32.NewProc("CancelIo")
	modAdvapi32                   = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW             = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegEnumKeyExW             = modAdvapi32.NewProc("RegEnumKeyExW")
	procRegQueryValueExW          = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey               = modAdvapi32.NewProc("RegCloseKey")
	hkeyLocalMachine     uintptr  = 0x80000002
)

// Exact process list terminated by mudrun_service.exe command_mudrun_stop().
var mudfishProcessNames = []string{
	"mudfish.exe",
	"mudflow.exe",
	"mudwfp_proxy.exe",
	"mudrun.exe",
	"mudrun_headless.exe",
}

type mudrunServiceReq struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// mudrunServiceStartReq always serializes "args" (even when empty) for mudrun_start.
type mudrunServiceStartReq struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type mudrunServiceResp struct {
	Status int    `json:"status"`
	Msg    string `json:"msg"`
}

type processEntry32W struct {
	dwSize              uint32
	cntUsage            uint32
	th32ProcessID       uint32
	th32DefaultHeapID   uintptr
	th32ModuleID        uint32
	cntThreads          uint32
	th32ParentProcessID uint32
	pcPriClassBase      int32
	dwFlags             uint32
	szExeFile           [syscall.MAX_PATH]uint16
}

func isMudfishTunnelReady() bool {
	// On Windows, Mudfish can route via TAP-Win32, Wintun, or WFP (FastConnect/Item mode).
	// In WFP mode no TAP adapter enters the "Up" state, so we rely on Mudfish's
	// core_running && core_ready && client_ready && confprogress (count >= total).
	return true
}

func isMudfishProcessRunning() bool {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == uintptr(syscall.InvalidHandle) || snap == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(snap))

	var entry processEntry32W
	entry.dwSize = uint32(unsafe.Sizeof(entry))
	ret, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	for ret != 0 {
		name := strings.ToLower(syscall.UTF16ToString(entry.szExeFile[:]))
		for _, target := range mudfishProcessNames {
			if name == target {
				return true
			}
		}
		ret, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	return false
}

func detectMudfishBinary() string {
	return detectMudfishBinaryWith(
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramFiles"),
		statIsFile,
		detectMudfishDirsFromRegistry,
		func(name string) (string, error) { return exec.LookPath(name) },
	)
}

func statIsFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func detectMudfishBinaryWith(
	pfX86, pf string,
	existsFn func(string) bool,
	regDirsFn func() []string,
	lookPathFn func(string) (string, error),
) string {
	var candidates []string
	if pfX86 != "" {
		candidates = append(candidates, filepath.Join(pfX86, "Mudfish Cloud VPN", "mudrun.exe"))
	}
	if pf != "" {
		candidates = append(candidates, filepath.Join(pf, "Mudfish Cloud VPN", "mudrun.exe"))
	}
	candidates = append(candidates,
		`C:\Program Files (x86)\Mudfish Cloud VPN\mudrun.exe`,
		`C:\Program Files\Mudfish Cloud VPN\mudrun.exe`,
	)

	seen := make(map[string]struct{}, len(candidates))
	check := func(path string) bool {
		if path == "" {
			return false
		}
		key := strings.ToLower(path)
		if _, ok := seen[key]; ok {
			return false
		}
		seen[key] = struct{}{}
		return existsFn(path)
	}

	for _, path := range candidates {
		if check(path) {
			return path
		}
	}

	if regDirsFn != nil {
		for _, dir := range regDirsFn() {
			if dir == "" {
				continue
			}
			p := filepath.Join(dir, "mudrun.exe")
			if check(p) {
				return p
			}
		}
	}

	if lookPathFn != nil {
		if p, err := lookPathFn("mudrun.exe"); err == nil && p != "" {
			return p
		}
	}
	return ""
}

func extractDirFromCommandValue(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		end := strings.IndexByte(s[1:], '"')
		if end >= 0 {
			s = s[1 : 1+end]
		}
	} else if idx := strings.Index(strings.ToLower(s), ".exe"); idx >= 0 {
		s = s[:idx+4]
	}
	if idx := strings.LastIndex(s, ","); idx > strings.LastIndexAny(s, `\/`) {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(s), ".exe") {
		return filepath.Dir(s)
	}
	return s
}

func detectMudfishDirsFromRegistry() []string {
	subKeys := []string{
		`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
	}
	var dirs []string
	for _, root := range subKeys {
		dirs = append(dirs, scanUninstallRegistryKey(root)...)
	}
	return dirs
}

func scanUninstallRegistryKey(subKeyPath string) []string {
	rootPtr, err := syscall.UTF16PtrFromString(subKeyPath)
	if err != nil {
		return nil
	}
	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(hkeyLocalMachine, uintptr(unsafe.Pointer(rootPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if ret != 0 {
		return nil
	}
	defer procRegCloseKey.Call(hKey)

	var dirs []string
	var nameBuf [256]uint16
	for idx := uint32(0); ; idx++ {
		nameLen := uint32(len(nameBuf))
		r, _, _ := procRegEnumKeyExW.Call(hKey, uintptr(idx), uintptr(unsafe.Pointer(&nameBuf[0])), uintptr(unsafe.Pointer(&nameLen)), 0, 0, 0, 0)
		if r != 0 {
			if syscall.Errno(r) == errorNoMoreItems {
				break
			}
			continue
		}
		childName := syscall.UTF16ToString(nameBuf[:nameLen])
		childPtr, err := syscall.UTF16PtrFromString(childName)
		if err != nil {
			continue
		}
		var hChild uintptr
		if rc, _, _ := procRegOpenKeyExW.Call(hKey, uintptr(unsafe.Pointer(childPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hChild))); rc != 0 {
			continue
		}
		displayName := readRegString(hChild, "DisplayName")
		if strings.Contains(strings.ToLower(displayName), "mudfish") {
			for _, field := range []string{"InstallLocation", "DisplayIcon", "UninstallString"} {
				if val := readRegString(hChild, field); val != "" {
					if dir := extractDirFromCommandValue(val); dir != "" {
						dirs = append(dirs, dir)
					}
				}
			}
		}
		procRegCloseKey.Call(hChild)
	}
	return dirs
}

func readRegString(hKey uintptr, valueName string) string {
	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}
	var valType uint32
	var bufSize uint32 = 1024
	buf := make([]byte, bufSize)
	ret, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufSize)),
	)
	if ret != 0 || (valType != 1 && valType != 2) || bufSize < 2 {
		return ""
	}
	u16 := make([]uint16, bufSize/2)
	for i := range u16 {
		u16[i] = uint16(buf[i*2]) | uint16(buf[i*2+1])<<8
	}
	return syscall.UTF16ToString(u16)
}

func quoteWindowsArgs(args []string) string {
	return escapeWindowsArgs(args)
}

func escapeWindowsArgs(args []string) string {
	escaped := make([]string, 0, len(args))
	for _, a := range args {
		escaped = append(escaped, syscall.EscapeArg(a))
	}
	return strings.Join(escaped, " ")
}

func buildMudrunStartArgs(cfg Config) []string {
	args := []string{}
	if cfg.MudfishPort > 0 && cfg.MudfishPort != 8282 {
		args = append(args, "-P", fmt.Sprintf("%d", cfg.MudfishPort))
	}
	if cfg.MudfishUsername != "" && cfg.MudfishPassword != "" {
		args = append(args, "-u", cfg.MudfishUsername, "-p", cfg.MudfishPassword)
	}
	args = append(args, cfg.MudfishExtraArgs...)
	return args
}

func encodeMudrunServiceRequest(command string, args []string) ([]byte, error) {
	var (
		data []byte
		err  error
	)
	if command == "mudrun_start" {
		if args == nil {
			args = []string{}
		}
		data, err = json.Marshal(mudrunServiceStartReq{Command: command, Args: args})
	} else {
		data, err = json.Marshal(mudrunServiceReq{Command: command, Args: args})
	}
	if err != nil {
		return nil, err
	}
	if len(data) > mudrunServiceMaxPayload {
		return nil, fmt.Errorf("mudrun_service 요청 크기 초과 (%d > %d)", len(data), mudrunServiceMaxPayload)
	}
	return data, nil
}

func decodeMudrunServiceResponse(raw []byte) (mudrunServiceResp, error) {
	trimmed := bytes.TrimSpace(bytes.TrimRight(raw, "\x00"))
	if len(trimmed) == 0 {
		return mudrunServiceResp{}, errors.New("mudrun_service 빈 응답")
	}
	var resp mudrunServiceResp
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return mudrunServiceResp{}, fmt.Errorf("mudrun_service 응답 파싱 실패: %w", err)
	}
	return resp, nil
}

func callMudrunServicePipe(command string, args []string, timeout time.Duration) (mudrunServiceResp, error) {
	payload, err := encodeMudrunServiceRequest(command, args)
	if err != nil {
		return mudrunServiceResp{}, err
	}

	pipePtr, err := syscall.UTF16PtrFromString(mudrunServicePipeName)
	if err != nil {
		return mudrunServiceResp{}, err
	}

	timeoutMs := uint32(timeout.Milliseconds())
	if timeoutMs == 0 {
		timeoutMs = 3000
	}
	// Wait briefly if another client holds the single pipe instance.
	procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(pipePtr)), uintptr(timeoutMs))

	h, err := syscall.CreateFile(
		pipePtr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		fileFlagOverlap,
		0,
	)
	if err != nil {
		return mudrunServiceResp{}, fmt.Errorf("mudrun_service 파이프 연결 실패: %w", err)
	}
	defer syscall.CloseHandle(h)

	if err := overlappedPipeWrite(h, payload, timeout); err != nil {
		return mudrunServiceResp{}, fmt.Errorf("mudrun_service 쓰기 실패: %w", err)
	}

	raw, err := overlappedPipeRead(h, mudrunServiceReadBuf, timeout)
	if err != nil {
		return mudrunServiceResp{}, fmt.Errorf("mudrun_service 읽기 실패: %w", err)
	}

	resp, err := decodeMudrunServiceResponse(raw)
	if err != nil {
		return mudrunServiceResp{}, err
	}
	if resp.Status != 200 {
		return resp, fmt.Errorf("mudrun_service 거부 (status=%d, msg=%s)", resp.Status, resp.Msg)
	}
	return resp, nil
}

func overlappedPipeWrite(h syscall.Handle, data []byte, timeout time.Duration) error {
	ev, _, callErr := procCreateEventW.Call(0, 1, 0, 0)
	if ev == 0 {
		return callErr
	}
	defer syscall.CloseHandle(syscall.Handle(ev))

	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ev)

	var written uint32
	err := syscall.WriteFile(h, data, &written, &ov)
	if err == nil {
		return nil
	}
	if err != errorIOPending {
		return err
	}

	waitRes, err := syscall.WaitForSingleObject(syscall.Handle(ev), uint32(timeout.Milliseconds()))
	if err != nil {
		return err
	}
	if waitRes != waitObject0 {
		procCancelIo.Call(uintptr(h))
		var drained uint32
		procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&drained)), 1)
		return errors.New("쓰기 시간 초과")
	}
	ok, _, gErr := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&written)), 0)
	if ok == 0 {
		return gErr
	}
	return nil
}

func overlappedPipeRead(h syscall.Handle, maxBytes int, timeout time.Duration) ([]byte, error) {
	ev, _, callErr := procCreateEventW.Call(0, 1, 0, 0)
	if ev == 0 {
		return nil, callErr
	}
	defer syscall.CloseHandle(syscall.Handle(ev))

	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ev)

	buf := make([]byte, maxBytes)
	var read uint32
	err := syscall.ReadFile(h, buf, &read, &ov)
	if err == nil {
		return buf[:read], nil
	}
	if err != errorIOPending {
		return nil, err
	}

	waitRes, err := syscall.WaitForSingleObject(syscall.Handle(ev), uint32(timeout.Milliseconds()))
	if err != nil {
		return nil, err
	}
	if waitRes != waitObject0 {
		procCancelIo.Call(uintptr(h))
		var drained uint32
		procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&drained)), 1)
		return nil, errors.New("읽기 시간 초과")
	}
	ok, _, gErr := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&read)), 0)
	if ok == 0 {
		return nil, gErr
	}
	return buf[:read], nil
}

func launchMudfishDaemon(cfg Config) error {
	startArgs := buildMudrunStartArgs(cfg)

	// 1. Preferred official Windows mechanism: ask LocalSystem mudrun_service
	// over \\.\pipe\mudrun_service to launch mudrun_headless.exe (no UAC, no browser popup).
	if _, err := callMudrunServicePipe("mudrun_start", startArgs, 5*time.Second); err == nil {
		log.Printf("[VPN] mudrun_service를 통해 미꾸라지(headless) 실행 완료 (UAC 없음).")
		return nil
	} else {
		log.Printf("[VPN] mudrun_service 실행 불가 (%v) → ShellExecuteExW 방식으로 전환합니다.", err)
	}

	// 2. Fallback: launch mudrun.exe -B directly via ShellExecuteExW.
	binPath := cfg.MudfishBinaryPath
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	if binPath == "" {
		return errors.New("미꾸라지(mudrun.exe)를 찾을 수 없습니다. 미꾸라지를 먼저 실행해 두거나 config.json의 mudfish_binary_path를 설정하세요")
	}

	args := append([]string{"-B"}, startArgs...)
	paramStr := escapeWindowsArgs(args)
	workDir := filepath.Dir(binPath)

	// mudrun.exe declares requireAdministrator in its manifest.
	// Using ShellExecuteExW ("open") honors the manifest and shows the UAC prompt cleanly
	// without requiring GFN Auto VPN itself to run elevated.
	if err := shellExecute("open", binPath, paramStr, workDir, swShowNormal); err != nil {
		if errors.Is(err, errShellExecuteCancelled) {
			return fmt.Errorf("미꾸라지 실행 실패 (%s): %w (UAC 권한 승인을 취소했다면 미꾸라지를 직접 실행해 주세요)", binPath, err)
		}
		if err2 := shellExecute("runas", binPath, paramStr, workDir, swShowNormal); err2 != nil {
			return fmt.Errorf("미꾸라지 실행 실패 (%s): %w (UAC 권한 승인을 취소했다면 미꾸라지를 직접 실행해 주세요)", binPath, err2)
		}
	}
	return nil
}

func stopMudfishDaemon(cfg Config) error {
	if !isMudfishProcessRunning() {
		return nil
	}

	// Ask LocalSystem mudrun_service to terminate all 5 elevated Mudfish binaries
	// (mudfish.exe, mudflow.exe, mudwfp_proxy.exe, mudrun.exe, mudrun_headless.exe) without UAC.
	if _, err := callMudrunServicePipe("mudrun_stop", nil, 5*time.Second); err != nil {
		return fmt.Errorf("mudrun_service 종료 요청 실패: %w", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !isMudfishProcessRunning() {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errors.New("mudrun_stop 이후에도 미꾸라지 프로세스가 남아 있습니다")
}
