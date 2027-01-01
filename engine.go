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
	AppVersion    string              `json:"app_version"`
	OS            string              `json:"os"`
	Arch          string              `json:"arch"`
	DryRun        bool                `json:"dry_run"`
	ConfigPath    string              `json:"config_path"`
	ConfigExists  bool                `json:"config_exists"`
	Config        Config              `json:"config"`
	GFN           GFNLiveStatus       `json:"gfn"`
	Mudfish       MudfishLiveStatus   `json:"mudfish"`
	MudfishUpdate MudfishUpdateStatus `json:"mudfish_update"`
	AppUpdate     AppUpdateStatus     `json:"app_update"`
	Automation    AutomationStatus    `json:"automation"`
	Logs          []LogEntry          `json:"logs"`
	PublicIP      *IPInfo             `json:"public_ip,omitempty"`
	UpdatedAt     string              `json:"updated_at"`
}

type AutomationEngine struct {
	cfgPath string
	dryRun  bool

	mu             sync.RWMutex
	appCtx         context.Context
	appCancel      context.CancelFunc
	cfg            Config
	configExists   bool
	vpn            *MudfishController
	isGFNRunningFn func() bool
	quitGFNFn      func(Config) error
	autoCancel     context.CancelFunc
	autoDone      chan struct{}
	autoStatus    AutomationStatus
	sessionState  string
	lastGFN       GFNLiveStatus
	lastMudfish   MudfishLiveStatus
	mudfishUpdate MudfishUpdateStatus
	appUpdate     AppUpdateStatus
	publicIP      *IPInfo
	logs          []LogEntry
	subscribers   map[chan struct{}]struct{}
	pollCancel    context.CancelFunc
}

