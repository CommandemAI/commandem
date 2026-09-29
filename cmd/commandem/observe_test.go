package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/health"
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
	got, err := collectHealthSignals(context.Background(), now)
	if err != nil || len(got) != 3 {
		t.Fatalf("health signals = %+v, err = %v", got, err)
	}
	for _, signal := range got {
		if signal.Summary == "one: tests" {
			if signal.Severity != "critical" || signal.State != "fail" || signal.Evidence != "3 unresolved findings: failed" {
				t.Fatalf("worst severity/count lost: %+v", signal)
			}
		} else if signal.Severity != "warning" || !strings.HasPrefix(signal.Evidence, "1 unresolved finding:") {
			t.Fatalf("unrelated check/project combined: %+v", signal)
		}
	}
	// Identity follows the check, not a representative finding's message hash.
	state.Projects["one"] = health.ProjectState{LastAudit: now, Findings: findings[1:2]}
	if err := health.SaveState(state); err != nil {
		t.Fatal(err)
	}
	after, err := collectHealthSignals(context.Background(), now)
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
