package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

type GFNLiveStatus struct {
	Installed    bool   `json:"installed"`
	AppPath      string `json:"app_path"`
	Running      bool   `json:"running"`
	LogPath      string `json:"log_path"`
	LogExists    bool   `json:"log_exists"`
	SessionState string `json:"session_state"`
	SessionLabel string `json:"session_label"`
}

type AutomationStatus struct {
	Running    bool   `json:"running"`
	Phase      string `json:"phase"`
	PhaseLabel string `json:"phase_label"`
	LastError  string `json:"last_error"`
}

type LogEntry struct {
	Time string `json:"time"`
	Text string `json:"text"`
}

type DashboardSnapshot struct {
	OS           string            `json:"os"`
	Arch         string            `json:"arch"`
	DryRun       bool              `json:"dry_run"`
	ConfigPath   string            `json:"config_path"`
	ConfigExists bool              `json:"config_exists"`
	Config       Config            `json:"config"`
	GFN          GFNLiveStatus     `json:"gfn"`
	Mudfish      MudfishLiveStatus `json:"mudfish"`
	Automation   AutomationStatus  `json:"automation"`
	Logs         []LogEntry        `json:"logs"`
	PublicIP     *IPInfo           `json:"public_ip,omitempty"`
	UpdatedAt    string            `json:"updated_at"`
}

type AutomationEngine struct {
	cfgPath string
	dryRun  bool

	mu             sync.RWMutex
	cfg            Config
	configExists   bool
	vpn            *MudfishController
	autoCancel     context.CancelFunc
	autoDone       chan struct{}
	autoStatus     AutomationStatus
	sessionState   string
	lastGFN        GFNLiveStatus
	lastMudfish    MudfishLiveStatus
	publicIP       *IPInfo
	logs           []LogEntry
	subscribers    map[chan struct{}]struct{}
	pollCancel     context.CancelFunc
}

func NewAutomationEngine(cfgPath string, cfg Config, configExists bool, dryRun bool) *AutomationEngine {
	e := &AutomationEngine{
		cfgPath:      cfgPath,
		dryRun:       dryRun,
		cfg:          cfg,
		configExists: configExists,
		vpn:          NewMudfishController(cfg, dryRun),
		autoStatus: AutomationStatus{
			Running:    false,
			Phase:      "idle",
			PhaseLabel: "대기 중",
		},
		sessionState: "idle",
		subscribers:  make(map[chan struct{}]struct{}),
	}
	e.RefreshDiagnostics()
	return e
}

// LogWriter captures Go standard log output into the UI ring buffer and triggers SSE updates.
type engineLogWriter struct {
	engine *AutomationEngine
}

func (w engineLogWriter) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\r\n")
	if line != "" {
		for _, part := range strings.Split(line, "\n") {
			w.engine.appendLog(part)
		}
	}
	return len(p), nil
}

func (e *AutomationEngine) LogWriter() io.Writer {
	return engineLogWriter{engine: e}
}

func (e *AutomationEngine) appendLog(line string) {
	now := time.Now().Format("15:04:05")
	// Strip duplicate leading timestamp if log.Ltime already prefixed it
	text := line
	if len(line) >= 9 && line[2] == ':' && line[5] == ':' && line[8] == ' ' {
		now = line[:8]
		text = line[9:]
	}
	e.mu.Lock()
	e.logs = append(e.logs, LogEntry{Time: now, Text: text})
	if len(e.logs) > 150 {
		e.logs = e.logs[len(e.logs)-150:]
	}
	e.mu.Unlock()
	e.notify()
}

func (e *AutomationEngine) ClearLogs() {
	e.mu.Lock()
	e.logs = nil
	e.mu.Unlock()
	e.notify()
}

func (e *AutomationEngine) Subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	e.mu.Lock()
	e.subscribers[ch] = struct{}{}
	e.mu.Unlock()
	return ch
}

func (e *AutomationEngine) Unsubscribe(ch chan struct{}) {
	e.mu.Lock()
	delete(e.subscribers, ch)
	e.mu.Unlock()
}

func (e *AutomationEngine) notify() {
	e.mu.RLock()
	for ch := range e.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.mu.RUnlock()
}

func (e *AutomationEngine) StartBackgroundPoller(ctx context.Context) {
	pollCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.pollCancel = cancel
	e.mu.Unlock()

	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				e.RefreshDiagnostics()
			}
		}
	}()
}

