package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
)

type Config struct {
	VPNMode               string   `json:"vpn_mode"`
	MudfishUsername       string   `json:"mudfish_username"`
	MudfishPassword       string   `json:"mudfish_password"`
	MudfishBinaryPath     string   `json:"mudfish_binary_path,omitempty"`
	MudfishPort           int      `json:"mudfish_port"`
	MudfishExtraArgs      []string `json:"mudfish_extra_args,omitempty"`
	GFNLogPath            string   `json:"gfn_log_path,omitempty"`
	GFNAppPath            string   `json:"gfn_app_path,omitempty"`
	TargetCountry         string   `json:"target_country"`
	ConnectTimeoutSec     int      `json:"connect_timeout_sec"`
	ItemReadyWaitSec      int      `json:"item_ready_wait_sec"`
	DisconnectDelaySec    int      `json:"disconnect_delay_sec"`
	ReconnectOnSessionEnd bool     `json:"reconnect_on_session_end"`
	ReconnectDelaySec     int      `json:"reconnect_delay_sec"`
	LaunchGFN             bool     `json:"launch_gfn"`
	WatchPollIntervalMs   int      `json:"watch_poll_interval_ms"`
}

func defaultConfig() Config {
	return Config{
		VPNMode:               "item",
		MudfishPort:           8282,
		TargetCountry:         "JP",
		ConnectTimeoutSec:     60,
		ItemReadyWaitSec:      6,
		DisconnectDelaySec:    2,
		ReconnectOnSessionEnd: true,
		ReconnectDelaySec:     3,
		LaunchGFN:             true,
		WatchPollIntervalMs:   200,
	}
}

// resolveRealUserHome returns the invoking non-root user's home directory when run under sudo on macOS/Linux.
func resolveRealUserHome() (string, string) {
	if runtime.GOOS != "windows" {
		if sudoUser := strings.TrimSpace(os.Getenv("SUDO_USER")); sudoUser != "" && sudoUser != "root" {
			if u, err := user.Lookup(sudoUser); err == nil && u.HomeDir != "" {
				return u.HomeDir, sudoUser
			}
		}
	}
	home, _ := os.UserHomeDir()
	return home, ""
}

func defaultConfigPath() string {
	exe, err := os.Executable()
	if err == nil {
		localCfg := filepath.Join(filepath.Dir(exe), "config.json")
		if _, statErr := os.Stat(localCfg); statErr == nil {
			return localCfg
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		cwdCfg := filepath.Join(cwd, "config.json")
		if _, statErr := os.Stat(cwdCfg); statErr == nil {
			return cwdCfg
		}
	}
	home, _ := resolveRealUserHome()
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "gfn-auto-vpn", "config.json")
		}
	}
	return filepath.Join(home, ".config", "gfn-auto-vpn", "config.json")
}

func defaultGFNLogPath() string {
	home, _ := resolveRealUserHome()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "NVIDIA", "GeForceNOW", "console.log")
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(localAppData, "NVIDIA Corporation", "GeForceNOW", "console.log")
	default:
		// Steam Deck / Linux official Flatpak path first
		flatpakPath := filepath.Join(home, ".var", "app", "com.nvidia.geforcenow", ".local", "state", "NVIDIA", "GeForceNOW", "console.log")
		if _, err := os.Stat(filepath.Dir(flatpakPath)); err == nil {
			return flatpakPath
		}
		// Fallback non-Flatpak Linux path
		nativePath := filepath.Join(home, ".local", "state", "NVIDIA", "GeForceNOW", "console.log")
		if _, err := os.Stat(filepath.Dir(nativePath)); err == nil {
			return nativePath
		}
		return flatpakPath
	}
}

func loadConfig(path string) (Config, error) {
	cfg := defaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("config.json 파싱 실패: %w", err)
	}

	applyConfigDefaults(&cfg)
	return cfg, nil
}

