package execsurface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/managedagents"
)

// testManagedClient builds a managedagents.Client pointed at srv with a
// resolvable (fake) credential, for use by tests that want a "configured"
// ManagedSurface.
func testManagedClient(srv *httptest.Server) *managedagents.Client {
	return &managedagents.Client{
		BaseURL:    srv.URL,
		Credential: managedagents.EnvCredential("COMMANDEM_TEST_MANAGED_KEY"),
		HTTPClient: &http.Client{},
	}
}

// TestManagedPhaseMapping is the M2 acceptance test "a phase-mapping table
// test covering each session status/stop_reason row the docs define". Every
// row is the one managedPhase's own doc comment documents, re-verified
// against session-operations.md and events-and-streaming.md 2026-10-13.
func TestManagedPhaseMapping(t *testing.T) {
	stop := func(typ string) *managedagents.StopReason {
		if typ == "" {
			return nil
		}
		return &managedagents.StopReason{Type: typ}
	}
	cases := []struct {
		name       string
		status     string
		stopReason string // "" means no StopReason object at all
		wantPhase  agents.Phase
		wantErr    string
	}{
		{"running", managedagents.SessionStatusRunning, "", agents.Executing, ""},
		{"rescheduling", managedagents.SessionStatusRescheduling, "", agents.Executing, ""},
		{"idle end_turn", managedagents.SessionStatusIdle, managedagents.StopReasonEndTurn, agents.Done, ""},
		{"idle requires_action", managedagents.SessionStatusIdle, managedagents.StopReasonRequiresAction, agents.AwaitingApproval, ""},
		{"idle budget_reached", managedagents.SessionStatusIdle, managedagents.StopReasonBudgetReached, agents.Failed, "budget"},
		{"idle no stop_reason", managedagents.SessionStatusIdle, "", agents.Failed, managedReasonUnexpectedIdle},
		{"idle unrecognized stop_reason", managedagents.SessionStatusIdle, "something_new", agents.Failed, "managed session idle with unrecognized stop_reason something_new"},
		{"terminated end_turn", managedagents.SessionStatusTerminated, managedagents.StopReasonEndTurn, agents.Done, ""},
		{"terminated budget_reached", managedagents.SessionStatusTerminated, managedagents.StopReasonBudgetReached, agents.Failed, "budget"},
		{"terminated requires_action", managedagents.SessionStatusTerminated, managedagents.StopReasonRequiresAction, agents.Failed, "terminated while requires_action"},
		{"terminated no stop_reason", managedagents.SessionStatusTerminated, "", agents.Failed, managedReasonTerminatedUnknown},
		{"unrecognized status", "quantum_superposition", "", agents.Failed, "unrecognized managed session status quantum_superposition"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := managedagents.Session{ID: "sesn_x", Status: tc.status, StopReason: stop(tc.stopReason)}
			phase, errText := managedPhase(sess)
			if phase != tc.wantPhase {
				t.Errorf("phase = %q, want %q", phase, tc.wantPhase)
			}
			if errText != tc.wantErr {
				t.Errorf("err = %q, want %q", errText, tc.wantErr)
			}
		})
	}
}

// sessionsPage is a tiny helper that builds the {"data": [...], "next_page":
// null} envelope ListSessions expects, for a fake /v1/sessions handler.
func sessionsPage(sessions ...map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{"data": sessions, "next_page": nil})
	return b
}

