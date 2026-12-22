import * as React from "react";
import {
  Play,
  Square,
  Settings,
  Power,
  Trash2,
  ExternalLink,
  AppWindow,
  SlidersHorizontal,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Progress } from "@/components/ui/progress";
import { SettingsDialog } from "@/components/SettingsDialog";
import type { Config, DashboardSnapshot } from "@/types";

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
  if (text.includes("[GFN]")) return "text-signal";
  if (text.includes("[VPN]") || text.includes("[확인]")) return "text-status-ok";
  return "text-ink-secondary";
}

export function App() {
  const [snap, setSnap] = React.useState<DashboardSnapshot | null>(null);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [actionError, setActionError] = React.useState("");
  const [busyKey, setBusyKey] = React.useState<string | null>(null);
  const logRef = React.useRef<HTMLDivElement>(null);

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
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [snap?.logs?.length]);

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

  async function handleQuit() {
    if (!window.confirm("종료할까요?")) return;
    await runAction("quit", () => postJSON("/api/quit"));
  }

  if (!snap) {
    return (
      <div className="app-shell flex flex-col gap-4">
        <div className="h-10 rounded-sm bg-paper-elevated" />
        <div className="h-20 rounded-sm bg-paper-elevated" />
        <div className="h-40 rounded-sm bg-paper-elevated" />
      </div>
    );
  }

  const { gfn, mudfish, automation, config } = snap;
  const mudfishPort = config.mudfish_port || 8282;

  const routePct = mudfish.core_running
    ? mudfish.route_total > 0
      ? Math.min(100, Math.round((mudfish.route_count / mudfish.route_total) * 100))
      : mudfish.state_code === "connected"
        ? 100
        : 20
    : 0;

  const routeText = !mudfish.core_running
    ? "0%"
    : mudfish.route_total > 0
      ? `${mudfish.route_count}/${mudfish.route_total} (${routePct}%)`
      : `${routePct}%`;

  const liveIndicatorClass =
    mudfish.state_code === "connected"
      ? "live-indicator live-indicator-ok"
      : mudfish.state_code === "connecting" || mudfish.state_code === "signin_required"
        ? "live-indicator live-indicator-warn"
        : mudfish.state_code === "daemon_off" && !mudfish.installed
          ? "live-indicator live-indicator-err"
          : "live-indicator live-indicator-idle";

  const mudfishShortMeta = !mudfish.daemon_reachable
    ? "미실행"
    : !mudfish.is_signed_in
      ? "로그인 필요"
      : mudfish.fullvpn_enabled
        ? "Full VPN"
        : "아이템 모드";

  const idleHeadline = !gfn.installed
    ? "GeForce NOW 미설치"
    : !mudfish.installed && !mudfish.daemon_reachable
      ? "미꾸라지 VPN 미설치"
      : mudfish.daemon_reachable && !mudfish.is_signed_in
        ? "미꾸라지 로그인 필요"
        : "준비 완료";

  function openMudfishWeb() {
    window.open(`http://127.0.0.1:${mudfishPort}`, "_blank");
  }

  return (
    <div className="app-shell flex flex-col gap-4">
      {/* Header */}
      <header className="flex shrink-0 items-center justify-between gap-4 border-b border-border pb-3">
        <div className="flex items-center gap-2.5">
          <span className="text-base font-medium text-ink-primary">GFN Auto VPN</span>
          {snap.dry_run ? <Badge tone="warn">모의 실행</Badge> : null}
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}>
            <Settings className="h-3.5 w-3.5" aria-hidden="true" />
            설정
          </Button>
          <Button variant="ghost" size="sm" onClick={handleQuit}>
            <Power className="h-3.5 w-3.5" aria-hidden="true" />
            종료
          </Button>
        </div>
      </header>

      {/* Main Action */}
      <section
        aria-label="GeForce Now 실행"
        className="vantage-ticks flex shrink-0 flex-col gap-3 bg-paper-elevated px-5 py-3.5"
      >
        <div className="flex flex-wrap items-center justify-between gap-4">
          <h1 className="text-xl font-normal text-ink-primary">
            {automation.running ? automation.phase_label : idleHeadline}
          </h1>
          {automation.running ? (
            <Button
              variant="destructive"
              size="lg"
              disabled={busyKey === "auto-stop"}
              onClick={() => runAction("auto-stop", () => postJSON("/api/automation/stop"))}
            >
              <Square className="h-4 w-4" aria-hidden="true" />
              {busyKey === "auto-stop" ? "중지 중…" : "GeForce Now 중지"}
            </Button>
          ) : (
            <Button
              variant="primary"
              size="lg"
              disabled={busyKey === "auto-start" || !gfn.installed}
              onClick={() => runAction("auto-start", () => postJSON("/api/automation/start"))}
            >
              <Play className="h-4 w-4" aria-hidden="true" />
              {busyKey === "auto-start" ? "시작 중…" : "GeForce Now 시작"}
            </Button>
          )}
        </div>

        {actionError || automation.last_error ? (
          <div role="alert" className="badge-tone-err rounded-sm px-3 py-2 text-xs">
            {actionError || automation.last_error}
          </div>
        ) : null}
      </section>

      {/* Compact Detection Table */}
      <section aria-label="감지 상태" className="shrink-0 border-y border-border">
        <table className="w-full border-collapse text-left text-sm">
          <tbody className="divide-y divide-border">
            {/* Row 1: GeForce NOW */}
            <tr title={gfn.app_path}>
              <td className="py-2.5 pr-4 font-medium text-ink-primary whitespace-nowrap">GeForce NOW</td>
              <td className="py-2.5 pr-4 whitespace-nowrap">
                <Badge tone={gfn.installed ? "success" : "err"}>
                  {gfn.installed ? "감지됨" : "미감지"}
                </Badge>
              </td>
              <td className="py-2.5 pr-4 text-xs text-ink-secondary whitespace-nowrap">
                {gfn.running ? gfn.session_label : "미실행"}
              </td>
              <td className="py-2.5 text-right whitespace-nowrap">
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={!gfn.installed || busyKey === "gfn-open"}
                  onClick={() => runAction("gfn-open", () => postJSON("/api/gfn/launch"))}
                >
                  <AppWindow className="h-3.5 w-3.5" aria-hidden="true" />
                  {gfn.running ? "창 보기" : "앱 실행"}
                </Button>
              </td>
            </tr>

            {/* Row 2: Mudfish VPN */}
            <tr title={mudfish.binary_path}>
              <td className="py-2.5 pr-4 font-medium text-ink-primary whitespace-nowrap">미꾸라지 VPN</td>
              <td className="py-2.5 pr-4 whitespace-nowrap">
                <Badge tone={mudfish.installed || mudfish.daemon_reachable ? "success" : "err"}>
                  {mudfish.installed || mudfish.daemon_reachable ? "감지됨" : "미감지"}
                </Badge>
              </td>
              <td className="py-2.5 pr-4 text-xs text-ink-secondary whitespace-nowrap">
                {mudfishShortMeta}
              </td>
              <td className="py-2.5 text-right whitespace-nowrap">
                {!mudfish.daemon_reachable ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={!mudfish.installed || busyKey === "mud-open"}
                    onClick={() => runAction("mud-open", () => postJSON("/api/mudfish/launch"))}
                  >
                    <AppWindow className="h-3.5 w-3.5" aria-hidden="true" />
                    앱 실행
                  </Button>
                ) : !mudfish.is_signed_in ? (
                  <Button variant="outline" size="sm" onClick={openMudfishWeb}>
                    <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                    로그인 페이지
                  </Button>
                ) : (
                  <Button variant="ghost" size="sm" onClick={openMudfishWeb}>
                    <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                    웹 대시보드
                  </Button>
                )}
              </td>
            </tr>

            {/* Row 3: Config file */}
            <tr title={snap.config_path}>
              <td className="py-2.5 pr-4 font-medium text-ink-primary whitespace-nowrap">설정 파일</td>
              <td className="py-2.5 pr-4 whitespace-nowrap">
                <Badge tone={snap.config_exists ? "success" : "warn"}>
                  {snap.config_exists ? "생성됨" : "미생성"}
                </Badge>
              </td>
              <td className="py-2.5 pr-4 text-xs text-ink-secondary whitespace-nowrap">
                {config.vpn_mode === "full" ? `Full VPN (${config.target_country})` : "아이템 모드"}
              </td>
              <td className="py-2.5 text-right whitespace-nowrap">
                <Button variant="ghost" size="sm" onClick={() => setSettingsOpen(true)}>
                  <SlidersHorizontal className="h-3.5 w-3.5" aria-hidden="true" />
                  {snap.config_exists ? "설정 편집" : "설정 생성"}
                </Button>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      {/* Live Mudfish VPN Status */}
      <section
        aria-label="미꾸라지 VPN 상태"
        className="vantage-ticks flex shrink-0 flex-col gap-3 bg-paper-elevated px-5 py-3.5"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div role="status" className="flex items-center gap-2.5 text-sm font-medium text-ink-primary">
            <span className={liveIndicatorClass} aria-hidden="true" />
            <span>{mudfish.state_label}</span>
            <span className="tabular-num text-xs text-ink-muted">{routeText}</span>
          </div>

          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={automation.running || busyKey === "vpn-on" || mudfish.state_code === "connected"}
              onClick={() => runAction("vpn-on", () => postJSON("/api/vpn/start"))}
            >
              {busyKey === "vpn-on" ? "연결 중…" : "수동 연결"}
            </Button>
            <Button
              variant="destructive"
              size="sm"
              disabled={(!mudfish.core_running && !snap.dry_run) || busyKey === "vpn-off"}
              onClick={() => runAction("vpn-off", () => postJSON("/api/vpn/stop"))}
            >
              {busyKey === "vpn-off" ? "해제 중…" : "연결 해제"}
            </Button>
          </div>
        </div>

        <Progress value={routePct} label="미꾸라지 연결 진행률" />
      </section>

      {/* Compact Log (Internal Scroll Only) */}
      <section aria-label="로그" className="flex min-h-0 flex-1 flex-col gap-2">
        <div className="flex shrink-0 items-center justify-between">
          <h2 className="text-xs font-medium text-ink-muted">활동 로그</h2>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => runAction("log-clear", () => postJSON("/api/logs/clear"))}
          >
            <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
            지우기
          </Button>
        </div>

        <div
          ref={logRef}
          className="log-stream min-h-0 flex-1 overflow-y-auto rounded-sm border border-border p-3 text-xs leading-relaxed"
        >
          {snap.logs.length === 0 ? (
            <div className="text-ink-muted">로그 없음</div>
          ) : (
            <div className="flex flex-col gap-1">
              {snap.logs.map((entry, idx) => (
                <div key={`${entry.time}-${idx}`} className="flex gap-2 break-words">
                  <span className="tabular-num shrink-0 select-none text-ink-muted">
                    {entry.time}
                  </span>
                  <span className={logToneClass(entry.text)}>{entry.text}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>

      <SettingsDialog
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
        configPath={snap.config_path}
        config={snap.config}
        onSave={handleSaveConfig}
      />
    </div>
  );
}
