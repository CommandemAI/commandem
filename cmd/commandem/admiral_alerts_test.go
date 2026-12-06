package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func TestAdmiralCurrentAlertsDisappearWhenSourcesRecover(t *testing.T) {
	now := time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)
	usage := usagefleet.Row{
		Provider: "codex", Account: "fixture", Kind: "subscription", LimitState: usagefleet.LimitAt,
		AsOf: now.Add(-time.Minute).Format(time.RFC3339), ResetsAt: now.Add(time.Minute).Format(time.RFC3339),
	}
	gate := rules.AdmGateRegression{
		Squadron: "sq-fixture", Project: "fixture", Member: "worker",
		LastPassHead: "pass", FailedHead: "fail", At: now,
	}
	initial := projectAdmiralAlerts(now, []usagefleet.Row{usage, usage}, []rules.AdmGateRegression{gate}, true, now, nil)
	if len(initial) != 3 {
		t.Fatalf("want one alert for each current issue, got %+v", initial)
	}
	resolved := projectAdmiralAlerts(now.Add(time.Minute), []usagefleet.Row{usage}, nil, false, time.Time{}, nil)
	if len(resolved) != 0 {
		t.Fatalf("resolved alerts linger: %+v", resolved)
	}
}

func TestAdmiralStepsProjectsOwnerPolicyRecovery(t *testing.T) {
	ownerStepFixture(t)
	path := policy.GlobalPath()
	for _, tc := range []struct {
		body string
		want int
	}{
		{"fixture_parse_marker = [", 1},
		{"# valid owner policy", 0},
	} {
		if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, stderr := ownedReminderCLI(t, "admiral", "steps", "--json")
		if code != 0 || stderr != "" {
			t.Fatalf("admiral steps: exit %d, stderr %q", code, stderr)
		}
		if strings.Contains(out, "fixture_parse_marker") || strings.Contains(out, path) {
			t.Fatalf("admiral steps exposed raw policy diagnostics: %s", out)
		}
		var wire struct {
			Queue struct {
				Alerts []admiral.LiveAlert `json:"alerts"`
			} `json:"admiral_steps"`
		}
		if err := json.Unmarshal([]byte(out), &wire); err != nil {
			t.Fatal(err)
		}
		if wire.Queue.Alerts == nil || len(wire.Queue.Alerts) != tc.want {
			t.Fatalf("want a non-null list with %d alerts, got %v", tc.want, wire.Queue.Alerts)
		}
		if tc.want > 0 && wire.Queue.Alerts[0].Kind != "policy-source" {
			t.Fatalf("wrong alert: %+v", wire.Queue.Alerts[0])
		}
	}
}

func TestAdmiralStepsShowsCurrentWakeFrequencyAlert(t *testing.T) {
	ownerStepFixture(t)
	now := time.Now()
	dir := filepath.Join(support.Dir(), admiral.StateDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		age  time.Duration
		want int
	}{{time.Minute, 1}, {2 * time.Hour, 0}} {
		state := admiral.StateFile{Alert: admiral.AlertConfig{WakesPerHour: 1}}
		for range 2 {
			state.Wakes = append(state.Wakes, admiral.WakeStamp{
				At: now.Add(-tc.age), Triggers: []string{rules.TriggerIdleLaneReadyWork},
			})
		}
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, stderr := ownedReminderCLI(t, "admiral", "steps", "--json")
		if code != 0 || stderr != "" {
			t.Fatalf("admiral steps: exit %d, stderr %q", code, stderr)
		}
		var wire struct {
			Queue struct {
				Alerts []admiral.LiveAlert `json:"alerts"`
			} `json:"admiral_steps"`
		}
		if err := json.Unmarshal([]byte(out), &wire); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, row := range wire.Queue.Alerts {
			if row.Kind == "wake-frequency" {
				count++
				if !strings.Contains(row.Detail, "2 times in the last hour, mostly idle-lane wakes") {
					t.Fatalf("missing count or breakdown: %+v", row)
				}
			}
		}
		if count != tc.want {
			t.Fatalf("got %d wake-frequency rows at age %s, want %d", count, tc.age, tc.want)
		}
	}
}