func (e *AutomationEngine) RefreshDiagnostics() {
	e.mu.RLock()
	cfg := e.cfg
	vpn := e.vpn
	sessionState := e.sessionState
	e.mu.RUnlock()

	_, cfgStatErr := os.Stat(e.cfgPath)
	cfgExists := cfgStatErr == nil

	gfnPath, gfnInstalled := detectGFNApp(cfg)
	_, logStatErr := os.Stat(cfg.GFNLogPath)
	gfnRunning := isGFNRunning()

	sessionLabel := "대기 중"
	switch sessionState {
	case "lobby":
		sessionLabel = "로비 대기"
	case "loading":
		sessionLabel = "게임 로딩 / 검증 중"
	case "streaming":
		sessionLabel = "스트리밍 중"
	default:
		if gfnRunning {
			sessionLabel = "실행 중"
		} else {
			sessionLabel = "미실행"
		}
	}

	gfnStatus := GFNLiveStatus{
		Installed:    gfnInstalled,
		AppPath:      gfnPath,
		Running:      gfnRunning,
		LogPath:      cfg.GFNLogPath,
		LogExists:    logStatErr == nil,
		SessionState: sessionState,
		SessionLabel: sessionLabel,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	mudfishStatus := vpn.LiveStatus(ctx)
	cancel()

	e.mu.Lock()
	e.configExists = cfgExists
	e.lastGFN = gfnStatus
	e.lastMudfish = mudfishStatus
	e.mu.Unlock()
	e.notify()
}

func (e *AutomationEngine) RefreshPublicIP(ctx context.Context) (IPInfo, error) {
	info, err := fetchPublicIPInfo(ctx)
	if err != nil {
		return IPInfo{}, err
	}
	e.mu.Lock()
	cp := info
	e.publicIP = &cp
	e.mu.Unlock()
	e.notify()
	return info, nil
}

func (e *AutomationEngine) Snapshot() DashboardSnapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()

	logsCopy := make([]LogEntry, len(e.logs))
	copy(logsCopy, e.logs)

	var ipCopy *IPInfo
	if e.publicIP != nil {
		c := *e.publicIP
		ipCopy = &c
	}

	return DashboardSnapshot{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		DryRun:       e.dryRun,
		ConfigPath:   e.cfgPath,
		ConfigExists: e.configExists,
		Config:       e.cfg,
		GFN:          e.lastGFN,
		Mudfish:      e.lastMudfish,
		Automation:   e.autoStatus,
		Logs:         logsCopy,
		PublicIP:     ipCopy,
		UpdatedAt:    time.Now().Format("15:04:05"),
	}
}

func (e *AutomationEngine) UpdateConfig(newCfg Config) error {
	applyConfigDefaults(&newCfg)
	if err := saveConfig(e.cfgPath, newCfg); err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg = newCfg
	e.configExists = true
	e.vpn.UpdateConfig(newCfg)
	e.mu.Unlock()

	log.Printf("[설정] config.json 저장 완료 (%s) — 모드: %s, OFF지연: %d초, 로비재연결: %v",
		e.cfgPath, newCfg.VPNMode, newCfg.DisconnectDelaySec, newCfg.ReconnectOnSessionEnd)
	e.RefreshDiagnostics()
	return nil
}

func (e *AutomationEngine) ManualVPNConnect(ctx context.Context) error {
	e.mu.RLock()
	vpn := e.vpn
	e.mu.RUnlock()
	err := vpn.Connect(ctx)
	e.RefreshDiagnostics()
	return err
}

func (e *AutomationEngine) ManualVPNDisconnect() error {
	e.mu.RLock()
	vpn := e.vpn
	e.mu.RUnlock()
	err := vpn.Disconnect()
	e.RefreshDiagnostics()
	return err
}

func (e *AutomationEngine) ManualLaunchMudfish() error {
	e.mu.RLock()
	vpn := e.vpn
	e.mu.RUnlock()
	log.Printf("[VPN] 미꾸라지 앱 실행 요청...")
	err := vpn.LaunchDaemon()
	go func() {
		time.Sleep(1500 * time.Millisecond)
		e.RefreshDiagnostics()
	}()
	return err
}

func (e *AutomationEngine) ManualLaunchGFN() error {
	e.mu.RLock()
	cfg := e.cfg
	e.mu.RUnlock()
	log.Printf("[GFN] GeForce NOW 앱 실행 요청...")
	err := launchGFNApp(cfg)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		e.RefreshDiagnostics()
	}()
	return err
}

func (e *AutomationEngine) setAutoStatus(running bool, phase, label, lastErr string) {
	e.mu.Lock()
	e.autoStatus = AutomationStatus{
		Running:    running,
		Phase:      phase,
		PhaseLabel: label,
		LastError:  lastErr,
	}
	e.mu.Unlock()
	e.notify()
}

func (e *AutomationEngine) setSessionState(state string) {
	e.mu.Lock()
	e.sessionState = state
	e.mu.Unlock()
	e.RefreshDiagnostics()
}

