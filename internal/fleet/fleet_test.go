package fleet

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestValidateName(t *testing.T) {
	ok := []string{"box", "home-server", "vps1"}
	for _, n := range ok {
		if err := ValidateName(n); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", n, err)
		}
	}
	bad := []string{"", "  ", "has:colon", "has space", "has/slash", "has\ttab"}
	for _, n := range bad {
		if err := ValidateName(n); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", n)
		}
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"https://box.ts.net:7375/": "https://box.ts.net:7375",
		"http://10.0.0.2:7375":     "http://10.0.0.2:7375",
		"https://x.example.com///": "https://x.example.com",
	}
	for in, want := range cases {
		got, err := NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = (%q,%v), want (%q,nil)", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "notaurl", "https://"} {
		if _, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) = nil error, want error", bad)
		}
	}
}

func TestSplitRunID(t *testing.T) {
	node, run, ok := SplitRunID("box:1700000000-abcdef")
	if !ok || node != "box" || run != "1700000000-abcdef" {
		t.Fatalf("SplitRunID namespaced = (%q,%q,%v)", node, run, ok)
	}
	// A bare local id (no separator) is not a remote target.
	if _, _, ok := SplitRunID("1700000000-abcdef"); ok {
		t.Error("bare id reported as namespaced")
	}
	// Only the FIRST colon splits (run ids themselves never contain ':' but be safe).
	node, run, ok = SplitRunID("box:a:b")
	if !ok || node != "box" || run != "a:b" {
		t.Errorf("first-colon split = (%q,%q,%v)", node, run, ok)
	}
	// Degenerate forms are not targets.
	for _, s := range []string{":x", "x:", ":", ""} {
		if _, _, ok := SplitRunID(s); ok {
			t.Errorf("SplitRunID(%q) reported ok", s)
		}
	}
}

func TestStoreRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the support dir

	// Empty to start.
	if nodes, err := List(); err != nil || len(nodes) != 0 {
		t.Fatalf("empty List = (%v,%v)", nodes, err)
	}

	if err := Add(Node{Name: "box", BaseURL: "https://box.ts.net:7375", Token: "a-very-long-token-abcdefghijklmnop", Slots: 4}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	nodes, _ := List()
	if len(nodes) != 1 || nodes[0].Name != "box" || nodes[0].BaseURL != "https://box.ts.net:7375" || nodes[0].Slots != 4 {
		t.Fatalf("after Add: %+v", nodes)
	}
	if nodes[0].AddedAt.IsZero() {
		t.Error("AddedAt not stamped")
	}
	var stored nodeStore
	raw, err := os.ReadFile(Path())
	if err != nil || json.Unmarshal(raw, &stored) != nil || stored.SchemaVersion != nodeSchemaVersion {
		t.Fatalf("store schema after capacity write = %d, err=%v", stored.SchemaVersion, err)
	}

	// Re-add same name replaces (idempotent rotate), not duplicate.
	if err := Add(Node{Name: "box", BaseURL: "http://10.0.0.9:7375", Token: "another-long-token-qrstuvwxyz012345"}); err != nil {
		t.Fatalf("re-Add: %v", err)
	}
	nodes, _ = List()
	if len(nodes) != 1 || nodes[0].BaseURL != "http://10.0.0.9:7375" {
		t.Fatalf("re-Add didn't replace: %+v", nodes)
	}

	// Reject bad inputs.
	if err := Add(Node{Name: "bad:name", BaseURL: "http://x:1", Token: "t-with-enough-length-xxxxxxxxxxxx"}); err == nil {
		t.Error("Add accepted a name with ':'")
	}
	if err := Add(Node{Name: "notoken", BaseURL: "http://x:1", Token: ""}); err == nil {
		t.Error("Add accepted an empty token")
	}
	if err := Add(Node{Name: "badslots", BaseURL: "http://x:1", Token: "t-with-enough-length-xxxxxxxxxxxx", Slots: -1}); err == nil {
		t.Error("Add accepted negative slots")
	}

	// Remove.
	ok, err := Remove("box")
	if err != nil || !ok {
		t.Fatalf("Remove: (%v,%v)", ok, err)
	}
	if nodes, _ := List(); len(nodes) != 0 {
		t.Fatalf("after Remove: %+v", nodes)
	}
	if ok, _ := Remove("box"); ok {
		t.Error("Remove of a missing node reported ok")
	}
}

