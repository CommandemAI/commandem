package agents

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const agyQuotaErr = "antigravity: exit status 3: Antigravity ended with ERROR: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 161h6m21s."

func agyLimitsEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func TestAntigravityChatQuotaSignal(t *testing.T) {
	// The subscription refusal comes from a native ERROR result captured in
	// November. The per-model wording is a separate diagnostic shipped by agy.
	const quota = "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 161h6m21s."
	const script = `#!/bin/sh
printf '%s\n' "$FIXTURE_FRAME"
exit "$FIXTURE_EXIT"
`
	bin := filepath.Join(t.TempDir(), "fake-agy")
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	for _, tc := range []struct {
		name, status, text, exit string
		wantLimit                bool
	}{
		{"account quota", "ERROR", quota, "3", true},
		{"account quota with RPC status", "ERROR", "RESOURCE_EXHAUSTED (code 429): " + quota, "3", true},
		{"stream refusal with clean exit", "ERROR", quota, "0", true},
		{"model quota", "ERROR", "RESOURCE_EXHAUSTED (code 429): You have exhausted your quota on this model.", "3", false},
		{"status without account scope", "ERROR", "RESOURCE_EXHAUSTED (code 429)", "3", false},
		{"invalid model", "ERROR", "invalid model selection: quota-model not recognized", "3", false},
		{"signed out", "ERROR", "Please sign in to view available models.", "3", false},
		{"backend capacity", "ERROR", "Selected model is at capacity.", "3", false},
		{"network", "ERROR", "Cannot connect to the quota service.", "3", false},
		{"assistant discusses quota", "SUCCESS", quota, "0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agyLimitsEnv(t)
			result := map[string]string{"conversation_id": "fixture-id", "status": tc.status}
			terminal := "error"
			if tc.status == "SUCCESS" {
				terminal = "result"
				result["response"] = tc.text
			} else {
				result["error"] = tc.text
			}
			frame, err := json.Marshal(map[string]any{"event": "result", "result": result})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("FIXTURE_FRAME", string(frame))
			t.Setenv("FIXTURE_EXIT", tc.exit)
			opts := ChatOpts{WorkingDir: t.TempDir(), Project: "fixture", Account: "spare"}
			events := runChatEvents(t, &antigravityAgent{}, opts, "{\"text\":\"hello\"}\n")
			var signal *ChatEvent
			terminals := 0
			for _, ev := range events {
				switch ev.Event {
				case "ratelimit":
					if signal != nil || terminals != 0 || ev.RateStatus != "rejected" {
						t.Fatalf("expected one rejected signal before the turn ended: %+v", ev)
					}
					signal = &ev
				case "result", "error":
					terminals++
					if ev.Event != terminal || (terminal == "error" && !strings.Contains(ev.Message, tc.text)) {
						t.Fatalf("wrong terminal for fixture: %+v", ev)
					}
				}
			}
			if terminals != 1 {
				t.Fatalf("expected one terminal, got %d", terminals)
			}
			if (signal != nil) != tc.wantLimit {
				t.Errorf("rejected ratelimit signal = %v, want %v", signal != nil, tc.wantLimit)
			}
			limits := AntigravityLimits()
			record, found := limits["spare"]
			if found != tc.wantLimit || len(limits) > 1 {
				t.Errorf("recorded accounts = %+v, want only the exhausted account", limits)
			}
			if tc.wantLimit && signal != nil {
				limited, err := time.Parse(time.RFC3339, record.LimitedAt)
				if err != nil || signal.ResetsAt != limited.Add(161*time.Hour+6*time.Minute+21*time.Second).Format(time.RFC3339) ||
					record.ResetsAt != signal.ResetsAt {
					t.Errorf("signal reset %q and account record %+v disagree with the provider duration", signal.ResetsAt, record)
				}
			}
			if tc.status == "ERROR" {
				// The run/failover path uses this typed classification instead
				// of reading the desktop event stream.
				refusal := ClassifyQuotaError("antigravity", "spare", errors.New("Antigravity ended with ERROR: "+tc.text))
				provider, account, reset, classified := QuotaDetails(refusal)
				if classified != tc.wantLimit || classified && (provider != "antigravity" || account != "spare" || reset == "") {
					t.Errorf("run quota classification = %q %q %q %v, want account limit %v", provider, account, reset, classified, tc.wantLimit)
				}
			}
		})
	}
}

func TestRecordAntigravityLimitParsesResetsIn(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if !RecordAntigravityLimit("spare", agyQuotaErr, now) {
		t.Fatal("quota error was not recorded")
	}
	got := AntigravityLimits()["spare"]
	want := now.Add(161*time.Hour + 6*time.Minute + 21*time.Second).Format(time.RFC3339)
	if got.ResetsAt != want {
		t.Fatalf("resets_at = %q, want %q", got.ResetsAt, want)
	}
	if strings.Contains(got.Source, "exit status") || !strings.HasPrefix(got.Source, "Individual quota reached") {
		t.Fatalf("source should be the provider limit line: %q", got.Source)
	}
}

func TestRecordAntigravityLimitReplacesAndIgnoresOtherErrors(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if RecordAntigravityLimit("a", "Antigravity ended with ERROR: network unreachable", now) {
		t.Fatal("a non-quota error must not be recorded")
	}
	RecordAntigravityLimit("a", agyQuotaErr, now)
	RecordAntigravityLimit("b", agyQuotaErr, now)
	RecordAntigravityLimit("a", "usage limit reached, Resets in 1h", now.Add(time.Minute))
	l := AntigravityLimits()
	if len(l) != 2 || l["a"].ResetsAt != now.Add(time.Minute+time.Hour).Format(time.RFC3339) {
		t.Fatalf("one entry per account, latest wins: %+v", l)
	}
}

func TestRecordAntigravityLimitAbsoluteAndUnknown(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local)
	RecordAntigravityLimit("", "usage limit reached. Available after Nov 21 at 9:54 PM", now)
	RecordAntigravityLimit("x", "Individual quota reached.", now)
	l := AntigravityLimits()
	want := time.Date(2026, 11, 21, 21, 54, 0, 0, time.Local).UTC().Format(time.RFC3339)
	if l["default"].ResetsAt != want {
		t.Fatalf("absolute reset = %q, want %q", l["default"].ResetsAt, want)
	}
	if l["x"].ResetsAt != "unknown" {
		t.Fatalf("no reset text must record unknown: %+v", l["x"])
	}
}

func TestRecordAntigravityLimitNewerSchemaAndCorrupt(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Now()
	p := filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), "antigravity_limits.json")
	_ = os.WriteFile(p, []byte(`{"schema":9,"limits":[]}`), 0o600)
	if RecordAntigravityLimit("a", agyQuotaErr, now) {
		t.Fatal("must not rewrite a newer-schema file")
	}
	_ = os.WriteFile(p, []byte(`{not json`), 0o600)
	if !RecordAntigravityLimit("a", agyQuotaErr, now) {
		t.Fatal("corrupt file should be quarantined and rewritten")
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatal("corrupt file not quarantined")
	}
}
