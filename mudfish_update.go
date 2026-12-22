package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const mudfishReleasesBaseURL = "https://mudfish.net/releases/"

type MudfishUpdateStatus struct {
	InstalledVersion string `json:"installed_version"`
	LatestVersion    string `json:"latest_version"`
	DownloadURL      string `json:"download_url"`
	FileName         string `json:"file_name"`
	UpdateAvailable  bool   `json:"update_available"`
	State            string `json:"state"` // idle, checking, up_to_date, available, downloading, launched, error
	Progress         int    `json:"progress"`
	LastError        string `json:"last_error"`
	CheckedAt        string `json:"checked_at"`
}

func mudfishReleasePattern(goos, goarch string) (*regexp.Regexp, error) {
	switch goos {
	case "windows":
		if goarch == "386" {
			return regexp.MustCompile(`mudfish-(\d+\.\d+\.\d+)-i386-win2k-setup\.exe`), nil
		}
		return regexp.MustCompile(`mudfish-(\d+\.\d+\.\d+)-x86_64-win2k-setup\.exe`), nil
	case "darwin":
		return regexp.MustCompile(`mudfish-(\d+\.\d+\.\d+)-universal\.dmg`), nil
	case "linux":
		return regexp.MustCompile(`mudfish-(\d+\.\d+\.\d+)-linux-x86_64\.sh`), nil
	default:
		return nil, fmt.Errorf("지원하지 않는 OS입니다: %s/%s", goos, goarch)
	}
}

func parseSemverParts(v string) (int, int, int, bool) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(v), "v"))
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, 0, false
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, 0, false
	}
	var pat int
	if len(parts) == 3 {
		pat, err = strconv.Atoi(parts[2])
		if err != nil {
			return 0, 0, 0, false
		}
	}
	return maj, min, pat, true
}

// compareSemver returns -1 if a < b, 0 if a == b, 1 if a > b.
func compareSemver(a, b string) int {
	a1, a2, a3, okA := parseSemverParts(a)
	b1, b2, b3, okB := parseSemverParts(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	if a1 != b1 {
		if a1 < b1 {
			return -1
		}
		return 1
	}
	if a2 != b2 {
		if a2 < b2 {
			return -1
		}
		return 1
	}
	if a3 != b3 {
		if a3 < b3 {
			return -1
		}
		return 1
	}
	return 0
}

func parseLatestMudfishRelease(htmlBody, baseURL, goos, goarch string) (version, fileName, downloadURL string, err error) {
	re, err := mudfishReleasePattern(goos, goarch)
	if err != nil {
		return "", "", "", err
	}
	matches := re.FindAllStringSubmatch(htmlBody, -1)
	if len(matches) == 0 {
		return "", "", "", fmt.Errorf("미꾸라지 릴리즈 목록에서 %s/%s 설치 파일을 찾지 못했습니다", goos, goarch)
	}

	bestVer := ""
	bestFile := ""
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		file := m[0]
		ver := m[1]
		if bestVer == "" || compareSemver(bestVer, ver) < 0 {
			bestVer = ver
			bestFile = file
		}
	}
	if bestVer == "" {
		return "", "", "", fmt.Errorf("유효한 미꾸라지 버전을 찾지 못했습니다")
	}
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	return bestVer, bestFile, baseURL + bestFile, nil
}

func fetchLatestMudfishRelease(ctx context.Context, baseURL string) (version, fileName, downloadURL string, err error) {
	if baseURL == "" {
		baseURL = mudfishReleasesBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "gfn-auto-vpn")

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("미꾸라지 릴리즈 서버 접속 실패: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("미꾸라지 릴리즈 서버 응답 오류 (HTTP %d)", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", "", "", err
	}
	return parseLatestMudfishRelease(string(body), baseURL, runtime.GOOS, runtime.GOARCH)
}

func downloadMudfishInstaller(ctx context.Context, downloadURL, fileName string, onProgress func(pct int)) (string, error) {
	dir := filepath.Join(os.TempDir(), "gfn-auto-vpn-updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	destPath := filepath.Join(dir, filepath.Base(fileName))
	partPath := destPath + ".part"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "gfn-auto-vpn")

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("설치 파일 다운로드 실패: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("설치 파일 다운로드 오류 (HTTP %d)", resp.StatusCode)
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}

	total := resp.ContentLength
	var written int64
	lastPct := -1
	buf := make([]byte, 32*1024)

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				_ = os.Remove(partPath)
				return "", wErr
			}
			written += int64(n)
			if total > 0 && onProgress != nil {
				pct := int((written * 100) / total)
				if pct > 100 {
					pct = 100
				}
				if pct != lastPct {
					lastPct = pct
					onProgress(pct)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(partPath)
			return "", fmt.Errorf("다운로드 중 오류: %w", readErr)
		}
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	if onProgress != nil {
		onProgress(100)
	}

	_ = os.Remove(destPath)
	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	return destPath, nil
}
