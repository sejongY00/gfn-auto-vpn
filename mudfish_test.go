package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	ctrl.isProcessRunningFn = func() bool { return false }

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
		mu           sync.Mutex
		daemonUp     = true
		coreRunning  bool
		gfnRunning   = true
		stopCalls    int
		haltCalls    int
		haltHeader   string
		osStopCalls  int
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
			haltHeader = r.Header.Get("X-Mudfish-Launcher")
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
	engine.vpn.isProcessRunningFn = func() bool { return false }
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
	if haltHeader != "1" {
		t.Fatalf("expected X-Mudfish-Launcher: 1 on /do/mudrun/halt, got %q", haltHeader)
	}
	if osStopCalls != 1 {
		t.Fatalf("expected OS stop cleanup to be called once on Shutdown, got %d", osStopCalls)
	}
	if coreRunning || daemonUp || gfnRunning {
		t.Fatalf("expected GFN, VPN core, and Mudfish daemon to all be stopped after Shutdown()")
	}
}

func TestMudfishAutologinHandshakeAndNoSecretLeak(t *testing.T) {
	var (
		mu              sync.Mutex
		isSignedIn      bool
		signinCalls     int
		authCalls       int
		authHeader      string
		gotFormFields   = map[string]string{}
		gotAuthBody     mudfishAuthReq
		origLogOutput   = log.Writer()
		logBuf          bytes.Buffer
	)
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLogOutput)

	const (
		oldTok = "secret-token-v3-old"
		newTok = "secret-token-v3-new"
		newJWT = "secret-jwt-value-xyz"
	)

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		signinCalls++
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm failed: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, k := range []string{"autologin", "username", "password", "item_conf_mode", "version"} {
			gotFormFields[k] = r.FormValue(k)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":200,"token_v3":"` + newTok + `","jwt":"` + newJWT + `","expert_mode":true,"lang":"ko","alias_enable":false}`))
	}))
	defer apiSrv.Close()

	mudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/do/mudrun/status":
			_ = json.NewEncoder(w).Encode(mudrunStatusResp{
				Status:       200,
				Version:      "6.7.3",
				Username:     "alice",
				IsSignedIn:   isSignedIn,
				Autologin:    true,
				TokenV3:      oldTok,
				APIServer:    "api.mudfish.net",
				ItemConfMode: "dafault",
			})
		case "/do/auth":
			authCalls++
			authHeader = r.Header.Get("X-Mudfish-Launcher")
			if err := json.NewDecoder(r.Body).Decode(&gotAuthBody); err != nil {
				t.Errorf("decode /do/auth failed: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			isSignedIn = true
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		}
	}))
	defer mudSrv.Close()

	cfg := defaultConfig()
	ctrl := NewMudfishController(cfg, false)
	ctrl.baseURL = mudSrv.URL
	ctrl.autologinURLOverride = apiSrv.URL
	ctrl.autologinClient = apiSrv.Client()
	ctrl.isProcessRunningFn = func() bool { return false }

	st, err := ctrl.ensureDaemonAndSignIn(context.Background(), 5*time.Second)
	if err != nil {
		t.Fatalf("ensureDaemonAndSignIn() failed: %v", err)
	}
	if !st.IsSignedIn {
		t.Fatalf("expected IsSignedIn == true after autologin")
	}

	mu.Lock()
	defer mu.Unlock()
	if signinCalls != 1 || authCalls != 1 {
		t.Fatalf("expected signinCalls=1 authCalls=1, got %d %d", signinCalls, authCalls)
	}
	if gotFormFields["autologin"] != "ON" || gotFormFields["username"] != "alice" || gotFormFields["password"] != oldTok || gotFormFields["item_conf_mode"] != "dafault" || gotFormFields["version"] != "6.7.3" {
		t.Fatalf("unexpected signin_ng_v3 form fields: %+v", gotFormFields)
	}
	if authHeader != "1" {
		t.Fatalf("expected X-Mudfish-Launcher: 1 on /do/auth, got %q", authHeader)
	}
	if gotAuthBody.Username != "alice" || gotAuthBody.Password != oldTok || !gotAuthBody.RememberMe || gotAuthBody.TokenV3 != newTok || gotAuthBody.JWT != newJWT || gotAuthBody.Lang != "ko" {
		t.Fatalf("unexpected /do/auth body: %+v", gotAuthBody)
	}
	logs := logBuf.String()
	for _, secret := range []string{oldTok, newTok, newJWT} {
		if strings.Contains(logs, secret) {
			t.Fatalf("secret %q leaked in logs: %s", secret, logs)
		}
	}
}

func TestMudfishAutologinCaptchaFallbackSingleAttempt(t *testing.T) {
	var (
		signinCalls   atomic.Int32
		authCalls     atomic.Int32
		origLogOutput = log.Writer()
		logBuf        bytes.Buffer
	)
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLogOutput)

	const secretTok = "super-secret-captcha-tok"

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signinCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":401,"msg":"captcha required"}`))
	}))
	defer apiSrv.Close()

	mudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/do/mudrun/status":
			_ = json.NewEncoder(w).Encode(mudrunStatusResp{
				Status:     200,
				Version:    "6.7.3",
				Username:   "alice",
				IsSignedIn: false,
				Autologin:  true,
				TokenV3:    secretTok,
				APIServer:  "api.mudfish.net",
			})
		case "/do/auth":
			authCalls.Add(1)
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		}
	}))
	defer mudSrv.Close()

	ctrl := NewMudfishController(defaultConfig(), false)
	ctrl.baseURL = mudSrv.URL
	ctrl.autologinURLOverride = apiSrv.URL
	ctrl.autologinClient = apiSrv.Client()
	ctrl.isProcessRunningFn = func() bool { return false }

	_, err := ctrl.ensureDaemonAndSignIn(context.Background(), 1500*time.Millisecond)
	if err == nil {
		t.Fatalf("expected timeout error when captcha blocks autologin")
	}
	if signinCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 autologin attempt, got %d", signinCalls.Load())
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected 0 /do/auth calls on captcha, got %d", authCalls.Load())
	}
	if strings.Contains(logBuf.String(), secretTok) {
		t.Fatalf("secret leaked in logs: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "CAPTCHA") {
		t.Fatalf("expected CAPTCHA message in logs, got: %s", logBuf.String())
	}
}

