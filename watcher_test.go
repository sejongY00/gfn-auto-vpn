package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseGFNLogLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want GFNEventType
	}{
		{
			name: "game loading state",
			line: "2026-12-18 10:44:18.486 INFO  gfn/StreamerManagerService  Advancing to state: Loading ",
			want: EventGameLoading,
		},
		{
			name: "streaming begin primary",
			line: "2026-12-18 10:44:34.270 INFO  gfn/StreamerManagerService  Advancing to state: Streaming ",
			want: EventStreamingStarted,
		},
		{
			name: "streaming begin secondary",
			line: "2026-12-18 10:44:34.269 INFO  gfn/loadingUi  Successfully started streaming, exiting loading state ",
			want: EventStreamingStarted,
		},
		{
			name: "streaming begin service callback",
			line: "2026-12-18 10:44:34.263 INFO  streamingService  onStreamingBegin ",
			want: EventStreamingStarted,
		},
		{
			name: "session normal done",
			line: "2026-12-18 13:43:24.158 INFO  gfn/StreamerManagerService  Advancing to state: Done ",
			want: EventSessionEnded,
		},
		{
			name: "session terminal error",
			line: "2026-12-18 11:19:40.998 INFO  gfn/StreamerManagerService  Advancing to error state:  TerminalError ",
			want: EventSessionEnded,
		},
		{
			name: "app shutdown",
			line: "2026-12-18 13:43:28.903 INFO  PluginsNotificationHandlerService  Application is shutting down, sending telemetry for all plugins before exit ",
			want: EventAppShutdown,
		},
		{
			name: "unrelated info line",
			line: "2026-12-18 10:44:15.265 INFO  gfn/grid  processServerInfo ",
			want: EventNone,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseGFNLogLine(tc.line)
			if got != tc.want {
				t.Fatalf("ParseGFNLogLine() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLogWatcherTailAndRotation(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "console.log")

	// Pre-populate old log content that must be ignored on startup.
	if err := os.WriteFile(logPath, []byte("2026-12-17 09:00:00.000 INFO  gfn/StreamerManagerService  Advancing to state: Streaming \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events := make(chan GFNEvent, 16)
	watcher := NewLogWatcher(logPath, 30*time.Millisecond)
	go watcher.Watch(ctx, events)

	// Give watcher time to seek EOF.
	time.Sleep(100 * time.Millisecond)

	// Ensure old line did NOT emit an event.
	select {
	case ev := <-events:
		t.Fatalf("expected no event from pre-existing log lines, got %v", ev)
	default:
	}

	// Simulate GeForce NOW rotating console.log -> console.log.bak and creating a brand-new console.log.
	if err := os.Rename(logPath, logPath+".bak"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	writeLine := func(s string) {
		if _, err := f.WriteString(s + "\n"); err != nil {
			t.Fatal(err)
		}
		_ = f.Sync()
	}

	writeLine("2026-12-18 10:44:18.486 INFO  gfn/StreamerManagerService  Advancing to state: Loading ")
	writeLine("2026-12-18 10:44:34.270 INFO  gfn/StreamerManagerService  Advancing to state: Streaming ")
	writeLine("2026-12-18 13:43:24.158 INFO  gfn/StreamerManagerService  Advancing to state: Done ")

	wantSeq := []GFNEventType{EventGameLoading, EventStreamingStarted, EventSessionEnded}
	for i, want := range wantSeq {
		select {
		case ev := <-events:
			if ev.Type != want {
				t.Fatalf("event[%d] = %v, want %v", i, ev.Type, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for event[%d] (%v)", i, want)
		}
	}
}

func TestInGameQuitDialogDoesNotStopAutomationAndReconnectsOnLobby(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "console.log")
	if err := os.WriteFile(logPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := defaultConfig()
	cfg.GFNLogPath = logPath
	cfg.LaunchGFN = false
	cfg.DisconnectDelaySec = 0
	cfg.ReconnectOnSessionEnd = true
	cfg.ReconnectDelaySec = 1
	cfg.WatchPollIntervalMs = 30

	var gfnAlive atomic.Bool
	gfnAlive.Store(true)

	engine := NewAutomationEngine(filepath.Join(tmpDir, "config.json"), cfg, true, true)
	engine.isGFNRunningFn = func() bool { return gfnAlive.Load() }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	loopDone := make(chan error, 1)
	go func() {
		loopDone <- engine.runAutomationLoop(ctx, cfg)
	}()

	waitFor := func(desc string, timeout time.Duration, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	appendLine := func(line string) {
		t.Helper()
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(line + "\n")
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Wait until automation enters lobby_ready with VPN connected.
	waitFor("initial lobby VPN connected", 3*time.Second, func() bool {
		snap := engine.Snapshot()
		return snap.Automation.Phase == "lobby_ready" && engine.vpn.IsRunning()
	})

	// 1. Enter game streaming -> VPN disconnects.
	appendLine("2026-12-23 09:53:32.000 INFO  gfn/StreamerManagerService  Advancing to state: Loading ")
	appendLine("2026-12-23 09:53:46.000 INFO  gfn/StreamerManagerService  Advancing to state: Streaming ")
	waitFor("VPN disconnected during streaming", 3*time.Second, func() bool {
		return !engine.vpn.IsRunning()
	})

	// 2. Press Cmd+Q during streaming: GFN logs "Application is shutting down" before
	// cancelling app shutdown and returning to lobby ("Advancing to state: Done").
	appendLine("2026-12-23 09:53:59.490 INFO  PluginsNotificationHandlerService  Application is shutting down, sending telemetry for all plugins before exit ")
	time.Sleep(250 * time.Millisecond)
	select {
	case err := <-loopDone:
		t.Fatalf("automation loop exited prematurely while GFN was still running (err=%v)", err)
	default:
	}

	appendLine("2026-12-23 09:54:03.039 INFO  gfn/StreamerManagerService  Advancing to state: Done ")

	// 3. Automation must stay alive and reconnect VPN for lobby.
	waitFor("VPN reconnected on lobby return", 4*time.Second, func() bool {
		snap := engine.Snapshot()
		return snap.Automation.Phase == "lobby_ready" && engine.vpn.IsRunning()
	})

	// 4. Actual GFN app exit -> automation finishes and disconnects VPN.
	gfnAlive.Store(false)
	appendLine("2026-12-23 09:55:00.000 INFO  PluginsNotificationHandlerService  Application is shutting down, sending telemetry for all plugins before exit ")

	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("runAutomationLoop returned error on real exit: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for automation loop to exit after GFN closed")
	}

	if engine.vpn.IsRunning() {
		t.Fatalf("expected VPN to be disconnected after GFN exited")
	}
}
