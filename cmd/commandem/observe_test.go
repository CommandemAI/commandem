package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestGatherObserveRunsAllSourcesConcurrentlyAndSortsSignals(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	collectors := observeCollectors{}
	for i, source := range observeSourceOrder {
		i, source := i, source
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) {
			time.Sleep(40 * time.Millisecond)
			severity := "info"
			if i == 3 {
				severity = "critical"
			}
			return []observeSignal{{
				ID: source + ":one", Source: source, Kind: "fixture", State: "observed", Severity: severity,
				Summary: source, Evidence: "fixture", ObservedAt: now.Add(time.Duration(i) * time.Minute),
				FreshUntil: now.Add(time.Hour), References: signalRefs(), Actions: signalActions(),
			}}, nil
		}
	}
	started := time.Now()
	got := gatherObserve(context.Background(), now, collectors)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.SchemaVersion != observeSchemaVersion || !got.GeneratedAt.Equal(now) {
		t.Fatalf("snapshot identity = schema %d at %s", got.SchemaVersion, got.GeneratedAt)
	}
	if len(got.Sources) != len(observeSourceOrder) || len(got.Signals) != len(observeSourceOrder) {
		t.Fatalf("sources/signals = %d/%d", len(got.Sources), len(got.Signals))
	}
	if got.Signals[0].Source != "capacity" || got.Signals[0].Severity != "critical" {
		t.Fatalf("critical signal must sort first: %#v", got.Signals[0])
	}
	if got.Signals[1].Source != "receipts" { // newest info signal first
		t.Fatalf("info signals must sort newest first: %#v", got.Signals)
	}
}

func TestGatherObservePreservesPartialSignalsAndNamesSourceError(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	boom := errors.New("fleet registry unreadable")
	collectors := observeCollectors{}
	for _, source := range observeSourceOrder {
		source := source
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) {
			if source == "fleet" {
				return []observeSignal{{
					ID: "node:last-known", Source: source, Kind: "node", State: "unknown", Severity: "warning",
					Summary: "last known node", Evidence: "cached", ObservedAt: now, FreshUntil: now,
					References: signalRefs(), Actions: signalActions(),
				}}, boom
			}
			return nil, nil
		}
	}
	got := gatherObserve(context.Background(), now, collectors)
	if len(got.Signals) != 1 || got.Sources["fleet"].Error != boom.Error() || got.Sources["fleet"].Count != 1 {
		t.Fatalf("partial snapshot = %#v", got)
	}
	for _, source := range observeSourceOrder {
		if _, ok := got.Sources[source]; !ok {
			t.Fatalf("missing source status for %q", source)
		}
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["signals"] == nil || wire["sources"] == nil {
		t.Fatalf("empty collections must remain present: %s", b)
	}
}

func TestGatherObserveReportsMissingCollectorWithoutDroppingOtherSources(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	got := gatherObserve(context.Background(), now, observeCollectors{
		"runs": func(context.Context, time.Time) ([]observeSignal, error) {
			return []observeSignal{{ID: "run:one", Source: "runs", Severity: "info", ObservedAt: now}}, nil
		},
	})
	if len(got.Signals) != 1 {
		t.Fatalf("signals = %#v", got.Signals)
	}
	if got.Sources["approvals"].Error != "collector unavailable" {
		t.Fatalf("missing collector status = %#v", got.Sources["approvals"])
	}
	if got.Signals[0].References == nil || got.Signals[0].Actions == nil || got.Signals[0].FreshUntil.IsZero() {
		t.Fatalf("signal collections/freshness were not normalized: %#v", got.Signals[0])
	}
}

func TestObserveRunActionsAdvertiseOnlyExecutableRetries(t *testing.T) {
	local := &agents.AgentRun{Phase: agents.Failed}
	if got := observeRunActions(local); len(got) != 2 || got[1] != "retry" {
		t.Fatalf("local failed actions = %#v", got)
	}
	quota := &agents.AgentRun{Phase: agents.Failed, Agent: "codex", Reason: "quota_exhausted"}
	if got := observeRunActions(quota); len(got) != 3 || got[2] != "reroute" {
		t.Fatalf("quota-exhausted local actions = %#v", got)
	}
	orchestrated := &agents.AgentRun{Phase: agents.Failed, Kind: "conduct"}
	if got := observeRunActions(orchestrated); len(got) != 1 || got[0] != "open" {
		t.Fatalf("orchestrated failed actions = %#v", got)
	}
	fleetRun := &agents.AgentRun{Phase: agents.Killed, Node: "lab"}
	if got := observeRunActions(fleetRun); len(got) != 1 || got[0] != "open" {
		t.Fatalf("fleet killed actions = %#v", got)
	}
}

