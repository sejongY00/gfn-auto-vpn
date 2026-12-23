//go:build linux

package main

import (
	"os"
	"os/exec"
)

func stopMudfishDaemon(cfg Config) error {
	var cmd *exec.Cmd
	if os.Geteuid() != 0 {
		cmd = exec.Command("sudo", "-n", "pkill", "-TERM", "-f", "mudrun-headless")
	} else {
		cmd = exec.Command("pkill", "-TERM", "-f", "mudrun-headless")
	}
	_ = cmd.Run()
	return nil
}
