//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strings"
)

func detectGFNApp(cfg Config) (string, bool) {
	if cfg.GFNAppPath != "" {
		parts := strings.Fields(cfg.GFNAppPath)
		if len(parts) > 0 {
			if _, err := os.Stat(parts[0]); err == nil {
				return cfg.GFNAppPath, true
			}
			if _, err := exec.LookPath(parts[0]); err == nil {
				return cfg.GFNAppPath, true
			}
		}
		return cfg.GFNAppPath, false
	}
	if err := exec.Command("flatpak", "info", "com.nvidia.geforcenow").Run(); err == nil {
		return "flatpak: com.nvidia.geforcenow", true
	}
	return "flatpak: com.nvidia.geforcenow", false
}

func launchGFNApp(cfg Config) error {
	var cmdArgs []string
	if cfg.GFNAppPath != "" {
		cmdArgs = strings.Fields(cfg.GFNAppPath)
	} else {
		cmdArgs = []string{"flatpak", "run", "com.nvidia.geforcenow"}
	}

	_, sudoUser := resolveRealUserHome()
	var cmd *exec.Cmd
	if os.Geteuid() == 0 && sudoUser != "" {
		// Preserve desktop/Wayland/X11 session variables so Flatpak GUI works in Desktop & Gaming Mode.
		u, err := user.Lookup(sudoUser)
		envArgs := []string{"-u", sudoUser, "env"}
		for _, key := range []string{"DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "XAUTHORITY"} {
			if val := os.Getenv(key); val != "" {
				envArgs = append(envArgs, key+"="+val)
			}
		}
		if os.Getenv("XDG_RUNTIME_DIR") == "" && err == nil && u.Uid != "" {
			envArgs = append(envArgs, "XDG_RUNTIME_DIR=/run/user/"+u.Uid)
		}
		if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && err == nil && u.Uid != "" {
			envArgs = append(envArgs, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/"+u.Uid+"/bus")
		}
		envArgs = append(envArgs, cmdArgs...)
		cmd = exec.Command("sudo", envArgs...)
	} else {
		cmd = exec.Command(cmdArgs[0], cmdArgs[1:]...)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("GeForce NOW 실행 실패 (%s): %w", strings.Join(cmdArgs, " "), err)
	}
	return nil
}

func isGFNRunning() bool {
	// Official Flatpak app runs GeForceNOW binary inside sandbox.
	if err := exec.Command("pgrep", "-f", "com.nvidia.geforcenow").Run(); err == nil {
		return true
	}
	if err := exec.Command("pgrep", "-x", "GeForceNOW").Run(); err == nil {
		return true
	}
	return false
}

func quitGFNApp(cfg Config) error {
	_ = exec.Command("flatpak", "kill", "com.nvidia.geforcenow").Run()
	_ = exec.Command("pkill", "-TERM", "-x", "GeForceNOW").Run()
	return nil
}
