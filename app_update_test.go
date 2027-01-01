package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseGitHubLatestReleaseAndAssetSelection(t *testing.T) {
	payload := []byte(`{
		"tag_name": "v1.2.0",
		"html_url": "https://github.com/sejongY00/gfn-auto-vpn/releases/tag/v1.2.0",
		"assets": [
			{"name": "GFN-Auto-VPN-macos-universal.zip", "browser_download_url": "https://example.com/macos.zip"},
			{"name": "GFN-Auto-VPN-v1.2.0-macos-universal.dmg", "browser_download_url": "https://example.com/macos-v1.2.0.dmg"},
			{"name": "GFN-Auto-VPN-v1.2.0-windows-amd64.exe", "browser_download_url": "https://example.com/win-v1.2.0.exe"},
			{"name": "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe", "browser_download_url": "https://example.com/win-v1.2.0-setup.exe"},
			{"name": "gfn-auto-vpn-v1.2.0-steamdeck-linux-amd64", "browser_download_url": "https://example.com/linux-v1.2.0"}
		]
	}`)

	ver, relURL, name, dl, err := parseGitHubLatestRelease(payload, "windows", "amd64")
	if err != nil {
		t.Fatalf("windows parse failed: %v", err)
	}
	if ver != "1.2.0" || relURL != "https://github.com/sejongY00/gfn-auto-vpn/releases/tag/v1.2.0" || name != "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe" || dl != "https://example.com/win-v1.2.0-setup.exe" {
		t.Fatalf("unexpected windows release: ver=%q rel=%q name=%q dl=%q", ver, relURL, name, dl)
	}

	ver, _, name, dl, err = parseGitHubLatestRelease(payload, "darwin", "arm64")
	if err != nil || ver != "1.2.0" || name != "GFN-Auto-VPN-v1.2.0-macos-universal.dmg" || dl != "https://example.com/macos-v1.2.0.dmg" {
		t.Fatalf("unexpected darwin release: ver=%q name=%q dl=%q err=%v", ver, name, dl, err)
	}

	ver, _, name, dl, err = parseGitHubLatestRelease(payload, "linux", "amd64")
	if err != nil || ver != "1.2.0" || name != "gfn-auto-vpn-v1.2.0-steamdeck-linux-amd64" || dl != "https://example.com/linux-v1.2.0" {
		t.Fatalf("unexpected linux release: ver=%q name=%q dl=%q err=%v", ver, name, dl, err)
	}

	// Legacy fallback: releases with unversioned names or .zip macOS assets should still resolve.
	legacyPayload := []byte(`{
		"tag_name": "v1.1.1",
		"html_url": "https://github.com/sejongY00/gfn-auto-vpn/releases/tag/v1.1.1",
		"assets": [
			{"name": "GFN-Auto-VPN-macos-universal.zip", "browser_download_url": "https://example.com/legacy-macos.zip"},
			{"name": "GFN-Auto-VPN-windows-amd64.exe", "browser_download_url": "https://example.com/legacy-win.exe"}
		]
	}`)
	ver, _, name, dl, err = parseGitHubLatestRelease(legacyPayload, "darwin", "arm64")
	if err != nil || ver != "1.1.1" || name != "GFN-Auto-VPN-macos-universal.zip" || dl != "https://example.com/legacy-macos.zip" {
		t.Fatalf("unexpected legacy darwin release: ver=%q name=%q dl=%q err=%v", ver, name, dl, err)
	}
	ver, _, name, dl, err = parseGitHubLatestRelease(legacyPayload, "windows", "amd64")
	if err != nil || ver != "1.1.1" || name != "GFN-Auto-VPN-windows-amd64.exe" || dl != "https://example.com/legacy-win.exe" {
		t.Fatalf("unexpected legacy windows release: ver=%q name=%q dl=%q err=%v", ver, name, dl, err)
	}
}

