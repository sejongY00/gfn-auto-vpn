package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

type AppUpdateStatus struct {
	InstalledVersion string `json:"installed_version"`
	LatestVersion    string `json:"latest_version"`
	ReleaseURL       string `json:"release_url"`
	DownloadURL      string `json:"download_url"`
	AssetName        string `json:"asset_name"`
	UpdateAvailable  bool   `json:"update_available"`
	State            string `json:"state"` // idle, checking, up_to_date, available, downloading, restarting, error
	Progress         int    `json:"progress"`
	LastError        string `json:"last_error"`
	CheckedAt        string `json:"checked_at"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubLatestReleaseResp struct {
	TagName string               `json:"tag_name"`
	HTMLURL string               `json:"html_url"`
	Assets  []githubReleaseAsset `json:"assets"`
}

func normalizeVersionTag(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

func selectAppReleaseAsset(assets []githubReleaseAsset, latestVer, goos, goarch string) (name, downloadURL string) {
	// First pass: exact canonical artifact names (versioned first, then unversioned legacy)
	var exactCandidates []string
	verTag := ""
	if norm := normalizeVersionTag(latestVer); norm != "" {
		verTag = "v" + norm
	}
	switch goos {
	case "windows":
		if verTag != "" {
			exactCandidates = append(exactCandidates, fmt.Sprintf("GFN-Auto-VPN-%s-windows-%s-setup.exe", verTag, goarch))
		}
		exactCandidates = append(exactCandidates, fmt.Sprintf("GFN-Auto-VPN-windows-%s-setup.exe", goarch))
		if verTag != "" {
			exactCandidates = append(exactCandidates, fmt.Sprintf("GFN-Auto-VPN-%s-windows-%s.exe", verTag, goarch))
		}
		exactCandidates = append(exactCandidates, fmt.Sprintf("GFN-Auto-VPN-windows-%s.exe", goarch))
	case "darwin":
		if verTag != "" {
			exactCandidates = append(exactCandidates, fmt.Sprintf("GFN-Auto-VPN-%s-macos-universal.dmg", verTag))
		}
		exactCandidates = append(exactCandidates, "GFN-Auto-VPN-macos-universal.dmg")
	case "linux":
		if verTag != "" {
			exactCandidates = append(exactCandidates, fmt.Sprintf("gfn-auto-vpn-%s-steamdeck-linux-%s", verTag, goarch))
		}
		exactCandidates = append(exactCandidates, fmt.Sprintf("gfn-auto-vpn-steamdeck-linux-%s", goarch))
	}
	for _, exact := range exactCandidates {
		for _, a := range assets {
			if strings.EqualFold(a.Name, exact) {
				return a.Name, a.BrowserDownloadURL
			}
		}
	}

	// Second pass: flexible suffix/keyword fallback (prefer setup.exe on Windows, .dmg on macOS)
	for _, a := range assets {
		low := strings.ToLower(a.Name)
		switch goos {
		case "windows":
			if strings.Contains(low, "windows") && strings.HasSuffix(low, "setup.exe") {
				return a.Name, a.BrowserDownloadURL
			}
		case "darwin":
			if strings.Contains(low, "macos") && strings.HasSuffix(low, ".dmg") {
				return a.Name, a.BrowserDownloadURL
			}
		case "linux":
			if strings.Contains(low, "linux") && strings.Contains(low, goarch) {
				return a.Name, a.BrowserDownloadURL
			}
		}
	}

	// Third pass: legacy fallback (portable .exe on Windows, .zip on macOS)
	switch goos {
	case "windows":
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.Contains(low, "windows") && strings.HasSuffix(low, ".exe") && !strings.HasSuffix(low, "setup.exe") {
				return a.Name, a.BrowserDownloadURL
			}
		}
	case "darwin":
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.Contains(low, "macos") && strings.HasSuffix(low, ".zip") {
				return a.Name, a.BrowserDownloadURL
			}
		}
	}
	return "", ""
}

func parseGitHubLatestRelease(body []byte, goos, goarch string) (latestVer, releaseURL, assetName, downloadURL string, err error) {
	var rel githubLatestReleaseResp
	if err := json.Unmarshal(body, &rel); err != nil {
		return "", "", "", "", fmt.Errorf("GitHub 릴리즈 응답 파싱 실패: %w", err)
	}
	latestVer = normalizeVersionTag(rel.TagName)
	if latestVer == "" {
		return "", "", "", "", fmt.Errorf("최신 릴리즈 태그 정보를 찾을 수 없습니다")
	}
	assetName, downloadURL = selectAppReleaseAsset(rel.Assets, latestVer, goos, goarch)
	return latestVer, rel.HTMLURL, assetName, downloadURL, nil
}

func fetchLatestAppRelease(ctx context.Context, apiBaseURL, repo string) (latestVer, releaseURL, assetName, downloadURL string, err error) {
	if repo == "" {
		repo = AppRepo
	}
	if apiBaseURL == "" {
		apiBaseURL = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(apiBaseURL, "/"), repo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "gfn-auto-vpn/"+normalizeVersionTag(AppVersion))

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", "", fmt.Errorf("GitHub 릴리즈 조회 실패: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", "", "", "", fmt.Errorf("아직 게시된 GitHub 릴리즈가 없습니다")
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", "", "", fmt.Errorf("GitHub 릴리즈 API 오류 (HTTP %d)", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", "", "", "", err
	}
	return parseGitHubLatestRelease(body, runtime.GOOS, runtime.GOARCH)
}

func isAppUpdateAvailable(installedVer, latestVer string) bool {
	normInstalled := normalizeVersionTag(installedVer)
	normLatest := normalizeVersionTag(latestVer)
	if normLatest == "" {
		return false
	}
	if _, _, _, ok := parseSemverParts(normInstalled); !ok {
		// Unversioned "dev" builds do not prompt to self-overwrite automatically.
		return false
	}
	return compareSemver(normInstalled, normLatest) < 0
}
