package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestMudfishHTTPControllerConnectAndDisconnect(t *testing.T) {
	var (
		mu          sync.Mutex
		coreRunning bool
		coreReady   bool
		rtCount     int
		rtTotal     int
		startCalls  int
		stopCalls   int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/do/mudrun/status":
			_ = json.NewEncoder(w).Encode(mudrunStatusResp{
				Status:           200,
				IsSignedIn:       true,
				CoreRunning:      coreRunning,
				CoreReady:        coreReady,
				ClientReady:      coreReady,
				ShowConfProgress: coreRunning && rtCount < rtTotal,
			})
		case "/do/getconfprogress":
			_ = json.NewEncoder(w).Encode(mudfishConfProgressResp{
				Count: rtCount,
				Total: rtTotal,
			})
		case "/do/mudfish/start":
			startCalls++
			coreRunning = true
			rtCount = 0
			rtTotal = 7
			go func() {
				time.Sleep(100 * time.Millisecond)
				mu.Lock()
				coreReady = true
				mu.Unlock()
				// Simulate real Mudfish delay where core_ready=true happens before routes finish (0/7 -> 7/7)
				time.Sleep(300 * time.Millisecond)
				mu.Lock()
				rtCount = 7
				mu.Unlock()
			}()
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		case "/do/mudfish/stop":
			stopCalls++
			coreRunning = false
			coreReady = false
			rtCount = 0
			rtTotal = 0
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.VPNMode = "item"
	cfg.ConnectTimeoutSec = 5

	ctrl := NewMudfishController(cfg, false)
	ctrl.baseURL = srv.URL
	ctrl.tunnelReadyFn = func() bool { return true }

	if err := ctrl.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() failed: %v", err)
	}
	if !ctrl.IsRunning() {
		t.Fatalf("expected IsRunning() == true after Connect()")
	}

	if err := ctrl.Disconnect(); err != nil {
		t.Fatalf("Disconnect() failed: %v", err)
	}
	if ctrl.IsRunning() {
		t.Fatalf("expected IsRunning() == false after Disconnect()")
	}

	mu.Lock()
	defer mu.Unlock()
	if startCalls != 1 || stopCalls != 1 {
		t.Fatalf("expected startCalls=1 stopCalls=1, got start=%d stop=%d", startCalls, stopCalls)
	}
}
