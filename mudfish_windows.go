//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func isMudfishTunnelReady() bool {
	// On Windows, Mudfish can route via TAP-Win32, Wintun, or WFP (FastConnect/Item mode).
	// In WFP mode no TAP adapter enters the "Up" state, so we rely on Mudfish's
	// core_running && core_ready && client_ready && confprogress (count >= total).
	return true
}

func detectMudfishBinary() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Mudfish Cloud VPN", "mudrun.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Mudfish Cloud VPN", "mudrun.exe"),
		`C:\Program Files (x86)\Mudfish Cloud VPN\mudrun.exe`,
		`C:\Program Files\Mudfish Cloud VPN\mudrun.exe`,
	}

	for _, path := range candidates {
		if path == "" {
			continue
		}
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}

	if p, err := exec.LookPath("mudrun.exe"); err == nil {
		return p
	}
	return ""
}

func quoteWindowsArgs(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\"") {
			escaped := strings.ReplaceAll(a, `"`, `\"`)
			quoted = append(quoted, `"`+escaped+`"`)
		} else {
			quoted = append(quoted, a)
		}
	}
	return strings.Join(quoted, " ")
}

func launchMudfishDaemon(cfg Config) error {
	binPath := cfg.MudfishBinaryPath
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	if binPath == "" {
		return errors.New("미꾸라지(mudrun.exe)를 찾을 수 없습니다. 미꾸라지를 먼저 실행해 두거나 config.json의 mudfish_binary_path를 설정하세요")
	}

	args := []string{"-B"}
	if cfg.MudfishPort > 0 && cfg.MudfishPort != 8282 {
		args = append(args, "-P", fmt.Sprintf("%d", cfg.MudfishPort))
	}
	if cfg.MudfishUsername != "" && cfg.MudfishPassword != "" {
		args = append(args, "-u", cfg.MudfishUsername, "-p", cfg.MudfishPassword)
	}
	args = append(args, cfg.MudfishExtraArgs...)

	paramStr := quoteWindowsArgs(args)
	workDir := filepath.Dir(binPath)

	// mudrun.exe declares requireAdministrator in its manifest.
	// Using ShellExecuteW ("open") honors the manifest and shows the UAC prompt cleanly
	// without requiring GFN Auto VPN itself to run elevated.
	if err := shellExecute("open", binPath, paramStr, workDir, swShowNormal); err != nil {
		if err2 := shellExecute("runas", binPath, paramStr, workDir, swShowNormal); err2 != nil {
			return fmt.Errorf("미꾸라지 실행 실패 (%s): %w (UAC 권한 승인을 취소했다면 미꾸라지를 직접 실행해 주세요)", binPath, err2)
		}
	}
	return nil
}

func stopMudfishDaemon(cfg Config) error {
	// Mudfish Windows daemon (mudrun.exe) exits cleanly via POST /do/mudrun/halt
	// called in QuitDaemon() without requiring elevated process-termination privileges.
	return nil
}
