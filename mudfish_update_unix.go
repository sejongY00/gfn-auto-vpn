//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
)

var (
	macPlistVersionRe  = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`)
	linuxOptVersionRe  = regexp.MustCompile(`/opt/mudfish/(\d+\.\d+\.\d+)/`)
)

func detectInstalledMudfishVersion(binPath string) string {
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	if binPath == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		plistPath := filepath.Join(binPath, "Contents", "Info.plist")
		if data, err := os.ReadFile(plistPath); err == nil {
			if m := macPlistVersionRe.FindSubmatch(data); len(m) == 2 {
				return string(m[1])
			}
		}
		return ""
	}
	if m := linuxOptVersionRe.FindStringSubmatch(binPath); len(m) == 2 {
		return m[1]
	}
	return ""
}

func launchMudfishInstaller(installerPath string) error {
	if runtime.GOOS == "darwin" {
		_, sudoUser := resolveRealUserHome()
		var cmd *exec.Cmd
		if os.Geteuid() == 0 && sudoUser != "" {
			cmd = exec.Command("sudo", "-u", sudoUser, "open", installerPath)
		} else {
			cmd = exec.Command("open", installerPath)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("DMG 열기 실패 (%s): %w (%s)", installerPath, err, string(out))
		}
		return nil
	}

	// Linux / Steam Deck: make installer executable and open containing folder if possible.
	_ = os.Chmod(installerPath, 0o755)
	_ = openBrowserURL(filepath.Dir(installerPath))
	return nil
}
