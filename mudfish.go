package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	defaultMudfishAPIServer = "api.mudfish.net"
	mudfishHTTPClientTimeout = 25 * time.Second
	mudfishPollTimeout      = 5 * time.Second
	mudfishActionTimeout    = 20 * time.Second
	mudfishQuitPollTimeout  = 1 * time.Second
)

var errAutologinCaptcha = errors.New("미꾸라지 자동 로그인에 계정 인증(CAPTCHA)이 필요합니다")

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
	Autologin        bool   `json:"autologin"`
	TokenV3          string `json:"token_v3"`
	APIServer        string `json:"api_server"`
	ItemConfMode     string `json:"item_conf_mode"`
}

type mudfishSigninResp struct {
	Status      int             `json:"status"`
	Msg         string          `json:"msg"`
	TokenV3     string          `json:"token_v3"`
	JWT         string          `json:"jwt"`
	ExpertMode  json.RawMessage `json:"expert_mode"`
	Lang        string          `json:"lang"`
	AliasEnable json.RawMessage `json:"alias_enable"`
}

type mudfishAuthReq struct {
	Username    string          `json:"username"`
	Password    string          `json:"password"`
	RememberMe  bool            `json:"remember_me"`
	TokenV3     string          `json:"token_v3"`
	JWT         string          `json:"jwt"`
	ExpertMode  json.RawMessage `json:"expert_mode"`
	Lang        string          `json:"lang"`
	AliasEnable json.RawMessage `json:"alias_enable"`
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
	cfg                  Config
	dryRun               bool
	baseURL              string
	client               *http.Client
	autologinClient      *http.Client
	autologinURLOverride string
	tunnelReadyFn        func() bool
	launchDaemonFn       func(Config) error
	stopDaemonFn         func(Config) error
	isProcessRunningFn   func() bool

	mu      sync.Mutex
	running bool
}

func NewMudfishController(cfg Config, dryRun bool) *MudfishController {
	port := cfg.MudfishPort
	if port <= 0 {
		port = 8282
	}
	return &MudfishController{
		cfg:                cfg,
		dryRun:             dryRun,
		baseURL:            fmt.Sprintf("http://127.0.0.1:%d", port),
		client:             &http.Client{Timeout: mudfishHTTPClientTimeout},
		autologinClient:    &http.Client{Timeout: 10 * time.Second},
		tunnelReadyFn:      isMudfishTunnelReady,
		launchDaemonFn:     launchMudfishDaemon,
		stopDaemonFn:       stopMudfishDaemon,
		isProcessRunningFn: isMudfishProcessRunning,
	}
}

func (m *MudfishController) snapshot() (Config, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg, m.baseURL
}

func (m *MudfishController) LiveStatus(ctx context.Context) MudfishLiveStatus {
	cfg, _ := m.snapshot()
	binPath := cfg.MudfishBinaryPath
	if binPath == "" {
		binPath = detectMudfishBinary()
	}
	installed := false
	if binPath != "" {
		if _, err := os.Stat(binPath); err == nil {
			installed = true
		}
	}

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

	pollCtx, pollCancel := context.WithTimeout(ctx, mudfishPollTimeout)
	st, err := m.fetchStatus(pollCtx)
	pollCancel()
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

	progCtx, progCancel := context.WithTimeout(ctx, mudfishPollTimeout)
	if prog, pErr := m.fetchConfProgress(progCtx); pErr == nil {
		ls.RouteCount = prog.Count
		ls.RouteTotal = prog.Total
	}
	progCancel()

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
	cfg, _ := m.snapshot()
	m.mu.Lock()
	launchFn := m.launchDaemonFn
	m.mu.Unlock()
	if launchFn == nil {
		launchFn = launchMudfishDaemon
	}
	return launchFn(cfg)
}

