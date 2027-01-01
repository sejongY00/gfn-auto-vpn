import * as React from "react";
import {
  Play,
  Square,
  Menu,
  Settings,
  Shield,
  Power,
  Trash2,
  Download,
  RefreshCw,
  X,
  Minus,
  ChevronRight,
  AlertCircle,
} from "lucide-react";
import { SettingsDialog } from "@/components/SettingsDialog";
import { MudfishDialog } from "@/components/MudfishDialog";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import type { Config, DashboardSnapshot } from "@/types";
import heroEcosystem from "@/assets/gfn-hero-ecosystem.jpg";
import hero50Series from "@/assets/gfn-hero-50series.jpg";

declare global {
  interface Window {
    __gfnWindowDrag?: () => Promise<void>;
    __gfnWindowMinimize?: () => Promise<void>;
    __gfnWindowClose?: () => Promise<void>;
    __gfnWindowConfirmClose?: () => Promise<void>;
    __gfnQuitPromptAck?: () => Promise<void>;
    __gfnRequestQuitPrompt?: () => void;
  }
}

const HERO_SLIDES = [
  {
    id: "ecosystem",
    src: heroEcosystem,
    badge: "RTX CLOUD",
    title: "GeForce NOW 클라우드",
    subtitle: "일본 VPN 자동 연결 · 스트리밍 시 직결 전환",
  },
  {
    id: "rtx50",
    src: hero50Series,
    badge: "ULTIMATE",
    title: "저지연 한국 직결 스트리밍",
    subtitle: "로비 복귀 시 자동 재연결 · 종료 시 안전 해제",
  },
];

function GitHubIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" className={className} aria-hidden="true">
      <path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z" />
    </svg>
  );
}

