package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"time"
)

//go:embed all:ui
var uiAssets embed.FS

type UIServer struct {
	engine   *AutomationEngine
	quitFunc func()
}

func NewUIServer(engine *AutomationEngine, quitFunc func()) *UIServer {
	return &UIServer{
		engine:   engine,
		quitFunc: quitFunc,
	}
}

func (s *UIServer) Handler() http.Handler {
	mux := http.NewServeMux()

	uiFS, err := fs.Sub(uiAssets, "ui")
	if err != nil {
		log.Fatalf("임베디드 UI 로드 실패: %v", err)
	}
	mux.Handle("/", http.FileServer(http.FS(uiFS)))

	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/automation/start", s.handleAutomationStart)
	mux.HandleFunc("/api/automation/stop", s.handleAutomationStop)
	mux.HandleFunc("/api/vpn/start", s.handleVPNStart)
	mux.HandleFunc("/api/vpn/stop", s.handleVPNStop)
	mux.HandleFunc("/api/mudfish/launch", s.handleMudfishLaunch)
	mux.HandleFunc("/api/mudfish/web", s.handleMudfishWeb)
	mux.HandleFunc("/api/open/github", s.handleOpenGitHub)
	mux.HandleFunc("/api/mudfish/update/check", s.handleMudfishUpdateCheck)
	mux.HandleFunc("/api/mudfish/update/install", s.handleMudfishUpdateInstall)
	mux.HandleFunc("/api/app/update/check", s.handleAppUpdateCheck)
	mux.HandleFunc("/api/app/update/install", s.handleAppUpdateInstall)
	mux.HandleFunc("/api/gfn/launch", s.handleGFNLaunch)
	mux.HandleFunc("/api/refresh", s.handleRefresh)
	mux.HandleFunc("/api/ip", s.handleIP)
	mux.HandleFunc("/api/logs/clear", s.handleClearLogs)
	mux.HandleFunc("/api/quit", s.handleQuit)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *UIServer) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.Snapshot())
}

func (s *UIServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := s.engine.Subscribe()
	defer s.engine.Unsubscribe(ch)

	send := func() bool {
		data, err := json.Marshal(s.engine.Snapshot())
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send() {
		return
	}

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !send() {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprintf(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *UIServer) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		snap := s.engine.Snapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"path":   snap.ConfigPath,
			"exists": snap.ConfigExists,
			"config": snap.Config,
		})
	case http.MethodPost:
		var incoming Config
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "잘못된 JSON 형식: " + err.Error()})
			return
		}
		if err := s.engine.UpdateConfig(incoming); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "snapshot": s.engine.Snapshot()})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *UIServer) handleAutomationStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.StartAutomation(); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleAutomationStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.engine.StopAutomation()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleVPNStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parentCtx := s.engine.AppContext()
	go func() {
		ctx, cancel := context.WithTimeout(parentCtx, 65*time.Second)
		defer cancel()
		if err := s.engine.ManualVPNConnect(ctx); err != nil {
			if parentCtx.Err() != nil {
				log.Printf("[VPN] 앱 종료로 수동 VPN 연결이 취소되었습니다.")
				return
			}
			log.Printf("[오류] 수동 VPN 연결 실패: %v", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *UIServer) handleVPNStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.ManualVPNDisconnect(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleMudfishLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.ManualLaunchMudfish(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleMudfishWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	snap := s.engine.Snapshot()
	port := snap.Config.MudfishPort
	if port <= 0 {
		port = 8282
	}
	target := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := openBrowserURL(target); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": target})
}

func (s *UIServer) handleOpenGitHub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	target := fmt.Sprintf("https://github.com/%s", AppRepo)
	if err := openBrowserURL(target); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": target})
}

func (s *UIServer) handleMudfishUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	st, err := s.engine.CheckMudfishUpdate(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *UIServer) handleMudfishUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.StartMudfishUpdate(); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *UIServer) handleAppUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st, err := s.engine.CheckAppUpdate(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *UIServer) handleAppUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.StartAppUpdate(s.quitFunc); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *UIServer) handleGFNLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.engine.ManualLaunchGFN(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleRefresh(w http.ResponseWriter, r *http.Request) {
	s.engine.RefreshDiagnostics()
	writeJSON(w, http.StatusOK, s.engine.Snapshot())
}

func (s *UIServer) handleIP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	info, err := s.engine.RefreshPublicIP(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *UIServer) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.engine.ClearLogs()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *UIServer) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.quitFunc != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			s.quitFunc()
		}()
	}
}

func listenLoopback(preferredPort int) (net.Listener, string, error) {
	if preferredPort > 0 {
		addr := fmt.Sprintf("127.0.0.1:%d", preferredPort)
		// Brief retry window so a self-updated restarted instance can cleanly reclaim the port.
		for attempt := 0; attempt < 6; attempt++ {
			if ln, err := net.Listen("tcp", addr); err == nil {
				return ln, "http://" + ln.Addr().String(), nil
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	return ln, "http://" + ln.Addr().String(), nil
}