func TestSelectAppReleaseAssetWindows(t *testing.T) {
	tests := []struct {
		name      string
		latestVer string
		arch      string
		assets    []githubReleaseAsset
		wantName  string
		wantURL   string
	}{
		{
			name:      "prefers versioned setup over portable even when portable is listed first",
			latestVer: "1.2.0",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "GFN-Auto-VPN-v1.2.0-windows-amd64.exe", BrowserDownloadURL: "https://example.com/portable.exe"},
				{Name: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe", BrowserDownloadURL: "https://example.com/setup.exe"},
			},
			wantName: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe",
			wantURL:  "https://example.com/setup.exe",
		},
		{
			name:      "selects versioned setup when only setup exists",
			latestVer: "1.2.0",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "GFN-Auto-VPN-v1.2.0-macos-universal.dmg", BrowserDownloadURL: "https://example.com/macos.dmg"},
				{Name: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe", BrowserDownloadURL: "https://example.com/setup.exe"},
			},
			wantName: "GFN-Auto-VPN-v1.2.0-windows-amd64-setup.exe",
			wantURL:  "https://example.com/setup.exe",
		},
		{
			name:      "prefers unversioned setup over legacy portable",
			latestVer: "1.2.0",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "GFN-Auto-VPN-v1.2.0-windows-amd64.exe", BrowserDownloadURL: "https://example.com/portable.exe"},
				{Name: "GFN-Auto-VPN-windows-amd64-setup.exe", BrowserDownloadURL: "https://example.com/unversioned-setup.exe"},
			},
			wantName: "GFN-Auto-VPN-windows-amd64-setup.exe",
			wantURL:  "https://example.com/unversioned-setup.exe",
		},
		{
			name:      "falls back to legacy versioned portable when no setup exists",
			latestVer: "1.1.3",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "GFN-Auto-VPN-windows-amd64.exe", BrowserDownloadURL: "https://example.com/unversioned-portable.exe"},
				{Name: "GFN-Auto-VPN-v1.1.3-windows-amd64.exe", BrowserDownloadURL: "https://example.com/v1.1.3-portable.exe"},
			},
			wantName: "GFN-Auto-VPN-v1.1.3-windows-amd64.exe",
			wantURL:  "https://example.com/v1.1.3-portable.exe",
		},
		{
			name:      "falls back to legacy unversioned portable when no setup or versioned portable exists",
			latestVer: "1.1.1",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "GFN-Auto-VPN-windows-amd64.exe", BrowserDownloadURL: "https://example.com/unversioned-portable.exe"},
			},
			wantName: "GFN-Auto-VPN-windows-amd64.exe",
			wantURL:  "https://example.com/unversioned-portable.exe",
		},
		{
			name:      "flexible fallback prefers windows setup over portable exe",
			latestVer: "1.2.0",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "gfn-custom-windows-portable.exe", BrowserDownloadURL: "https://example.com/custom-portable.exe"},
				{Name: "gfn-custom-windows-installer-setup.exe", BrowserDownloadURL: "https://example.com/custom-setup.exe"},
			},
			wantName: "gfn-custom-windows-installer-setup.exe",
			wantURL:  "https://example.com/custom-setup.exe",
		},
		{
			name:      "flexible fallback selects non-setup windows exe when no setup exists",
			latestVer: "1.2.0",
			arch:      "amd64",
			assets: []githubReleaseAsset{
				{Name: "gfn-custom-windows-portable.exe", BrowserDownloadURL: "https://example.com/custom-portable.exe"},
			},
			wantName: "gfn-custom-windows-portable.exe",
			wantURL:  "https://example.com/custom-portable.exe",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotName, gotURL := selectAppReleaseAsset(tc.assets, tc.latestVer, "windows", tc.arch)
			if gotName != tc.wantName || gotURL != tc.wantURL {
				t.Fatalf("selectAppReleaseAsset() = (%q, %q), want (%q, %q)", gotName, gotURL, tc.wantName, tc.wantURL)
			}
		})
	}
}

func TestIsAppUpdateAvailable(t *testing.T) {
	if !isAppUpdateAvailable("1.0.0", "1.1.0") {
		t.Fatalf("expected 1.0.0 -> 1.1.0 update available")
	}
	if isAppUpdateAvailable("1.1.0", "1.1.0") {
		t.Fatalf("expected 1.1.0 -> 1.1.0 NOT available")
	}
	if isAppUpdateAvailable("1.2.0", "1.1.0") {
		t.Fatalf("expected 1.2.0 -> 1.1.0 NOT available")
	}
	if isAppUpdateAvailable("dev", "1.1.0") {
		t.Fatalf("expected dev build NOT to trigger self-overwrite")
	}
}

func TestFetchLatestAppReleaseMockServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/sejongY00/gfn-auto-vpn/releases/latest" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.3.0","html_url":"https://github.com/sejongY00/gfn-auto-vpn/releases/tag/v1.3.0","assets":[]}`))
	}))
	defer srv.Close()

	ver, relURL, _, _, err := fetchLatestAppRelease(context.Background(), srv.URL, "sejongY00/gfn-auto-vpn")
	if err != nil {
		t.Fatalf("fetchLatestAppRelease failed: %v", err)
	}
	if ver != "1.3.0" || relURL != "https://github.com/sejongY00/gfn-auto-vpn/releases/tag/v1.3.0" {
		t.Fatalf("unexpected result: ver=%q relURL=%q", ver, relURL)
	}
}
