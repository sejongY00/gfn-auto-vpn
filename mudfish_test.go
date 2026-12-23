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

func TestShutdownDisconnectsAndQuitsMudfishDaemon(t *testing.T) {
	var (
		mu          sync.Mutex
		daemonUp    = true
		coreRunning bool
		gfnRunning  = true
		stopCalls   int
		haltCalls   int
		osStopCalls int
		gfnQuitCalls int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !daemonUp {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/do/mudrun/status":
			_ = json.NewEncoder(w).Encode(mudrunStatusResp{
				Status:      200,
				IsSignedIn:  true,
				CoreRunning: coreRunning,
				CoreReady:   coreRunning,
				ClientReady: coreRunning,
			})
		case "/do/getconfprogress":
			_ = json.NewEncoder(w).Encode(mudfishConfProgressResp{Count: 7, Total: 7})
		case "/do/mudfish/start":
			coreRunning = true
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		case "/do/mudfish/stop":
			stopCalls++
			coreRunning = false
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		case "/do/mudrun/halt":
			haltCalls++
			daemonUp = false
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.ConnectTimeoutSec = 5
	engine := NewAutomationEngine(t.TempDir()+"/config.json", cfg, true, false)
	engine.vpn.baseURL = srv.URL
	engine.vpn.tunnelReadyFn = func() bool { return true }
	engine.vpn.stopDaemonFn = func(Config) error {
		mu.Lock()
		osStopCalls++
		mu.Unlock()
		return nil
	}
	engine.isGFNRunningFn = func() bool {
		mu.Lock()
		defer mu.Unlock()
		return gfnRunning
	}
	engine.quitGFNFn = func(Config) error {
		mu.Lock()
		gfnQuitCalls++
		gfnRunning = false
		mu.Unlock()
		return nil
	}

	// Simulate manual VPN connect without running automation.
	if err := engine.ManualVPNConnect(context.Background()); err != nil {
		t.Fatalf("ManualVPNConnect() failed: %v", err)
	}
	if !engine.vpn.IsRunning() {
		t.Fatalf("expected VPN to be running after ManualVPNConnect()")
	}

	engine.Shutdown()

	mu.Lock()
	defer mu.Unlock()
	if gfnQuitCalls != 1 {
		t.Fatalf("expected quitGFNFn to be called once on Shutdown, got %d", gfnQuitCalls)
	}
	if stopCalls != 1 {
		t.Fatalf("expected VPN /do/mudfish/stop to be called once on Shutdown, got %d", stopCalls)
	}
	if haltCalls != 1 {
		t.Fatalf("expected /do/mudrun/halt to be called once on Shutdown, got %d", haltCalls)
	}
	if osStopCalls != 1 {
		t.Fatalf("expected OS stop cleanup to be called once on Shutdown, got %d", osStopCalls)
	}
	if coreRunning || daemonUp || gfnRunning {
		t.Fatalf("expected GFN, VPN core, and Mudfish daemon to all be stopped after Shutdown()")
	}
}