func TestDiffObserveProducesDeterministicTypedChanges(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	before := observeSnapshot{
		SchemaVersion: observeSchemaVersion,
		Generation:    "sha256:before",
		GeneratedAt:   now,
		Signals: []observeSignal{
			{ID: "removed", Summary: "old", ObservedAt: now},
			{ID: "changed", Summary: "before", ObservedAt: now},
		},
		Sources: map[string]observeSourceStatus{"runs": {Count: 2}},
	}
	after := observeSnapshot{
		SchemaVersion: observeSchemaVersion,
		Generation:    "sha256:after",
		GeneratedAt:   now.Add(time.Minute),
		Signals: []observeSignal{
			{ID: "changed", Summary: "after", ObservedAt: now.Add(time.Minute)},
			{ID: "added", Summary: "new", ObservedAt: now.Add(time.Minute)},
		},
		Sources: map[string]observeSourceStatus{"runs": {Count: 2}},
	}

	got := diffObserve(before, after)
	if got.SchemaVersion != observeSchemaVersion || got.BaseGeneration != before.Generation ||
		got.Generation != after.Generation || !got.GeneratedAt.Equal(after.GeneratedAt) {
		t.Fatalf("delta identity = %#v", got)
	}
	if len(got.Upsert) != 2 || got.Upsert[0].ID != "changed" || got.Upsert[1].ID != "added" {
		t.Fatalf("upserts = %#v", got.Upsert)
	}
	if len(got.Remove) != 1 || got.Remove[0] != "removed" {
		t.Fatalf("removals = %#v", got.Remove)
	}
	if got.Sources["runs"].Count != 2 {
		t.Fatalf("source status = %#v", got.Sources)
	}
}

func TestObserveSummaryClipped(t *testing.T) {
	task := strings.Repeat("界", 5000) + "\nsecond line\tmore"
	collectors := observeCollectors{}
	for _, source := range observeSourceOrder {
		source := source
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) {
			return []observeSignal{{ID: source + ":long-task", Summary: task}}, nil
		}
	}
	got := gatherObserve(context.Background(), time.Now(), collectors)
	if len(got.Signals) != len(observeSourceOrder) {
		t.Fatalf("signals = %d", len(got.Signals))
	}
	for _, signal := range got.Signals {
		if len([]rune(signal.Summary)) > 183 || strings.ContainsAny(signal.Summary, "\r\n\t") {
			t.Fatalf("%s summary is not bounded to one line: %q", signal.Source, signal.Summary)
		}
		if signal.Summary != strings.Repeat("界", 180)+"..." {
			t.Fatalf("%s summary lost its prefix or truncation marker: %q", signal.Source, signal.Summary)
		}
	}
}

func TestObserveReceiptCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_REGISTRY_DIR", home)
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	for i := 0; i < 55; i++ {
		if err := agents.AppendReceipt(agents.Receipt{
			RunID: fmt.Sprintf("run-%02d", i), Project: "fixture", Task: strings.Repeat("x", 5000),
			FinishedAt: time.Date(2026, 9, 22, 12, i, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"default", nil, 50},
		{"explicit", []string{"-n", "2"}, 2},
		{"zero", []string{"-n", "0"}, 0},
		{"larger-than-store", []string{"-n", "100"}, 55},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := execVerb(t, append([]string{"observe", "--json"}, tc.args...)...)
			if code != 0 {
				t.Fatalf("observe exit %d: %s", code, out)
			}
			var got observeSnapshot
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("decode snapshot: %v: %s", err, out)
			}
			count := 0
			for _, signal := range got.Signals {
				if signal.Source != "receipts" {
					continue
				}
				if signal.ID != fmt.Sprintf("receipt:run-%02d", 54-count) {
					t.Fatalf("expected most recent receipts, got %q at %d", signal.ID, count)
				}
				if len(signal.Summary) > 183 {
					t.Fatalf("receipt summary not clipped: %d bytes", len(signal.Summary))
				}
				count++
			}
			if count != tc.want || got.Sources["receipts"].Count != tc.want {
				t.Fatalf("receipt signals/status = %d/%d, want %d", count, got.Sources["receipts"].Count, tc.want)
			}
		})
	}
	if code, out := execVerb(t, "observe", "--json", "-n", "-1"); code != 2 || !strings.Contains(out, "non-negative") {
		t.Fatalf("negative cap exit %d: %s", code, out)
	}
}

