package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type mudrunStatusResp struct {
	Status           int    `json:"status"`
	Version          string `json:"version"`
	Username         string `json:"username"`
	IsSignedIn       bool   `json:"isSignedIn"`
	CoreRunning      bool   `json:"core_running"`
	CoreReady        bool   `json:"core_ready"`
	ClientReady      bool   `json:"client_ready"`
	ShowConfProgress bool   `json:"show_confprogress"`
	FullVPNEnabled   bool   `json:"fullvpn_enabled"`
}

type MudfishLiveStatus struct {
	Installed        bool   `json:"installed"`
	BinaryPath       string `json:"binary_path"`
	DaemonReachable  bool   `json:"daemon_reachable"`
	Version          string `json:"version"`
	SignedInUser     string `json:"signed_in_user"`
	IsSignedIn       bool   `json:"is_signed_in"`
	CoreRunning      bool   `json:"core_running"`
	CoreReady        bool   `json:"core_ready"`
	ClientReady      bool   `json:"client_ready"`
	ShowConfProgress bool   `json:"show_conf_progress"`
	FullVPNEnabled   bool   `json:"fullvpn_enabled"`
	RouteCount       int    `json:"route_count"`
	RouteTotal       int    `json:"route_total"`
	TunnelConnected  bool   `json:"tunnel_connected"`
	StateCode        string `json:"state_code"`
	StateLabel       string `json:"state_label"`
}

type mudfishActionResp struct {
	Status int    `json:"status"`
	Msg    string `json:"msg"`
}

type mudfishConfProgressResp struct {
	Msg           string `json:"msg"`
	RTTNCompleted int    `json:"rtt_n_completed"`
	Count         int    `json:"count"`
	Total         int    `json:"total"`
}

type MudfishController struct {
	cfg           Config
	dryRun        bool
	baseURL       string
	client        *http.Client
	tunnelReadyFn func() bool
	stopDaemonFn  func(Config) error

	mu      sync.Mutex
	running bool
}

func NewMudfishController(cfg Config, dryRun bool) *MudfishController {
	port := cfg.MudfishPort
	if port <= 0 {
		port = 8282
	}
	return &MudfishController{
		cfg:           cfg,
		dryRun:        dryRun,
		baseURL:       fmt.Sprintf("http://127.0.0.1:%d", port),
		client:        &http.Client{Timeout: 5 * time.Second},
		tunnelReadyFn: isMudfishTunnelReady,
		stopDaemonFn:  stopMudfishDaemon,
	}
}

func (m *MudfishController) LiveStatus(ctx context.Context) MudfishLiveStatus {
	binPath := m.cfg.MudfishBinaryPath
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	installed := binPath != ""

	ls := MudfishLiveStatus{
		Installed:       installed,
		BinaryPath:      binPath,
		Version:         detectInstalledMudfishVersion(binPath),
		TunnelConnected: m.tunnelReadyFn(),
	}

	if m.dryRun {
		m.mu.Lock()
		dryRunning := m.running
		m.mu.Unlock()
		ls.DaemonReachable = true
		ls.IsSignedIn = true
		ls.CoreRunning = dryRunning
		ls.CoreReady = dryRunning
		ls.ClientReady = dryRunning
		ls.TunnelConnected = dryRunning
		if dryRunning {
			ls.StateCode = "connected"
			ls.StateLabel = "연결됨 (DRY-RUN)"
		} else {
			ls.StateCode = "disconnected"
			ls.StateLabel = "연결 해제됨 (DRY-RUN)"
		}
		return ls
	}

	st, err := m.fetchStatus(ctx)
	if err != nil {
		ls.StateCode = "daemon_off"
		if installed {
			ls.StateLabel = "미꾸라지 앱 꺼짐"
		} else {
			ls.StateLabel = "미꾸라지 미설치"
		}
		return ls
	}

	ls.DaemonReachable = true
	ls.Version = st.Version
	ls.SignedInUser = st.Username
	ls.IsSignedIn = st.IsSignedIn
	ls.CoreRunning = st.CoreRunning
	ls.CoreReady = st.CoreReady
	ls.ClientReady = st.ClientReady
	ls.ShowConfProgress = st.ShowConfProgress
	ls.FullVPNEnabled = st.FullVPNEnabled

	if prog, pErr := m.fetchConfProgress(ctx); pErr == nil {
		ls.RouteCount = prog.Count
		ls.RouteTotal = prog.Total
	}

	switch {
	case !st.IsSignedIn:
		ls.StateCode = "signin_required"
		ls.StateLabel = "로그인 필요"
	case !st.CoreRunning:
		ls.StateCode = "disconnected"
		ls.StateLabel = "연결 해제됨 (직결)"
	case st.CoreReady && st.ClientReady && ls.TunnelConnected && (ls.RouteTotal == 0 || ls.RouteCount >= ls.RouteTotal):
		ls.StateCode = "connected"
		ls.StateLabel = "연결됨 (일본 경유)"
	default:
		ls.StateCode = "connecting"
		if ls.RouteTotal > 0 {
			ls.StateLabel = fmt.Sprintf("라우팅 적용 중 (%d/%d)", ls.RouteCount, ls.RouteTotal)
		} else {
			ls.StateLabel = "터널 연결 중..."
		}
	}
	return ls
}

