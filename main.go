package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

type AppState int

const (
	StateLobby AppState = iota
	StateStreaming
)

func init() {
	// Native GUI toolkits (macOS Cocoa / Windows WebView2) require the main OS thread.
	runtime.LockOSThread()
}

func main() {
	log.SetFlags(log.Ltime)
	cleanupOldSelfUpdateBinary()

	configPathFlag := flag.String("config", "", "config.json 경로 (기본값: 자동 탐색)")
	versionFlag := flag.Bool("version", false, "현재 앱 버전 출력 후 종료")
	initFlag := flag.Bool("init", false, "대화형 초기 설정(config.json 생성)")
	cliFlag := flag.Bool("cli", false, "UI 없이 터미널에서 바로 자동화 실행 (스팀덱 게이밍 모드 등)")
	browserFlag := flag.Bool("browser", false, "네이티브 창 대신 기본 웹 브라우저에서 UI 열기")
	portFlag := flag.Int("port", 18282, "UI 웹 대시보드 포트 (기본: 18282)")
	noOpenFlag := flag.Bool("no-open", false, "네이티브 창/브라우저를 자동으로 열지 않고 서버만 실행")
	autoStartFlag := flag.Bool("autostart", false, "UI 실행과 동시에 자동화도 바로 시작")
	dryRunFlag := flag.Bool("dry-run", false, "미꾸라지를 실제로 제어하지 않고 로그 감지만 테스트")
	watchOnlyFlag := flag.Bool("watch-only", false, "GeForce NOW 앱을 자동 실행하지 않고 로그만 감시")
	checkIPFlag := flag.Bool("check-ip", false, "현재 공인 IP와 국가 코드만 확인하고 종료")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("gfn-auto-vpn %s (%s/%s)\n", AppVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	if *checkIPFlag {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		info, err := fetchPublicIPInfo(ctx)
		if err != nil {
			log.Fatalf("IP 확인 실패: %v", err)
		}
		fmt.Printf("현재 IP: %s | 국가: %s\n", info.IP, info.Country)
		return
	}

	cfgPath := *configPathFlag
	if cfgPath == "" {
		cfgPath = defaultConfigPath()
	}

	if *initFlag {
		if err := runInteractiveInit(cfgPath); err != nil {
			log.Fatalf("초기 설정 실패: %v", err)
		}
		return
	}

	configExists := true
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			configExists = false
			cfg = defaultConfig()
			applyConfigDefaults(&cfg)
		} else {
			log.Fatalf("설정 파일(%s)을 읽을 수 없습니다: %v\n먼저 './gfn-auto-vpn -init' 으로 설정을 생성하세요.", cfgPath, err)
		}
	}

	if *watchOnlyFlag {
		cfg.LaunchGFN = false
	}

	engine := NewAutomationEngine(cfgPath, cfg, configExists, *dryRunFlag)

	writers := []io.Writer{os.Stderr, engine.LogWriter()}
	if logFile := setupLogFile(cfgPath); logFile != nil {
		defer logFile.Close()
		writers = append(writers, logFile)
	}
	log.SetOutput(bestEffortMultiWriter(writers...))

	if !configExists {
		log.Printf("[안내] config.json이 아직 없어 기본 설정(vpn_mode=item, 127.0.0.1:8282)으로 시작합니다.")
	}

	// Headless CLI mode (-cli): immediately run automation in terminal and exit when GFN closes.
	if *cliFlag {
		ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stopSignals()
		if err := engine.runAutomationLoop(ctx, cfg); err != nil {
			log.Fatalf("[오류] %v", err)
		}
		return
	}

	// Default UI mode: start embedded local companion dashboard.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	engine.StartBackgroundPoller(ctx)
	defer engine.Shutdown()

	ln, url, err := listenLoopback(*portFlag)
	if err != nil {
		log.Fatalf("[오류] UI 서버 시작 실패: %v", err)
	}

	uiServer := NewUIServer(engine, stopSignals)
	httpSrv := &http.Server{
		Handler:     uiServer.Handler(),
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[오류] HTTP 서버 오류: %v", err)
		}
	}()

	log.Printf("=== gfn-auto-vpn %s UI 시작 (%s/%s) ===", AppVersion, runtime.GOOS, runtime.GOARCH)
	log.Printf("[UI] 대시보드 주소: %s", url)

	if *autoStartFlag {
		if err := engine.StartAutomation(); err != nil {
			log.Printf("[오류] 자동화 시작 실패: %v", err)
		}
	}

	// Fetch initial public IP and check latest Mudfish release in background (non-blocking)
	go func() {
		ipCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _ = engine.RefreshPublicIP(ipCtx)
	}()
	go func() {
		upCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _ = engine.CheckMudfishUpdate(upCtx)
	}()
	go func() {
		appUpCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _ = engine.CheckAppUpdate(appUpCtx)
	}()

	if *noOpenFlag {
		<-ctx.Done()
	} else if *browserFlag {
		if err := openBrowserURL(url); err != nil {
			log.Printf("[UI] 브라우저 자동 열기 실패 (%v) → 직접 접속하세요: %s", err, url)
		}
		<-ctx.Done()
	} else {
		// Launch true native OS desktop window on main OS thread (fixed widescreen launcher size).
		if err := runNativeWindow(ctx, "GFN Auto VPN", url, 960, 560); err != nil {
			log.Printf("[오류] 네이티브 창 실행 오류: %v", err)
		}
		stopSignals()
	}

	log.Printf("[종료] 앱을 안전하게 종료합니다...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func setupLogFile(cfgPath string) *os.File {
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(dir, "gfn-auto-vpn.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil
	}
	return f
}

// bestEffortMultiWriter writes to every writer even if an earlier writer fails
// (for example, os.Stderr returns ERROR_INVALID_HANDLE in -H=windowsgui builds).
type multiBestEffortWriter struct {
	writers []io.Writer
}

func bestEffortMultiWriter(writers ...io.Writer) io.Writer {
	cp := make([]io.Writer, 0, len(writers))
	for _, w := range writers {
		if w != nil {
			cp = append(cp, w)
		}
	}
	return &multiBestEffortWriter{writers: cp}
}

func (m *multiBestEffortWriter) Write(p []byte) (int, error) {
	for _, w := range m.writers {
		_, _ = w.Write(p)
	}
	return len(p), nil
}

func logPostDisconnectIP(parentCtx context.Context, vpnMode string, dryRun bool) {
	if dryRun || vpnMode != "full" {
		return
	}
	time.Sleep(1500 * time.Millisecond)
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()
	if info, err := fetchPublicIPInfo(ctx); err == nil {
		log.Printf("[확인] 직결 전환 확인됨: 현재 국가=%s, IP=%s", info.Country, info.IP)
	}
}