func TestObserveHealthCollapsed(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now().UTC()
	findings := []health.Finding{
		{Check: "tests", Status: health.StatusSkip, Message: "skipped", Hash: "skip"},
		{Check: "tests", Status: health.StatusFail, Message: "failed", Hash: "fail"},
		{Check: "tests", Status: health.StatusSkip, Message: "later skip", Hash: "later"},
		{Check: "tests", Status: health.StatusFail, Message: "resolved", Hash: "resolved", ResolvedAt: &now},
		{Check: "lint", Status: health.StatusSkip, Message: "no lint", Hash: "lint"},
	}
	state := health.State{Projects: map[string]health.ProjectState{
		"one": {LastAudit: now, Findings: findings},
		"two": {LastAudit: now, Findings: findings[:1]},
	}}
	if err := health.SaveState(state); err != nil {
		t.Fatal(err)
	}
	// "one"/"two" are not registered projects; opt in so the collapse logic is
	// what this test exercises (unregistered health state is hidden by default).
	ctx := withObserveIncludeUnregistered(context.Background(), true)
	got, err := collectHealthSignals(ctx, now)
	if err != nil || len(got) != 3 {
		t.Fatalf("health signals = %+v, err = %v", got, err)
	}
	for _, signal := range got {
		if signal.Summary == "one: tests" {
			if signal.Severity != "warning" || signal.State != "fail" || signal.Evidence != "3 unresolved findings: failed" {
				t.Fatalf("worst severity/count lost: %+v", signal)
			}
		} else if signal.Severity != "info" || signal.State != "skip" || !strings.HasPrefix(signal.Evidence, "1 unresolved finding:") {
			t.Fatalf("unrelated check/project combined: %+v", signal)
		}
	}
	// Identity follows the check, not a representative finding's message hash.
	state.Projects["one"] = health.ProjectState{LastAudit: now, Findings: findings[1:2]}
	if err := health.SaveState(state); err != nil {
		t.Fatal(err)
	}
	after, err := collectHealthSignals(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, signal := range after {
		if signal.Summary == "one: tests" {
			for _, before := range got {
				if before.Summary == signal.Summary && before.ID != signal.ID {
					t.Fatalf("health identity changed: %s -> %s", before.ID, signal.ID)
				}
			}
		}
	}
}

func TestObserveSurfacesQuotaExhaustionAndDeclaredFailover(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []*agents.AgentRun{
		{RunID: "exhausted", Project: "P", Task: "first", Agent: "codex", Account: "work",
			Phase: agents.Failed, Reason: "quota_exhausted", QuotaWindow: "five_hour", QuotaResetAt: "2026-09-23T14:30:00Z", EnqueuedAt: now},
		{RunID: "failed-over", Project: "P", Task: "second", Agent: "codex", Account: "personal",
			FallbackAccount: "personal", FailoverFrom: "work", Phase: agents.Done, Reason: "verified", EnqueuedAt: now,
			FailoverHistory: []agents.FailoverTransition{{FromAgent: "codex", FromAccount: "work",
				ToAgent: "codex", ToAccount: "personal", Reason: "quota_exhausted",
				ContextPolicy: "task_only", ContextState: "not_transferred",
				ContextReason: "provider_session_not_portable", HandbackAfter: "2026-09-23T14:30:00Z",
				HandbackState: "eligible_after_reset"}}},
		{RunID: "uncertain", Project: "P", Task: "third", Agent: "codex", Account: "backup",
			FailoverFrom: "claude/opus@work", Phase: agents.Failed, Reason: "error", EnqueuedAt: now,
			FailoverHistory: []agents.FailoverTransition{{FromAgent: "claude", FromAccount: "work",
				ToAgent: "codex", ToAccount: "backup", Reason: "quota_exhausted",
				ContextPolicy: "reviewed_matrix", ContextState: continuationrelay.StateDeliveryUncertain,
				ContextReason: "provider_request_written_acceptance_unknown"}}},
	} {
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
	}
	signals, err := collectRunSignals(context.Background(), now)
	if err != nil || len(signals) != 3 {
		t.Fatalf("signals = %+v, err = %v", signals, err)
	}
	byID := map[string]observeSignal{}
	for _, signal := range signals {
		byID[signal.ID] = signal
	}
	if got := byID["quota:codex:work:five_hour:2026-09-23T14:30:00Z"]; got.Severity != "critical" || got.Provider != "codex" ||
		got.Account != "work" || !strings.Contains(got.Evidence, "14:30") {
		t.Fatalf("exhausted signal = %+v", got)
	}
	if got := byID["run:failed-over"]; got.Severity != "warning" ||
		!strings.Contains(got.Evidence, "work -> personal") ||
		!strings.Contains(got.Evidence, "source session context was not transferred") ||
		!strings.Contains(got.Evidence, "handback eligible after 2026-09-23T14:30:00Z") {
		t.Fatalf("failover signal = %+v", got)
	}
	if got := byID["run:uncertain"]; got.Severity != "warning" ||
		!strings.Contains(got.Evidence, "request was written") ||
		!strings.Contains(got.Evidence, "acceptance is unknown") {
		t.Fatalf("uncertain relay signal = %+v", got)
	}
}

func TestObservePreservesEveryGateResultForCausalInspection(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	statuses := []gatecontract.ResultStatus{
		gatecontract.ResultPassed, gatecontract.ResultRejected, gatecontract.ResultTampered,
		gatecontract.ResultVacuous, gatecontract.ResultInconclusive, gatecontract.ResultInfrastructureError,
	}
	for i, status := range statuses {
		gate := &gatecontract.GateResult{
			Format: gatecontract.ResultFormat, SchemaVersion: gatecontract.SchemaVersion,
			ContractID: "release", ContractRevision: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Status: status, Aggregation: gatecontract.AggregateAll,
			Claims: []gatecontract.ClaimResult{{ClaimID: "ship", Statement: "The release is sound.", Status: status,
				Checks: []gatecontract.CheckResult{{CheckID: "verify", Status: status, DurationMS: 12, EvidenceIDs: []string{"tests"}}}}},
			ProtectedInputs: []gatecontract.ProtectedInputFinding{{Kind: gatecontract.ProtectedTest, Path: "tests/release", Status: gatecontract.InputUnchanged}},
			Evidence:        []gatecontract.EvidenceReference{{ID: "tests", Kind: gatecontract.EvidenceTest, Path: "tests/release"}},
			Limitations:     []string{"Does not prove deployment health."}, StartedAt: now, FinishedAt: now.Add(time.Second),
		}
		if err := agents.AppendReceipt(agents.Receipt{RunID: fmt.Sprintf("gate-%d", i), Project: "P", Task: string(status), FinishedAt: now.Add(time.Duration(i) * time.Second), Gate: gate}); err != nil {
			t.Fatal(err)
		}
	}
	signals, err := collectReceiptSignals(context.Background(), now, len(statuses))
	if err != nil || len(signals) != len(statuses) {
		t.Fatalf("signals = %+v, err = %v", signals, err)
	}
	seen := map[gatecontract.ResultStatus]bool{}
	for _, signal := range signals {
		if signal.Gate == nil {
			t.Fatalf("typed gate result missing from signal %+v", signal)
		}
		seen[signal.Gate.Status] = true
		if len(signal.Gate.Claims) != 1 || len(signal.Gate.Claims[0].Checks) != 1 || len(signal.Gate.Limitations) != 1 {
			t.Fatalf("causal gate detail was collapsed: %+v", signal.Gate)
		}
	}
	for _, status := range statuses {
		if !seen[status] {
			t.Errorf("missing %s signal", status)
		}
	}
}

func staleFixture(id, severity string, observed time.Time, fresh time.Time) observeSignal {
	return observeSignal{ID: id, Source: "capacity", Kind: "receipt", State: "observed", Severity: severity,
		Summary: id, Evidence: "fixture", ObservedAt: observed, FreshUntil: fresh,
		References: signalRefs(), Actions: signalActions()}
}

func TestObserveRanksStaleBelowCurrentAndKeepsOriginalSeverity(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	old := now.Add(-39 * 24 * time.Hour)
	collectors := observeCollectors{}
	for _, source := range observeSourceOrder {
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) { return nil, nil }
	}
	collectors["capacity"] = func(context.Context, time.Time) ([]observeSignal, error) {
		return []observeSignal{
			staleFixture("stale-critical", "critical", old, old.Add(time.Hour)),
			staleFixture("current-info", "info", now.Add(-time.Minute), now.Add(time.Hour)),
			staleFixture("current-warning", "warning", now.Add(-2*time.Minute), now.Add(time.Hour)),
			staleFixture("stale-warning", "warning", old, old.Add(time.Hour)),
		}, nil
	}
	got := gatherObserve(context.Background(), now, collectors).Signals
	var order []string
	for _, s := range got {
		order = append(order, s.ID)
	}
	want := []string{"current-warning", "current-info", "stale-critical", "stale-warning"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v (current first, then stale; today's order inside each)", order, want)
	}
	byID := map[string]observeSignal{}
	for _, s := range got {
		byID[s.ID] = s
	}
	sc := byID["stale-critical"]
	if !sc.Stale || sc.Severity != "critical" || sc.EffectiveSeverity != "stale" {
		t.Fatalf("stale critical = stale %v severity %q effective %q", sc.Stale, sc.Severity, sc.EffectiveSeverity)
	}
	cw := byID["current-warning"]
	if cw.Stale || cw.EffectiveSeverity != "warning" {
		t.Fatalf("current warning = stale %v effective %q", cw.Stale, cw.EffectiveSeverity)
	}
}

func TestObserveOnlyReviewedOrSuccessfulRunsAgeOutAfterTheRunEventWindow(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-39 * 24 * time.Hour)
	memory := &runreview.Memory{}
	memory.SetBirth(old.Add(-time.Hour))
	restore := runreview.UseBackend(memory)
	defer restore()
	recent := now.Add(-2 * time.Hour)
	for _, run := range []*agents.AgentRun{
		{RunID: "old-failed", Project: "P", Task: "a", Agent: "claude", Phase: agents.Failed, EnqueuedAt: old, EndedAt: old},
		{RunID: "old-quota", Project: "P", Task: "b", Agent: "claude", Account: "default", Phase: agents.Failed,
			Reason: "quota_exhausted", QuotaWindow: "five_hour", QuotaResetAt: "2026-09-25T17:00:00Z", EnqueuedAt: old, EndedAt: old},
		{RunID: "new-failed", Project: "P", Task: "c", Agent: "claude", Phase: agents.Failed, EnqueuedAt: recent, EndedAt: recent},
		{RunID: "old-done", Project: "P", Task: "success", Phase: agents.Done, EnqueuedAt: old, EndedAt: old},
		{RunID: "old-running", Project: "P", Task: "d", Agent: "claude", Phase: agents.Executing, EnqueuedAt: old, StartedAt: old},
	} {
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
	}
	collectors := observeCollectors{}
	for _, source := range observeSourceOrder {
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) { return nil, nil }
	}
	collectors["runs"] = collectRunSignals
	snap := gatherObserve(context.Background(), now, collectors)
	got := map[string]observeSignal{}
	for _, s := range snap.Signals {
		got[s.ID] = s
	}
	if s := got["run:old-failed"]; s.Stale || s.Severity != "critical" || !s.NeedsAction || s.Tier != bridgeWaiting {
		t.Fatalf("39-day-old unseen failure must still wait for the owner: %+v", s)
	}
	if s := got["quota:claude:default:five_hour:2026-09-25T17:00:00Z"]; s.Stale || s.Severity != "critical" || !s.NeedsAction {
		t.Fatalf("39-day-old unseen quota failure stays pending: %+v", s)
	}
	if s := got["run:old-done"]; !s.Stale || s.EffectiveSeverity != "stale" {
		t.Fatalf("old successful run must still age out: %+v", s)
	}
	if s := got["run:new-failed"]; s.Stale || s.EffectiveSeverity != "critical" {
		t.Fatalf("2h-old failed run is current: %+v", s)
	}
	if s := got["run:old-running"]; s.Stale {
		t.Fatalf("a live run is state, not an event: its freshness is the collection's: %+v", s)
	}
	if snap.Signals[len(snap.Signals)-1].ID == "run:new-failed" || snap.Signals[0].ID != "run:new-failed" && snap.Signals[0].Stale {
		t.Fatalf("stale must sort last: %+v", snap.Signals)
	}
}

