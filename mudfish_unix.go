//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func isMudfishProcessRunning() bool {
	return false
}

func isMudfishTunnelReady() bool {
	if runtime.GOOS != "darwin" {
		return true
	}
	out, err := exec.Command("scutil", "--nc", "status", "Mudfish VPN").Output()
	if err != nil {
		// If the VPN service name differs or isn't registered yet, don't block forever.
		return true
	}
	firstLine := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	return strings.EqualFold(firstLine, "Connected")
}

func detectMudfishBinary() string {
	var candidates []string

	if runtime.GOOS == "darwin" {
		candidates = append(candidates,
			"/Applications/Mudfish Cloud VPN.app",
			"/Applications/Mudfish.app",
		)
	}

	// Linux / Steam Deck (/opt/mudfish/<version>/bin/mudrun-headless)
	for _, pattern := range []string{
		"/opt/mudfish/*/bin/mudrun-headless",
		"/opt/mudfish/*/bin/mudrun",
	} {
		matches, _ := filepath.Glob(pattern)
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		candidates = append(candidates, matches...)
	}

	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}

	for _, name := range []string{"mudrun-headless", "mudrun"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func launchMudfishDaemon(cfg Config) error {
	if runtime.GOOS == "darwin" {
		appPath := cfg.MudfishBinaryPath
		if appPath == "" {
			appPath = "/Applications/Mudfish Cloud VPN.app"
		}
		_, sudoUser := resolveRealUserHome()
		var cmd *exec.Cmd
		if os.Geteuid() == 0 && sudoUser != "" {
			cmd = exec.Command("sudo", "-u", sudoUser, "open", "-g", "-a", appPath)
		} else {
			cmd = exec.Command("open", "-g", "-a", appPath)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("미꾸라지 앱 실행 실패 (%s): %w (%s)", appPath, err, string(out))
		}
		return nil
	}

	// Linux / Steam Deck
	binPath := cfg.MudfishBinaryPath
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	if binPath == "" {
		return errors.New("미꾸라지 실행 파일(mudrun-headless)을 찾을 수 없습니다. 먼저 미꾸라지를 실행해 두거나 config.json의 mudfish_binary_path를 설정하세요")
	}

	args := []string{"-B"}
	if cfg.MudfishPort > 0 && cfg.MudfishPort != 8282 {
		args = append(args, "-P", fmt.Sprintf("%d", cfg.MudfishPort))
	}
	if cfg.MudfishUsername != "" && cfg.MudfishPassword != "" {
		args = append(args, "-u", cfg.MudfishUsername, "-p", cfg.MudfishPassword)
	}
	args = append(args, cfg.MudfishExtraArgs...)

	var cmd *exec.Cmd
	if os.Geteuid() != 0 {
		sudoArgs := append([]string{"-n", binPath}, args...)
		cmd = exec.Command("sudo", sudoArgs...)
	} else {
		cmd = exec.Command(binPath, args...)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("미꾸라지 데몬 실행 실패 (%s): %w (Linux/Steam Deck에서는 미리 mudrun-headless를 실행해 두거나 sudoers 등록이 필요합니다)", binPath, err)
	}
	return nil
}
