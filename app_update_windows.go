//go:build windows

package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// isWindowsInstallerAsset reports whether path points to a Windows Inno Setup installer executable.
func isWindowsInstallerAsset(path string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(path)))
	return strings.HasSuffix(base, "-setup.exe") || strings.HasSuffix(base, "setup.exe")
}

// isInnoInstalledDir reports whether dir contains an Inno Setup uninstaller (unins000.exe / unins*.exe).
func isInnoInstalledDir(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	if fi, err := os.Stat(filepath.Join(dir, "unins000.exe")); err == nil && !fi.IsDir() {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if strings.HasPrefix(name, "unins") && strings.HasSuffix(name, ".exe") {
			return true
		}
	}
	return false
}

// buildWindowsInstallerArgs builds the Inno Setup CLI flags for silent in-place upgrades
// or interactive installs (defaulting to current-user scope).
func buildWindowsInstallerArgs(installDir string, silent bool) []string {
	return buildWindowsInstallerArgsWithScope(installDir, silent, false)
}

// buildWindowsInstallerArgsWithScope builds the Inno Setup CLI flags for silent in-place
// upgrades or interactive installs. When allUsers is true, /ALLUSERS is included so Inno Setup
// upgrades an existing administrative (HKLM / Program Files) installation instead of defaulting
// to per-user mode under /VERYSILENT.
func buildWindowsInstallerArgsWithScope(installDir string, silent, allUsers bool) []string {
	if !silent {
		return nil
	}
	args := []string{
		"/VERYSILENT",
		"/SUPPRESSMSGBOXES",
		"/NORESTART",
		"/CLOSEAPPLICATIONS",
	}
	if allUsers {
		args = append(args, "/ALLUSERS")
	}
	if cleanDir := strings.TrimSpace(installDir); cleanDir != "" {
		args = append(args, "/DIR="+filepath.Clean(cleanDir))
	}
	return args
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".gfn-auto-vpn-writecheck-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func launchWindowsInstaller(installerPath, installDir string) (restarted bool, err error) {
	if absPath, absErr := filepath.Abs(installerPath); absErr == nil {
		installerPath = absPath
	}
	workDir := filepath.Dir(installerPath)

	if isInnoInstalledDir(installDir) {
		if !isDirWritable(installDir) {
			// Installed in a protected directory (e.g., Program Files): request elevation via UAC
			// and pass /ALLUSERS so Inno Setup upgrades the administrative installation cleanly.
			elevatedArgs := buildWindowsInstallerArgsWithScope(installDir, true, true)
			if err := shellExecute("runas", installerPath, quoteWindowsArgs(elevatedArgs), workDir, swShowNormal); err != nil {
				return false, fmt.Errorf("관리자 권한으로 업데이트 설치 프로그램 실행 실패: %w", err)
			}
			log.Printf("[업데이트] 관리자 권한으로 자동 업그레이드를 시작합니다 (%s → %s)", filepath.Base(installerPath), installDir)
			return true, nil
		}

		args := buildWindowsInstallerArgs(installDir, true)
		paramStr := quoteWindowsArgs(args)
		cmd := exec.Command(installerPath, args...)
		cmd.Dir = workDir
		if err := cmd.Start(); err != nil {
			// Fall back to ShellExecuteW ("open" then "runas") if CreateProcess requires elevation.
			if openErr := shellExecute("open", installerPath, paramStr, workDir, swShowNormal); openErr != nil {
				if runasErr := shellExecute("runas", installerPath, paramStr, workDir, swShowNormal); runasErr != nil {
					return false, fmt.Errorf("업데이트 설치 프로그램 실행 실패 (%w / %v)", err, runasErr)
				}
			}
		}
		log.Printf("[업데이트] 자동 업그레이드를 시작합니다 (%s → %s)", filepath.Base(installerPath), installDir)
		return true, nil
	}

	// Running as a legacy portable executable: launch the installer interactively so the user
	// can complete installation cleanly without overwriting the portable file in place.
	if err := shellExecute("open", installerPath, "", workDir, swShowNormal); err != nil {
		if err2 := shellExecute("runas", installerPath, "", workDir, swShowNormal); err2 != nil {
			return false, fmt.Errorf("설치 프로그램 실행 실패 (%s): %w", installerPath, err2)
		}
	}
	log.Printf("[업데이트] 설치 마법사를 실행했습니다 (%s). 안내에 따라 설치를 완료해 주세요.", filepath.Base(installerPath))
	return false, nil
}

// applyAppUpdateOnPlatform applies a downloaded Windows update.
// For Inno Setup installers (*-setup.exe), it launches the installer (silently when updating
// an installed copy, or interactively when migrating from a legacy portable executable).
// For legacy portable .exe releases, it renames the running .exe to .old, swaps in the new
// binary, and spawns the updated executable.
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

	// Never overwrite the running executable with an Inno Setup installer binary.
	if isWindowsInstallerAsset(downloadedPath) {
		return launchWindowsInstaller(downloadedPath, dir)
	}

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