func applyConfigDefaults(cfg *Config) {
	if envUser := os.Getenv("MUDFISH_USER"); envUser != "" {
		cfg.MudfishUsername = envUser
	}
	if envPass := os.Getenv("MUDFISH_PASS"); envPass != "" {
		cfg.MudfishPassword = envPass
	}
	cfg.VPNMode = strings.ToLower(strings.TrimSpace(cfg.VPNMode))
	if cfg.VPNMode != "full" && cfg.VPNMode != "item" {
		cfg.VPNMode = "item"
	}
	if cfg.MudfishPort <= 0 {
		cfg.MudfishPort = 8282
	}
	if cfg.TargetCountry == "" {
		cfg.TargetCountry = "JP"
	}
	cfg.TargetCountry = strings.ToUpper(strings.TrimSpace(cfg.TargetCountry))
	if cfg.ConnectTimeoutSec <= 0 {
		cfg.ConnectTimeoutSec = 60
	}
	if cfg.ItemReadyWaitSec < 0 {
		cfg.ItemReadyWaitSec = 0
	}
	if cfg.DisconnectDelaySec < 0 {
		cfg.DisconnectDelaySec = 0
	}
	if cfg.ReconnectDelaySec < 0 {
		cfg.ReconnectDelaySec = 0
	}
	if cfg.WatchPollIntervalMs <= 0 {
		cfg.WatchPollIntervalMs = 200
	}
	if cfg.GFNLogPath == "" {
		cfg.GFNLogPath = defaultGFNLogPath()
	} else {
		cfg.GFNLogPath = expandHomePath(cfg.GFNLogPath)
	}
	if cfg.MudfishBinaryPath != "" {
		cfg.MudfishBinaryPath = expandHomePath(cfg.MudfishBinaryPath)
	}
	if cfg.GFNAppPath != "" {
		cfg.GFNAppPath = expandHomePath(cfg.GFNAppPath)
	}
}

func expandHomePath(p string) string {
	if strings.HasPrefix(p, "~/") || p == "~" {
		home, _ := resolveRealUserHome()
		if home != "" {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func saveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func runInteractiveInit(path string) error {
	reader := bufio.NewReader(os.Stdin)
	cfg := defaultConfig()

	fmt.Println("=== gfn-auto-vpn 초기 설정 ===")
	fmt.Printf("설정 파일 저장 위치: %s\n\n", path)

	fmt.Print("미꾸라지(Mudfish) 아이디 [비워두면 미꾸라지 앱 저장 로그인 사용]: ")
	id, _ := reader.ReadString('\n')
	cfg.MudfishUsername = strings.TrimSpace(id)

	if cfg.MudfishUsername != "" {
		fmt.Print("미꾸라지(Mudfish) 비밀번호: ")
		pw, _ := reader.ReadString('\n')
		cfg.MudfishPassword = strings.TrimSpace(pw)
	}

	fmt.Printf("VPN 모드 선택 (item: 지포스나우 아이템 [기본] / full: Full VPN) [%s]: ", cfg.VPNMode)
	mode, _ := reader.ReadString('\n')
	if s := strings.ToLower(strings.TrimSpace(mode)); s == "item" || s == "full" {
		cfg.VPNMode = s
	}

	if cfg.VPNMode == "full" {
		fmt.Printf("목표 국가 코드 [기본: %s]: ", cfg.TargetCountry)
		cc, _ := reader.ReadString('\n')
		if s := strings.TrimSpace(cc); s != "" {
			cfg.TargetCountry = strings.ToUpper(s)
		}
	}

	fmt.Print("게임 종료 후 로비 복귀 시 VPN 자동 재연결? (Y/n) [기본: Y]: ")
	reconn, _ := reader.ReadString('\n')
	reconn = strings.ToLower(strings.TrimSpace(reconn))
	if reconn == "n" || reconn == "no" {
		cfg.ReconnectOnSessionEnd = false
	}

	detectedMudfish := detectMudfishBinary()
	if detectedMudfish != "" {
		fmt.Printf("감지된 미꾸라지 경로: %s\n", detectedMudfish)
	} else {
		fmt.Println("미꾸라지 실행 파일을 자동 감지하지 못했습니다. (설치 후 config.json의 mudfish_binary_path에 직접 입력 가능)")
	}
	fmt.Printf("감지된 GFN 로그 경로: %s\n", defaultGFNLogPath())

	if err := saveConfig(path, cfg); err != nil {
		return fmt.Errorf("설정 저장 실패: %w", err)
	}
	fmt.Printf("\n설정이 저장되었습니다: %s (권한 0600)\n", path)
	if cfg.VPNMode == "item" {
		fmt.Println("※ 미리 미꾸라지 웹 UI(http://127.0.0.1:8282)에서 'GeForce NOW' 아이템을 추가하고 일본 중계 서버로 저장해 두세요. (Full VPN OFF)")
	} else {
		fmt.Println("※ 미리 미꾸라지 웹 UI(http://127.0.0.1:8282)에서 '설정 → 프로그램 → Full VPN 모드'를 일본 중계 서버로 저장해 두세요.")
	}
	return nil
}
