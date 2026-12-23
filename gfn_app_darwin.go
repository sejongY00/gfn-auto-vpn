//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

const defaultMacGFNBundleID = "com.nvidia.gfnpc.mall"

func detectGFNApp(cfg Config) (string, bool) {
	appPath := cfg.GFNAppPath
	if appPath == "" {
		appPath = "/Applications/GeForceNOW.app"
	}
	_, err := os.Stat(appPath)
	return appPath, err == nil
}

func launchGFNApp(cfg Config) error {
	appPath, _ := detectGFNApp(cfg)

	_, sudoUser := resolveRealUserHome()
	var cmd *exec.Cmd
	if os.Geteuid() == 0 && sudoUser != "" {
		// Launch GUI app as the logged-in desktop user instead of root.
		cmd = exec.Command("sudo", "-u", sudoUser, "open", "-a", appPath)
	} else {
		cmd = exec.Command("open", "-a", appPath)
	}

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("GeForce NOW 실행 실패 (%s): %w (%s)", appPath, err, string(out))
	}
	return nil
}

func isGFNRunning() bool {
	return exec.Command("pgrep", "-x", "GeForceNOW").Run() == nil
}

func quitGFNApp(cfg Config) error {
	appPath, _ := detectGFNApp(cfg)
	bundleID := detectMacAppBundleID(appPath, defaultMacGFNBundleID)
	terminateMacAppByBundleID(bundleID, 3*time.Second, true)
	return nil
}
