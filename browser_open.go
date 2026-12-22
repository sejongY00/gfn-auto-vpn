package main

import (
	"os"
	"os/exec"
	"runtime"
)

func openBrowserURL(url string) error {
	switch runtime.GOOS {
	case "darwin":
		_, sudoUser := resolveRealUserHome()
		if os.Geteuid() == 0 && sudoUser != "" {
			return exec.Command("sudo", "-u", sudoUser, "open", url).Start()
		}
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		_, sudoUser := resolveRealUserHome()
		if os.Geteuid() == 0 && sudoUser != "" {
			return exec.Command("sudo", "-u", sudoUser, "xdg-open", url).Start()
		}
		return exec.Command("xdg-open", url).Start()
	}
}
