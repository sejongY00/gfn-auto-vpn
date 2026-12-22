import * as React from "react";
import {
  ExternalLink,
  Download,
  RefreshCw,
  Wifi,
  WifiOff,
  AppWindow,
  CheckCircle2,
} from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import type { MudfishLiveStatus, MudfishUpdateStatus } from "@/types";

interface MudfishDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  mudfish: MudfishLiveStatus;
  mudfishUpdate: MudfishUpdateStatus;
  automationRunning: boolean;
  dryRun: boolean;
  busyKey: string | null;
  onLaunchMudfish: () => void;
  onOpenWebUI: () => void;
  onVPNConnect: () => void;
  onVPNDisconnect: () => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
}

export function MudfishDialog({
  open,
  onOpenChange,
  mudfish,
  mudfishUpdate,
  automationRunning,
  dryRun,
  busyKey,
  onLaunchMudfish,
  onOpenWebUI,
  onVPNConnect,
  onVPNDisconnect,
  onCheckUpdate,
  onInstallUpdate,
}: MudfishDialogProps) {
  const installedVer = mudfish.version || mudfishUpdate?.installed_version || "";
  const latestVer = mudfishUpdate?.latest_version || "";

  const routePct = mudfish.core_running
    ? mudfish.route_total > 0
      ? Math.min(100, Math.round((mudfish.route_count / mudfish.route_total) * 100))
      : mudfish.state_code === "connected"
        ? 100
        : 20
    : 0;

  const statusDotClass =
    mudfish.state_code === "connected"
      ? "live-indicator live-indicator-ok"
      : mudfish.state_code === "connecting" || mudfish.state_code === "signin_required"
        ? "live-indicator live-indicator-warn"
        : mudfish.state_code === "daemon_off" && !mudfish.installed
          ? "live-indicator live-indicator-err"
          : "live-indicator live-indicator-idle";

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[min(92%,28rem)]">
        <DialogHeader>
          <DialogTitle>미꾸라지 설정</DialogTitle>
        </DialogHeader>

        <div className="mt-4 flex flex-col gap-4">
          {/* Live Mudfish Status Card */}
          <div className="rounded-sm border border-border bg-paper-base/80 p-3.5">
            <div className="flex items-center justify-between gap-3">
              <div className="flex items-center gap-2.5 min-w-0">
                <span className={statusDotClass} aria-hidden="true" />
                <span className="truncate text-sm font-medium text-ink-primary">
                  {mudfish.state_label}
                </span>
              </div>
              <span className="tabular-num text-xs text-ink-muted shrink-0">
                {mudfish.daemon_reachable
                  ? mudfish.signed_in_user
                    ? mudfish.signed_in_user
                    : "미로그인"
                  : "미실행"}
              </span>
            </div>

            {mudfish.core_running ? (
              <div className="mt-2.5 flex flex-col gap-1">
                <div className="flex items-center justify-between text-[11px] text-ink-muted">
                  <span>
                    {mudfish.route_total > 0
                      ? `라우팅 적용 (${mudfish.route_count}/${mudfish.route_total})`
                      : "터널 상태"}
                  </span>
                  <span className="tabular-num text-signal">{routePct}%</span>
                </div>
                <div className="gfn-progress-track">
                  <div className="gfn-progress-fill" style={{ width: `${routePct}%` }} />
                </div>
              </div>
            ) : null}

            {mudfish.binary_path ? (
              <div
                className="mono-code mt-2.5 truncate text-[11px] text-ink-muted"
                title={mudfish.binary_path}
              >
                {mudfish.binary_path}
              </div>
            ) : null}
          </div>

          {/* Manual VPN ON / OFF & Launcher Controls */}
          <div className="flex flex-col gap-2">
            <span className="text-xs font-medium text-ink-secondary">수동 VPN 제어</span>
            <div className="grid grid-cols-2 gap-2">
              <Button
                variant="primary"
                size="sm"
                disabled={
                  automationRunning ||
                  busyKey === "vpn-on" ||
                  mudfish.state_code === "connected" ||
                  (!mudfish.installed && !mudfish.daemon_reachable)
                }
                onClick={onVPNConnect}
                className="h-9"
              >
                <Wifi className="h-3.5 w-3.5" aria-hidden="true" />
                {busyKey === "vpn-on" ? "연결 중…" : "수동 ON"}
              </Button>
              <Button
                variant="destructive"
                size="sm"
                disabled={(!mudfish.core_running && !dryRun) || busyKey === "vpn-off"}
                onClick={onVPNDisconnect}
                className="h-9"
              >
                <WifiOff className="h-3.5 w-3.5" aria-hidden="true" />
                {busyKey === "vpn-off" ? "해제 중…" : "수동 OFF"}
              </Button>
            </div>

            <div className="grid grid-cols-2 gap-2 pt-1">
              <Button
                variant="outline"
                size="sm"
                disabled={!mudfish.installed || mudfish.daemon_reachable || busyKey === "mud-open"}
                onClick={onLaunchMudfish}
                className="h-9"
              >
                <AppWindow className="h-3.5 w-3.5" aria-hidden="true" />
                {mudfish.daemon_reachable ? "앱 실행 중" : "미꾸라지 실행"}
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={!mudfish.daemon_reachable}
                onClick={onOpenWebUI}
                className="h-9"
              >
                <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                {mudfish.daemon_reachable && !mudfish.is_signed_in ? "로그인 페이지" : "웹 UI 열기"}
              </Button>
            </div>
          </div>

          <Separator />

          {/* Mudfish Version & Update Section */}
          <div className="flex flex-col gap-2.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-ink-secondary">미꾸라지 버전 및 업데이트</span>
              <button
                type="button"
                disabled={mudfishUpdate?.state === "checking" || busyKey === "mud-check"}
                onClick={onCheckUpdate}
                className="gfn-pill h-6 px-2 text-[11px]"
              >
                <RefreshCw
                  className={`h-3 w-3 ${mudfishUpdate?.state === "checking" ? "animate-spin" : ""}`}
                  aria-hidden="true"
                />
                {mudfishUpdate?.state === "checking" ? "확인 중" : "다시 확인"}
              </button>
            </div>

            <div className="flex items-center justify-between rounded-sm border border-border bg-paper-base/80 px-3.5 py-2.5 text-xs">
              <div className="flex flex-col gap-0.5">
                <span className="text-ink-muted">설치된 버전</span>
                <span className="tabular-num font-medium text-ink-primary">
                  {installedVer ? `v${installedVer}` : "미설치"}
                </span>
              </div>
              <div className="flex flex-col items-end gap-0.5">
                <span className="text-ink-muted">최신 릴리즈</span>
                <span className="tabular-num font-medium text-signal">
                  {latestVer ? `v${latestVer}` : "확인 전"}
                </span>
              </div>
            </div>

            {mudfishUpdate?.state === "downloading" ? (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between text-xs text-ink-secondary">
                  <span>미꾸라지 v{latestVer} 다운로드 중…</span>
                  <span className="tabular-num text-signal">{mudfishUpdate.progress}%</span>
                </div>
                <div className="gfn-progress-track">
                  <div
                    className="gfn-progress-fill"
                    style={{ width: `${mudfishUpdate.progress}%` }}
                  />
                </div>
              </div>
            ) : mudfishUpdate?.update_available && latestVer ? (
              <Button
                variant="primary"
                size="sm"
                disabled={automationRunning || busyKey === "mud-update"}
                onClick={onInstallUpdate}
                className="h-9 w-full"
              >
                <Download className="h-3.5 w-3.5" aria-hidden="true" />
                미꾸라지 v{latestVer}{" "}
                {mudfish.installed || mudfish.daemon_reachable ? "업데이트" : "설치"}
              </Button>
            ) : mudfishUpdate?.state === "launched" ? (
              <div className="rounded-sm border border-border bg-paper-base/80 px-3 py-2 text-xs text-ink-secondary">
                설치 프로그램을 실행했습니다. 설치 완료 후 상단의 <b>다시 확인</b>을 눌러 버전을 갱신하세요.
              </div>
            ) : latestVer ? (
              <div className="flex items-center gap-2 text-xs text-status-ok">
                <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" />
                <span>최신 미꾸라지 버전(v{latestVer})을 사용 중입니다.</span>
              </div>
            ) : null}

            {mudfishUpdate?.last_error ? (
              <div role="alert" className="badge-tone-err rounded-sm px-3 py-2 text-xs">
                {mudfishUpdate.last_error}
              </div>
            ) : null}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
