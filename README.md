# gfn-auto-vpn (GeForce NOW 일본 계정 미꾸라지 자동 ON/OFF 런처)

**macOS · Windows · Steam Deck(SteamOS)** 3개 기기에서 지포스나우(GeForce NOW) **설치형 네이티브 앱**을 그대로 쓰면서 미꾸라지(Mudfish) VPN을 자동으로 켜고 끄는 크로스플랫폼 런처입니다.

## 동작 방식

1. 미꾸라지 로컬 API(`http://127.0.0.1:8282/do/mudrun/status`, `/do/mudfish/start`, `/do/mudfish/stop`)를 직접 호출해 VPN 코어만 깔끔하게 켜고 끕니다.
   * **macOS/Windows에서 `sudo`나 관리자 권한 없이 일반 실행 가능!** (미꾸라지 앱 자체만 켜져 있거나 자동 실행되면 됩니다.)
   * **`"vpn_mode": "item"` (기본값, 추천):** Full VPN 없이 미꾸라지 **GeForce NOW 일반 아이템(또는 커스텀 아이템)**만 사용합니다. `core_running && core_ready && client_ready`가 되는 정확한 순간 GFN을 실행합니다.
   * **`"vpn_mode": "full"`:** Full VPN 모드 사용 시 공인 IP가 `JP`로 바뀔 때까지 추가 확인 후 GFN을 실행합니다.
2. 준비가 끝나면 해당 OS의 **GeForce NOW 네이티브 앱을 자동 실행**합니다.
3. GFN의 `console.log`를 실시간 감시(로그 로테이션 자동 대응)하다가 **스트리밍 시작(`Advancing to state: Streaming`)**이 감지되면 2초 뒤 **`POST /do/mudfish/stop`으로 미꾸라지 VPN만 자동 해제(한국 직결 전환)**합니다.
4. 게임을 끄고 **로비로 복귀(`Advancing to state: Done` / `TerminalError`)**하면 3초 뒤 GFN 앱이 계속 켜져 있는지 확인한 뒤 **`POST /do/mudfish/start`로 일본 VPN을 자동 재연결**합니다.
5. **GeForce NOW 앱을 완전히 종료**(또는 `Ctrl+C`)하면 **미꾸라지 VPN 연결을 무조건 해제**하여 트래픽 낭비를 막습니다.

---

## 1. 최초 1회 공통 준비 (미꾸라지)

1. 미꾸라지 앱을 실행하고 웹 UI(`http://127.0.0.1:8282`)에서 **로그인 유지(Remember Me)**를 체크하고 로그인합니다.
2. **아이템 모드(기본 추천, Full VPN OFF):** **아이템 → 아이템 구매/추가**에서 **GeForce NOW** 아이템을 장착하고 중계 서버를 **일본(JP)**으로 저장합니다.
   * *(만약 아이템 모드에서 지역 검증이 간혹 튕기면 `config.json`에서 `"vpn_mode": "full"`로 바꾸고 미꾸라지 `설정 → 프로그램 → Full VPN 모드`를 일본 노드로 켜시면 됩니다.)*
   * 이 설정은 미꾸라지 계정에 저장되므로 맥·윈도우·스팀덱 모두에 자동 적용됩니다.

---

## 2. OS별 실행 방법

### macOS (Apple Silicon / Intel 공용 `.dmg` · `.app`)
* 릴리즈에서 **`GFN-Auto-VPN-v<버전>-macos-universal.dmg`**를 다운로드해 연 뒤 **`GFN Auto VPN.app`을 `Applications` 폴더로 드래그**해서 설치합니다.
* 로컬 빌드 시에도 `dist/GFN Auto VPN.app`과 `dist/GFN-Auto-VPN-v<버전>-macos-universal.dmg`가 함께 생성됩니다. 실행하면 **네이티브 macOS 앱 창(Cocoa + WKWebView)**으로 바로 열립니다! (`sudo` 불필요, 브라우저 탭 안 열림)
* 터미널에서 실행할 수도 있습니다:
  ```bash
  open "/Users/ysj7705/.gemini/antigravity/scratch/gfn-auto-vpn/dist/GFN Auto VPN.app"
  ```