func NewAutomationEngine(cfgPath string, cfg Config, configExists bool, dryRun bool) *AutomationEngine {
	appCtx, appCancel := context.WithCancel(context.Background())
	e := &AutomationEngine{
		cfgPath:        cfgPath,
		dryRun:         dryRun,
		appCtx:         appCtx,
		appCancel:      appCancel,
		cfg:            cfg,
		configExists:   configExists,
		vpn:            NewMudfishController(cfg, dryRun),
		isGFNRunningFn: isGFNRunning,
		quitGFNFn:      quitGFNApp,
		autoStatus: AutomationStatus{
			Running:    false,
			Phase:      "idle",
			PhaseLabel: "대기 중",
		},
		mudfishUpdate: MudfishUpdateStatus{
			State: "idle",
		},
		appUpdate: AppUpdateStatus{
			InstalledVersion: normalizeVersionTag(AppVersion),
			State:            "idle",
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

func (e *AutomationEngine) checkGFNRunning() bool {
	e.mu.RLock()
	fn := e.isGFNRunningFn
	e.mu.RUnlock()
	if fn != nil {
		return fn()
	}
	return isGFNRunning()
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
	gfnRunning := e.checkGFNRunning()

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
	if mudfishStatus.Version != "" {
		e.mudfishUpdate.InstalledVersion = mudfishStatus.Version
		if e.mudfishUpdate.LatestVersion != "" && e.mudfishUpdate.State != "downloading" && e.mudfishUpdate.State != "checking" {
			avail := compareSemver(mudfishStatus.Version, e.mudfishUpdate.LatestVersion) < 0
			e.mudfishUpdate.UpdateAvailable = avail
			if !avail {
				e.mudfishUpdate.State = "up_to_date"
			} else if e.mudfishUpdate.State == "up_to_date" {
				e.mudfishUpdate.State = "available"
			}
		}
	}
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
		AppVersion:    normalizeVersionTag(AppVersion),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		DryRun:        e.dryRun,
		ConfigPath:    e.cfgPath,
		ConfigExists:  e.configExists,
		Config:        e.cfg,
		GFN:           e.lastGFN,
		Mudfish:       e.lastMudfish,
		MudfishUpdate: e.mudfishUpdate,
		AppUpdate:     e.appUpdate,
		Automation:    e.autoStatus,
		Logs:          logsCopy,
		PublicIP:      ipCopy,
		UpdatedAt:     time.Now().Format("15:04:05"),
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

func (e *AutomationEngine) AppContext() context.Context {
	e.mu.RLock()
	ctx := e.appCtx
	e.mu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (e *AutomationEngine) ManualVPNConnect(ctx context.Context) error {
	e.mu.RLock()
	vpn := e.vpn
	e.mu.RUnlock()
	err := vpn.Connect(ctx)
	e.mu.Lock()
	if !e.autoStatus.Running {
		if err != nil && ctx.Err() != context.Canceled {
			e.autoStatus.Phase = "vpn_error"
			e.autoStatus.LastError = err.Error()
		} else if err == nil && e.autoStatus.Phase == "vpn_error" {
			e.autoStatus.Phase = "idle"
			e.autoStatus.PhaseLabel = "대기 중"
			e.autoStatus.LastError = ""
		}
	}
	e.mu.Unlock()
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

func (e *AutomationEngine) CheckMudfishUpdate(ctx context.Context) (MudfishUpdateStatus, error) {
	e.mu.Lock()
	if e.mudfishUpdate.State == "downloading" {
		st := e.mudfishUpdate
		e.mu.Unlock()
		return st, nil
	}
	installedVer := e.lastMudfish.Version
	if installedVer == "" {
		installedVer = detectInstalledMudfishVersion(e.cfg.MudfishBinaryPath)
	}
	e.mudfishUpdate.InstalledVersion = installedVer
	e.mudfishUpdate.State = "checking"
	e.mudfishUpdate.LastError = ""
	e.mu.Unlock()
	e.notify()

	latestVer, fileName, dlURL, err := fetchLatestMudfishRelease(ctx, mudfishReleasesBaseURL)
	if err != nil {
		e.mu.Lock()
		e.mudfishUpdate.State = "error"
		e.mudfishUpdate.LastError = err.Error()
		st := e.mudfishUpdate
		e.mu.Unlock()
		e.notify()
		return st, err
	}

	updateAvail := installedVer == "" || compareSemver(installedVer, latestVer) < 0
	state := "up_to_date"
	if updateAvail {
		state = "available"
	}

	e.mu.Lock()
	e.mudfishUpdate = MudfishUpdateStatus{
		InstalledVersion: installedVer,
		LatestVersion:    latestVer,
		DownloadURL:      dlURL,
		FileName:         fileName,
		UpdateAvailable:  updateAvail,
		State:            state,
		Progress:         0,
		LastError:        "",
		CheckedAt:        time.Now().Format("15:04:05"),
	}
	st := e.mudfishUpdate
	e.mu.Unlock()
	e.notify()

	if installedVer != "" && updateAvail {
		log.Printf("[업데이트] 미꾸라지 새 버전 발견: v%s → v%s (%s)", installedVer, latestVer, fileName)
	} else if installedVer != "" {
		log.Printf("[업데이트] 미꾸라지가 최신 버전입니다 (v%s).", installedVer)
	} else {
		log.Printf("[업데이트] 미꾸라지 최신 설치 버전 확인: v%s (%s)", latestVer, fileName)
	}
	return st, nil
}

func (e *AutomationEngine) StartMudfishUpdate() error {
	e.mu.Lock()
	if e.autoCancel != nil {
		e.mu.Unlock()
		return fmt.Errorf("자동화가 실행 중입니다. 먼저 중지한 뒤 미꾸라지를 업데이트하세요")
	}
	if e.mudfishUpdate.State == "downloading" {
		e.mu.Unlock()
		return fmt.Errorf("미꾸라지 설치 파일을 이미 다운로드 중입니다")
	}
	dlURL := e.mudfishUpdate.DownloadURL
	fileName := e.mudfishUpdate.FileName
	latestVer := e.mudfishUpdate.LatestVersion
	vpn := e.vpn
	e.mu.Unlock()

	if dlURL == "" || fileName == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		st, err := e.CheckMudfishUpdate(ctx)
		cancel()
		if err != nil {
			return err
		}
		dlURL = st.DownloadURL
		fileName = st.FileName
		latestVer = st.LatestVersion
	}

	e.mu.Lock()
	e.mudfishUpdate.State = "downloading"
	e.mudfishUpdate.Progress = 0
	e.mudfishUpdate.LastError = ""
	e.mu.Unlock()
	e.notify()

	go func() {
		if vpn.IsRunning() {
			log.Printf("[업데이트] 업데이트 전 실행 중인 미꾸라지 VPN 연결을 해제합니다...")
			_ = vpn.Disconnect()
			e.RefreshDiagnostics()
		}

		log.Printf("[업데이트] 미꾸라지 v%s 설치 파일 다운로드 중... (%s)", latestVer, fileName)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		path, err := downloadMudfishInstaller(ctx, dlURL, fileName, func(pct int) {
			e.mu.Lock()
			if e.mudfishUpdate.Progress != pct {
				e.mudfishUpdate.Progress = pct
				e.mu.Unlock()
				e.notify()
				return
			}
			e.mu.Unlock()
		})
		if err != nil {
			log.Printf("[오류] 미꾸라지 다운로드 실패: %v", err)
			e.mu.Lock()
			e.mudfishUpdate.State = "error"
			e.mudfishUpdate.LastError = err.Error()
			e.mu.Unlock()
			e.notify()
			return
		}

		log.Printf("[업데이트] 다운로드 완료 → 설치 프로그램 실행 중 (%s)", path)
		if err := launchMudfishInstaller(path); err != nil {
			log.Printf("[오류] 미꾸라지 설치 프로그램 실행 실패: %v", err)
			e.mu.Lock()
			e.mudfishUpdate.State = "error"
			e.mudfishUpdate.LastError = err.Error()
			e.mu.Unlock()
			e.notify()
			return
		}

		e.mu.Lock()
		e.mudfishUpdate.State = "launched"
		e.mudfishUpdate.Progress = 100
		e.mudfishUpdate.LastError = ""
		e.mu.Unlock()
		e.notify()

		if runtime.GOOS == "linux" {
			log.Printf("[업데이트] 다운로드 완료: 터미널에서 `sudo sh %s` 로 설치하세요.", path)
		} else {
			log.Printf("[업데이트] 미꾸라지 v%s 설치 프로그램을 실행했습니다. 설치 완료 후 버전이 자동 갱신됩니다.", latestVer)
		}
	}()

	return nil
}

func (e *AutomationEngine) CheckAppUpdate(ctx context.Context) (AppUpdateStatus, error) {
	e.mu.Lock()
	if e.appUpdate.State == "downloading" || e.appUpdate.State == "restarting" {
		st := e.appUpdate
		e.mu.Unlock()
		return st, nil
	}
	installedVer := normalizeVersionTag(AppVersion)
	e.appUpdate.InstalledVersion = installedVer
	e.appUpdate.State = "checking"
	e.appUpdate.LastError = ""
	e.mu.Unlock()
	e.notify()

	latestVer, relURL, assetName, dlURL, err := fetchLatestAppRelease(ctx, "", AppRepo)
	if err != nil {
		e.mu.Lock()
		e.appUpdate.State = "error"
		e.appUpdate.LastError = err.Error()
		st := e.appUpdate
		e.mu.Unlock()
		e.notify()
		return st, err
	}

	avail := isAppUpdateAvailable(installedVer, latestVer)
	state := "up_to_date"
	if avail {
		state = "available"
	}

	e.mu.Lock()
	e.appUpdate = AppUpdateStatus{
		InstalledVersion: installedVer,
		LatestVersion:    latestVer,
		ReleaseURL:       relURL,
		DownloadURL:      dlURL,
		AssetName:        assetName,
		UpdateAvailable:  avail,
		State:            state,
		Progress:         0,
		LastError:        "",
		CheckedAt:        time.Now().Format("15:04:05"),
	}
	st := e.appUpdate
	e.mu.Unlock()
	e.notify()

	if avail {
		log.Printf("[업데이트] GFN Auto VPN 새 버전 발견: v%s → v%s", installedVer, latestVer)
	} else {
		log.Printf("[업데이트] GFN Auto VPN 최신 릴리즈 확인 완료 (현재: %s, 최신: v%s)", installedVer, latestVer)
	}
	return st, nil
}

func (e *AutomationEngine) StartAppUpdate(quitFunc func()) error {
	e.mu.Lock()
	if e.autoCancel != nil {
		e.mu.Unlock()
		return fmt.Errorf("자동화가 실행 중입니다. 먼저 중지한 뒤 앱을 업데이트하세요")
	}
	if e.appUpdate.State == "downloading" || e.appUpdate.State == "restarting" {
		e.mu.Unlock()
		return fmt.Errorf("앱 업데이트가 이미 진행 중입니다")
	}
	dlURL := e.appUpdate.DownloadURL
	assetName := e.appUpdate.AssetName
	relURL := e.appUpdate.ReleaseURL
	latestVer := e.appUpdate.LatestVersion
	vpn := e.vpn
	e.mu.Unlock()

	if latestVer == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		st, err := e.CheckAppUpdate(ctx)
		cancel()
		if err != nil {
			return err
		}
		dlURL = st.DownloadURL
		assetName = st.AssetName
		relURL = st.ReleaseURL
		latestVer = st.LatestVersion
	}

	// If this OS does not yet have a direct binary asset in the latest release, open the GitHub Release page.
	if dlURL == "" || assetName == "" {
		if relURL != "" {
			log.Printf("[업데이트] 현재 OS용 자동 업데이트 파일이 릴리즈에 없어 릴리즈 페이지를 엽니다: %s", relURL)
			_ = openBrowserURL(relURL)
			return nil
		}
		return fmt.Errorf("현재 OS(%s/%s)용 업데이트 파일을 찾을 수 없습니다", runtime.GOOS, runtime.GOARCH)
	}

	e.mu.Lock()
	e.appUpdate.State = "downloading"
	e.appUpdate.Progress = 0
	e.appUpdate.LastError = ""
	e.mu.Unlock()
	e.notify()

	go func() {
		if vpn.IsRunning() {
			log.Printf("[업데이트] 앱 업데이트 전 미꾸라지 VPN 연결을 안전하게 해제합니다...")
			_ = vpn.Disconnect()
			e.RefreshDiagnostics()
		}

		log.Printf("[업데이트] GFN Auto VPN v%s 다운로드 중... (%s)", latestVer, assetName)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		path, err := downloadMudfishInstaller(ctx, dlURL, assetName, func(pct int) {
			e.mu.Lock()
			if e.appUpdate.Progress != pct {
				e.appUpdate.Progress = pct
				e.mu.Unlock()
				e.notify()
				return
			}
			e.mu.Unlock()
		})
		if err != nil {
			log.Printf("[오류] 앱 업데이트 다운로드 실패: %v", err)
			e.mu.Lock()
			e.appUpdate.State = "error"
			e.appUpdate.LastError = err.Error()
			e.mu.Unlock()
			e.notify()
			return
		}

		log.Printf("[업데이트] 다운로드 완료 → 새 버전(v%s) 적용 및 재시작 중...", latestVer)
		restarted, err := applyAppUpdateOnPlatform(path)
		if err != nil {
			log.Printf("[오류] 앱 업데이트 적용 실패: %v", err)
			e.mu.Lock()
			e.appUpdate.State = "error"
			e.appUpdate.LastError = err.Error()
			e.mu.Unlock()
			e.notify()
			return
		}

		e.mu.Lock()
		if restarted {
			e.appUpdate.State = "restarting"
		} else {
			e.appUpdate.State = "available"
		}
		e.appUpdate.Progress = 100
		e.appUpdate.LastError = ""
		e.mu.Unlock()
		e.notify()

		if restarted && quitFunc != nil {
			time.Sleep(250 * time.Millisecond)
			quitFunc()
		}
	}()

	return nil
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

// stopAutomationTimeout covers Disconnect() worst-case teardown (~13s) plus RefreshDiagnostics() (2s).
const stopAutomationTimeout = 15 * time.Second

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
			case <-time.After(stopAutomationTimeout):
				log.Printf("[자동화] 종료 대기 시간 초과 (%s) — 정리 작업을 계속 진행합니다.", stopAutomationTimeout)
			}
		}
	}
}

func (e *AutomationEngine) Shutdown() {
	e.mu.Lock()
	appCancel := e.appCancel
	e.appCancel = nil
	pollCancel := e.pollCancel
	e.pollCancel = nil
	vpn := e.vpn
	cfg := e.cfg
	quitGFN := e.quitGFNFn
	e.mu.Unlock()

	if appCancel != nil {
		appCancel()
	}
	if pollCancel != nil {
		pollCancel()
	}

	e.StopAutomation()

	if !e.dryRun && e.checkGFNRunning() && quitGFN != nil {
		log.Printf("[GFN] GeForce NOW 앱을 함께 종료합니다...")
		if err := quitGFN(cfg); err != nil {
			log.Printf("[GFN] GeForce NOW 앱 종료 경고: %v", err)
		} else {
			log.Printf("[GFN] GeForce NOW 앱 종료 완료.")
		}
	}
	if vpn != nil {
		// Always disconnect VPN core and gracefully close the Mudfish launcher app on exit.
		if err := vpn.QuitDaemon(); err != nil {
			log.Printf("[VPN] 미꾸라지 앱 종료 경고: %v", err)
		}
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
		if e.checkGFNRunning() {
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
		disconnectTimer    *time.Timer
		disconnectCh       <-chan time.Time
		reconnectTimer     *time.Timer
		reconnectCh        <-chan time.Time
		shutdownCheckTimer *time.Timer
		shutdownCheckCh    <-chan time.Time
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
	cancelShutdownCheckTimer := func() {
		if shutdownCheckTimer != nil {
			shutdownCheckTimer.Stop()
			shutdownCheckTimer = nil
			shutdownCheckCh = nil
		}
	}
	defer cancelDisconnectTimer()
	defer cancelReconnectTimer()
	defer cancelShutdownCheckTimer()

	log.Printf("[대기] 게임 실행을 기다리는 중...")

	for {
		select {
		case <-ctx.Done():
			log.Printf("[종료] 자동화가 중지되었습니다. 미꾸라지를 정리합니다.")
			return nil

		case <-procTicker.C:
			running := e.checkGFNRunning()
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
				gfnSeenRunning = true
				cancelShutdownCheckTimer()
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
				gfnSeenRunning = true
				cancelShutdownCheckTimer()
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
				gfnSeenRunning = true
				cancelShutdownCheckTimer()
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
				gfnSeenRunning = true
				if !e.checkGFNRunning() {
					log.Printf("[GFN] GeForce NOW 종료 이벤트 감지. 미꾸라지를 끄고 자동화를 종료합니다.")
					return nil
				}
				// GeForce NOW logs "Application is shutting down" when pressing Cmd+Q / QuitGame
				// during streaming, then cancels app shutdown to return to the lobby ("Advancing to state: Done").
				// Verify whether the process actually exits before stopping automation.
				log.Printf("[GFN] 종료 요청 감지 — 실제 앱 종료 여부를 확인합니다...")
				cancelShutdownCheckTimer()
				shutdownCheckTimer = time.NewTimer(1500 * time.Millisecond)
				shutdownCheckCh = shutdownCheckTimer.C
			}

		case <-shutdownCheckCh:
			shutdownCheckTimer = nil
			shutdownCheckCh = nil
			if !e.checkGFNRunning() {
				log.Printf("[GFN] GeForce NOW 앱 종료가 확인되었습니다. 미꾸라지를 끄고 자동화를 종료합니다.")
				return nil
			}
			log.Printf("[GFN] GeForce NOW 앱이 계속 실행 중입니다 (게임만 종료 또는 취소됨) — 감시를 유지합니다.")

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
			if state == StateLobby && (!gfnSeenRunning || e.checkGFNRunning()) {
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
