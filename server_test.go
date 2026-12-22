package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestUIServerEmbeddedIndexAndConfigSave(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.json")

	cfg := defaultConfig()
	applyConfigDefaults(&cfg)

	engine := NewAutomationEngine(cfgPath, cfg, false, true)
	srv := NewUIServer(engine, nil)
	handler := srv.Handler()

	// 1. Embedded index.html serves cleanly
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "GFN Auto VPN") {
		t.Fatalf("GET / body missing expected UI title")
	}

	// 2. /api/state initially reports config_exists == false
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/state status = %d, want 200", rec.Code)
	}
	var snap DashboardSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("failed to parse /api/state: %v", err)
	}
	if snap.ConfigExists {
		t.Fatalf("expected ConfigExists == false before save")
	}

	// 3. POST /api/config creates config.json and updates live state
	updated := cfg
	updated.VPNMode = "full"
	updated.DisconnectDelaySec = 5
	bodyBytes, _ := json.Marshal(updated)

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewReader(bodyBytes)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/config status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// 4. /api/state now reports config_exists == true and updated values
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("failed to parse /api/state after save: %v", err)
	}
	if !snap.ConfigExists {
		t.Fatalf("expected ConfigExists == true after POST /api/config")
	}
	if snap.Config.VPNMode != "full" || snap.Config.DisconnectDelaySec != 5 {
		t.Fatalf("unexpected saved config: mode=%s delay=%d", snap.Config.VPNMode, snap.Config.DisconnectDelaySec)
	}
}

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) {
	return 0, bytes.ErrTooLarge
}

func TestBestEffortMultiWriterContinuesAfterError(t *testing.T) {
	var buf bytes.Buffer
	w := bestEffortMultiWriter(failingWriter{}, &buf)
	n, err := w.Write([]byte("hello windowsgui\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != len("hello windowsgui\n") {
		t.Fatalf("wrote %d bytes, want %d", n, len("hello windowsgui\n"))
	}
	if buf.String() != "hello windowsgui\n" {
		t.Fatalf("downstream writer got %q, want %q", buf.String(), "hello windowsgui\n")
	}
}
