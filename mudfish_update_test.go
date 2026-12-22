package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"6.6.0", "6.7.3", -1},
		{"6.7.3", "6.7.3", 0},
		{"6.10.0", "6.7.3", 1},
		{"v6.7.3", "6.7.2", 1},
		{"5.15.2", "6.0.0", -1},
		{"", "6.7.3", -1},
	}
	for _, tc := range tests {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseLatestMudfishRelease(t *testing.T) {
	sampleHTML := `
	<html><body>
	<a href="mudfish-6.6.0-x86_64-win2k-setup.exe">6.6.0</a>
	<a href="mudfish-6.7.3-x86_64-win2k-setup.exe">6.7.3</a>
	<a href="mudfish-6.10.1-x86_64-win2k-setup.exe">6.10.1</a>
	<a href="mudfish-6.7.2-universal.dmg">6.7.2</a>
	<a href="mudfish-6.7.3-universal.dmg">6.7.3</a>
	<a href="mudfish-6.7.3-linux-x86_64.sh">6.7.3</a>
	</body></html>`

	ver, file, url, err := parseLatestMudfishRelease(sampleHTML, "https://mudfish.net/releases/", "windows", "amd64")
	if err != nil {
		t.Fatalf("windows parse failed: %v", err)
	}
	if ver != "6.10.1" || file != "mudfish-6.10.1-x86_64-win2k-setup.exe" || url != "https://mudfish.net/releases/mudfish-6.10.1-x86_64-win2k-setup.exe" {
		t.Fatalf("unexpected windows result: ver=%q file=%q url=%q", ver, file, url)
	}

	ver, file, _, err = parseLatestMudfishRelease(sampleHTML, "https://mudfish.net/releases/", "darwin", "arm64")
	if err != nil || ver != "6.7.3" || file != "mudfish-6.7.3-universal.dmg" {
		t.Fatalf("unexpected darwin result: ver=%q file=%q err=%v", ver, file, err)
	}

	ver, file, _, err = parseLatestMudfishRelease(sampleHTML, "https://mudfish.net/releases/", "linux", "amd64")
	if err != nil || ver != "6.7.3" || file != "mudfish-6.7.3-linux-x86_64.sh" {
		t.Fatalf("unexpected linux result: ver=%q file=%q err=%v", ver, file, err)
	}
}

func TestDownloadMudfishInstaller(t *testing.T) {
	payload := []byte("mock-mudfish-installer-binary-content")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	lastPct := 0
	path, err := downloadMudfishInstaller(context.Background(), srv.URL+"/mudfish-test.exe", "mudfish-test-download.exe", func(pct int) {
		lastPct = pct
	})
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	defer os.Remove(path)

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded payload mismatch: got %q", string(got))
	}
	if lastPct != 100 {
		t.Fatalf("expected final progress 100, got %d", lastPct)
	}
}
