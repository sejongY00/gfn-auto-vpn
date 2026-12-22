//go:build linux

package main

import (
	"context"
	"fmt"
	"log"
	"os/exec"
)

// On Steam Deck / Linux, launch in standalone Chromium/Chrome/Edge --app window mode
// (frameless app window with no browser tabs or address bar), falling back to xdg-open.
func runNativeWindow(ctx context.Context, title, url string, width, height int) error {
	appArg := "--app=" + url
	sizeArg := fmt.Sprintf("--window-size=%d,%d", width, height)

	type candidate struct {
		bin  string
		args []string
	}
	candidates := []candidate{
		{bin: "google-chrome", args: []string{appArg, sizeArg}},
		{bin: "chromium", args: []string{appArg, sizeArg}},
		{bin: "chromium-browser", args: []string{appArg, sizeArg}},
		{bin: "microsoft-edge", args: []string{appArg, sizeArg}},
		{bin: "brave-browser", args: []string{appArg, sizeArg}},
		{bin: "flatpak", args: []string{"run", "com.google.Chrome", appArg, sizeArg}},
		{bin: "flatpak", args: []string{"run", "com.microsoft.Edge", appArg, sizeArg}},
	}

	for _, c := range candidates {
		path, err := exec.LookPath(c.bin)
		if err != nil {
			continue
		}
		if c.bin == "flatpak" && len(c.args) >= 2 {
			if exec.Command("flatpak", "info", c.args[1]).Run() != nil {
				continue
			}
		}
		cmd := exec.CommandContext(ctx, path, c.args...)
		if err := cmd.Start(); err == nil {
			done := make(chan error, 1)
			go func() {
				done <- cmd.Wait()
			}()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return nil
			}
		}
	}

	log.Printf("[UI] 독립 앱 창 브라우저를 찾지 못해 기본 브라우저로 엽니다: %s", url)
	_ = openBrowserURL(url)
	<-ctx.Done()
	return nil
}
