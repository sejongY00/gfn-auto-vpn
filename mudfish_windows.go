//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func isMudfishTunnelReady() bool {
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

	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(binPath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("미꾸라지 실행 실패 (%s): %w (Windows에서 미꾸라지가 꺼져 있다면 먼저 미꾸라지를 실행해 두거나 관리자 권한으로 실행하세요)", binPath, err)
	}
	return nil
}