// TestManagedSurfaceRequiresActionEntersAttention is the M2 acceptance test
// "requires_action maps to awaiting-approval AND yields an attention item".
// The attention-item half is proven at the CONTRACT level: Phase ==
// agents.AwaitingApproval is the exact value cmd/commandem/fleet.go's
// filterFleetAttention already treats as "awaiting approval" attention for
// ANY namespaced run, regardless of which surface produced it (that
// function switches only on AgentRun.Phase -- read 2026-10-13 while writing
// this test; it cannot be called directly from here without an import cycle,
// since cmd/commandem depends on internal/execsurface, not the reverse).
// Wiring ManagedSurface into that fold-in (fleetSurfaces()) is M3's job
// (design-agent-builder.md section 8); this test pins the contract M3 will
// rely on.
func TestManagedSurfaceRequiresActionEntersAttention(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(sessionsPage(map[string]any{
			"id":     "sesn_needs_you",
			"status": "idle",
			"stop_reason": map[string]any{
				"type": "requires_action",
			},
			"metadata":   map[string]string{"commandem_run_id": "7-abc"},
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"updated_at": time.Now().UTC().Format(time.RFC3339),
		}))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_TEST_MANAGED_KEY", "sk-ant-test")

	s := NewManagedSurface("anthropic", testManagedClient(srv))
	runs, err := s.Runs(context.Background())
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("got %d runs, want 1", len(runs))
	}
	r := runs[0]
	if r.RunID != "anthropic:sesn_needs_you" {
		t.Errorf("RunID = %q, want anthropic:sesn_needs_you", r.RunID)
	}
	if r.SessionID != "sesn_needs_you" {
		t.Errorf("SessionID = %q, want sesn_needs_you", r.SessionID)
	}
	if r.Phase != agents.AwaitingApproval {
		t.Fatalf("Phase = %q, want %q (the attention-triggering value)", r.Phase, agents.AwaitingApproval)
	}

	// Mirror cmd/commandem/fleet.go's filterFleetAttention switch (quoted in
	// this test's doc comment) to prove the contract it depends on holds:
	// AwaitingApproval (and Failed/Planned) are attention-worthy, anything
	// else is skipped.
	needsAttention := false
	switch r.Phase {
	case agents.Failed, agents.AwaitingApproval, agents.Planned:
		needsAttention = true
	}
	if !needsAttention {
		t.Error("requires_action-derived run does not satisfy the attention-worthy phase set")
	}
}

// TestManagedSurfaceUnreachableIsNotedNeverBlocks is the M2 acceptance test
// "an unreachable or erroring API is NOTED (like noteUnreachableNodes) and
// never blocks or errors MergeRuns" -- proven with a hanging server (never
// responds) and a short-deadline context, through the real MergeRuns fan-out
// (the same generic, offline-tolerant mechanism NodeSurface already relies
// on: MergeRuns catches a Surface.Runs error and records s.Name(), never
// propagating it).
func TestManagedSurfaceUnreachableIsNotedNeverBlocks(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block // never respond until the test unblocks it below
	}))
	// Defers run LIFO: close(block) must unblock the handler BEFORE
	// srv.Close() runs, because httptest.Server.Close() blocks until every
	// outstanding request completes -- registering them in this order (so
	// srv.Close() is deferred first, close(block) second) makes close(block)
	// run first.
	defer srv.Close()
	defer close(block)
	t.Setenv("COMMANDEM_TEST_MANAGED_KEY", "sk-ant-test")

	s := NewManagedSurface("anthropic", testManagedClient(srv))

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	runs, unreachable := MergeRuns(ctx, []Surface{s})
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Fatalf("MergeRuns took %v, want it to return promptly once the context deadline passes", elapsed)
	}
	if runs != nil {
		t.Errorf("runs = %v, want nil", runs)
	}
	if len(unreachable) != 1 || unreachable[0] != "anthropic" {
		t.Errorf("unreachable = %v, want [anthropic]", unreachable)
	}
}

// TestManagedSurfaceNoCredentialIsCheapNoop is the M2 acceptance test "no
// credential configured = cheap no-op with no HTTP call": a surface built
// with no Credential (e.g. `fleet add` ran before any account/key was set)
// must never touch the network. The server fails the test if it's hit.
func TestManagedSurfaceNoCredentialIsCheapNoop(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
	}))
	defer srv.Close()

	unconfigured := NewManagedSurface("anthropic", &managedagents.Client{BaseURL: srv.URL, HTTPClient: &http.Client{}})

	runs, err := unconfigured.Runs(context.Background())
	if err != nil || runs != nil {
		t.Errorf("Runs = (%v,%v), want (nil,nil)", runs, err)
	}
	receipts, err := unconfigured.Receipts(context.Background())
	if err != nil || receipts != nil {
		t.Errorf("Receipts = (%v,%v), want (nil,nil)", receipts, err)
	}
	if hit {
		t.Error("the httptest server was called with no credential configured, want zero HTTP calls")
	}

	// A nil *managedagents.Client entirely (NewManagedSurface(name, nil)) is
	// the other shape of "not configured" and must be equally inert.
	nilClient := NewManagedSurface("anthropic", nil)
	if runs, err := nilClient.Runs(context.Background()); err != nil || runs != nil {
		t.Errorf("nil-client Runs = (%v,%v), want (nil,nil)", runs, err)
	}
}