func TestObserveHealthHidesWorkbenchLanesByDefaultAndReportsTheCount(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	for _, c := range []registry.ProjectConfig{
		{Name: "base", WorkingDir: t.TempDir()},
		{Name: "base-claude-lane", WorkingDir: t.TempDir(), Tags: []string{workbench.Tag}},
	} {
		if _, err := registry.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	finding := []health.Finding{{Check: "tests", Status: health.StatusFail, Message: "failed", Hash: "f"}}
	state := health.State{Projects: map[string]health.ProjectState{
		"base":             {LastAudit: now, Findings: finding},
		"base-claude-lane": {LastAudit: now, Findings: finding},
		"unregistered":     {LastAudit: now, Findings: finding},
	}}
	if err := health.SaveState(state); err != nil {
		t.Fatal(err)
	}
	var hidden, hiddenUnreg int32
	ctx := context.WithValue(context.Background(), observeHiddenKey, &hidden)
	ctx = context.WithValue(ctx, observeHiddenUnregisteredKey, &hiddenUnreg)
	got, err := collectHealthSignals(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, s.Project)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "base" || hidden != 1 || hiddenUnreg != 1 {
		t.Fatalf("default view = %v lanes=%d unregistered=%d, want base, 1 lane, 1 unregistered", names, hidden, hiddenUnreg)
	}
	// Each opt-in is separate and precise: lanes do not imply unregistered.
	hidden, hiddenUnreg = 0, 0
	lanes, err := collectHealthSignals(withObserveIncludeWorkbenches(ctx, true), now)
	if err != nil || len(lanes) != 2 || hidden != 0 || hiddenUnreg != 1 {
		t.Fatalf("include-workbenches = %d signals lanes=%d unreg=%d err=%v, want 2/0/1", len(lanes), hidden, hiddenUnreg, err)
	}
	hidden, hiddenUnreg = 0, 0
	all, err := collectHealthSignals(withObserveIncludeUnregistered(withObserveIncludeWorkbenches(ctx, true), true), now)
	if err != nil || len(all) != 3 || hidden != 0 || hiddenUnreg != 0 {
		t.Fatalf("both opt-ins = %d signals lanes=%d unreg=%d err=%v, want 3/0/0", len(all), hidden, hiddenUnreg, err)
	}
}

func observeOnly(source string, c observeCollector) observeCollectors {
	collectors := observeCollectors{}
	for _, name := range observeSourceOrder {
		collectors[name] = func(context.Context, time.Time) ([]observeSignal, error) { return nil, nil }
	}
	collectors[source] = c
	return collectors
}

func TestObserveConditionsStayCurrentWhenNotRechecked(t *testing.T) {
	now := time.Date(2026, 11, 4, 18, 0, 0, 0, time.UTC)
	old := now.Add(-6 * time.Hour)
	svc := observeSignal{ID: "service:web", Source: "services", Kind: "service", State: "down", Severity: "critical",
		Summary: "web service is down", ObservedAt: old, FreshUntil: old.Add(5 * time.Minute),
		References: signalRefs(), Actions: signalActions()}
	cap := observeSignal{ID: "capacity:codex", Source: "capacity", Kind: "capacity", State: "limited", Severity: "critical",
		Summary: "codex default 5h", ObservedAt: old, FreshUntil: old.Add(5 * time.Minute),
		References: signalRefs(), Actions: signalActions()}
	got := gatherObserve(context.Background(), now, observeOnly("services", func(context.Context, time.Time) ([]observeSignal, error) {
		return []observeSignal{svc, cap}, nil
	})).Signals
	for _, s := range got {
		if s.Stale || !s.Unconfirmed || s.Severity != "critical" || s.EffectiveSeverity != "critical" {
			t.Fatalf("a condition not rechecked for 6h must stay current and critical, flagged unconfirmed: %+v", s)
		}
	}
	if len(got) != 2 {
		t.Fatalf("signals = %d", len(got))
	}
}

func TestObserveReceiptsAgeOutOnTheSameWindowAsRuns(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Date(2026, 11, 4, 18, 0, 0, 0, time.UTC)
	mk := func(id string, age time.Duration) observeSignal {
		at := now.Add(-age)
		return observeSignal{ID: id, Source: "receipts", Kind: "receipt", State: "failed", Severity: "critical",
			Summary: id, ObservedAt: at, FreshUntil: at.Add(observeRunEventWindow),
			References: signalRefs(), Actions: signalActions()}
	}
	got := gatherObserve(context.Background(), now, observeOnly("receipts", func(context.Context, time.Time) ([]observeSignal, error) {
		return []observeSignal{mk("six-days", 6*24*time.Hour), mk("eight-days", 8*24*time.Hour)}, nil
	})).Signals
	by := map[string]observeSignal{}
	for _, s := range got {
		by[s.ID] = s
	}
	if by["six-days"].Stale || !by["eight-days"].Stale || by["eight-days"].EffectiveSeverity != "stale" {
		t.Fatalf("receipt window: %+v / %+v", by["six-days"], by["eight-days"])
	}
	if by["six-days"].AgesOutAt == nil {
		t.Fatalf("an event must say when it ages out: %+v", by["six-days"])
	}
}

func TestObserveReceiptCollectorUsesTheRunWindow(t *testing.T) {
	// The collector itself must not grant receipts a longer window than runs.
	src, err := os.ReadFile("observe.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "30 * 24 * time.Hour") {
		t.Fatal("receipts still carry a 30-day window; use observeRunEventWindow")
	}
}

func TestObserveUnknownAgeIsNeverStale(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 11, 4, 18, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{RunID: "undated", Project: "P", Task: "t", Agent: "claude", Phase: agents.Failed}); err != nil {
		t.Fatal(err)
	}
	got := gatherObserve(context.Background(), now, observeOnly("runs", collectRunSignals)).Signals
	if len(got) != 1 || got[0].Stale || !got[0].AgeUnknown || got[0].EffectiveSeverity != "critical" {
		t.Fatalf("an undated finished run must stay current with age unknown: %+v", got)
	}
}