async function postJSON<T = unknown>(url: string, body?: unknown): Promise<T> {
  const res = await fetch(url, {
    method: "POST",
    headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error((data as { error?: string }).error || `HTTP ${res.status}`);
  }
  return data as T;
}

function logToneClass(text: string): string {
  if (text.includes("[오류]") || text.includes("실패")) return "text-status-err";
  if (text.includes("[업데이트]")) return "text-[#b7f25a]";
  if (text.includes("[GFN]")) return "text-signal";
  if (text.includes("[VPN]") || text.includes("[확인]")) return "text-status-ok";
  return "text-ink-secondary";
}

export function App() {
  const [snap, setSnap] = React.useState<DashboardSnapshot | null>(null);
  const [leftTab, setLeftTab] = React.useState<"status" | "logs">("status");
  const [menuOpen, setMenuOpen] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [mudfishOpen, setMudfishOpen] = React.useState(false);
  const [quitOpen, setQuitOpen] = React.useState(false);
  const [logsOpen, setLogsOpen] = React.useState(false);
  const [slideIdx, setSlideIdx] = React.useState(0);
  const [actionError, setActionError] = React.useState("");
  const [busyKey, setBusyKey] = React.useState<string | null>(null);
  const logRef = React.useRef<HTMLDivElement>(null);
  const menuRef = React.useRef<HTMLDivElement>(null);

  React.useEffect(() => {
    let active = true;
    fetch("/api/state")
      .then((r) => r.json())
      .then((data: DashboardSnapshot) => {
        if (active) setSnap(data);
      })
      .catch(() => {});

    const es = new EventSource("/api/events");
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data) as DashboardSnapshot;
        if (active) setSnap(parsed);
      } catch {
        // ignore
      }
    };
    return () => {
      active = false;
      es.close();
    };
  }, []);

  React.useEffect(() => {
    const timer = window.setInterval(() => {
      setSlideIdx((prev) => (prev + 1) % HERO_SLIDES.length);
    }, 14000);
    return () => window.clearInterval(timer);
  }, []);

  React.useEffect(() => {
    if (logsOpen && logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [snap?.logs?.length, logsOpen]);

  React.useEffect(() => {
    if (!menuOpen) return;
    function onPointerDown(e: MouseEvent) {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    }
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape") setMenuOpen(false);
    }
    window.addEventListener("mousedown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [menuOpen]);

  React.useEffect(() => {
    window.__gfnRequestQuitPrompt = () => {
      setMenuOpen(false);
      setQuitOpen(true);
    };
    return () => {
      delete window.__gfnRequestQuitPrompt;
    };
  }, []);

  async function runAction(key: string, fn: () => Promise<unknown>) {
    setActionError("");
    setBusyKey(key);
    try {
      await fn();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "요청 처리 중 오류가 발생했습니다.");
    } finally {
      setBusyKey((cur) => (cur === key ? null : cur));
    }
  }

  async function handleSaveConfig(next: Config) {
    const res = await postJSON<{ snapshot?: DashboardSnapshot }>("/api/config", next);
    if (res.snapshot) setSnap(res.snapshot);
  }

  function handleHeaderMouseDown(e: React.MouseEvent<HTMLElement>) {
    if (e.button !== 0) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest("button, a, input, select, textarea, [data-no-drag]")) {
      return;
    }
    if (typeof window.__gfnWindowDrag === "function") {
      void window.__gfnWindowDrag();
    }
  }

  function handleWindowMinimize() {
    if (typeof window.__gfnWindowMinimize === "function") {
      void window.__gfnWindowMinimize();
    }
  }

  function handleWindowClose() {
    setMenuOpen(false);
    setQuitOpen(true);
  }

  function confirmQuit() {
    setQuitOpen(false);
    if (typeof window.__gfnWindowConfirmClose === "function") {
      void window.__gfnWindowConfirmClose();
      return;
    }
    if (typeof window.__gfnWindowClose === "function") {
      void window.__gfnWindowClose();
      return;
    }
    void runAction("quit", () => postJSON("/api/quit"));
  }

  function openGitHubRepo() {
    postJSON("/api/open/github").catch(() => {
      window.open("https://github.com/sejongY00/gfn-auto-vpn", "_blank");
    });
  }

  if (!snap) {
    return (
      <div className="gfn-stage flex items-center justify-center">
        <div className="flex items-center gap-3 text-sm tracking-widest text-signal">
          <span className="gfn-brand-bar animate-pulse" />
          <span>INITIALIZING GEFORCE NOW LAUNCHER…</span>
        </div>
      </div>
    );
  }

  const {
    gfn,
    mudfish,
    mudfish_update: mudfishUpdate,
    app_update: appUpdate,
    automation,
    config,
  } = snap;

  const mudfishPort = config.mudfish_port || 8282;
  const mudfishVersion = mudfish.version || mudfishUpdate?.installed_version || "";
  const appVerRaw = snap.app_version || appUpdate?.installed_version || "dev";
  const appVerLabel = appVerRaw === "dev" ? "dev" : `v${appVerRaw}`;
  const isWindowsNative = typeof window.__gfnWindowMinimize === "function";
  const isMac = snap.os === "darwin";

  const mudfishOutdated = Boolean(mudfishUpdate?.update_available && mudfishUpdate?.latest_version);

  const routePct = mudfish.core_running
    ? mudfish.route_total > 0
      ? Math.min(100, Math.round((mudfish.route_count / mudfish.route_total) * 100))
      : mudfish.state_code === "connected"
        ? 100
        : 20
    : 0;

  const activeProgressPct =
    appUpdate?.state === "downloading"
      ? appUpdate.progress
      : mudfishUpdate?.state === "downloading"
        ? mudfishUpdate.progress
        : routePct;

  const liveIndicatorClass =
    mudfish.state_code === "connected"
      ? "live-indicator live-indicator-ok"
      : mudfish.state_code === "connecting" || mudfish.state_code === "signin_required"
        ? "live-indicator live-indicator-warn"
        : mudfish.state_code === "daemon_off" && !mudfish.installed
          ? "live-indicator live-indicator-err"
          : "live-indicator live-indicator-idle";

  const idleHeadline = !gfn.installed
    ? "GeForce NOW 미설치"
    : !mudfish.installed && !mudfish.daemon_reachable
      ? "미꾸라지 VPN 미설치"
      : mudfish.daemon_reachable && !mudfish.is_signed_in
        ? "미꾸라지 로그인 필요"
        : "준비 완료";

  const mainHeadline = automation.running ? automation.phase_label : idleHeadline;
  const recentLogs = snap.logs.slice(-3).reverse();
  const activeError = actionError || automation.last_error || appUpdate?.last_error;
  const currentSlide = HERO_SLIDES[slideIdx];

  function openMudfishWeb() {
    postJSON("/api/mudfish/web").catch(() => {
      window.open(`http://127.0.0.1:${mudfishPort}`, "_blank");
    });
  }

  return (
    <div className="gfn-stage">
      {/* Full-bleed GeForce NOW Official Key Visual */}
      {HERO_SLIDES.map((slide, idx) => (
        <img
          key={slide.id}
          src={slide.src}
          alt=""
          aria-hidden="true"
          className="gfn-hero-img"
          style={{
            opacity: idx === slideIdx ? 1 : 0,
            transform: idx === slideIdx ? "scale(1.02)" : "scale(1.06)",
          }}
        />
      ))}

      {/* Soft Edge Scrim */}
      <div className="gfn-scrim" />

      {/* Foreground HUD Layer */}
      <div className="relative z-10 flex h-full w-full flex-col justify-between">
        {/* AIRY FRAMELESS DRAGGABLE TOP BAR */}
        <header
          onMouseDown={handleHeaderMouseDown}
          className={`flex items-center justify-between gap-4 py-3.5 ${
            isMac ? "pl-20 pr-5" : "px-6"
          }`}
        >
          {/* Top-Left: Wordmark + Version + GitHub Icon */}
          <div className="flex items-center gap-3 min-w-0">
            <span className="gfn-brand-bar" aria-hidden="true" />
            <div className="flex items-baseline gap-2">
              <span className="text-[15px] font-bold tracking-[0.12em] text-ink-primary whitespace-nowrap">
                GFN AUTO VPN
              </span>
              <span
                className="tabular-num text-[11px] font-medium tracking-wider text-signal whitespace-nowrap"
                title={
                  appUpdate?.latest_version
                    ? `현재 ${appVerLabel} / GitHub 최신 릴리즈 v${appUpdate.latest_version}`
                    : `현재 ${appVerLabel}`
                }
              >
                {appVerLabel}
              </span>
            </div>

            <button
              type="button"
              onClick={openGitHubRepo}
              title="GitHub 저장소 열기 (sejongY00/gfn-auto-vpn)"
              aria-label="GitHub 저장소 열기"
              className="gfn-top-icon"
            >
              <GitHubIcon className="h-[17px] w-[17px]" />
            </button>

            {snap.dry_run ? (
              <span className="badge-tone-warn rounded-full px-2 py-0.5 text-[10px] font-medium tracking-wider">
                DRY-RUN
              </span>
            ) : null}
          </div>

          {/* Top-Right: Release Update Pill + Frameless Window Controls */}
          <div className="flex items-center gap-1.5 shrink-0">
            {appUpdate?.state === "downloading" ? (
              <button type="button" disabled className="gfn-pill gfn-pill-green h-7 px-3 text-[11px]">
                <Download className="h-3.5 w-3.5" aria-hidden="true" />
                앱 다운로드 {appUpdate.progress}%
              </button>
            ) : appUpdate?.state === "restarting" ? (
              <button type="button" disabled className="gfn-pill gfn-pill-green h-7 px-3 text-[11px]">
                <RefreshCw className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                재시작 중…
              </button>
            ) : appUpdate?.update_available && appUpdate?.latest_version ? (
              <button
                type="button"
                disabled={automation.running || busyKey === "app-update"}
                title={`GFN Auto VPN v${appUpdate.latest_version}으로 자동 업데이트 후 재시작`}
                onClick={() => runAction("app-update", () => postJSON("/api/app/update/install"))}
                className="gfn-pill gfn-pill-green h-7 px-3 text-[11px] font-medium"
              >
                <Download className="h-3.5 w-3.5" aria-hidden="true" />
                v{appUpdate.latest_version} 업데이트
              </button>
            ) : (
              <button
                type="button"
                disabled={appUpdate?.state === "checking" || busyKey === "app-check"}
                title={
                  appUpdate?.latest_version
                    ? `앱 최신 버전 확인됨 (v${appUpdate.latest_version}) · 클릭하여 다시 확인`
                    : "GitHub 최신 릴리즈 확인"
                }
                onClick={() => runAction("app-check", () => postJSON("/api/app/update/check"))}
                className="gfn-pill h-7 px-3 text-[11px]"
              >
                <RefreshCw
                  className={`h-3 w-3 ${appUpdate?.state === "checking" ? "animate-spin" : ""}`}
                  aria-hidden="true"
                />
                {appUpdate?.state === "checking"
                  ? "확인 중"
                  : appUpdate?.state === "up_to_date" && appUpdate?.latest_version
                    ? `최신 v${appUpdate.latest_version}`
                    : "릴리즈 확인"}
              </button>
            )}

            {isWindowsNative ? (
              <div className="ml-1 flex items-center gap-0.5">
                <button
                  type="button"
                  onClick={handleWindowMinimize}
                  title="최소화"
                  aria-label="최소화"
                  className="gfn-win-btn"
                >
                  <Minus className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
                <button
                  type="button"
                  onClick={handleWindowClose}
                  title="닫기"
                  aria-label="닫기"
                  className="gfn-win-btn gfn-win-btn-close"
                >
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>
            ) : !isMac ? (
              <button
                type="button"
                onClick={handleWindowClose}
                title="앱 종료"
                className="gfn-pill h-7 px-2.5 text-[11px]"
              >
                <Power className="h-3.5 w-3.5" aria-hidden="true" />
                종료
              </button>
            ) : null}
          </div>
        </header>

        {/* FLOATING ERROR TOAST */}
        {activeError ? (
          <div className="pointer-events-none fixed left-1/2 top-14 z-30 w-[min(92%,34rem)] -translate-x-1/2">
            <div
              role="alert"
              className="pointer-events-auto flex items-center justify-between gap-3 rounded-lg border border-status-err/60 bg-[#1a0d10]/92 px-3.5 py-2 text-xs text-[#ffd2d2] backdrop-blur-md"
            >
              <span className="truncate">{activeError}</span>
              {actionError ? (
                <button
                  type="button"
                  onClick={() => setActionError("")}
                  aria-label="오류 닫기"
                  className="shrink-0 text-[#ffb4b4] hover:text-white cursor-pointer"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              ) : null}
            </div>
          </div>
        ) : null}

        {/* MAIN CONTENT AREA: Left Stacked Column (Reference Layout) + Bottom-Right Pill CTA */}
        <main className="flex flex-1 items-end justify-between gap-6 px-6 pb-6">
          {/* LEFT STACKED COLUMN (~286px wide, matching reference launcher left panels) */}
          <aside className="flex w-[286px] shrink-0 flex-col gap-2.5">
            {/* UPPER CARD: Mini Visual Banner + Tabbed Status / Logs */}
            <section className="gfn-card overflow-hidden">
              {/* Mini Banner Preview with Slide Dots */}
              <div className="relative h-[126px] w-full overflow-hidden">
                <img
                  src={currentSlide.src}
                  alt=""
                  aria-hidden="true"
                  className="h-full w-full object-cover object-center transition-all duration-500"
                />
                <div className="absolute inset-0 bg-gradient-to-t from-[#0b0e13] via-[#0b0e13]/35 to-transparent" />
                <div className="absolute left-3 top-2.5 inline-flex items-center gap-1.5 rounded-full bg-black/55 px-2 py-0.5 text-[10px] font-semibold tracking-widest text-signal backdrop-blur-sm">
                  {currentSlide.badge}
                </div>
                <div className="absolute bottom-2.5 left-3 right-3 flex items-end justify-between gap-2">
                  <div className="min-w-0">
                    <div className="truncate text-[13px] font-semibold text-white">
                      {currentSlide.title}
                    </div>
                    <div className="truncate text-[10px] text-ink-secondary/90">
                      {currentSlide.subtitle}
                    </div>
                  </div>
                  <div className="flex items-center gap-1 pb-0.5 shrink-0" aria-label="배경 전환">
                    {HERO_SLIDES.map((s, idx) => (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => setSlideIdx(idx)}
                        aria-label={`배경 ${idx + 1}`}
                        className={`h-1.5 rounded-full transition-all cursor-pointer ${
                          idx === slideIdx
                            ? "w-4 bg-signal"
                            : "w-1.5 bg-white/35 hover:bg-white/60"
                        }`}
                      />
                    ))}
                  </div>
                </div>
              </div>

              {/* Tab Header (상태 | 로그) */}
              <div className="flex items-center justify-between border-b border-white/10 px-3.5 pt-2">
                <div className="flex items-center gap-4 text-xs">
                  <button
                    type="button"
                    onClick={() => setLeftTab("status")}
                    className={`pb-2 font-medium transition-colors cursor-pointer ${
                      leftTab === "status"
                        ? "border-b-2 border-signal text-white"
                        : "text-ink-muted hover:text-ink-primary"
                    }`}
                  >
                    상태
                  </button>
                  <button
                    type="button"
                    onClick={() => setLeftTab("logs")}
                    className={`pb-2 font-medium transition-colors cursor-pointer ${
                      leftTab === "logs"
                        ? "border-b-2 border-signal text-white"
                        : "text-ink-muted hover:text-ink-primary"
                    }`}
                  >
                    로그
                  </button>
                </div>

                {leftTab === "logs" ? (
                  <button
                    type="button"
                    onClick={() => setLogsOpen(true)}
                    className="mb-1.5 inline-flex items-center gap-0.5 text-[10px] font-medium text-signal/90 hover:text-signal cursor-pointer"
                  >
                    전체
                    <ChevronRight className="h-3 w-3" aria-hidden="true" />
                  </button>
                ) : (
                  <span className="mb-1.5 tabular-num text-[10px] text-ink-muted">
                    {config.vpn_mode === "full" ? `FULL · ${config.target_country}` : "ITEM · JP"}
                    {snap.public_ip?.Country ? ` · ${snap.public_ip.Country}` : ""}
                  </span>
                )}
              </div>

              {/* Tab Content (Compact 3-Row Info List matching Reference Notice Box) */}
              <div className="flex h-[94px] flex-col justify-center gap-2 px-3.5 py-2.5 text-[11px]">
                {leftTab === "status" ? (
                  <>
                    <div className="flex items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 text-ink-secondary">
                        <span
                          className={`h-1.5 w-1.5 rounded-full ${gfn.installed ? "bg-status-ok" : "bg-status-err"}`}
                        />
                        GeForce NOW
                      </span>
                      <span className="font-medium text-ink-primary">
                        {!gfn.installed ? "미설치" : gfn.running ? gfn.session_label : "대기"}
                      </span>
                    </div>

                    <div className="flex items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 text-ink-secondary">
                        <span
                          className={`h-1.5 w-1.5 rounded-full ${
                            mudfish.state_code === "connected"
                              ? "bg-status-ok"
                              : mudfish.daemon_reachable
                                ? "bg-status-warn"
                                : "bg-ink-muted"
                          }`}
                        />
                        미꾸라지 VPN
                      </span>
                      <span className="tabular-num font-medium text-ink-primary">
                        {mudfishVersion ? `v${mudfishVersion}` : mudfish.installed ? "설치됨" : "미설치"}
                      </span>
                    </div>

                    <div className="flex items-center justify-between gap-2">
                      <span className="text-ink-secondary">연결 상태</span>
                      <span className="truncate font-medium text-ink-primary">
                        {mudfish.state_label}
                      </span>
                    </div>
                  </>
                ) : recentLogs.length === 0 ? (
                  <div className="text-center text-ink-muted">기록된 활동 로그가 없습니다.</div>
                ) : (
                  recentLogs.map((entry, idx) => (
                    <button
                      key={`${entry.time}-${idx}`}
                      type="button"
                      onClick={() => setLogsOpen(true)}
                      className="flex items-center justify-between gap-2 text-left hover:text-white cursor-pointer"
                    >
                      <span className={`truncate ${logToneClass(entry.text)}`}>{entry.text}</span>
                      <span className="tabular-num shrink-0 text-[10px] text-ink-muted">
                        {entry.time}
                      </span>
                    </button>
                  ))
                )}
              </div>
            </section>

            {/* LOWER CARD: Telemetry Summary & Outdated Mudfish Alert (Matching Bottom-Left Reference Card) */}
            <section
              aria-label="실행 상태 요약"
              className="gfn-card flex flex-col gap-2.5 px-4 py-3.5"
            >
              <div className="flex items-center justify-between gap-2">
                <div role="status" className="flex items-center gap-2 min-w-0">
                  <span className={liveIndicatorClass} aria-hidden="true" />
                  <h1 className="truncate text-[14px] font-semibold text-ink-primary">
                    {mainHeadline}
                  </h1>
                </div>
                <span className="tabular-num text-[11px] font-medium text-signal shrink-0">
                  {activeProgressPct}%
                </span>
              </div>

              <div
                className="gfn-progress-track"
                role="progressbar"
                aria-valuenow={activeProgressPct}
                aria-valuemin={0}
                aria-valuemax={100}
              >
                <div className="gfn-progress-fill" style={{ width: `${activeProgressPct}%` }} />
              </div>

              {mudfishOutdated ? (
                <button
                  type="button"
                  onClick={() => setMudfishOpen(true)}
                  className="badge-tone-warn flex items-center justify-between gap-1.5 rounded-md px-2.5 py-1.5 text-left text-[11px] font-medium hover:brightness-110 cursor-pointer"
                >
                  <span className="inline-flex items-center gap-1.5 truncate">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                    <span className="truncate">미꾸라지 새 버전 (v{mudfishUpdate.latest_version})</span>
                  </span>
                  <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                </button>
              ) : (
                <p className="text-[11px] leading-relaxed text-ink-muted">
                  {automation.running
                    ? "스트리밍 시작 감지 시 자동으로 한국 직결 전환됩니다."
                    : "시작 버튼을 누르면 일본 VPN 연결 후 GFN이 자동 실행됩니다."}
                </p>
              )}
            </section>
          </aside>

          {/* BOTTOM-RIGHT: Circular Hamburger Menu + Pill-Shaped GeForce NOW CTA */}
          <div className="flex items-center gap-3 shrink-0">
            <div ref={menuRef} className="relative">
              {menuOpen ? (
                <div
                  role="menu"
                  aria-label="설정 메뉴"
                  className="gfn-dialog-panel absolute bottom-[56px] left-0 z-30 flex w-48 flex-col p-1.5"
                >
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setMenuOpen(false);
                      setMudfishOpen(true);
                    }}
                    className="flex items-center justify-between gap-2 rounded-md px-3 py-2 text-left text-xs font-medium text-ink-primary hover:bg-white/10 cursor-pointer"
                  >
                    <span className="inline-flex items-center gap-2">
                      <Shield className="h-3.5 w-3.5 text-signal" aria-hidden="true" />
                      미꾸라지 설정
                    </span>
                    {mudfishOutdated ? (
                      <span
                        className="h-2 w-2 rounded-full bg-status-warn"
                        title={`v${mudfishUpdate.latest_version} 업데이트 가능`}
                      />
                    ) : null}
                  </button>

                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setMenuOpen(false);
                      setSettingsOpen(true);
                    }}
                    className="flex items-center gap-2 rounded-md px-3 py-2 text-left text-xs font-medium text-ink-primary hover:bg-white/10 cursor-pointer"
                  >
                    <Settings className="h-3.5 w-3.5 text-ink-secondary" aria-hidden="true" />
                    앱 설정
                  </button>
                </div>
              ) : null}

              <button
                type="button"
                onClick={() => setMenuOpen((v) => !v)}
                aria-expanded={menuOpen}
                aria-haspopup="menu"
                title="메뉴 (미꾸라지 설정 · 앱 설정)"
                aria-label="설정 메뉴 열기"
                className="gfn-circle-btn relative flex h-[48px] w-[48px] items-center justify-center"
              >
                <Menu className="h-5 w-5" aria-hidden="true" />
                {mudfishOutdated ? (
                  <span className="absolute right-2.5 top-2.5 h-2 w-2 rounded-full bg-status-warn" />
                ) : null}
              </button>
            </div>

            {automation.running ? (
              <button
                type="button"
                disabled={busyKey === "auto-stop"}
                onClick={() => runAction("auto-stop", () => postJSON("/api/automation/stop"))}
                className="gfn-cta gfn-cta-stop flex h-[48px] min-w-[216px] items-center justify-center gap-2.5 px-7"
              >
                <Square className="h-4 w-4 fill-current" aria-hidden="true" />
                <span className="text-[15px] font-bold tracking-wide">
                  {busyKey === "auto-stop" ? "중지 중…" : "자동화 중지"}
                </span>
              </button>
            ) : (
              <button
                type="button"
                disabled={busyKey === "auto-start" || !gfn.installed}
                onClick={() => runAction("auto-start", () => postJSON("/api/automation/start"))}
                className="gfn-cta gfn-cta-primary flex h-[48px] min-w-[216px] items-center justify-center gap-2.5 px-7"
              >
                <Play className="h-4 w-4 fill-current" aria-hidden="true" />
                <span className="text-[15px] font-bold tracking-wide">
                  {busyKey === "auto-start" ? "시작 중…" : "GeForce NOW 시작"}
                </span>
              </button>
            )}
          </div>
        </main>
      </div>

      {/* SLIDE-OVER FULL ACTIVITY LOG DRAWER */}
      {logsOpen ? (
        <div
          className="fixed inset-0 z-30 flex items-end justify-start bg-black/45 p-6 backdrop-blur-[2px]"
          onClick={() => setLogsOpen(false)}
        >
          <aside
            aria-label="활동 로그"
            onClick={(e) => e.stopPropagation()}
            className="gfn-card relative flex h-[400px] w-[min(92%,520px)] flex-col overflow-hidden"
          >
            <div className="flex shrink-0 items-center justify-between border-b border-border px-4 py-3">
              <div className="flex items-center gap-2">
                <span className="gfn-brand-bar" aria-hidden="true" />
                <h2 className="text-xs font-semibold tracking-[0.12em] text-ink-primary">
                  활동 로그 ({snap.logs.length})
                </h2>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => runAction("log-clear", () => postJSON("/api/logs/clear"))}
                  className="gfn-pill h-6 px-2.5 text-[11px]"
                >
                  <Trash2 className="h-3 w-3" aria-hidden="true" />
                  지우기
                </button>
                <button
                  type="button"
                  onClick={() => setLogsOpen(false)}
                  aria-label="로그 닫기"
                  className="gfn-pill h-6 w-6 justify-center p-0"
                >
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>
            </div>

            <div
              ref={logRef}
              className="log-stream min-h-0 flex-1 overflow-y-auto p-3.5 text-xs leading-relaxed"
            >
              {snap.logs.length === 0 ? (
                <div className="text-ink-muted">기록된 활동 로그가 없습니다.</div>
              ) : (
                <div className="flex flex-col gap-1">
                  {snap.logs.map((entry, idx) => (
                    <div key={`${entry.time}-${idx}`} className="flex gap-2.5 break-words">
                      <span className="tabular-num shrink-0 select-none text-signal/80">
                        {entry.time}
                      </span>
                      <span className={logToneClass(entry.text)}>{entry.text}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </aside>
        </div>
      ) : null}

      {/* MUDFISH SETTINGS MODAL */}
      <MudfishDialog
        open={mudfishOpen}
        onOpenChange={setMudfishOpen}
        mudfish={mudfish}
        mudfishUpdate={mudfishUpdate}
        automationRunning={automation.running}
        dryRun={snap.dry_run}
        busyKey={busyKey}
        onLaunchMudfish={() => runAction("mud-open", () => postJSON("/api/mudfish/launch"))}
        onOpenWebUI={openMudfishWeb}
        onVPNConnect={() => runAction("vpn-on", () => postJSON("/api/vpn/start"))}
        onVPNDisconnect={() => runAction("vpn-off", () => postJSON("/api/vpn/stop"))}
        onCheckUpdate={() => runAction("mud-check", () => postJSON("/api/mudfish/update/check"))}
        onInstallUpdate={() => runAction("mud-update", () => postJSON("/api/mudfish/update/install"))}
      />

      {/* APP SETTINGS MODAL */}
      <SettingsDialog
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
        configPath={snap.config_path}
        config={snap.config}
        onSave={handleSaveConfig}
      />

      {/* QUIT CONFIRMATION MODAL */}
      <Dialog open={quitOpen} onOpenChange={setQuitOpen}>
        <DialogContent className="w-[min(92%,22.5rem)]">
          <DialogHeader>
            <DialogTitle>GFN Auto VPN 종료</DialogTitle>
          </DialogHeader>
          <p className="mt-3 text-xs leading-relaxed text-ink-secondary">
            {gfn.running || automation.running || mudfish.core_running || mudfish.daemon_reachable
              ? "실행 중인 GeForce NOW와 미꾸라지 VPN 앱을 안전하게 종료한 뒤 GFN Auto VPN을 닫습니다."
              : "GFN Auto VPN을 종료하시겠습니까?"}
          </p>
          <div className="mt-5 flex items-center justify-end gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={busyKey === "quit"}
              onClick={() => setQuitOpen(false)}
            >
              취소
            </Button>
            <Button
              variant="destructive"
              size="sm"
              disabled={busyKey === "quit"}
              onClick={confirmQuit}
              className="bg-status-err/20 text-[#ffd2d2] hover:bg-status-err/35"
            >
              <Power className="h-3.5 w-3.5" aria-hidden="true" />
              {busyKey === "quit" ? "종료 중…" : "종료"}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
