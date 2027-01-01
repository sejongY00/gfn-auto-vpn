//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
)

var htdocsVersionRe = regexp.MustCompile(`htdocs-www-(\d+\.\d+\.\d+)\.tar$`)

// detectInstalledMudfishVersion detects the installed Mudfish version on Windows
// from htdocs-www-<ver>.tar even when mudrun.exe is not currently running.
func detectInstalledMudfishVersion(binPath string) string {
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	if binPath == "" {
		return ""
	}
	dir := filepath.Dir(binPath)
	matches, _ := filepath.Glob(filepath.Join(dir, "htdocs-www-*.tar"))
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	best := ""
	for _, path := range matches {
		if m := htdocsVersionRe.FindStringSubmatch(filepath.Base(path)); len(m) == 2 {
			if best == "" || compareSemver(best, m[1]) < 0 {
				best = m[1]
			}
		}
	}
	return best
}

func launchMudfishInstaller(installerPath string) error {
	workDir := filepath.Dir(installerPath)
	if err := shellExecute("open", installerPath, "", workDir, swShowNormal); err != nil {
		if errors.Is(err, errShellExecuteCancelled) {
			return fmt.Errorf("미꾸라지 설치 프로그램 실행 실패 (%s): %w", installerPath, err)
		}
		if err2 := shellExecute("runas", installerPath, "", workDir, swShowNormal); err2 != nil {
			return fmt.Errorf("미꾸라지 설치 프로그램 실행 실패 (%s): %w", installerPath, err2)
		}
	}
	return nil
}