func TestObserveEmptyRegistryFailsOpenAndInvalidConfigsAreCounted(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	finding := []health.Finding{{Check: "tests", Status: health.StatusFail, Message: "failed", Hash: "f"}}
	if err := health.SaveState(health.State{Projects: map[string]health.ProjectState{
		"someone": {LastAudit: now, Findings: finding}}}); err != nil {
		t.Fatal(err)
	}
	got, err := collectHealthSignals(context.Background(), now)
	if err != nil || len(got) != 1 {
		t.Fatalf("with zero registered projects nothing may be hidden as unregistered: %+v err=%v", got, err)
	}
	// One valid project plus one that fails to parse.
	if _, err := registry.Register(registry.ProjectConfig{Name: "ok", WorkingDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry.Dir(), "broken.toml"), []byte("name = ["), 0o600); err != nil {
		t.Fatal(err)
	}
	var invalid int32
	ctx := context.WithValue(context.Background(), observeInvalidKey, &invalid)
	if _, err := collectHealthSignals(ctx, now); err != nil || invalid != 1 {
		t.Fatalf("invalid config count = %d err=%v, want 1", invalid, err)
	}
}

func TestObserveHidesALaneIdentifiedOnlyByItsDirectory(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	laneDir := filepath.Join(t.TempDir(), workbench.DirName, "agentx")
	if err := os.MkdirAll(laneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []registry.ProjectConfig{{Name: "base", WorkingDir: t.TempDir()}, {Name: "base-agentx", WorkingDir: laneDir}} {
		if _, err := registry.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	finding := []health.Finding{{Check: "tests", Status: health.StatusFail, Message: "failed", Hash: "f"}}
	if err := health.SaveState(health.State{Projects: map[string]health.ProjectState{
		"base": {LastAudit: now, Findings: finding}, "base-agentx": {LastAudit: now, Findings: finding}}}); err != nil {
		t.Fatal(err)
	}
	got, err := collectHealthSignals(context.Background(), now)
	if err != nil || len(got) != 1 || got[0].Project != "base" {
		t.Fatalf("directory-only lane must be hidden: %+v err=%v", got, err)
	}
}
