//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func cleanupOldSelfUpdateBinary() {
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return
	}
	if runtime.GOOS == "darwin" {
		if appDir := macAppBundlePath(exePath); appDir != "" {
			_ = os.RemoveAll(appDir + ".old")
			_ = os.RemoveAll(appDir + ".new")
		}
	}
	_ = os.Remove(exePath + ".old")
}

func macAppBundlePath(exePath string) string {
	clean := filepath.Clean(exePath)
	marker := ".app" + string(filepath.Separator) + "Contents" + string(filepath.Separator) + "MacOS"
	idx := strings.Index(clean, marker)
	if idx < 0 {
		return ""
	}
	return clean[:idx+len(".app")]
}

func replaceMacAppBundle(appBundle, sourceApp string) (replaced bool, err error) {
	stagedApp := appBundle + ".new"
	_ = os.RemoveAll(stagedApp)
	if out, copyErr := exec.Command("ditto", sourceApp, stagedApp).CombinedOutput(); copyErr != nil {
		_ = os.RemoveAll(stagedApp)
		// If the parent directory isn't writable (e.g., /Applications without admin perms),
		// fall back to opening the downloaded installer instead of failing hard.
		if strings.Contains(strings.ToLower(string(out)), "permission denied") {
			return false, nil
		}
		return false, fmt.Errorf("앱 번들 스테이징 복사 실패: %w (%s)", copyErr, strings.TrimSpace(string(out)))
	}

	oldApp := appBundle + ".old"
	_ = os.RemoveAll(oldApp)
	if err := os.Rename(appBundle, oldApp); err != nil {
		_ = os.RemoveAll(stagedApp)
		return false, nil
	}
	if err := os.Rename(stagedApp, appBundle); err != nil {
		_ = os.Rename(oldApp, appBundle)
		_ = os.RemoveAll(stagedApp)
		return false, fmt.Errorf("앱 번들 교체 실패: %w", err)
	}
	_ = os.RemoveAll(oldApp)
	return true, nil
}

func detachMacDMG(mountDir string) {
	if err := exec.Command("hdiutil", "detach", mountDir, "-quiet").Run(); err != nil {
		_ = exec.Command("hdiutil", "detach", mountDir, "-force", "-quiet").Run()
	}
}

func applyAppUpdateOnPlatform(downloadedPath string) (restarted bool, err error) {
	exePath, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("현재 실행 파일 경로를 찾을 수 없습니다: %w", err)
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		exePath = resolved
	}

	lowerPath := strings.ToLower(downloadedPath)
	if runtime.GOOS == "darwin" && strings.HasSuffix(lowerPath, ".dmg") {
		appBundle := macAppBundlePath(exePath)
		if appBundle != "" {
			mountDir, mkErr := os.MkdirTemp("", "gfn-auto-vpn-dmg-*")
			if mkErr == nil {
				defer os.RemoveAll(mountDir)
				_, attachErr := exec.Command(
					"hdiutil", "attach",
					"-nobrowse", "-readonly", "-noverify", "-noautoopen",
					"-mountpoint", mountDir,
					downloadedPath,
				).CombinedOutput()
				if attachErr == nil {
					newApp := filepath.Join(mountDir, "GFN Auto VPN.app")
					var replaced bool
					var repErr error
					if _, statErr := os.Stat(newApp); statErr == nil {
						replaced, repErr = replaceMacAppBundle(appBundle, newApp)
					}
					detachMacDMG(mountDir)
					if repErr != nil {
						return false, repErr
					}
					if replaced {
						_ = os.Remove(downloadedPath)
						_ = exec.Command("open", "-n", appBundle).Start()
						return true, nil
					}
				}
			}
		}
		// Fallback: mount & open downloaded DMG so the user can drag into Applications
		_ = exec.Command("open", downloadedPath).Start()
		return false, nil
	}

	if runtime.GOOS == "darwin" && strings.HasSuffix(lowerPath, ".zip") {
		appBundle := macAppBundlePath(exePath)
		if appBundle != "" {
			extractDir, mkErr := os.MkdirTemp("", "gfn-auto-vpn-extract-*")
			if mkErr != nil {
				return false, mkErr
			}
			defer os.RemoveAll(extractDir)

			if out, unzipErr := exec.Command("ditto", "-x", "-k", downloadedPath, extractDir).CombinedOutput(); unzipErr != nil {
				return false, fmt.Errorf("업데이트 압축 해제 실패: %w (%s)", unzipErr, string(out))
			}

			newApp := filepath.Join(extractDir, "GFN Auto VPN.app")
			if _, statErr := os.Stat(newApp); statErr == nil {
				replaced, repErr := replaceMacAppBundle(appBundle, newApp)
				if repErr != nil {
					return false, repErr
				}
				if replaced {
					_ = os.Remove(downloadedPath)
					_ = exec.Command("open", "-n", appBundle).Start()
					return true, nil
				}
			}
		}
		// Fallback: reveal downloaded zip in Finder
		_ = exec.Command("open", "-R", downloadedPath).Start()
		return false, nil
	}

	// Linux / Steam Deck (or standalone Unix binary): atomic rename in place
	dir := filepath.Dir(exePath)
	staged := filepath.Join(dir, ".gfn-auto-vpn-update.tmp")
	if err := copyFileToPathUnix(downloadedPath, staged); err != nil {
		return false, fmt.Errorf("업데이트 파일 복사 실패: %w", err)
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		_ = os.Remove(staged)
		return false, err
	}
	if err := os.Rename(staged, exePath); err != nil {
		_ = os.Remove(staged)
		return false, fmt.Errorf("실행 파일 교체 실패: %w", err)
	}
	_ = os.Remove(downloadedPath)

	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return false, fmt.Errorf("업데이트된 앱 재시작 실패: %w", err)
	}
	return true, nil
}

func copyFileToPathUnix(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
