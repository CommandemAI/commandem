package execsurface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
)

// localStore builds a fresh on-disk agent store seeded with the given runs.
func localStore(t *testing.T, runs ...*agents.AgentRun) *agents.Store {
	t.Helper()
	s, err := agents.LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	for _, r := range runs {
		if err := s.PutRun(r); err != nil {
			t.Fatalf("PutRun: %v", err)
		}
	}
	return s
}

func TestLocalSurface(t *testing.T) {
	r1 := &agents.AgentRun{RunID: "1-aaa", Project: "api", Task: "fix", Phase: agents.Queued, EnqueuedAt: time.Now()}
	r2 := &agents.AgentRun{RunID: "2-bbb", Project: "web", Task: "add", Phase: agents.Executing, EnqueuedAt: time.Now()}
	s := Local(localStore(t, r1, r2))

	if s.Name() != "local" || s.Kind() != KindLocal {
		t.Fatalf("Name/Kind = %q/%q", s.Name(), s.Kind())
	}
	runs, err := s.Runs(context.Background())
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("got %d local runs, want 2", len(runs))
	}
	// A local surface never sets a namespace or a Live line; ids are bare and
	// pass through unmodified (the pre-refactor ListRuns() fold-in behavior).
	ids := map[string]bool{}
	for _, r := range runs {
		if r.Node != "" {
			t.Errorf("local run %s has Node=%q, want empty", r.RunID, r.Node)
		}
		if r.Live != "" {
			t.Errorf("local run %s has Live=%q, want empty", r.RunID, r.Live)
		}
		ids[r.RunID] = true
	}
	if !ids["1-aaa"] || !ids["2-bbb"] {
		t.Errorf("missing a local run id: %v", ids)
	}

	// A local surface contributes no receipts (the activity feed reads its own
	// store aggregation).
	rc, err := s.Receipts(context.Background())
	if err != nil || rc != nil {
		t.Fatalf("Receipts = (%v,%v), want (nil,nil)", rc, err)
	}
}

// fakeNode stands up an /api/queue endpoint mirroring a real `commandem node`,
// returning one run (with control bytes in a string, to prove sanitizing) and
// one receipt.
func fakeNode(t *testing.T) fleet.Node {
	t.Helper()
	const tok = "node-bearer-token-1234567890abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/queue" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"runs": []map[string]any{
				{"run_id": "1700000000-aaa", "project": "api\x1b]0;evil", "task": "fix\tretry",
					"phase": "executing", "kind": "autopilot", "out_tokens": 1200,
					"started_at": time.Now().UTC().Format(time.RFC3339), "live": "editing\x07 retry.go"},
			},
			"receipts": []map[string]any{
				{"project": "api", "task": "add health check", "kind": "autopilot",
					"reason": "done", "cost_usd": 0.42, "branch": "commandem/health",
					"diff_stat": "2 files changed", "finished_at": time.Now().UTC().Format(time.RFC3339Nano)},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return fleet.Node{Name: "box", BaseURL: srv.URL, Token: tok}
}

func TestNodeSurface(t *testing.T) {
	s := FromNode(fakeNode(t))
	if s.Name() != "box" || s.Kind() != KindNode {
		t.Fatalf("Name/Kind = %q/%q", s.Name(), s.Kind())
	}

	runs, err := s.Runs(context.Background())
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("got %d node runs, want 1", len(runs))
	}
	r := runs[0]
	// Namespaced id, Node stamped, control runes stripped (tab -> space, the
	// OSC/BEL escapes removed), started_at reused as enqueued_at.
	if r.RunID != "box:1700000000-aaa" {
		t.Errorf("RunID = %q, want box:1700000000-aaa", r.RunID)
	}
	if r.Node != "box" {
		t.Errorf("Node = %q, want box", r.Node)
	}
	if r.Project != "api]0;evil" {
		t.Errorf("Project = %q, want sanitized 'api]0;evil'", r.Project)
	}
	if r.Task != "fix retry" {
		t.Errorf("Task = %q, want 'fix retry' (tab->space)", r.Task)
	}
	if r.Live != "editing retry.go" {
		t.Errorf("Live = %q, want 'editing retry.go' (BEL stripped)", r.Live)
	}
	if r.StartedAt.IsZero() || !r.EnqueuedAt.Equal(r.StartedAt) {
		t.Errorf("EnqueuedAt(%v) should equal StartedAt(%v)", r.EnqueuedAt, r.StartedAt)
	}

	rc, err := s.Receipts(context.Background())
	if err != nil {
		t.Fatalf("Receipts: %v", err)
	}
	if len(rc) != 1 || rc[0].Node != "box" || rc[0].Project != "api" || rc[0].Reason != "done" || rc[0].CostUSD != 0.42 {
		t.Fatalf("receipt wrong: %+v", rc)
	}

	// A bad token errors (offline-tolerant contract: the error is surfaced, not
	// swallowed, and no runs come back).
	bad := FromNode(fleet.Node{Name: "box", BaseURL: s.node.BaseURL, Token: "wrong"})
	if got, err := bad.Runs(context.Background()); err == nil || got != nil {
		t.Errorf("bad-token Runs = (%v,%v), want (nil, error)", got, err)
	}
}