// TestManagedSurfaceFiltersToCommandemSessions proves Runs/Receipts only
// ever surface sessions that carry the commandem_run_id metadata marker --
// a workspace can hold sessions Commandem never created, and ListSessions
// (internal/managedagents) documents no server-side metadata filter, so the
// client-side filter is load-bearing.
func TestManagedSurfaceFiltersToCommandemSessions(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(sessionsPage(
			map[string]any{"id": "sesn_ours", "status": "running", "metadata": map[string]string{"commandem_run_id": "1-a"}, "created_at": now, "updated_at": now},
			map[string]any{"id": "sesn_foreign", "status": "running", "metadata": map[string]string{"owner": "someone-else"}, "created_at": now, "updated_at": now},
			map[string]any{"id": "sesn_no_metadata", "status": "running", "created_at": now, "updated_at": now},
		))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_TEST_MANAGED_KEY", "sk-ant-test")

	s := NewManagedSurface("anthropic", testManagedClient(srv))
	runs, err := s.Runs(context.Background())
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 || runs[0].SessionID != "sesn_ours" {
		t.Fatalf("Runs = %+v, want exactly the commandem_run_id-tagged session", runs)
	}
}

// TestManagedSurfaceReceiptsDeriveCostAndSkipInFlight proves Receipts only
// emits finished (Done/Failed) sessions and reads cost from the session's
// own usage.list_cost (see sessionCostUSD's doc comment for why Commandem
// doesn't recompute it).
func TestManagedSurfaceReceiptsDeriveCostAndSkipInFlight(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(sessionsPage(
			map[string]any{
				"id": "sesn_done", "status": "idle",
				"stop_reason": map[string]any{"type": "end_turn"},
				"metadata":    map[string]string{"commandem_run_id": "1-a", "commandem_project": "api", "commandem_task": "fix bug"},
				"usage":       map[string]any{"list_cost": map[string]any{"amount": "187", "currency": "USD"}},
				"created_at":  now, "updated_at": now,
			},
			map[string]any{
				"id": "sesn_running", "status": "running",
				"metadata":   map[string]string{"commandem_run_id": "2-b"},
				"created_at": now, "updated_at": now,
			},
			map[string]any{
				"id": "sesn_budget_failed", "status": "idle",
				"stop_reason": map[string]any{"type": "budget_reached"},
				"metadata":    map[string]string{"commandem_run_id": "3-c"},
				"created_at":  now, "updated_at": now,
			},
		))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_TEST_MANAGED_KEY", "sk-ant-test")

	s := NewManagedSurface("anthropic", testManagedClient(srv))
	receipts, err := s.Receipts(context.Background())
	if err != nil {
		t.Fatalf("Receipts: %v", err)
	}
	if len(receipts) != 2 {
		t.Fatalf("got %d receipts, want 2 (running session excluded)", len(receipts))
	}
	byReason := map[string]Receipt{}
	for _, r := range receipts {
		byReason[r.Reason] = r
	}
	done, ok := byReason["done"]
	if !ok {
		t.Fatalf("no 'done' receipt in %+v", receipts)
	}
	if done.CostUSD != 1.87 {
		t.Errorf("done.CostUSD = %v, want 1.87 (187 cents)", done.CostUSD)
	}
	if done.Project != "api" || done.Task != "fix bug" {
		t.Errorf("done.Project/Task = %q/%q, want api/fix bug", done.Project, done.Task)
	}
	if done.Kind != "managed" || done.Node != "anthropic" {
		t.Errorf("done.Kind/Node = %q/%q, want managed/anthropic", done.Kind, done.Node)
	}
	budgetFailed, ok := byReason["budget"]
	if !ok {
		t.Fatalf("no 'budget' receipt in %+v", receipts)
	}
	if budgetFailed.CostUSD != 0 {
		t.Errorf("budgetFailed.CostUSD = %v, want 0 (no usage reported)", budgetFailed.CostUSD)
	}
}
