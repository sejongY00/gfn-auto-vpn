//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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
	exePath, _ := detectGFNApp(cfg)
	cmd := exec.Command(exePath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("GeForce NOW 실행 실패 (%s): %w", exePath, err)
	}
	return nil
}

func isGFNRunning() bool {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq GeForceNOW.exe", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "geforcenow.exe")
}