func (m *MudfishController) UpdateConfig(cfg Config) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	port := cfg.MudfishPort
	if port <= 0 {
		port = 8282
	}
	m.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
}

func (m *MudfishController) LaunchDaemon() error {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	return launchMudfishDaemon(cfg)
}

// QuitDaemon gracefully disconnects the Mudfish VPN core and shuts down
// the Mudfish launcher daemon/app via /do/mudrun/halt + OS fallback.
func (m *MudfishController) QuitDaemon() error {
	if m.dryRun {
		log.Printf("[DRY-RUN][VPN] 미꾸라지 앱 종료 요청 (API: %s/do/mudrun/halt)", m.baseURL)
		return nil
	}

	m.mu.Lock()
	cfg := m.cfg
	stopFn := m.stopDaemonFn
	m.mu.Unlock()

	// 1. Always disconnect VPN core first so routes/NetworkExtension tear down cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	st, err := m.fetchStatus(ctx)
	cancel()
	daemonReachable := err == nil

	if daemonReachable && st.CoreRunning {
		_ = m.Disconnect()
		// Brief pause for Mudfish NetworkExtension cleanup before halting mudrun.
		time.Sleep(500 * time.Millisecond)
	}

	// 2. Ask mudrun itself to exit cleanly via its local HTTP API (/do/mudrun/halt).
	// Works across macOS, Windows (even when mudrun.exe is elevated), and Linux.
	if daemonReachable {
		log.Printf("[VPN] 미꾸라지 앱을 함께 종료합니다... (POST /do/mudrun/halt)")
		haltCtx, haltCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = m.postAction(haltCtx, "/do/mudrun/halt")
		haltCancel()

		deadline := time.Now().Add(2500 * time.Millisecond)
		for time.Now().Before(deadline) {
			chkCtx, chkCancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			_, stErr := m.fetchStatus(chkCtx)
			chkCancel()
			if stErr != nil {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
	}

	// 3. OS-specific cleanup (e.g., macOS menu bar wrapper app if still present).
	if stopFn != nil {
		if err := stopFn(cfg); err != nil {
			return err
		}
	}

	if daemonReachable {
		log.Printf("[VPN] 미꾸라지 앱 종료 완료.")
	}
	return nil
}

func (m *MudfishController) IsRunning() bool {
	if m.dryRun {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.running
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, err := m.fetchStatus(ctx)
	if err == nil {
		return st.CoreRunning
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *MudfishController) fetchStatus(ctx context.Context) (mudrunStatusResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.baseURL+"/do/mudrun/status", nil)
	if err != nil {
		return mudrunStatusResp{}, err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return mudrunStatusResp{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return mudrunStatusResp{}, err
	}
	var st mudrunStatusResp
	if err := json.Unmarshal(body, &st); err != nil {
		return mudrunStatusResp{}, fmt.Errorf("mudrun status 파싱 실패: %w (body=%s)", err, string(body))
	}
	return st, nil
}

func (m *MudfishController) fetchConfProgress(ctx context.Context) (mudfishConfProgressResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.baseURL+"/do/getconfprogress", nil)
	if err != nil {
		return mudfishConfProgressResp{}, err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return mudfishConfProgressResp{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return mudfishConfProgressResp{}, err
	}
	var prog mudfishConfProgressResp
	if err := json.Unmarshal(body, &prog); err != nil {
		return mudfishConfProgressResp{}, err
	}
	return prog, nil
}

func (m *MudfishController) postAction(ctx context.Context, path string) (mudfishActionResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+path, strings.NewReader(""))
	if err != nil {
		return mudfishActionResp{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	resp, err := m.client.Do(req)
	if err != nil {
		return mudfishActionResp{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return mudfishActionResp{}, err
	}
	var out mudfishActionResp
	if err := json.Unmarshal(body, &out); err != nil {
		// Some endpoints may return plain empty 200 OK
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return mudfishActionResp{Status: resp.StatusCode}, nil
		}
		return mudfishActionResp{}, fmt.Errorf("%s 응답 파싱 실패 (HTTP %d): %w", path, resp.StatusCode, err)
	}
	return out, nil
}

func (m *MudfishController) ensureDaemonAndSignIn(ctx context.Context, timeout time.Duration) (mudrunStatusResp, error) {
	deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 1. Check if Mudfish local HTTP daemon is already running.
	if st, err := m.fetchStatus(deadlineCtx); err == nil {
		if st.IsSignedIn {
			return st, nil
		}
		log.Printf("[VPN] 미꾸라지 런처 실행 중이나 로그인이 필요합니다 → %s 에서 '로그인 유지' 체크 후 로그인해주세요 (대기 중...)", m.baseURL)
	} else {
		log.Printf("[VPN] 미꾸라지 런처가 꺼져 있어 자동으로 실행합니다...")
		if err := m.LaunchDaemon(); err != nil {
			return mudrunStatusResp{}, err
		}
	}

	// 2. Wait for daemon to answer and be signed in.
	ticker := time.NewTicker(600 * time.Millisecond)
	defer ticker.Stop()

	warnedSignIn := false
	var lastErr error
	for {
		st, err := m.fetchStatus(deadlineCtx)
		if err == nil {
			if st.IsSignedIn {
				return st, nil
			}
			if !warnedSignIn {
				log.Printf("[VPN] 미꾸라지 로그인 대기 중... (%s 에서 '로그인 유지'로 로그인하면 다음부터 자동 연결됩니다)", m.baseURL)
				warnedSignIn = true
			}
		} else {
			lastErr = err
		}

		select {
		case <-deadlineCtx.Done():
			if warnedSignIn {
				return mudrunStatusResp{}, fmt.Errorf("미꾸라지 로그인 대기 시간 초과 (%s)", timeout)
			}
			if lastErr != nil {
				return mudrunStatusResp{}, fmt.Errorf("미꾸라지 런처(%s) 응답 시간 초과 (%s): %w", m.baseURL, timeout, lastErr)
			}
			return mudrunStatusResp{}, fmt.Errorf("미꾸라지 런처(%s) 응답 시간 초과 (%s)", m.baseURL, timeout)
		case <-ticker.C:
		}
	}
}

// Connect starts the Mudfish VPN core via local HTTP API (/do/mudfish/start)
// and waits until core_running && core_ready && client_ready (and JP IP in full mode).
func (m *MudfishController) Connect(ctx context.Context) error {
	if m.dryRun {
		log.Printf("[DRY-RUN][VPN] 미꾸라지 ON 요청 (모드: %s, API: %s/do/mudfish/start)", m.cfg.VPNMode, m.baseURL)
		m.mu.Lock()
		m.running = true
		m.mu.Unlock()
		return nil
	}

	timeout := time.Duration(m.cfg.ConnectTimeoutSec) * time.Second
	st, err := m.ensureDaemonAndSignIn(ctx, timeout)
	if err != nil {
		return err
	}

	alreadyReady := st.CoreRunning && st.CoreReady && st.ClientReady && !st.ShowConfProgress && m.tunnelReadyFn()
	if alreadyReady {
		if prog, pErr := m.fetchConfProgress(ctx); pErr == nil && (prog.Total == 0 || prog.Count >= prog.Total) {
			log.Printf("[VPN] 미꾸라지 VPN 코어가 이미 100%% 연결되어 있습니다.")
		} else {
			alreadyReady = false
		}
	}

	if !alreadyReady {
		if !st.CoreRunning {
			log.Printf("[VPN] 미꾸라지 VPN 연결 시작 중... (POST /do/mudfish/start)")
			res, err := m.postAction(ctx, "/do/mudfish/start")
			if err != nil {
				return fmt.Errorf("미꾸라지 시작 요청 실패: %w", err)
			}
			if res.Status != 200 && res.Status != 201 {
				return fmt.Errorf("미꾸라지 시작 거부됨 (status=%d, msg=%s)", res.Status, res.Msg)
			}
		}

		// Poll BOTH /do/mudrun/status and /do/getconfprogress until:
		// 1) core_running && core_ready && client_ready
		// 2) route installation reaches 100% (count >= total when total > 0, or show_confprogress == false after routes settle)
		log.Printf("[VPN] 미꾸라지 터널 및 라우팅 100%% 완료 대기 중...")
		deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		ticker := time.NewTicker(600 * time.Millisecond)
		defer ticker.Stop()

		lastProgressStr := ""
		sawNonZeroTotal := false
		coreReadySince := time.Time{}

	waitReady:
		for {
			cur, err := m.fetchStatus(deadlineCtx)
			if err == nil && cur.CoreRunning && cur.CoreReady && cur.ClientReady {
				if coreReadySince.IsZero() {
					coreReadySince = time.Now()
				}
				prog, pErr := m.fetchConfProgress(deadlineCtx)
				if pErr == nil {
					if prog.Total > 0 {
						sawNonZeroTotal = true
						pct := (prog.Count * 100) / prog.Total
						if pct > 100 {
							pct = 100
						}
						progressStr := fmt.Sprintf("%d/%d (%d%%)", prog.Count, prog.Total, pct)
						if progressStr != lastProgressStr {
							log.Printf("[VPN] 미꾸라지 라우팅 적용 중: %s", progressStr)
							lastProgressStr = progressStr
						}
						if prog.Count >= prog.Total && m.tunnelReadyFn() {
							// Routes 100% applied AND OS VPN tunnel is Connected!
							break waitReady
						}
					} else if !cur.ShowConfProgress && m.tunnelReadyFn() {
						// When total == 0 and progress bar is gone:
						// wait briefly (3s) after core_ready in case routes are just being submitted (e.g. 0->7).
						if sawNonZeroTotal || time.Since(coreReadySince) >= 3*time.Second {
							break waitReady
						}
					}
				} else if !cur.ShowConfProgress && m.tunnelReadyFn() && time.Since(coreReadySince) >= 3*time.Second {
					break waitReady
				}
			}
			select {
			case <-deadlineCtx.Done():
				return fmt.Errorf("미꾸라지 터널/라우팅 완료 대기 시간 초과 (%s)", timeout)
			case <-ticker.C:
			}
		}

		// Brief settle buffer so macOS utun/routes are fully active before GFN opens.
		select {
		case <-time.After(1 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	if m.cfg.VPNMode == "full" {
		log.Printf("[VPN] Full VPN 모드: 공인 IP 국가(%s) 확인 중...", m.cfg.TargetCountry)
		info, err := waitForCountry(ctx, m.cfg.TargetCountry, timeout)
		if err != nil {
			return fmt.Errorf("일본 IP 전환 확인 실패: %w (미꾸라지 웹 UI에서 Full VPN 모드가 %s 노드로 저장되어 있는지 확인하세요)", err, m.cfg.TargetCountry)
		}
		log.Printf("[VPN] 연결 완료! 현재 국가=%s, IP=%s", info.Country, info.IP)
	} else {
		log.Printf("[VPN] 미꾸라지 아이템 모드 연결 완료! (core_ready=true, client_ready=true)")
	}

	m.mu.Lock()
	m.running = true
	m.mu.Unlock()
	return nil
}

// Disconnect gracefully stops the Mudfish VPN core via local HTTP API (/do/mudfish/stop)
// without killing the Mudfish launcher app or requiring sudo/root.
func (m *MudfishController) Disconnect() error {
	m.mu.Lock()
	wasRunning := m.running
	m.running = false
	m.mu.Unlock()

	if m.dryRun {
		if wasRunning {
			log.Printf("[DRY-RUN][VPN] 미꾸라지 OFF 요청 (API: %s/do/mudfish/stop)", m.baseURL)
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	st, err := m.fetchStatus(ctx)
	if err != nil {
		// Daemon is not running; nothing to disconnect.
		return nil
	}
	if !st.CoreRunning {
		return nil
	}

	log.Printf("[VPN] 미꾸라지 VPN 연결 해제 중... (POST /do/mudfish/stop)")
	res, err := m.postAction(ctx, "/do/mudfish/stop")
	if err != nil {
		log.Printf("[VPN] 미꾸라지 해제 요청 오류: %v", err)
		return err
	}
	if res.Status != 200 && res.Status != 201 {
		log.Printf("[VPN] 미꾸라지 해제 응답 경고 (status=%d, msg=%s)", res.Status, res.Msg)
	}

	// Wait briefly until core_running becomes false.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := m.fetchStatus(ctx)
		if err != nil || !cur.CoreRunning {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	log.Printf("[VPN] 미꾸라지 OFF 완료! (한국 직결 전환)")
	return nil
}