func TestMergeRunsMergesAndTolerates(t *testing.T) {
	local := Local(localStore(t,
		&agents.AgentRun{RunID: "1-local", Project: "cli", Phase: agents.Queued, EnqueuedAt: time.Now()},
	))
	node := FromNode(fakeNode(t))
	dead := FromNode(fleet.Node{Name: "dead", BaseURL: "http://127.0.0.1:1", Token: "t"})

	runs, unreachable := MergeRuns(context.Background(), []Surface{local, node, dead})

	// The merged set is local + the reachable node's runs; the dead node
	// contributes nothing but is named unreachable (never fatal).
	if len(runs) != 2 {
		t.Fatalf("merged %d runs, want 2 (1 local + 1 node)", len(runs))
	}
	ids := map[string]bool{}
	for _, r := range runs {
		ids[r.RunID] = true
	}
	if !ids["1-local"] || !ids["box:1700000000-aaa"] {
		t.Errorf("merged ids missing an expected run: %v", ids)
	}
	if len(unreachable) != 1 || unreachable[0] != "dead" {
		t.Errorf("unreachable = %v, want [dead]", unreachable)
	}

	// Empty surface set is a cheap no-op.
	if r, u := MergeRuns(context.Background(), nil); r != nil || u != nil {
		t.Errorf("MergeRuns(nil) = (%v,%v), want (nil,nil)", r, u)
	}
}

func TestMergeReceiptsMergesAndTolerates(t *testing.T) {
	node := FromNode(fakeNode(t))
	dead := FromNode(fleet.Node{Name: "dead", BaseURL: "http://127.0.0.1:1", Token: "t"})
	// A LocalSurface contributes no receipts, so it never appears here.
	local := Local(localStore(t))

	rcs, unreachable := MergeReceipts(context.Background(), []Surface{local, node, dead})
	if len(rcs) != 1 || rcs[0].Node != "box" {
		t.Fatalf("merged receipts = %+v, want 1 from box", rcs)
	}
	if len(unreachable) != 1 || unreachable[0] != "dead" {
		t.Errorf("unreachable = %v, want [dead]", unreachable)
	}
}

// TestIterateSurfacesReproducesNodeAdaptation asserts the seam produces exactly
// the namespaced runs the old cmd-layer node adaptation did: iterating
// FromNodes(...) through MergeRuns yields the same ids/fields as a direct
// fleet.FetchRuns + manual namespacing. This is the byte-identical guard for
// the queue/attention/web/MCP fold-in.
func TestIterateSurfacesReproducesNodeAdaptation(t *testing.T) {
	node := fakeNode(t)

	// The reference: what remoteRunsForQueue used to compute inline.
	raw, _ := fleet.FetchRuns(context.Background(), []fleet.Node{node})
	wantIDs := make([]string, 0, len(raw))
	for _, r := range raw {
		wantIDs = append(wantIDs, fleet.NamespaceRunID(r.Node, r.RunID))
	}
	sort.Strings(wantIDs)

	// The seam path.
	got, _ := MergeRuns(context.Background(), FromNodes([]fleet.Node{node}))
	gotIDs := make([]string, 0, len(got))
	for _, r := range got {
		gotIDs = append(gotIDs, r.RunID)
	}
	sort.Strings(gotIDs)

	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("id count %d != %d", len(gotIDs), len(wantIDs))
	}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Errorf("id[%d] = %q, want %q", i, gotIDs[i], wantIDs[i])
		}
	}
}

// TestNodeRunsCarrySwarmID pins S11: NodeSurface.Runs copies fields one by one
// from the node's reduced /api/queue row, so without explicit plumbing a
// remote swarm worker silently loses its swarm. It also pins the untrusted-
// payload rules: a malformed swarm id is dropped (with its worker label), and
// the label is control-stripped.
func TestNodeRunsCarrySwarmID(t *testing.T) {
	const tok = "node-bearer-token-1234567890abcdef"
	const sid = "sw-1700000000-0123456789ab"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"runs": []map[string]any{
			{"run_id": "1-a", "project": "api", "phase": "executing", "swarm_id": sid, "swarm_worker": "w2\x1b[31m"},
			{"run_id": "1-b", "project": "api", "phase": "executing", "swarm_id": "not a swarm\x1b]0;x", "swarm_worker": "w9"},
			{"run_id": "1-c", "project": "api", "phase": "queued"},
		}})
	}))
	t.Cleanup(srv.Close)
	runs, err := FromNode(fleet.Node{Name: "box", BaseURL: srv.URL, Token: tok}).Runs(context.Background())
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	got := map[string]*agents.AgentRun{}
	for _, r := range runs {
		got[r.RunID] = r.AgentRun
	}
	if r := got["box:1-a"]; r == nil || r.SwarmID != sid || r.SwarmWorker != "w2[31m" {
		t.Errorf("stamped node run = %+v, want swarm_id %s + control-stripped worker w2[31m", r, sid)
	}
	if r := got["box:1-b"]; r == nil || r.SwarmID != "" || r.SwarmWorker != "" {
		t.Errorf("malformed swarm id must be dropped with its worker label, got %+v", r)
	}
	if r := got["box:1-c"]; r == nil || r.SwarmID != "" {
		t.Errorf("unstamped node run gained a swarm id: %+v", r)
	}
}
