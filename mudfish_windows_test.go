//go:build windows

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodeDecodeMudrunServiceProtocol(t *testing.T) {
	raw, err := encodeMudrunServiceRequest("mudrun_start", nil)
	if err != nil {
		t.Fatalf("encode mudrun_start failed: %v", err)
	}
	if string(raw) != `{"command":"mudrun_start","args":[]}` {
		t.Fatalf("unexpected mudrun_start JSON: %s", string(raw))
	}

	cfg := defaultConfig()
	cfg.MudfishPort = 9090
	cfg.MudfishUsername = "alice"
	cfg.MudfishPassword = `p\w"`
	cfg.MudfishExtraArgs = []string{"-N"}
	args := buildMudrunStartArgs(cfg)
	rawArgs, err := encodeMudrunServiceRequest("mudrun_start", args)
	if err != nil {
		t.Fatalf("encode mudrun_start with args failed: %v", err)
	}
	var decoded mudrunServiceStartReq
	if err := json.Unmarshal(rawArgs, &decoded); err != nil {
		t.Fatalf("unmarshal encoded request failed: %v", err)
	}
	if decoded.Command != "mudrun_start" || len(decoded.Args) != 7 || decoded.Args[5] != `p\w"` {
		t.Fatalf("unexpected decoded args: %+v", decoded)
	}

	stopRaw, err := encodeMudrunServiceRequest("mudrun_stop", nil)
	if err != nil {
		t.Fatalf("encode mudrun_stop failed: %v", err)
	}
	if string(stopRaw) != `{"command":"mudrun_stop"}` {
		t.Fatalf("unexpected mudrun_stop JSON: %s", string(stopRaw))
	}

	oversized := []string{strings.Repeat("a", mudrunServiceMaxPayload)}
	if _, err := encodeMudrunServiceRequest("mudrun_start", oversized); err == nil {
		t.Fatalf("expected error for oversized payload")
	}

	resp, err := decodeMudrunServiceResponse([]byte("{ \"status\": 200, \"msg\": \"ok\" }\x00\x00"))
	if err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if resp.Status != 200 || resp.Msg != "ok" {
		t.Fatalf("unexpected response: %+v", resp)
	}

	if _, err := decodeMudrunServiceResponse([]byte("\x00\x00")); err == nil {
		t.Fatalf("expected error for empty response")
	}
}

func TestDetectMudfishBinaryWithEmptyEnvAndRegistry(t *testing.T) {
	var checked []string
	existsFn := func(p string) bool {
		checked = append(checked, p)
		return strings.EqualFold(p, `D:\Apps\Mudfish\mudrun.exe`)
	}
	regFn := func() []string {
		return []string{`D:\Apps\Mudfish`}
	}
	got := detectMudfishBinaryWith("", "", existsFn, regFn, nil)
	if got != `D:\Apps\Mudfish\mudrun.exe` {
		t.Fatalf("expected registry path, got %q", got)
	}
	for _, p := range checked {
		if !filepath.IsAbs(p) {
			t.Fatalf("relative path checked when env vars empty: %q", p)
		}
	}

	lookPathCalled := false
	got = detectMudfishBinaryWith("", "", func(string) bool { return false }, func() []string { return nil }, func(name string) (string, error) {
		lookPathCalled = true
		return `E:\Tools\mudrun.exe`, nil
	})
	if !lookPathCalled || got != `E:\Tools\mudrun.exe` {
		t.Fatalf("expected LookPath fallback, got %q (called=%v)", got, lookPathCalled)
	}
}

func TestExtractDirFromCommandValue(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`"C:\Custom\Mudfish\uninstall.exe" /S`, `C:\Custom\Mudfish`},
		{`C:\Custom\Mudfish\mudrun.exe,0`, `C:\Custom\Mudfish`},
		{`C:\Program Files (x86)\Mudfish Cloud VPN\mudrun.exe`, `C:\Program Files (x86)\Mudfish Cloud VPN`},
		{`D:\Mudfish\`, `D:\Mudfish\`},
		{``, ``},
	}
	for _, tc := range cases {
		if got := extractDirFromCommandValue(tc.in); got != tc.want {
			t.Errorf("extractDirFromCommandValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEscapeWindowsArgsTrailingBackslash(t *testing.T) {
	got := escapeWindowsArgs([]string{"-u", "alice", "-p", `pa ss\`})
	if !strings.Contains(got, `"pa ss\\"`) {
		t.Fatalf("expected trailing backslash with space to be properly escaped by syscall.EscapeArg, got: %s", got)
	}
	got2 := escapeWindowsArgs([]string{`C:\Program Files\Test\`})
	if got2 != `"C:\Program Files\Test\\"` {
		t.Fatalf("expected %q, got %q", `"C:\Program Files\Test\\"`, got2)
	}
	got3 := quoteWindowsArgs([]string{`a\"b`})
	if got3 != `a\\\"b` {
		t.Fatalf("expected %q, got %q", `a\\\"b`, got3)
	}
}