func TestMudfishSlowStartSucceedsOver5Seconds(t *testing.T) {
	var (
		mu          sync.Mutex
		coreRunning bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/do/mudrun/status":
			mu.Lock()
			cr := coreRunning
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(mudrunStatusResp{
				Status:      200,
				IsSignedIn:  true,
				CoreRunning: cr,
				CoreReady:   cr,
				ClientReady: cr,
			})
		case "/do/getconfprogress":
			_ = json.NewEncoder(w).Encode(mudfishConfProgressResp{Count: 5, Total: 5})
		case "/do/mudfish/start":
			time.Sleep(5300 * time.Millisecond)
			mu.Lock()
			coreRunning = true
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(mudfishActionResp{Status: 200})
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.VPNMode = "item"
	cfg.ConnectTimeoutSec = 15

	ctrl := NewMudfishController(cfg, false)
	ctrl.baseURL = srv.URL
	ctrl.tunnelReadyFn = func() bool { return true }
	ctrl.isProcessRunningFn = func() bool { return false }

	if err := ctrl.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() should succeed for >5s /do/mudfish/start, got: %v", err)
	}
}

func TestMudfishQuitDaemonRunsOSCleanupEvenWhenUnreachable(t *testing.T) {
	var (
		osStopCalls   atomic.Int32
		origLogOutput = log.Writer()
		logBuf        bytes.Buffer
	)
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLogOutput)

	// Closed server simulates unreachable daemon.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := srv.URL
	srv.Close()

	ctrl := NewMudfishController(defaultConfig(), false)
	ctrl.baseURL = deadURL
	ctrl.isProcessRunningFn = func() bool { return true }
	ctrl.stopDaemonFn = func(Config) error {
		osStopCalls.Add(1)
		return nil
	}

	_ = ctrl.QuitDaemon()
	if osStopCalls.Load() != 1 {
		t.Fatalf("expected stopDaemonFn to run even when fetchStatus fails, got %d", osStopCalls.Load())
	}
	logs := logBuf.String()
	if strings.Contains(logs, "미꾸라지 앱 종료 완료.") {
		t.Fatalf("must not log completion when Mudfish process still running: %s", logs)
	}
	if !strings.Contains(logs, "종료 확인 경고") {
		t.Fatalf("expected warning log when process remains running, got: %s", logs)
	}
}

func TestMudfishEnsureDaemonSkipsLaunchWhenProcessRunning(t *testing.T) {
	var (
		statusPolls atomic.Int32
		launchCalls atomic.Int32
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/do/mudrun/status" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if statusPolls.Add(1) <= 2 {
			// Simulate daemon starting up: invalid/incomplete response before HTTP is ready.
			hj, ok := w.(http.Hijacker)
			if ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(mudrunStatusResp{
			Status:     200,
			IsSignedIn: true,
		})
	}))
	defer srv.Close()

	ctrl := NewMudfishController(defaultConfig(), false)
	ctrl.baseURL = srv.URL
	ctrl.isProcessRunningFn = func() bool { return true }
	ctrl.launchDaemonFn = func(Config) error {
		launchCalls.Add(1)
		return nil
	}

	st, err := ctrl.ensureDaemonAndSignIn(context.Background(), 5*time.Second)
	if err != nil {
		t.Fatalf("ensureDaemonAndSignIn() failed: %v", err)
	}
	if !st.IsSignedIn {
		t.Fatalf("expected IsSignedIn == true")
	}
	if launchCalls.Load() != 0 {
		t.Fatalf("expected 0 LaunchDaemon calls when process is already running, got %d", launchCalls.Load())
	}
}

func TestMudfishLiveStatusChecksBinaryStat(t *testing.T) {
	cfg := defaultConfig()
	cfg.MudfishBinaryPath = filepath.Join(t.TempDir(), "does-not-exist", "mudrun.exe")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	srv.Close()

	ctrl := NewMudfishController(cfg, false)
	ctrl.baseURL = srv.URL
	ctrl.tunnelReadyFn = func() bool { return false }

	ls := ctrl.LiveStatus(context.Background())
	if ls.Installed {
		t.Fatalf("expected Installed=false for nonexistent binary path %q", cfg.MudfishBinaryPath)
	}

	existing := filepath.Join(t.TempDir(), "mudrun.exe")
	if err := os.WriteFile(existing, []byte("x"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	cfg.MudfishBinaryPath = existing
	ctrl.UpdateConfig(cfg)
	ls = ctrl.LiveStatus(context.Background())
	if !ls.Installed {
		t.Fatalf("expected Installed=true for existing binary path %q", existing)
	}
}

func TestIsValidAPIServerHost(t *testing.T) {
	for _, host := range []string{"api.mudfish.net", "api.example.com:8443"} {
		if !isValidAPIServerHost(host) {
			t.Fatalf("expected %q to be valid", host)
		}
	}
	for _, host := range []string{"", "https://api.mudfish.net", "api.mudfish.net/foo", "api.mudfish.net?x=1", "api mudfish"} {
		if isValidAPIServerHost(host) {
			t.Fatalf("expected %q to be rejected", host)
		}
	}
}
