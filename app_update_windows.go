//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// cleanupOldSelfUpdateBinary removes the leftover .old executable renamed during a previous Windows self-update.
func cleanupOldSelfUpdateBinary() {
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return
	}
	oldPath := exePath + ".old"
	if _, err := os.Stat(oldPath); err != nil {
		return
	}
	go func() {
		for i := 0; i < 10; i++ {
			if err := os.Remove(oldPath); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(400 * time.Millisecond)
		}
	}()
}

// applyAppUpdateOnPlatform replaces the running Windows .exe by renaming it to .old,
// moving the downloaded .exe into place, and spawning the updated executable.
// Returns restarted=true when the caller should exit the current process.
func applyAppUpdateOnPlatform(downloadedPath string) (restarted bool, err error) {
	exePath, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("현재 실행 파일 경로를 찾을 수 없습니다: %w", err)
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		exePath = resolved
	}

	dir := filepath.Dir(exePath)
	stagedPath := filepath.Join(dir, ".gfn-auto-vpn-update.tmp.exe")
	if err := copyFileToPath(downloadedPath, stagedPath); err != nil {
		// Directory might be read-only (e.g., Program Files); fall back to running downloaded exe directly.
		if launchErr := shellExecute("open", downloadedPath, "", filepath.Dir(downloadedPath), swShowNormal); launchErr != nil {
			return false, fmt.Errorf("업데이트 파일 배치 실패 (%w) 및 직접 실행 실패 (%v)", err, launchErr)
		}
		return true, nil
	}

	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)

	// Windows permits renaming a currently running executable even though it cannot be overwritten directly.
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(stagedPath)
		return false, fmt.Errorf("기존 실행 파일 백업 실패: %w", err)
	}

	if err := os.Rename(stagedPath, exePath); err != nil {
		// Roll back original executable
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(stagedPath)
		return false, fmt.Errorf("새 실행 파일 교체 실패: %w", err)
	}

	_ = os.Remove(downloadedPath)

	// Spawn the newly replaced executable with the same arguments.
	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return false, fmt.Errorf("업데이트된 앱 재시작 실패: %w", err)
	}
	return true, nil
}

func copyFileToPath(src, dst string) error {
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
