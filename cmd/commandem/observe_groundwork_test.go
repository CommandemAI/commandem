package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

func groundworkHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_REGISTRY_DIR"} {
		t.Setenv(k, home)
	}
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_CHAT_AGENT", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
}

func TestGroundworkHygieneNeverCritical(t *testing.T) {
	groundworkHome(t)
	now := time.Now().UTC()
	err := health.SaveState(health.State{Projects: map[string]health.ProjectState{"fixture": {
		LastAudit: now, Findings: []health.Finding{{Check: "git_clean", Status: health.StatusSkip, Message: "skip", Hash: "skip"}, {Check: "git_clean", Status: health.StatusFail, Message: "dirty", Hash: "fail"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := collectHealthSignals(withObserveIncludeUnregistered(context.Background(), true), now)
	if err != nil || len(got) != 1 {
		t.Fatalf("fixture: %v %v", got, err)
	}
	if got[0].Severity != "warning" || got[0].State != "fail" {
		t.Fatalf("hygiene must retain worst finding without critical urgency: %+v", got[0])
	}
}

func TestGroundworkUnknownQuotaNeutral(t *testing.T) {
	rows := observeCapacityRows(fleetUsageReport{Rows: []fleetUsageRow{{Provider: "codex", Window: "week"}}}, time.Now())
	if len(rows) != 1 || rows[0].Severity != "info" || rows[0].State != "unknown" {
		t.Fatalf("unknown quota: %+v", rows)
	}
}

func TestGroundworkFailingCheckCritical(t *testing.T) {
	no := false
	rows := observeNotificationRows(&snapshot.Snapshot{Projects: []project.Project{{Name: "fixture", IsPeriodic: true, CheckOK: &no, CheckResults: []project.CheckResult{{Name: "test", OK: false}}}}}, time.Now())
	if len(rows) != 1 || rows[0].Severity != "critical" {
		t.Fatalf("actual failing-check attention must stay urgent: %+v", rows)
	}
}

func TestGroundworkGoOwnsActionProjection(t *testing.T) {
	now := time.Now().UTC()
	fixtures := []observeSignal{
		{ID: "hygiene", Source: "health", Kind: "project-health", State: "fail", Severity: "critical"},
		{ID: "unknown-quota", Source: "capacity", Kind: "capacity", State: "unknown", Severity: "warning"},
		{ID: "failed-run", Source: "runs", Kind: "run", State: "failed", Severity: "critical"},
		{ID: "down-site", Source: "services", Kind: "service", State: "down", Severity: "critical"},
		{ID: "check", Source: "notifications", Kind: "attention", State: "needs-action", Severity: "critical"},
	}
	collectors := observeCollectors{}
	for _, key := range observeSourceOrder {
		collectors[key] = func(context.Context, time.Time) ([]observeSignal, error) { return nil, nil }
	}
	collectors["health"] = func(context.Context, time.Time) ([]observeSignal, error) { return fixtures, nil }
	got := gatherObserve(context.Background(), now, collectors)
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err = json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	var count int
	if len(wire["needs_action"]) == 0 {
		t.Error("Go snapshot must publish needs_action count")
	} else if err = json.Unmarshal(wire["needs_action"], &count); err != nil || count != 3 {
		t.Errorf("count=%d err=%v", count, err)
	}
	if delta := diffObserve(observeSnapshot{}, got); delta.NeedsAction != 3 {
		t.Errorf("delta lost action count: %d", delta.NeedsAction)
	}
	var signals []map[string]any
	if err = json.Unmarshal(wire["signals"], &signals); err != nil {
		t.Fatal(err)
	}
	for _, s := range signals {
		want := s["id"] != "hygiene" && s["id"] != "unknown-quota"
		if s["needs_action"] != want {
			t.Errorf("Go action projection %s=%v want %v", s["id"], s["needs_action"], want)
		}
		if s["id"] == "unknown-quota" && s["severity"] != "info" {
			t.Errorf("unreported quota remained urgent: %+v", s)
		}
	}
}

func TestGroundworkOriginRoundTripRetryAndQueue(t *testing.T) {
	groundworkHome(t)
	var run agents.AgentRun
	if err := json.Unmarshal([]byte(`{"run_id":"origin-fixture","project":"fixture","task":"fix","phase":"failed","origin_signal":"service:fixture"}`), &run); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.PutRun(&run); err != nil {
		t.Fatal(err)
	}
	store, err = agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	retry, err := retryRunFrom(store.GetRun(run.RunID), "retry-fixture", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for label, v := range map[string]any{"stored": store.GetRun(run.RunID), "retry": retry, "queue": runJSON{AgentRun: &run}, "web": runToWebJSON(&run, "", "")} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err = json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m["origin_signal"] != "service:fixture" {
			t.Errorf("%s lost origin: %v", label, m["origin_signal"])
		}
	}
	var receipt agents.Receipt
	if err = json.Unmarshal([]byte(`{"project":"fixture","task":"fix","kind":"runner","origin_signal":"service:fixture"}`), &receipt); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["origin_signal"] != "service:fixture" {
		t.Errorf("receipt lost origin: %v", m["origin_signal"])
	}
}

func TestGroundworkEnqueueAcceptsAndPersistsOrigin(t *testing.T) {
	name, _, _ := launchFixture(t)
	code, out := execVerb(t, "enqueue", name, "Repair the fixture", "--origin-signal", "service:fixture")
	if code != 0 {
		t.Fatalf("enqueue exit=%d: %s", code, out)
	}
	runs := queuedRuns(t)
	if len(runs) != 1 {
		t.Fatalf("runs=%d", len(runs))
	}
	b, _ := json.Marshal(runs[0])
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["origin_signal"] != "service:fixture" {
		t.Fatalf("enqueue lost origin: %v", m["origin_signal"])
	}
}

func TestGroundworkLaunchPinsOriginInDelegation(t *testing.T) {
	name, _, _ := launchFixture(t)
	for _, via := range []string{"enqueue", "autopilot"} {
		before := launchPreview(t, name, "--mission", launchMissionID, "--via", via)
		after := launchPreview(t, name, "--mission", launchMissionID, "--via", via, "--origin-signal", "service:fixture")
		found := false
		for i, a := range after.Argv {
			if a == "--origin-signal" && i+1 < len(after.Argv) && after.Argv[i+1] == "service:fixture" {
				found = true
			}
		}
		if !found || after.Revision == before.Revision {
			t.Fatalf("%s origin not bound to preview/delegate: %+v", via, after)
		}
	}
}

func TestGroundworkApproveCarriesOriginToRealReceiptPath(t *testing.T) {
	approveFixture(t) // owned fake provider, no network or provider turns
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "origin-approve", Project: "role-fixture", Task: "fixture task", Plan: "fixture plan", Phase: agents.AwaitingApproval, Mode: "plan", OriginSignal: "service:fixture"}
	if err = store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err = executeRun(context.Background(), store, run, false); err != nil {
		t.Fatal(err)
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, receipt := range receipts {
		if receipt.RunID == run.RunID {
			found = true
			if receipt.OriginSignal != run.OriginSignal {
				t.Fatalf("approved receipt lost origin: %+v", receipt)
			}
		}
	}
	if !found {
		t.Fatal("no receipt written")
	}
}

func TestGroundworkOriginValidationAndLegacyOmission(t *testing.T) {
	name, _, _ := launchFixture(t)
	for _, value := range []string{"", " service:fixture", "service:fixture\n", strings.Repeat("x", 513)} {
		code, out := execVerb(t, "enqueue", name, "No dispatch", "--origin-signal", value)
		if code != 2 {
			t.Errorf("invalid origin exit=%d: %s", code, out)
		}
	}
	if got := queuedRuns(t); len(got) != 0 {
		t.Fatalf("invalid origins staged %d runs", len(got))
	}
	for label, value := range map[string]any{"run": agents.AgentRun{}, "queue": runToWebJSON(&agents.AgentRun{}, "", ""), "receipt": agents.Receipt{}} {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "origin_signal") {
			t.Errorf("legacy %s gained nonempty origin: %s", label, b)
		}
	}
}

func TestGroundworkFailedRunAndDownSiteRemainCritical(t *testing.T) {
	groundworkHome(t)
	now := time.Now().UTC()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.PutRun(&agents.AgentRun{RunID: "failed", Project: "fixture", Task: "Synthetic", Phase: agents.Failed, EndedAt: now}); err != nil {
		t.Fatal(err)
	}
	runs, err := collectRunSignals(context.Background(), now)
	if err != nil || len(runs) != 1 || runs[0].Severity != "critical" {
		t.Fatalf("failed run: %+v %v", runs, err)
	}
	if err = monitor.SaveState(monitor.MonitorState{Projects: map[string]monitor.ProjectState{"down": {CurrentStatus: monitor.StatusDown, LastChecked: now}, "up": {CurrentStatus: monitor.StatusUp, LastChecked: now}}}); err != nil {
		t.Fatal(err)
	}
	sites, err := collectServiceSignals(context.Background(), now)
	if err != nil || len(sites) != 2 {
		t.Fatalf("site fixture: %+v %v", sites, err)
	}
	for _, site := range sites {
		want := "healthy"
		if site.State == "down" {
			want = "critical"
		}
		if site.Severity != want {
			t.Errorf("site grade: %+v", site)
		}
	}
}