func (e *AutomationEngine) StartAutomation() error {
	e.mu.Lock()
	if e.autoCancel != nil {
		e.mu.Unlock()
		return fmt.Errorf("자동화가 이미 실행 중입니다")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	e.autoCancel = cancel
	e.autoDone = done
	cfg := e.cfg
	e.mu.Unlock()

	go func() {
		defer func() {
			e.mu.Lock()
			e.autoCancel = nil
			e.autoDone = nil
			e.sessionState = "idle"
			e.mu.Unlock()
			close(done)
			e.RefreshDiagnostics()
		}()

		err := e.runAutomationLoop(ctx, cfg)
		if err != nil && ctx.Err() == nil {
			log.Printf("[오류] %v", err)
			e.setAutoStatus(false, "error", "오류 발생", err.Error())
		} else {
			e.setAutoStatus(false, "idle", "대기 중", "")
		}
	}()

	return nil
}

func (e *AutomationEngine) StopAutomation() {
	e.mu.Lock()
	cancel := e.autoCancel
	done := e.autoDone
	e.mu.Unlock()

	if cancel != nil {
		log.Printf("[자동화] 중지 요청됨. 미꾸라지를 정리합니다...")
		cancel()
		if done != nil {
			select {
			case <-done:
			case <-time.After(6 * time.Second):
			}
		}
	}
}

func (e *AutomationEngine) Shutdown() {
	e.StopAutomation()
	e.mu.Lock()
	pollCancel := e.pollCancel
	e.mu.Unlock()
	if pollCancel != nil {
		pollCancel()
	}
}

func (e *AutomationEngine) runAutomationLoop(ctx context.Context, cfg Config) error {
	log.Printf("=== 자동화 시작 (%s/%s, 모드: %s) ===", runtime.GOOS, runtime.GOARCH, cfg.VPNMode)
	e.setAutoStatus(true, "connecting_vpn", "미꾸라지 연결 중...", "")

	e.mu.RLock()
	vpn := e.vpn
	e.mu.RUnlock()

	defer func() {
		_ = vpn.Disconnect()
		e.RefreshDiagnostics()
	}()

	// 1. Start watching console.log BEFORE launching GFN so we catch log rotation cleanly.
	events := make(chan GFNEvent, 32)
	watcher := NewLogWatcher(cfg.GFNLogPath, time.Duration(cfg.WatchPollIntervalMs)*time.Millisecond)
	go watcher.Watch(ctx, events)

	// 2. Connect Mudfish and wait until 100% ready (routes + OS tunnel).
	if err := vpn.Connect(ctx); err != nil {
		return err
	}
	e.RefreshDiagnostics()

	// 3. Launch GeForce NOW native app (unless LaunchGFN is false).
	if cfg.LaunchGFN {
		e.setAutoStatus(true, "launching_gfn", "GeForce NOW 실행 중...", "")
		if isGFNRunning() {
			log.Printf("[GFN] GeForce NOW가 이미 실행 중입니다.")
		} else {
			log.Printf("[GFN] GeForce NOW 앱 실행 중...")
			if err := launchGFNApp(cfg); err != nil {
				return err
			}
		}
	} else {
		log.Printf("[GFN] 감시 전용 모드: GeForce NOW 앱을 직접 실행하시면 자동으로 감지합니다.")
	}

	e.setSessionState("lobby")
	e.setAutoStatus(true, "lobby_ready", "로비 대기 (VPN 연결됨)", "")

	gfnSeenRunning := false
	gfnLaunchDeadline := time.Now().Add(20 * time.Second)
	procTicker := time.NewTicker(2 * time.Second)
	defer procTicker.Stop()

	state := StateLobby
	var (
		disconnectTimer *time.Timer
		disconnectCh    <-chan time.Time
		reconnectTimer  *time.Timer
		reconnectCh     <-chan time.Time
	)

	cancelDisconnectTimer := func() {
		if disconnectTimer != nil {
			disconnectTimer.Stop()
			disconnectTimer = nil
			disconnectCh = nil
		}
	}
	cancelReconnectTimer := func() {
		if reconnectTimer != nil {
			reconnectTimer.Stop()
			reconnectTimer = nil
			reconnectCh = nil
		}
	}
	defer cancelDisconnectTimer()
	defer cancelReconnectTimer()

	log.Printf("[대기] 게임 실행을 기다리는 중...")

	for {
		select {
		case <-ctx.Done():
			log.Printf("[종료] 자동화가 중지되었습니다. 미꾸라지를 정리합니다.")
			return nil

		case <-procTicker.C:
			running := isGFNRunning()
			if running {
				gfnSeenRunning = true
			} else if gfnSeenRunning {
				log.Printf("[GFN] GeForce NOW 앱 종료가 감지되었습니다. 미꾸라지를 끄고 자동화를 종료합니다.")
				return nil
			} else if cfg.LaunchGFN && time.Now().After(gfnLaunchDeadline) {
				log.Printf("[경고] GeForce NOW 프로세스가 20초 동안 감지되지 않았습니다. 계속 감시합니다...")
				gfnLaunchDeadline = time.Now().Add(24 * time.Hour)
			}

		case ev := <-events:
			switch ev.Type {
			case EventGameLoading:
				log.Printf("[GFN] 게임 로딩 시작 감지 (일본 IP 검증 진행 중)")
				e.setSessionState("loading")
				e.setAutoStatus(true, "game_loading", "게임 로딩 (일본 검증 중)", "")
				cancelDisconnectTimer()
				if !vpn.IsRunning() {
					log.Printf("[VPN] 게임 로딩 중 VPN이 꺼져 있어 재연결을 시도합니다...")
					if err := vpn.Connect(ctx); err != nil {
						log.Printf("[오류] 재연결 실패: %v", err)
					}
					e.RefreshDiagnostics()
				}

			case EventStreamingStarted:
				if state == StateStreaming {
					continue
				}
				state = StateStreaming
				cancelReconnectTimer()
				e.setSessionState("streaming")
				delay := time.Duration(cfg.DisconnectDelaySec) * time.Second
				log.Printf("[GFN] 게임 스트리밍 시작 감지! %s 후 미꾸라지를 자동으로 끕니다.", delay)
				e.setAutoStatus(true, "streaming_vpn_off", fmt.Sprintf("스트리밍 시작 (%s 후 VPN 해제)", delay), "")
				if delay == 0 {
					_ = vpn.Disconnect()
					e.setAutoStatus(true, "streaming_vpn_off", "스트리밍 중 (한국 직결)", "")
					e.RefreshDiagnostics()
					go logPostDisconnectIP(ctx, cfg.VPNMode, e.dryRun)
				} else {
					cancelDisconnectTimer()
					disconnectTimer = time.NewTimer(delay)
					disconnectCh = disconnectTimer.C
				}

			case EventSessionEnded:
				if state == StateLobby && disconnectTimer == nil {
					continue
				}
				state = StateLobby
				cancelDisconnectTimer()
				e.setSessionState("lobby")
				log.Printf("[GFN] 게임 세션 종료 (로비 복귀) 감지.")
				if cfg.ReconnectOnSessionEnd {
					delay := time.Duration(cfg.ReconnectDelaySec) * time.Second
					log.Printf("[VPN] %s 후 GFN 앱이 계속 켜져 있으면 일본 VPN을 자동 재연결합니다.", delay)
					e.setAutoStatus(true, "reconnecting_vpn", fmt.Sprintf("로비 복귀 (%s 후 VPN 재연결 대기)", delay), "")
					cancelReconnectTimer()
					reconnectTimer = time.NewTimer(delay)
					reconnectCh = reconnectTimer.C
				} else {
					e.setAutoStatus(true, "lobby_ready", "로비 복귀 (VPN OFF 유지)", "")
				}

			case EventAppShutdown:
				log.Printf("[GFN] GeForce NOW 종료 이벤트 감지. 미꾸라지를 끄고 자동화를 종료합니다.")
				return nil
			}

		case <-disconnectCh:
			disconnectTimer = nil
			disconnectCh = nil
			if state == StateStreaming {
				_ = vpn.Disconnect()
				e.setAutoStatus(true, "streaming_vpn_off", "스트리밍 중 (한국 직결)", "")
				e.RefreshDiagnostics()
				go logPostDisconnectIP(ctx, cfg.VPNMode, e.dryRun)
			}

		case <-reconnectCh:
			reconnectTimer = nil
			reconnectCh = nil
			if state == StateLobby && (!gfnSeenRunning || isGFNRunning()) {
				log.Printf("[VPN] 로비 상태 유지 확인 → 다음 게임을 위해 일본 VPN 재연결 중...")
				e.setAutoStatus(true, "reconnecting_vpn", "VPN 재연결 중…", "")
				if err := vpn.Connect(ctx); err != nil {
					log.Printf("[오류] 로비 재연결 실패: %v", err)
					e.setAutoStatus(true, "lobby_ready", "로비 대기 (재연결 실패)", err.Error())
				} else {
					e.setAutoStatus(true, "lobby_ready", "로비 대기 (VPN 연결됨)", "")
				}
				e.RefreshDiagnostics()
			}
		}
	}
}
