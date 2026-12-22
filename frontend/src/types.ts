export interface Config {
  vpn_mode: "item" | "full" | string;
  mudfish_username: string;
  mudfish_password: string;
  mudfish_binary_path?: string;
  mudfish_port: number;
  mudfish_extra_args?: string[];
  gfn_log_path?: string;
  gfn_app_path?: string;
  target_country: string;
  connect_timeout_sec: number;
  item_ready_wait_sec: number;
  disconnect_delay_sec: number;
  reconnect_on_session_end: boolean;
  reconnect_delay_sec: number;
  launch_gfn: boolean;
  watch_poll_interval_ms: number;
}

export interface GFNLiveStatus {
  installed: boolean;
  app_path: string;
  running: boolean;
  log_path: string;
  log_exists: boolean;
  session_state: string;
  session_label: string;
}

export interface MudfishLiveStatus {
  installed: boolean;
  binary_path: string;
  daemon_reachable: boolean;
  version: string;
  signed_in_user: string;
  is_signed_in: boolean;
  core_running: boolean;
  core_ready: boolean;
  client_ready: boolean;
  show_conf_progress: boolean;
  fullvpn_enabled: boolean;
  route_count: number;
  route_total: number;
  tunnel_connected: boolean;
  state_code: string;
  state_label: string;
}

export interface MudfishUpdateStatus {
  installed_version: string;
  latest_version: string;
  download_url: string;
  file_name: string;
  update_available: boolean;
  state: "idle" | "checking" | "up_to_date" | "available" | "downloading" | "launched" | "error" | string;
  progress: number;
  last_error: string;
  checked_at: string;
}

export interface AppUpdateStatus {
  installed_version: string;
  latest_version: string;
  release_url: string;
  download_url: string;
  asset_name: string;
  update_available: boolean;
  state: "idle" | "checking" | "up_to_date" | "available" | "downloading" | "restarting" | "error" | string;
  progress: number;
  last_error: string;
  checked_at: string;
}

export interface AutomationStatus {
  running: boolean;
  phase: string;
  phase_label: string;
  last_error: string;
}

export interface LogEntry {
  time: string;
  text: string;
}

export interface IPInfo {
  IP: string;
  Country: string;
}

export interface DashboardSnapshot {
  app_version: string;
  os: string;
  arch: string;
  dry_run: boolean;
  config_path: string;
  config_exists: boolean;
  config: Config;
  gfn: GFNLiveStatus;
  mudfish: MudfishLiveStatus;
  mudfish_update: MudfishUpdateStatus;
  app_update: AppUpdateStatus;
  automation: AutomationStatus;
  logs: LogEntry[];
  public_ip?: IPInfo;
  updated_at: string;
}
