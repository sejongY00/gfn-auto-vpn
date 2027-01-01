//go:build windows

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIsWindowsInstallerAsset(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe", want: true},
		{path: `C:\Users\tester\AppData\Local\Temp\GFN-Auto-VPN-windows-amd64-setup.exe`, want: true},
		{path: "GFN-Auto-VPN-V1.2.0-WINDOWS-AMD64-SETUP.EXE", want: true},
		{path: `C:\Temp\setup.exe`, want: true},
		{path: "GFN-Auto-VPN-v1.2.0-windows-amd64.exe", want: false},
		{path: "GFN-Auto-VPN.exe", want: false},
		{path: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe.old", want: false},
		{path: "", want: false},
	}

	for _, tc := range tests {
		if got := isWindowsInstallerAsset(tc.path); got != tc.want {
			t.Errorf("isWindowsInstallerAsset(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestIsInnoInstalledDir(t *testing.T) {
	t.Run("detects unins000.exe", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "unins000.exe"), []byte("stub"), 0o644); err != nil {
			t.Fatalf("write unins000.exe: %v", err)
		}
		if !isInnoInstalledDir(dir) {
			t.Fatalf("expected isInnoInstalledDir(%q) = true", dir)
		}
	})

	t.Run("detects numbered unins*.exe case-insensitively", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "GFN Auto VPN [1]")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "UNINS001.EXE"), []byte("stub"), 0o644); err != nil {
			t.Fatalf("write UNINS001.EXE: %v", err)
		}
		if !isInnoInstalledDir(dir) {
			t.Fatalf("expected isInnoInstalledDir(%q) = true", dir)
		}
	})

	t.Run("returns false for portable directory without uninstaller", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "GFN-Auto-VPN.exe"), []byte("stub"), 0o644); err != nil {
			t.Fatalf("write exe: %v", err)
		}
		if isInnoInstalledDir(dir) {
			t.Fatalf("expected isInnoInstalledDir(%q) = false", dir)
		}
	})

	t.Run("ignores directory named unins000.exe", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "unins000.exe"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if isInnoInstalledDir(dir) {
			t.Fatalf("expected isInnoInstalledDir(%q) = false when unins000.exe is a directory", dir)
		}
	})

	t.Run("returns false for empty or missing dir", func(t *testing.T) {
		if isInnoInstalledDir("") {
			t.Fatalf("expected false for empty dir")
		}
		if isInnoInstalledDir(filepath.Join(t.TempDir(), "does-not-exist")) {
			t.Fatalf("expected false for non-existent dir")
		}
	})
}

func TestBuildWindowsInstallerArgs(t *testing.T) {
	t.Run("silent upgrade includes Inno Setup flags and cleaned DIR", func(t *testing.T) {
		got := buildWindowsInstallerArgs(`C:\Users\tester\AppData\Local\Programs\GFN Auto VPN\`, true)
		want := []string{
			"/VERYSILENT",
			"/SUPPRESSMSGBOXES",
			"/NORESTART",
			"/CLOSEAPPLICATIONS",
			`/DIR=C:\Users\tester\AppData\Local\Programs\GFN Auto VPN`,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("buildWindowsInstallerArgs() = %#v, want %#v", got, want)
		}
	})

	t.Run("silent upgrade without installDir omits /DIR", func(t *testing.T) {
		got := buildWindowsInstallerArgs("   ", true)
		want := []string{
			"/VERYSILENT",
			"/SUPPRESSMSGBOXES",
			"/NORESTART",
			"/CLOSEAPPLICATIONS",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("buildWindowsInstallerArgs() = %#v, want %#v", got, want)
		}
	})

	t.Run("silent all-users upgrade includes /ALLUSERS flag", func(t *testing.T) {
		got := buildWindowsInstallerArgsWithScope(`C:\Program Files\GFN Auto VPN`, true, true)
		want := []string{
			"/VERYSILENT",
			"/SUPPRESSMSGBOXES",
			"/NORESTART",
			"/CLOSEAPPLICATIONS",
			"/ALLUSERS",
			`/DIR=C:\Program Files\GFN Auto VPN`,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("buildWindowsInstallerArgsWithScope(..., true, true) = %#v, want %#v", got, want)
		}
	})

	t.Run("interactive install returns no silent flags", func(t *testing.T) {
		got := buildWindowsInstallerArgs(`C:\Users\tester\Downloads`, false)
		if len(got) != 0 {
			t.Fatalf("buildWindowsInstallerArgs(..., false) = %#v, want empty", got)
		}
		if gotAll := buildWindowsInstallerArgsWithScope(`C:\Program Files\GFN Auto VPN`, false, true); len(gotAll) != 0 {
			t.Fatalf("buildWindowsInstallerArgsWithScope(..., false, true) = %#v, want empty", gotAll)
		}
	})
}