func TestFetchRunsAndKill(t *testing.T) {
	// A fake node exposing /api/queue and /api/dispatch, requiring the bearer.
	const tok = "node-bearer-token-1234567890abcdef"
	var killedRun, enqProject, enqTask string
	readiness := Readiness{Status: ReadinessUnknown}
	enqueuePosts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"readiness": readiness,
				"runs": []map[string]any{
					{"run_id": "1700000000-aaa", "project": "api", "task": "fix retry",
						"phase": "executing", "kind": "autopilot", "out_tokens": 1200,
						"started_at": time.Now().UTC().Format(time.RFC3339), "live": "editing retry.go"},
					{"run_id": "1700000001-bbb", "project": "web", "task": "add oauth", "phase": "queued"},
				},
				"receipts": []map[string]any{
					{"project": "api", "task": "add health check", "kind": "autopilot",
						"reason": "done", "cost_usd": 0.42, "branch": "commandem/health",
						"diff_stat": "2 files changed", "finished_at": time.Now().UTC().Format(time.RFC3339Nano)},
					{"project": "web", "task": "no timestamp", "kind": "runner", "reason": "max-turns"}, // dropped: no finished_at
				},
			})
		case "/api/dispatch":
			var body struct {
				Action  string            `json:"action"`
				Project string            `json:"project"`
				Flags   map[string]string `json:"flags"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Action {
			case "kill":
				killedRun = body.Flags["run"]
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
			case "enqueue":
				enqueuePosts++
				enqProject, enqTask = body.Project, body.Flags["task"]
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	node := Node{Name: "box", BaseURL: srv.URL, Token: tok}

	// FetchRuns returns both runs, no errors.
	runs, errs := FetchRuns(context.Background(), []Node{node})
	if len(errs) != 0 {
		t.Fatalf("unexpected node errors: %v", errs)
	}
	if len(runs) != 2 {
		t.Fatalf("got %d runs, want 2", len(runs))
	}
	var exec *RemoteRun
	for i := range runs {
		if runs[i].RunID == "1700000000-aaa" {
			exec = &runs[i]
		}
	}
	if exec == nil {
		t.Fatal("executing run not found")
	}
	if exec.Node != "box" || exec.Project != "api" || exec.Phase != "executing" ||
		exec.Kind != "autopilot" || exec.OutTokens != 1200 || exec.Live != "editing retry.go" {
		t.Fatalf("run fields wrong: %+v", exec)
	}
	if exec.StartedAt.IsZero() {
		t.Error("started_at not parsed")
	}

	// Wrong token -> unauthorized error, no runs, never fatal.
	_, errs = FetchRuns(context.Background(), []Node{{Name: "box", BaseURL: srv.URL, Token: "wrong"}})
	if errs["box"] == nil {
		t.Error("expected unauthorized error for bad token")
	}

	// A dead node degrades to an error, not a hang/panic.
	_, errs = FetchRuns(context.Background(), []Node{{Name: "dead", BaseURL: "http://127.0.0.1:1", Token: tok}})
	if errs["dead"] == nil {
		t.Error("expected error for unreachable node")
	}

	// KillRemote posts the un-namespaced id to /api/dispatch.
	if err := KillRemote(context.Background(), node, "1700000000-aaa"); err != nil {
		t.Fatalf("KillRemote: %v", err)
	}
	if killedRun != "1700000000-aaa" {
		t.Errorf("node received kill for %q, want 1700000000-aaa", killedRun)
	}

	// EnqueueRemote posts the project + task to /api/dispatch (stage-only).
	if err := EnqueueRemote(context.Background(), node, "api", "add a health check"); err != nil {
		t.Fatalf("EnqueueRemote: %v", err)
	}
	if enqProject != "api" || enqTask != "add a health check" {
		t.Errorf("node received enqueue (project=%q task=%q), want (api, add a health check)", enqProject, enqTask)
	}

	// A reachable node with evidence of dead provider auth refuses the task
	// before dispatch. Repair is cleared by node-side success evidence.
	readiness = Readiness{Status: ReadinessBlocked, Provider: "claude", Reason: "latest provider run could not authenticate"}
	postsBefore := enqueuePosts
	if err := EnqueueRemote(context.Background(), node, "api", "must not stage"); err == nil || !strings.Contains(err.Error(), "not runnable") {
		t.Fatalf("blocked EnqueueRemote error = %v, want readiness refusal", err)
	}
	if enqueuePosts != postsBefore {
		t.Fatalf("blocked EnqueueRemote posted dispatch: posts %d -> %d", postsBefore, enqueuePosts)
	}
	readiness = Readiness{Status: ReadinessReady, Provider: "claude"}

	// A wrong token is rejected, not silently accepted.
	if err := EnqueueRemote(context.Background(), Node{Name: "box", BaseURL: srv.URL, Token: "wrong"}, "api", "x"); err == nil {
		t.Error("EnqueueRemote with a bad token should error")
	}

	// FetchReceipts pulls finished-run receipts, node-stamped, dropping the
	// undated one (a receipt with no finished_at can't sort into the feed).
	rcs, rerrs := FetchReceipts(context.Background(), []Node{node})
	if len(rerrs) != 0 {
		t.Fatalf("FetchReceipts errors: %v", rerrs)
	}
	if len(rcs) != 1 {
		t.Fatalf("got %d receipts, want 1 (the undated one dropped)", len(rcs))
	}
	if rcs[0].Node != "box" || rcs[0].Project != "api" || rcs[0].Reason != "done" ||
		rcs[0].CostUSD != 0.42 || rcs[0].Branch != "commandem/health" || rcs[0].FinishedAt.IsZero() {
		t.Fatalf("receipt fields wrong: %+v", rcs[0])
	}
}

func TestNamespaceRoundTrips(t *testing.T) {
	id := NamespaceRunID("box", "1700000000-aaa")
	if id != "box:1700000000-aaa" {
		t.Fatalf("NamespaceRunID = %q", id)
	}
	node, run, ok := SplitRunID(id)
	if !ok || node != "box" || run != "1700000000-aaa" {
		t.Fatalf("round-trip failed: (%q,%q,%v)", node, run, ok)
	}
}

// TestDispatchOpStart pins the theater synergy #6 ("Operations on the
// Outpost", DESIGN.md option B, owner decision 2026-10-29) Mac-triggered
// remote op-start: POST {node}/api/dispatch {"action":"op-start",
// "flags":{"op":"<id>"}}, mirroring EnqueueRemote/KillRemote's shape and
// error handling exactly (same readiness pre-check, same 401/403/200
// mapping).
func TestDispatchOpStart(t *testing.T) {
	const tok = "node-bearer-token-1234567890abcdef"
	var gotAction, gotOp string
	var posts int
	readiness := Readiness{Status: ReadinessReady, Provider: "claude"}
	dispatchStatus := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{"readiness": readiness})
		case "/api/dispatch":
			posts++
			var body struct {
				Action string            `json:"action"`
				Flags  map[string]string `json:"flags"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotAction, gotOp = body.Action, body.Flags["op"]
			w.WriteHeader(dispatchStatus)
			if dispatchStatus == http.StatusOK {
				_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	node := Node{Name: "box", BaseURL: srv.URL, Token: tok}

	// Happy path: op-start posted with the exact op id, un-namespaced.
	if err := DispatchOpStart(context.Background(), node, "op-1700000000-aabbccddeeff"); err != nil {
		t.Fatalf("DispatchOpStart: %v", err)
	}
	if gotAction != "op-start" || gotOp != "op-1700000000-aabbccddeeff" {
		t.Errorf("node received action=%q op=%q, want op-start/op-1700000000-aabbccddeeff", gotAction, gotOp)
	}
	if posts != 1 {
		t.Fatalf("expected exactly 1 dispatch POST, got %d", posts)
	}

	// A wrong token is rejected, not silently accepted.
	if err := DispatchOpStart(context.Background(), Node{Name: "box", BaseURL: srv.URL, Token: "wrong"}, "op-1700000000-aabbccddeeff"); err == nil {
		t.Error("DispatchOpStart with a bad token should error")
	}

	// A node that refused the dispatch (not started with --allow-dispatch)
	// surfaces the same actionable error EnqueueRemote/KillRemote give.
	dispatchStatus = http.StatusForbidden
	postsBefore := posts
	if err := DispatchOpStart(context.Background(), node, "op-1700000000-aabbccddeeff"); err == nil || !strings.Contains(err.Error(), "--allow-dispatch") {
		t.Fatalf("forbidden DispatchOpStart error = %v, want --allow-dispatch guidance", err)
	}
	if posts != postsBefore+1 {
		t.Fatalf("expected the forbidden case to still reach the dispatch call, posts %d -> %d", postsBefore, posts)
	}
	dispatchStatus = http.StatusOK

	// A node rejecting the op id (bad request) surfaces an actionable error.
	dispatchStatus = http.StatusBadRequest
	if err := DispatchOpStart(context.Background(), node, "op-1700000000-aabbccddeeff"); err == nil {
		t.Error("DispatchOpStart with a 400 should error")
	}
	dispatchStatus = http.StatusOK

	// A node whose own provider evidence shows it can't run anything refuses
	// BEFORE the op-start POST -- same guardrail EnqueueRemote already has
	// (fleet.go's readiness pre-check), so a remote op-start can't trigger a
	// dispatch doomed to fail on arrival.
	readiness = Readiness{Status: ReadinessBlocked, Provider: "claude", Reason: "latest provider run could not authenticate"}
	postsBefore = posts
	if err := DispatchOpStart(context.Background(), node, "op-1700000000-aabbccddeeff"); err == nil || !strings.Contains(err.Error(), "not runnable") {
		t.Fatalf("blocked DispatchOpStart error = %v, want readiness refusal", err)
	}
	if posts != postsBefore {
		t.Fatalf("blocked DispatchOpStart posted dispatch: posts %d -> %d", postsBefore, posts)
	}
}