* UI 없이 터미널에서만 바로 실행하려면 `-cli` 옵션을 붙입니다:
  ```bash
  ./dist/gfn-auto-vpn-macos-arm64 -cli
  ```
* 실행 로그는 UI, 터미널, `~/.config/gfn-auto-vpn/gfn-auto-vpn.log`에 동시에 기록됩니다.

### Windows (네이티브 GUI 인스톨러 `setup.exe`)
* 릴리즈에서 **`GFN-Auto-VPN-v<버전>-windows-amd64-setup.exe`**(Inno Setup 인스톨러)를 다운로드해 실행하면 간편하게 설치할 수 있습니다.
  * **기본 사용자별 설치(`%LOCALAPPDATA%\Programs\GFN Auto VPN`)**로 진행되어 **관리자 권한(UAC) 없이** 설치할 수 있으며(원하면 모든 사용자용 설치 선택 가능), **시작 메뉴 / 바탕화면 바로가기** 및 **제어판(Windows 설정) 앱 제거**를 지원합니다.
  * 실행하면 검은 콘솔 창 없이 **Windows 네이티브 창(WebView2, 다크 타이틀바 · Per-Monitor DPI · 번개 앱 아이콘)**으로 바로 열립니다. (Windows 10/11 기본 내장 WebView2 사용)
* 앱 자체는 일반 권한으로 실행되며, 미꾸라지가 꺼져 있을 때만 UAC로 미꾸라지(`mudrun.exe`)를 실행합니다.
* Windows에서 직접 빌드하려면 **Inno Setup 6 (`ISCC.exe`)**을 설치한 뒤 PowerShell에서 `.\build.ps1`을 실행하면 `dist\GFN-Auto-VPN-v<버전>-windows-amd64-setup.exe`가 생성됩니다.
  * 인스톨러 패키징 없이 실행 파일만 빌드하려면 `.\build.ps1 -SkipInstaller`, 프론트엔드 빌드를 건너뛰려면 `-SkipFrontend`, 버전을 직접 지정하려면 `-Version <버전>` 옵션을 사용할 수 있습니다.
