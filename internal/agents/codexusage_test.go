package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexQuotaFixture(t *testing.T) {
	mode := os.Getenv("COMMANDEM_QUOTA_FIXTURE")
	if mode == "" {
		return
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var req codexRPC
		if dec.Decode(&req) != nil {
			os.Exit(0)
		}
		switch req.Method {
		case "initialize":
			_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "initialized":
		case "account/rateLimits/read":
			if mode == "hang" {
				time.Sleep(time.Minute)
				os.Exit(1)
			}
			if mode == "error" {
				_ = enc.Encode(map[string]any{"id": req.ID, "error": map[string]any{"message": "sensitive detail"}})
				continue
			}
			used := 25
			if mode == "home" && strings.HasSuffix(os.Getenv("CODEX_HOME"), "second") {
				used = 73
			}
			// Unsolicited notifications cannot replace the requested full snapshot.
			_ = enc.Encode(map[string]any{"method": "account/rateLimits/updated", "params": map[string]any{}})
			_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{"rateLimitsByLimitId": map[string]any{"codex": map[string]any{"primary": map[string]any{"usedPercent": used, "windowDurationMins": 300, "resetsAt": 2000000000}}}}})
		default:
			os.Exit(9) // A quota read must never start a thread or model turn.
		}
	}
}

func TestReadCodexQuotaAtUsesSelectedHome(t *testing.T) {
	exe, _ := os.Executable()
	wrapper := filepath.Join(t.TempDir(), "codex")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexQuotaFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	t.Setenv("COMMANDEM_QUOTA_FIXTURE", "home")
	home := filepath.Join(t.TempDir(), "second")
	report, err := ReadCodexQuotaAt(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	if got := report.RateLimitsByLimitID["codex"].Primary.UsedPercent; got != 73 {
		t.Fatalf("selected CODEX_HOME was not routed to quota RPC: %v", got)
	}
}
func TestReadCodexQuota(t *testing.T) {
	for _, mode := range []string{"ok", "error", "hang"} {
		t.Run(mode, func(t *testing.T) {
			exe, _ := os.Executable()
			wrapper := filepath.Join(t.TempDir(), "codex")
			body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexQuotaFixture$\n"
			if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
			t.Setenv("COMMANDEM_QUOTA_FIXTURE", mode)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			report, err := ReadCodexQuota(ctx)
			if mode != "ok" {
				if err == nil {
					t.Fatal("expected failure")
				}
				if strings.Contains(err.Error(), "sensitive") {
					t.Fatal("leaked diagnostic")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			window := report.RateLimitsByLimitID["codex"].Primary
			if window == nil || window.UsedPercent != 25 || *window.WindowDurationMins != 300 || report.CheckedAt.IsZero() {
				t.Fatalf("bad snapshot: %+v", report)
			}
		})
	}
}
func TestCodexExecUsageKnownVersusMissing(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		known bool
	}{
		{`{"type":"turn.completed"}`, false},
		{`{"type":"turn.completed","usage":{"input_tokens":0,"output_tokens":0}}`, true},
	} {
		events, _ := (codexAgent{}).MapEvent([]byte(tc.raw), time.Now())
		if len(events) != 1 || events[0].UsageReported == nil || *events[0].UsageReported != tc.known {
			t.Fatalf("wrong usage availability: %+v", events)
		}
	}
}
