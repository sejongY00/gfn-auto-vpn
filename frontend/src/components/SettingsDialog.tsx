import * as React from "react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Separator } from "@/components/ui/separator";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Config } from "@/types";

interface SettingsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  configPath: string;
  config: Config | null;
  onSave: (next: Config) => Promise<void>;
}

const DEFAULT_FORM: Config = {
  vpn_mode: "item",
  mudfish_username: "",
  mudfish_password: "",
  mudfish_binary_path: "",
  mudfish_port: 8282,
  gfn_log_path: "",
  gfn_app_path: "",
  target_country: "JP",
  connect_timeout_sec: 60,
  item_ready_wait_sec: 6,
  disconnect_delay_sec: 2,
  reconnect_on_session_end: true,
  reconnect_delay_sec: 3,
  launch_gfn: true,
  watch_poll_interval_ms: 200,
};

export function SettingsDialog({
  open,
  onOpenChange,
  configPath,
  config,
  onSave,
}: SettingsDialogProps) {
  const [form, setForm] = React.useState<Config>(DEFAULT_FORM);
  const [saving, setSaving] = React.useState(false);
  const [errorMsg, setErrorMsg] = React.useState("");

  React.useEffect(() => {
    if (open && config) {
      setForm({ ...DEFAULT_FORM, ...config });
      setErrorMsg("");
    }
  }, [open, config]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setErrorMsg("");
    try {
      await onSave({
        ...form,
        target_country: (form.target_country || "JP").trim().toUpperCase(),
        mudfish_port: Number(form.mudfish_port) || 8282,
        connect_timeout_sec: Math.max(5, Number(form.connect_timeout_sec) || 60),
        disconnect_delay_sec: Math.max(0, Number(form.disconnect_delay_sec) || 0),
        reconnect_delay_sec: Math.max(0, Number(form.reconnect_delay_sec) || 0),
      });
      onOpenChange(false);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "저장 실패");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>앱 설정</DialogTitle>
        </DialogHeader>

        <div
          className="mono-code mt-2 truncate rounded-sm border border-border bg-paper-base px-3 py-1.5 text-xs text-ink-muted"
          title={configPath}
        >
          {configPath}
        </div>

        <form onSubmit={handleSubmit} className="mt-4 flex flex-col gap-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-vpn-mode">VPN 모드</Label>
              <Select
                value={form.vpn_mode === "full" ? "full" : "item"}
                onValueChange={(v) => setForm((prev) => ({ ...prev, vpn_mode: v }))}
              >
                <SelectTrigger id="cfg-vpn-mode" aria-label="VPN 모드">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="item">아이템 모드</SelectItem>
                  <SelectItem value="full">Full VPN</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-port">미꾸라지 포트</Label>
              <Input
                id="cfg-port"
                name="mudfish_port"
                type="number"
                inputMode="numeric"
                min={1}
                max={65535}
                value={form.mudfish_port}
                onChange={(e) => setForm((p) => ({ ...p, mudfish_port: Number(e.target.value) }))}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-country">국가 코드</Label>
              <Input
                id="cfg-country"
                name="target_country"
                maxLength={4}
                value={form.target_country}
                onChange={(e) => setForm((p) => ({ ...p, target_country: e.target.value }))}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-off-delay">OFF 지연 (초)</Label>
              <Input
                id="cfg-off-delay"
                name="disconnect_delay_sec"
                type="number"
                inputMode="numeric"
                min={0}
                max={60}
                value={form.disconnect_delay_sec}
                onChange={(e) => setForm((p) => ({ ...p, disconnect_delay_sec: Number(e.target.value) }))}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-reconn-delay">재연결 대기 (초)</Label>
              <Input
                id="cfg-reconn-delay"
                name="reconnect_delay_sec"
                type="number"
                inputMode="numeric"
                min={0}
                max={60}
                value={form.reconnect_delay_sec}
                onChange={(e) => setForm((p) => ({ ...p, reconnect_delay_sec: Number(e.target.value) }))}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cfg-timeout">타임아웃 (초)</Label>
              <Input
                id="cfg-timeout"
                name="connect_timeout_sec"
                type="number"
                inputMode="numeric"
                min={5}
                max={300}
                value={form.connect_timeout_sec}
                onChange={(e) => setForm((p) => ({ ...p, connect_timeout_sec: Number(e.target.value) }))}
              />
            </div>
          </div>

          <Separator />

          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="cfg-reconn-switch" className="text-sm text-ink-primary">
                로비 복귀 시 VPN 재연결
              </Label>
              <Switch
                id="cfg-reconn-switch"
                checked={form.reconnect_on_session_end}
                onCheckedChange={(checked) =>
                  setForm((p) => ({ ...p, reconnect_on_session_end: checked }))
                }
              />
            </div>

            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="cfg-launch-switch" className="text-sm text-ink-primary">
                GeForce NOW 자동 실행
              </Label>
              <Switch
                id="cfg-launch-switch"
                checked={form.launch_gfn}
                onCheckedChange={(checked) => setForm((p) => ({ ...p, launch_gfn: checked }))}
              />
            </div>
          </div>

          <details className="rounded-sm border border-border bg-paper-base p-3">
            <summary className="cursor-pointer select-none text-xs font-medium text-ink-secondary">
              고급 경로
            </summary>
            <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="cfg-mud-bin">미꾸라지 경로</Label>
                <Input
                  id="cfg-mud-bin"
                  name="mudfish_binary_path"
                  placeholder="자동 감지"
                  value={form.mudfish_binary_path ?? ""}
                  onChange={(e) => setForm((p) => ({ ...p, mudfish_binary_path: e.target.value }))}
                />
              </div>
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="cfg-gfn-app">GeForce NOW 경로</Label>
                <Input
                  id="cfg-gfn-app"
                  name="gfn_app_path"
                  placeholder="자동 감지"
                  value={form.gfn_app_path ?? ""}
                  onChange={(e) => setForm((p) => ({ ...p, gfn_app_path: e.target.value }))}
                />
              </div>
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="cfg-gfn-log">console.log 경로</Label>
                <Input
                  id="cfg-gfn-log"
                  name="gfn_log_path"
                  placeholder="자동 감지"
                  value={form.gfn_log_path ?? ""}
                  onChange={(e) => setForm((p) => ({ ...p, gfn_log_path: e.target.value }))}
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="cfg-mud-user">미꾸라지 ID</Label>
                <Input
                  id="cfg-mud-user"
                  name="mudfish_username"
                  autoComplete="off"
                  value={form.mudfish_username}
                  onChange={(e) => setForm((p) => ({ ...p, mudfish_username: e.target.value }))}
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="cfg-mud-pass">비밀번호</Label>
                <Input
                  id="cfg-mud-pass"
                  name="mudfish_password"
                  type="password"
                  autoComplete="off"
                  value={form.mudfish_password}
                  onChange={(e) => setForm((p) => ({ ...p, mudfish_password: e.target.value }))}
                />
              </div>
            </div>
          </details>

          {errorMsg ? (
            <div role="alert" className="badge-tone-err rounded-sm px-3 py-2 text-xs">
              {errorMsg}
            </div>
          ) : null}

          <div className="flex items-center justify-between gap-2 pt-1">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setForm({ ...DEFAULT_FORM })}
            >
              초기화
            </Button>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                취소
              </Button>
              <Button type="submit" variant="primary" disabled={saving}>
                {saving ? "저장 중…" : "저장"}
              </Button>
            </div>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