* 설정 파일과 실행 로그는 `%APPDATA%\gfn-auto-vpn\`에 저장되어 업그레이드 시에도 유지되며, WebView2 캐시는 `%LOCALAPPDATA%\gfn-auto-vpn\WebView2\`에 분리 저장됩니다.

### 자동 버전 확인 및 업데이트
* **GFN Auto VPN 앱 업데이트**: 상단 헤더에서 현재 앱 버전과 GitHub 최신 릴리즈를 자동 비교하며, 새 버전이 있으면 **원클릭 다운로드 → 자동 교체 및 재시작**을 지원합니다.
  * Windows에서는 최신 인스톨러(`GFN-Auto-VPN-v<버전>-windows-amd64-setup.exe`)를 내려받아 기존 설치 경로에 자동으로 업그레이드한 뒤 앱을 다시 실행합니다.
* **미꾸라지 VPN 업데이트**: 미꾸라지 행에서 현재 설치 버전과 공식 릴리즈(`mudfish.net/releases/`) 최신 버전을 자동 비교하며, 새 버전이 있거나 미설치 상태일 때 **원클릭 다운로드 및 설치 프로그램 실행**을 지원합니다.

### Steam Deck (SteamOS)
1. **데스크탑 모드**에서 공식 GeForce NOW 앱(`com.nvidia.geforcenow` Flatpak)과 미꾸라지 Linux 버전(`/opt/mudfish/<버전>/bin/mudrun-headless`)을 설치합니다.
2. `dist/gfn-auto-vpn-steamdeck-linux-amd64`를 `/home/deck/gfn-auto-vpn/`에 복사하고 실행 권한을 부여합니다:
   ```bash
   chmod +x /home/deck/gfn-auto-vpn/gfn-auto-vpn-steamdeck-linux-amd64
   ```
   *(데스크탑 모드에서 실행 시 Chrome/Chromium/Edge가 있으면 주소창 없는 독립 앱 창(`--app`)으로 열립니다.)*
3. **게이밍 모드에서 비밀번호 입력 없이 원클릭 실행하려면 (`sudoers`에 `mudrun-headless` 1줄 등록):**
   ```bash
   echo 'deck ALL=(root) NOPASSWD: /opt/mudfish/*/bin/mudrun-headless' | sudo tee /etc/sudoers.d/mudfish-headless
   sudo chmod 440 /etc/sudoers.d/mudfish-headless
   ```
4. Steam 데스크탑 모드에서 **비-Steam 게임 추가**로 `/home/deck/gfn-auto-vpn/gfn-auto-vpn-steamdeck-linux-amd64`를 등록하고, 게이밍 모드에서 UI 없이 바로 자동 실행하고 싶으면 시작 옵션에 `-cli`를 넣어두면 됩니다.

---

## 4. 유용한 CLI 옵션 및 `config.json` 설정

* 기본 실행 : 네이티브 앱 창으로 실행 (macOS WKWebView / Windows WebView2 / Linux 독립 앱 창)
* `-browser` : 네이티브 창 대신 기본 웹 브라우저 탭으로 열기
* `-autostart` : 앱 창을 열면서 동시에 자동화도 바로 시작
* `-cli` : UI 없이 터미널에서 바로 자동화 실행 (스팀덱 게이밍 모드 추천)
* `-port <포트>` : 내부 대시보드 포트 지정 (기본 `18282`)
* `-no-open` : 창을 열지 않고 백그라운드 서버만 실행
* `-init` : 터미널에서 대화형으로 `config.json` 생성
* `-config <경로>` : 특정 `config.json` 지정
* `-dry-run` : 미꾸라지를 실제로 켜고 끄지 않고 GFN 로그 감지 타이밍만 테스트
* `-watch-only` : GFN 앱을 자동 실행하지 않고, 이미 켜져 있거나 직접 켠 GFN 앱만 감시
* `-version` : 현재 앱 버전 출력 후 종료
* `-check-ip` : 현재 공인 IP와 국가 코드 확인

`config.json` 주요 옵션:
* `disconnect_delay_sec` (기본 `2`): 스트리밍 시작 감지 후 몇 초 뒤에 미꾸라지를 끌지 설정
* `reconnect_on_session_end` (기본 `true`): 게임 종료 후 로비 복귀 시 일본 VPN 자동 재연결 여부
* `reconnect_delay_sec` (기본 `3`): 로비 복귀 후 몇 초 기다렸다가 GFN 앱이 살아있으면 재연결할지 설정 (바로 GFN을 끄는 경우 불필요한 재연결 방지)
* `mudfish_binary_path` / `gfn_log_path` / `gfn_app_path`: 비워두면 OS별 기본 경로 자동 탐지

---

## 5. 로드맵 (Roadmap)

* [x] macOS 네이티브 앱 (`Cocoa + WKWebView`, Universal `arm64 + amd64`)
* [x] Windows 네이티브 GUI 실행 파일 (`WebView2`)
* [x] Windows 인스톨러 (Inno Setup `setup.exe`, 시작 메뉴/바탕화면 바로가기 · 앱 내 자동 업그레이드)
* [x] Steam Deck / Linux 실행 파일 및 CLI 모드 (`-cli`)
* [x] GitHub Actions CI 및 태그(`v*`) 기반 자동 릴리즈 빌드 (macOS `.dmg` · Windows `setup.exe`)
* [ ] **Steam Deck Decky Loader 플러그인 제작:**
  * SteamOS 게이밍 모드 Quick Access Menu(QAM)에서 **GeForce NOW + 미꾸라지 VPN 자동 ON/OFF**를 데스크탑 모드 전환 없이 바로 제어
  * 실시간 미꾸라지 라우팅 진행률·연결 상태 표시 및 `config.json` 설정 UI 통합
  * `gfn-auto-vpn`의 로컬 HTTP/SSE 백엔드(`127.0.0.1:18282`) 및 `console.log` 상태 감지 로직을 Decky 백엔드(Python 또는 사이드카 바이너리)와 연동
