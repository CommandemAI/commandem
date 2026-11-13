package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func bridgeFixture(t *testing.T, fields map[string]any) observeSignal {
	t.Helper()
	fields["id"] = "fixture"
	fields["observed_at"] = time.Now().UTC()
	fields["fresh_until"] = time.Now().Add(time.Hour)
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var s observeSignal
	if err = json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}
func bridgeGather(t *testing.T, signals ...observeSignal) map[string]any {
	t.Helper()
	cs := observeCollectors{}
	for _, k := range observeSourceOrder {
		cs[k] = func(context.Context, time.Time) ([]observeSignal, error) { return nil, nil }
	}
	cs["services"] = func(context.Context, time.Time) ([]observeSignal, error) { return signals, nil }
	b, err := json.Marshal(gatherObserve(context.Background(), time.Now(), cs))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err = json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestBridgeProducerOwnsTiers(t *testing.T) {
	groundworkHome(t)
	cases := []struct {
		name, kind, state, severity string
		extra                       map[string]any
		want                        int
	}{
		{"hygiene", "project-health", "fail", "critical", nil, 3},
		{"unknown quota", "capacity", "unknown", "critical", nil, 3},
		{"low quota", "capacity", "constrained", "warning", map[string]any{"used_pct": 84.9}, 3},
		{"high quota", "capacity", "constrained", "warning", map[string]any{"used_pct": 85.0}, 1},
		{"limited quota", "capacity", "limited", "critical", nil, 1},
		{"site blip", "service", "down", "critical", map[string]any{"consecutive_failures": 2}, 3},
		{"site down", "service", "down", "critical", map[string]any{"consecutive_failures": 3}, 1},
		{"site up", "service", "up", "healthy", nil, 3},
		{"check failing", "attention", "needs-action", "critical", map[string]any{"reason": "failing-checks"}, 1},
		{"approval", "approval", "waiting", "warning", nil, 0},
		{"plan", "run", string(agents.AwaitingApproval), "warning", nil, 0},
		{"running", "run", "executing", "info", nil, 2},
		{"queued", "run", "queued", "info", nil, 2},
		{"receipt", "receipt", "failed", "critical", nil, 3},
		{"unknown kind", "future-kind", "unknown", "critical", nil, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"kind": tc.kind, "state": tc.state, "severity": tc.severity}
			for k, v := range tc.extra {
				fields[k] = v
			}
			v := bridgeGather(t, bridgeFixture(t, fields))
			if v["bridge_schema"] != float64(1) {
				t.Errorf("missing Bridge schema: %v", v["bridge_schema"])
			}
			row := v["signals"].([]any)[0].(map[string]any)
			if tc.kind == "project-health" && row["severity"] == "critical" {
				t.Error("critical hygiene escaped producer ceiling")
			}
			if tc.kind == "capacity" && tc.state == "unknown" && row["severity"] != "info" {
				t.Error("unknown quota escaped neutral grade")
			}
			if row["tier"] != float64(tc.want) {
				t.Errorf("tier=%v want %d", row["tier"], tc.want)
			}
		})
	}
}
func TestBridgeFixUsesOriginAndObservedConditionNotRunSuccessAlone(t *testing.T) {
	groundworkHome(t)
	now := time.Now().UTC()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*agents.AgentRun{
		{RunID: "old", OriginSignal: "fixture", Project: "fixture", Task: "old", Phase: agents.Failed, EnqueuedAt: now.Add(-time.Hour), EndedAt: now.Add(-time.Hour)},
		{RunID: "latest", OriginSignal: "fixture", Project: "fixture", Task: "latest", Phase: agents.Done, EnqueuedAt: now.Add(-time.Minute), EndedAt: now.Add(-30 * time.Second)},
	} {
		if err = st.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, state, severity string
		observed              time.Time
		want                  string
	}{
		{"post-run healthy", "up", "healthy", now, "resolved"},
		{"reopened", "down", "critical", now, "failed"},
		{"old healthy is not verification", "up", "healthy", now.Add(-time.Hour), "unconfirmed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := bridgeFixture(t, map[string]any{"kind": "service", "state": tc.state, "severity": tc.severity, "consecutive_failures": 3})
			s.ObservedAt = tc.observed
			row := bridgeGather(t, s)["signals"].([]any)[0].(map[string]any)
			fix, ok := row["fix"].(map[string]any)
			if !ok {
				t.Fatal("missing fix link")
			}
			if fix["state"] != tc.want || fix["run_id"] != "latest" {
				t.Errorf("fix=%v want latest/%s", fix, tc.want)
			}
		})
	}
}

func TestBridgeFixPhaseStatesAndNoLinkedRun(t *testing.T) {
	for _, tc := range []struct {
		phase agents.Phase
		want  string
	}{
		{agents.Queued, "staged"}, {agents.Planned, "staged"}, {agents.AwaitingApproval, "staged"}, {agents.AwaitingContextReview, "staged"}, {agents.WaitingQuota, "staged"},
		{agents.Planning, "running"}, {agents.Executing, "running"}, {agents.Failed, "failed"}, {agents.Killed, "failed"},
	} {
		t.Run(string(tc.phase), func(t *testing.T) {
			groundworkHome(t)
			st, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if err = st.PutRun(&agents.AgentRun{RunID: "phase-run", OriginSignal: "fixture", Phase: tc.phase, EnqueuedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			row := bridgeGather(t, bridgeFixture(t, map[string]any{"kind": "service", "state": "down", "severity": "critical"}))["signals"].([]any)[0].(map[string]any)
			if f := row["fix"].(map[string]any); f["state"] != tc.want || f["run_id"] != "phase-run" {
				t.Errorf("phase link=%v", f)
			}
		})
	}
	t.Run("no link", func(t *testing.T) {
		groundworkHome(t)
		row := bridgeGather(t, bridgeFixture(t, map[string]any{"kind": "service", "state": "up", "severity": "healthy"}))["signals"].([]any)[0].(map[string]any)
		if row["fix"].(map[string]any)["state"] != "none" {
			t.Errorf("invented link: %v", row["fix"])
		}
	})
}