// QuitDaemon gracefully disconnects the Mudfish VPN core and shuts down
// the Mudfish launcher daemon/app via /do/mudrun/halt + OS fallback.
func (m *MudfishController) QuitDaemon() error {
	cfg, baseURL := m.snapshot()
	if m.dryRun {
		log.Printf("[DRY-RUN][VPN] 미꾸라지 앱 종료 요청 (API: %s/do/mudrun/halt)", baseURL)
		return nil
	}

	m.mu.Lock()
	stopFn := m.stopDaemonFn
	isProcRunningFn := m.isProcessRunningFn
	m.mu.Unlock()

	// 1. Always disconnect VPN core first so routes/NetworkExtension tear down cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	st, err := m.fetchStatus(ctx)
	cancel()
	daemonReachable := err == nil
	wasActive := daemonReachable || (isProcRunningFn != nil && isProcRunningFn())

	if daemonReachable && st.CoreRunning {
		if discErr := m.Disconnect(); discErr != nil {
			log.Printf("[VPN] 종료 전 연결 해제 경고: %v", discErr)
		}
		// Brief pause for Mudfish NetworkExtension/WFP cleanup before halting mudrun.
		time.Sleep(500 * time.Millisecond)
	}

	// 2. Ask mudrun itself to exit cleanly via its local HTTP API (/do/mudrun/halt).
	// Works across macOS, Windows (even when mudrun.exe is elevated), and Linux.
	var haltErr error
	if daemonReachable {
		log.Printf("[VPN] 미꾸라지 앱을 함께 종료합니다... (POST /do/mudrun/halt)")
		haltCtx, haltCancel := context.WithTimeout(context.Background(), 3*time.Second)
		res, hErr := m.postAction(haltCtx, "/do/mudrun/halt")
		haltCancel()
		if hErr != nil {
			haltErr = hErr
			log.Printf("[VPN] /do/mudrun/halt 요청 실패: %v", hErr)
		} else if res.Status != 0 && res.Status != 200 {
			haltErr = fmt.Errorf("status=%d, msg=%s", res.Status, res.Msg)
			log.Printf("[VPN] /do/mudrun/halt 응답 경고: %v", haltErr)
		}

		deadline := time.Now().Add(2500 * time.Millisecond)
		for time.Now().Before(deadline) {
			chkCtx, chkCancel := context.WithTimeout(context.Background(), mudfishQuitPollTimeout)
			_, stErr := m.fetchStatus(chkCtx)
			chkCancel()
			if stErr != nil {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
	}

	// 3. Always run OS-specific cleanup (even if fetchStatus failed or /do/mudrun/halt timed out).
	var osStopErr error
	if stopFn != nil {
		if sErr := stopFn(cfg); sErr != nil {
			osStopErr = sErr
			log.Printf("[VPN] 미꾸라지 OS 종료 처리 경고: %v", sErr)
		}
	}

	// 4. Verify daemon HTTP endpoint is unreachable and no Mudfish process remains.
	chkCtx, chkCancel := context.WithTimeout(context.Background(), mudfishQuitPollTimeout)
	_, stillUpErr := m.fetchStatus(chkCtx)
	chkCancel()
	httpStillUp := stillUpErr == nil
	procStillUp := isProcRunningFn != nil && isProcRunningFn()

	if httpStillUp || procStillUp || osStopErr != nil {
		log.Printf("[VPN] 미꾸라지 앱 종료 확인 경고 (http_up=%v, proc_up=%v, halt_err=%v, os_err=%v)", httpStillUp, procStillUp, haltErr, osStopErr)
		return osStopErr
	}

	if wasActive {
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
	_, baseURL := m.snapshot()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/do/mudrun/status", nil)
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
		return mudrunStatusResp{}, fmt.Errorf("mudrun status 파싱 실패: %w", err)
	}
	return st, nil
}

func (m *MudfishController) fetchConfProgress(ctx context.Context) (mudfishConfProgressResp, error) {
	_, baseURL := m.snapshot()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/do/getconfprogress", nil)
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
	_, baseURL := m.snapshot()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, strings.NewReader(""))
	if err != nil {
		return mudfishActionResp{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	if path == "/do/mudrun/halt" {
		req.Header.Set("X-Mudfish-Launcher", "1")
	}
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

func isValidAPIServerHost(host string) bool {
	if host == "" {
		return false
	}
	return !strings.ContainsAny(host, "/\\?# \t\r\n")
}

// performAutologin mirrors Mudfish's signin.html autologin flow:
//  1. POST https://{api_server}/signin_ng_v3 (multipart FormData)
//  2. POST <baseURL>/do/auth (JSON, X-Mudfish-Launcher: 1)
//
// Secrets (token_v3, jwt) are never logged.
func (m *MudfishController) performAutologin(ctx context.Context, st mudrunStatusResp) error {
	_, baseURL := m.snapshot()

	signinURL := m.autologinURLOverride
	if signinURL == "" {
		apiServer := strings.TrimSpace(st.APIServer)
		if apiServer == "" {
			apiServer = defaultMudfishAPIServer
		}
		if !isValidAPIServerHost(apiServer) {
			return fmt.Errorf("유효하지 않은 api_server 값")
		}
		signinURL = "https://" + apiServer + "/signin_ng_v3"
	}

	var formBuf bytes.Buffer
	mw := multipart.NewWriter(&formBuf)
	for _, kv := range []struct{ k, v string }{
		{"autologin", "ON"},
		{"username", st.Username},
		{"password", st.TokenV3},
		{"item_conf_mode", st.ItemConfMode},
		{"version", st.Version},
	} {
		if err := mw.WriteField(kv.k, kv.v); err != nil {
			return fmt.Errorf("autologin 요청 구성 실패: %w", err)
		}
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf("autologin 요청 마감 실패: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, signinURL, &formBuf)
	if err != nil {
		return fmt.Errorf("autologin 요청 생성 실패: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	httpClient := m.autologinClient
	if httpClient == nil {
		httpClient = m.client
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("signin_ng_v3 통신 실패: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return fmt.Errorf("signin_ng_v3 응답 읽기 실패: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return errAutologinCaptcha
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("signin_ng_v3 HTTP 오류 (status=%d)", resp.StatusCode)
	}

	var sr mudfishSigninResp
	if err := json.Unmarshal(body, &sr); err != nil {
		return fmt.Errorf("signin_ng_v3 응답 파싱 실패: %w", err)
	}
	if sr.Status == http.StatusUnauthorized {
		return errAutologinCaptcha
	}
	if sr.Status != http.StatusOK {
		return fmt.Errorf("signin_ng_v3 인증 실패 (status=%d, msg=%s)", sr.Status, sr.Msg)
	}

	authPayload, err := json.Marshal(mudfishAuthReq{
		Username:    st.Username,
		Password:    st.TokenV3,
		RememberMe:  true,
		TokenV3:     sr.TokenV3,
		JWT:         sr.JWT,
		ExpertMode:  sr.ExpertMode,
		Lang:        sr.Lang,
		AliasEnable: sr.AliasEnable,
	})
	if err != nil {
		return fmt.Errorf("/do/auth 요청 직렬화 실패: %w", err)
	}

	authReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL+"/do/auth", bytes.NewReader(authPayload))
	if err != nil {
		return fmt.Errorf("/do/auth 요청 생성 실패: %w", err)
	}
	authReq.Header.Set("Content-Type", "application/json")
	authReq.Header.Set("X-Mudfish-Launcher", "1")

	authResp, err := m.client.Do(authReq)
	if err != nil {
		return fmt.Errorf("/do/auth 통신 실패: %w", err)
	}
	defer authResp.Body.Close()

	authBody, err := io.ReadAll(io.LimitReader(authResp.Body, 64*1024))
	if err != nil {
		return fmt.Errorf("/do/auth 응답 읽기 실패: %w", err)
	}
	if authResp.StatusCode != http.StatusOK {
		return fmt.Errorf("/do/auth HTTP 오류 (status=%d)", authResp.StatusCode)
	}

	var out mudfishActionResp
	if err := json.Unmarshal(authBody, &out); err != nil {
		return fmt.Errorf("/do/auth 응답 파싱 실패: %w", err)
	}
	if out.Status != http.StatusOK {
		return fmt.Errorf("/do/auth 적용 실패 (status=%d, msg=%s)", out.Status, out.Msg)
	}
	return nil
}

func (m *MudfishController) tryAutologinOnce(ctx context.Context, st mudrunStatusResp, attempted *bool) bool {
	if *attempted || st.IsSignedIn || !st.Autologin || st.Username == "" || st.TokenV3 == "" {
		return false
	}
	*attempted = true
	log.Printf("[VPN] 저장된 로그인 유지 토큰으로 자동 로그인 시도 중...")
	if err := m.performAutologin(ctx, st); err != nil {
		if errors.Is(err, errAutologinCaptcha) {
			log.Printf("[VPN] %v — https://mudfish.net/signin_captcha 에서 인증 후 직접 로그인해 주세요.", err)
		} else {
			log.Printf("[VPN] 자동 로그인 실패 (수동 로그인 대기로 전환): %v", err)
		}
		return false
	}
	log.Printf("[VPN] 미꾸라지 자동 로그인 요청 완료.")
	return true
}

func (m *MudfishController) ensureDaemonAndSignIn(ctx context.Context, timeout time.Duration) (mudrunStatusResp, error) {
	_, baseURL := m.snapshot()
	m.mu.Lock()
	isProcRunningFn := m.isProcessRunningFn
	m.mu.Unlock()

	deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	autologinAttempted := false

	// 1. Check if Mudfish local HTTP daemon is already running.
	initCtx, initCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
	st, err := m.fetchStatus(initCtx)
	initCancel()
	if err == nil {
		if st.IsSignedIn {
			return st, nil
		}
		if m.tryAutologinOnce(deadlineCtx, st, &autologinAttempted) {
			postCtx, postCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
			cur, cErr := m.fetchStatus(postCtx)
			postCancel()
			if cErr == nil && cur.IsSignedIn {
				return cur, nil
			}
		} else {
			log.Printf("[VPN] 미꾸라지 런처 실행 중이나 로그인이 필요합니다 → %s 에서 '로그인 유지' 체크 후 로그인해주세요 (대기 중...)", baseURL)
		}
	} else if isProcRunningFn != nil && isProcRunningFn() {
		log.Printf("[VPN] 미꾸라지 프로세스가 이미 실행/시작 중입니다. 응답을 대기합니다...")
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
		pollCtx, pollCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
		st, err := m.fetchStatus(pollCtx)
		pollCancel()
		if err == nil {
			if st.IsSignedIn {
				return st, nil
			}
			if m.tryAutologinOnce(deadlineCtx, st, &autologinAttempted) {
				postCtx, postCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
				cur, cErr := m.fetchStatus(postCtx)
				postCancel()
				if cErr == nil && cur.IsSignedIn {
					return cur, nil
				}
			}
			if !warnedSignIn {
				log.Printf("[VPN] 미꾸라지 로그인 대기 중... (%s 에서 '로그인 유지'로 로그인하면 다음부터 자동 연결됩니다)", baseURL)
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
				return mudrunStatusResp{}, fmt.Errorf("미꾸라지 런처(%s) 응답 시간 초과 (%s): %w", baseURL, timeout, lastErr)
			}
			return mudrunStatusResp{}, fmt.Errorf("미꾸라지 런처(%s) 응답 시간 초과 (%s)", baseURL, timeout)
		case <-ticker.C:
		}
	}
}

// Connect starts the Mudfish VPN core via local HTTP API (/do/mudfish/start)
// and waits until core_running && core_ready && client_ready (and JP IP in full mode).
func (m *MudfishController) Connect(ctx context.Context) error {
	cfg, baseURL := m.snapshot()
	if m.dryRun {
		log.Printf("[DRY-RUN][VPN] 미꾸라지 ON 요청 (모드: %s, API: %s/do/mudfish/start)", cfg.VPNMode, baseURL)
		m.mu.Lock()
		m.running = true
		m.mu.Unlock()
		return nil
	}

	timeout := time.Duration(cfg.ConnectTimeoutSec) * time.Second
	st, err := m.ensureDaemonAndSignIn(ctx, timeout)
	if err != nil {
		return err
	}

	alreadyReady := st.CoreRunning && st.CoreReady && st.ClientReady && !st.ShowConfProgress && m.tunnelReadyFn()
	if alreadyReady {
		progCtx, progCancel := context.WithTimeout(ctx, mudfishPollTimeout)
		prog, pErr := m.fetchConfProgress(progCtx)
		progCancel()
		if pErr == nil && (prog.Total == 0 || prog.Count >= prog.Total) {
			log.Printf("[VPN] 미꾸라지 VPN 코어가 이미 100%% 연결되어 있습니다.")
		} else {
			alreadyReady = false
		}
	}

	if !alreadyReady {
		if !st.CoreRunning {
			log.Printf("[VPN] 미꾸라지 VPN 연결 시작 중... (POST /do/mudfish/start)")
			startCtx, startCancel := context.WithTimeout(ctx, mudfishActionTimeout)
			res, err := m.postAction(startCtx, "/do/mudfish/start")
			startCancel()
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
			pollCtx, pollCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
			cur, err := m.fetchStatus(pollCtx)
			pollCancel()
			if err == nil && cur.CoreRunning && cur.CoreReady && cur.ClientReady {
				if coreReadySince.IsZero() {
					coreReadySince = time.Now()
				}
				progCtx, progCancel := context.WithTimeout(deadlineCtx, mudfishPollTimeout)
				prog, pErr := m.fetchConfProgress(progCtx)
				progCancel()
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

		// Brief settle buffer so OS utun/routes/WFP are fully active before GFN opens.
		select {
		case <-time.After(1 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	if cfg.VPNMode == "full" {
		log.Printf("[VPN] Full VPN 모드: 공인 IP 국가(%s) 확인 중...", cfg.TargetCountry)
		info, err := waitForCountry(ctx, cfg.TargetCountry, timeout)
		if err != nil {
			return fmt.Errorf("일본 IP 전환 확인 실패: %w (미꾸라지 웹 UI에서 Full VPN 모드가 %s 노드로 저장되어 있는지 확인하세요)", err, cfg.TargetCountry)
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
	_, baseURL := m.snapshot()
	m.mu.Lock()
	wasRunning := m.running
	m.running = false
	m.mu.Unlock()

	if m.dryRun {
		if wasRunning {
			log.Printf("[DRY-RUN][VPN] 미꾸라지 OFF 요청 (API: %s/do/mudfish/stop)", baseURL)
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), mudfishActionTimeout)
	defer cancel()

	stCtx, stCancel := context.WithTimeout(ctx, mudfishPollTimeout)
	st, err := m.fetchStatus(stCtx)
	stCancel()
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
		chkCtx, chkCancel := context.WithTimeout(ctx, mudfishPollTimeout)
		cur, err := m.fetchStatus(chkCtx)
		chkCancel()
		if err != nil || !cur.CoreRunning {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	log.Printf("[VPN] 미꾸라지 OFF 완료! (한국 직결 전환)")
	return nil
}
