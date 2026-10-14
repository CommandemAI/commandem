// Managed Agents fleet surface (M3, design-agent-builder.md section 5.2):
// blackbox acceptance against a FAKE Managed API httptest server, pinned
// ahead of the real https://api.anthropic.com via COMMANDEM_MANAGED_AGENTS_BASE_URL
// (managedAgentsBaseURLEnv in cmd/commandem/managed_fleet.go). No live API is
// ever reached and nothing is spent: every assertion here is against a
// process-local test server.
package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeManagedAPI is a minimal, stateful double of the Managed Agents API
// surface M3 drives: list/create sessions, interrupt (an events POST), and
// archive. It records call order and counts so a test can assert "no POST at
// all" (enqueue) and "interrupt before archive" (kill) against REAL commandem
// subprocess behavior, not mocked Go calls.
type fakeManagedAPI struct {
	mu          sync.Mutex
	sessions    map[string]map[string]any
	nextID      int
	requests    int // all requests, including reads
	postCount   int // every POST /v1/sessions (session creation)
	callOrder   []string
	lastCreated map[string]any // last POST /v1/sessions request body
}

func newFakeManagedAPI() *fakeManagedAPI {
	return &fakeManagedAPI{sessions: map[string]map[string]any{}}
}

func (f *fakeManagedAPI) writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeManagedAPI) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			f.mu.Lock()
			data := make([]map[string]any, 0, len(f.sessions))
			for _, s := range f.sessions {
				data = append(data, s)
			}
			f.mu.Unlock()
			f.writeJSON(w, map[string]any{"data": data, "next_page": nil})
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.postCount++
			f.nextID++
			id := fmt.Sprintf("sess_%d", f.nextID)
			f.lastCreated = body
			sess := map[string]any{
				"id":             id,
				"status":         "running",
				"environment_id": body["environment_id"],
				"metadata":       body["metadata"],
				"budget":         body["budget"],
			}
			f.sessions[id] = sess
			f.mu.Unlock()
			f.writeJSON(w, sess)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/sessions/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		id, action := parts[0], parts[1]
		switch action {
		case "events":
			f.mu.Lock()
			f.callOrder = append(f.callOrder, "interrupt:"+id)
			f.mu.Unlock()
			f.writeJSON(w, map[string]any{})
		case "archive":
			f.mu.Lock()
			f.callOrder = append(f.callOrder, "archive:"+id)
			if s, ok := f.sessions[id]; ok {
				s["status"] = "terminated"
			}
			f.mu.Unlock()
			f.writeJSON(w, map[string]any{"id": id, "status": "terminated"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeManagedAPI) snapshot() (postCount int, order []string, lastCreated map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.postCount, append([]string(nil), f.callOrder...), f.lastCreated
}

// managedQueueRun is the subset of agents.AgentRun `commandem queue --json`
// fields this test needs.
type managedQueueRun struct {
	RunID     string `json:"run_id"`
	Node      string `json:"node"`
	Project   string `json:"project"`
	Task      string `json:"task"`
	Phase     string `json:"phase"`
	SessionID string `json:"session_id"`
	Reason    string `json:"reason"`
	Err       string `json:"err"`
}

func decodeQueueRuns(t *testing.T, out string) []managedQueueRun {
	t.Helper()
	var resp struct {
		Runs []managedQueueRun `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode queue --json: %v\n%s", err, out)
	}
	return resp.Runs
}

// managedFixture bundles a fake server plus the exact env (credential +
// base-URL override) every subprocess invocation touching it needs:
// managedagents.Client resolves its credential AT REQUEST TIME in whatever
// process is running (the same contract every other `--credential-ref`
// surface in commandem has), so a fresh `c.runEnv` call that omits it fails
// closed with "credential environment variable is unset" rather than
// silently reusing a previous invocation's environment.
type managedFixture struct {
	fake    *fakeManagedAPI
	srv     *httptest.Server
	name    string
	credEnv string
	env     []string
}

func newManagedFixture(t *testing.T, c *cli, name string) *managedFixture {
	t.Helper()
	fake := newFakeManagedAPI()
	srv := fake.server(t)
	credEnv := strings.ToUpper(name) + "_KEY"
	mf := &managedFixture{
		fake: fake, srv: srv, name: name, credEnv: credEnv,
		env: []string{credEnv + "=sk-test-key", "COMMANDEM_MANAGED_AGENTS_BASE_URL=" + srv.URL},
	}
	out, stderr, code := c.runEnv(mf.env,
		"fleet", "add", name, "--kind", "managed-agents",
		"--credential-ref", credEnv,
		"--environment", "env_test",
		"--agent-id", "agent_test",
		"--max-budget-usd", "3.5",
	)
	if code != 0 {
		t.Fatalf("fleet add --kind managed-agents exited %d: out=%s err=%s", code, out, stderr)
	}
	return mf
}

func (mf *managedFixture) run(c *cli, args ...string) (string, string, int) {
	return c.runEnv(mf.env, args...)
}

// TestManagedAgentsEnqueueStagesWithNoPOST is the enqueue half of the M3
// acceptance contract: `enqueue <surface>:<project> "<task>"` stages a
// durable local AgentRun and makes NO HTTP call to the Managed API at all --
// asserted here by a REAL subprocess hitting a REAL (fake) server and the
// server recording zero POST /v1/sessions calls afterward. Seen RED before
// the change: enqueueManaged did not exist, so `<node>:<project>` fell
// through to resolveConfig("anthropic") as a local project pattern and
// exited 1 ("no project named anthropic:demo-project").
func TestManagedAgentsEnqueueStagesWithNoPOST(t *testing.T) {
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")

	out, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "write a README")
	if code != 0 {
		t.Fatalf("enqueue exited %d: out=%s err=%s", code, out, stderr)
	}

	if postCount, _, _ := mf.fake.snapshot(); postCount != 0 {
		t.Fatalf("enqueue must make NO POST to the Managed API; got %d POST /v1/sessions call(s)", postCount)
	}

	qout, qerr, qcode := mf.run(c, "queue", "--json")
	if qcode != 0 {
		t.Fatalf("queue --json exited %d: %s", qcode, qerr)
	}
	runs := decodeQueueRuns(t, qout)
	found := false
	for _, r := range runs {
		if r.Node == "anthropic" && r.Project == "demo-project" {
			found = true
			if r.Phase != "queued" {
				t.Fatalf("staged managed run should read queued before the runner dispatches it, got %q", r.Phase)
			}
			if r.Task != "write a README" {
				t.Fatalf("task mismatch: got %q", r.Task)
			}
		}
	}
	if !found {
		t.Fatalf("staged managed run not present in `queue --json`: %+v", runs)
	}
	// A second POST count check after the queue read: `queue` must never
	// itself spend by probing the Managed API with a mutating call.
	if postCount, _, _ := mf.fake.snapshot(); postCount != 0 {
		t.Fatalf("queue --json must never POST to the Managed API; got %d", postCount)
	}
}

// TestManagedAgentsRunnerDispatchesWithBudget is the runner half: draining
// the queue creates a session and the request carries a budget (M3: "the
// runner POSTs a session WITH a budget" -- never omitted, per
// managedagents.ErrBudgetRequired's client-side refusal). Seen RED before
// the change: runnerExecuteClaimedWithTurns had no Node branch, so a managed
// run's run.Project ("demo-project", never registered) failed at
// projectByName with "project no longer in registry" and nothing was ever
// POSTed.
func TestManagedAgentsRunnerDispatchesWithBudget(t *testing.T) {
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")

	if _, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "write a README"); code != 0 {
		t.Fatalf("enqueue exited %d: %s", code, stderr)
	}

	rout, rerr, rcode := mf.run(c, "runner", "--auto-execute", "--budget-runs", "1", "--workers", "1")
	if rcode != 0 {
		t.Fatalf("runner --budget-runs 1 exited %d: out=%s err=%s", rcode, rout, rerr)
	}

	postCount, _, lastCreated := mf.fake.snapshot()
	if postCount != 1 {
		t.Fatalf("expected exactly 1 POST /v1/sessions from the runner, got %d (stderr=%s)", postCount, rerr)
	}
	if lastCreated == nil {
		t.Fatalf("no request body captured for the session create")
	}
	budget, ok := lastCreated["budget"].(map[string]any)
	if !ok || budget == nil {
		t.Fatalf("session create request carried no budget object: %#v", lastCreated)
	}
	maxListCost, _ := budget["max_list_cost"].(map[string]any)
	if maxListCost == nil || maxListCost["amount"] == nil {
		t.Fatalf("budget.max_list_cost.amount missing: %#v", budget)
	}
	if got := fmt.Sprintf("%v", maxListCost["amount"]); got != "350" {
		t.Fatalf("expected the surface's --max-budget-usd 3.5 to become 350 cents, got %q", got)
	}
	if agentID, _ := lastCreated["agent"].(string); agentID != "agent_test" {
		t.Fatalf("expected the surface's registered --agent-id, got %q", agentID)
	}
	if envID, _ := lastCreated["environment_id"].(string); envID != "env_test" {
		t.Fatalf("expected the surface's registered --environment, got %q", envID)
	}

	qout, qerr, qcode := mf.run(c, "queue", "--json")
	if qcode != 0 {
		t.Fatalf("queue --json exited %d: %s", qcode, qerr)
	}
	runs := decodeQueueRuns(t, qout)
	// Two DISTINCT entries are expected for the same logical unit of work:
	// the LOCAL dispatched record (its own local RunID, never the namespaced
	// <surface>:<session_id> form) and the LIVE ManagedSurface entry (RunID
	// IS that namespaced form -- fleet.NamespaceRunID). Both carry
	// SessionID == "sess_1" (ManagedSurface.Runs sets it on the live entry
	// too), so RunID shape is the only reliable discriminator.
	var local, live *managedQueueRun
	for i := range runs {
		r := &runs[i]
		if r.RunID == "anthropic:sess_1" {
			live = r
			continue
		}
		if r.Node == "anthropic" && r.Project == "demo-project" && r.SessionID == "sess_1" {
			local = r
		}
	}
	if local == nil {
		t.Fatalf("dispatched run's local record missing SessionID: %+v", runs)
	}
	if local.Phase != "done" {
		t.Fatalf("local record should read done (\"dispatched\") after a successful POST, got %q (err=%q)", local.Phase, local.Err)
	}
	if live == nil {
		t.Fatalf("live Managed session anthropic:sess_1 not folded into `queue --json`: %+v", runs)
	}
	if live.Phase != "executing" {
		t.Fatalf("a running session should map to phase executing, got %q", live.Phase)
	}
}

// TestManagedAgentsKillInterruptsThenArchives is the kill half: `kill --run
// <surface>:<session_id>` sends an interrupt event, THEN archives the
// session, in that order (design-agent-builder.md section 5.2 "Approve and
// kill"; M3 acceptance). Seen RED before the change: agentkill.go's
// namespaced-run branch called fleet.KillRemote unconditionally, which POSTs
// /api/dispatch (the Outpost node protocol) -- a 404 against this fake
// server, and neither interrupt nor archive would ever be recorded.
func TestManagedAgentsKillInterruptsThenArchives(t *testing.T) {
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")

	if _, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "write a README"); code != 0 {
		t.Fatalf("enqueue exited %d: %s", code, stderr)
	}
	if _, stderr, code := mf.run(c, "runner", "--auto-execute", "--budget-runs", "1", "--workers", "1"); code != 0 {
		t.Fatalf("runner exited %d: %s", code, stderr)
	}

	out, stderr, code := mf.run(c, "kill", "--run", "anthropic:sess_1")
	if code != 0 {
		t.Fatalf("kill --run anthropic:sess_1 exited %d: out=%s err=%s", code, out, stderr)
	}

	_, order, _ := mf.fake.snapshot()
	want := []string{"interrupt:sess_1", "archive:sess_1"}
	if len(order) < 2 || order[0] != want[0] || order[1] != want[1] {
		t.Fatalf("expected interrupt THEN archive, got call order %v", order)
	}
}

// TestManagedAgentsUnreachableSurfaceNeverBlocks is the offline-tolerance
// half: an unreachable Managed surface must never block `queue`/`status` --
// it is noted on stderr and the rest of the (empty, local-only) listing still
// renders, mirroring the existing Outpost node discipline. Points
// COMMANDEM_MANAGED_AGENTS_BASE_URL at a closed local port (connection
// refused immediately, never a hang). Seen RED before the change: before
// allFleetSurfaces/managedSurfaceFor existed, a managed-kind fleet.Node
// reaching queueOnce's execsurface.FromNode (the Outpost NodeSurface) would
// try an HTTP GET against its empty BaseURL and fail in a way never routed
// through the offline-tolerant unreachable-note path this test checks.
func TestManagedAgentsUnreachableSurfaceNeverBlocks(t *testing.T) {
	c := newCLI(t)
	// `commandem status` refuses outright with no project source at all
	// (internal/snapshot, unrelated to fleet surfaces) -- register one
	// trivial local project so this test isolates the thing it actually
	// checks (an unreachable MANAGED surface never blocks), not that
	// unrelated empty-registry requirement.
	c.gitRepo("demo")
	// A real httptest server, closed before use, so the port refuses the
	// connection immediately rather than timing out -- deterministic and
	// fast, unlike a routed-nowhere IP.
	srv := httptest.NewServer(http.NotFoundHandler())
	deadURL := srv.URL
	srv.Close()

	env := []string{"ANTHROPIC_KEY=sk-test-key", "COMMANDEM_MANAGED_AGENTS_BASE_URL=" + deadURL}
	if out, stderr, code := c.runEnv(env,
		"fleet", "add", "anthropic", "--kind", "managed-agents",
		"--credential-ref", "ANTHROPIC_KEY",
		"--environment", "env_test",
		"--agent-id", "agent_test",
	); code != 0 {
		t.Fatalf("fleet add --kind managed-agents exited %d: out=%s err=%s", code, out, stderr)
	}

	qout, qerr, qcode := c.runEnv(env, "queue", "--json")
	if qcode != 0 {
		t.Fatalf("queue --json must still exit 0 when a managed surface is unreachable; got %d: %s", qcode, qerr)
	}
	runs := decodeQueueRuns(t, qout)
	if len(runs) != 0 {
		t.Fatalf("expected no runs (nothing queued, surface unreachable), got %+v", runs)
	}
	if !strings.Contains(qerr, "unreachable") {
		t.Fatalf("expected a stderr note naming the unreachable surface, got: %q", qerr)
	}

	sout, serr, scode := c.runEnv(env, "status", "--json")
	if scode != 0 {
		t.Fatalf("status --json must still exit 0 when a managed surface is unreachable; got %d: %s", scode, serr)
	}
	if strings.TrimSpace(sout) == "" {
		t.Fatalf("status --json produced no output")
	}
}

func TestManagedAgentsDefaultRunnerNeverSpends(t *testing.T) {
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	if _, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "fixture task"); code != 0 {
		t.Fatalf("enqueue:%d %s", code, stderr)
	}
	mf.fake.mu.Lock()
	before := mf.fake.requests
	mf.fake.mu.Unlock()
	if _, stderr, code := mf.run(c, "runner", "--budget-runs", "1", "--workers", "1"); code != 0 {
		t.Fatalf("runner:%d %s", code, stderr)
	}
	mf.fake.mu.Lock()
	after := mf.fake.requests
	mf.fake.mu.Unlock()
	if after != before {
		t.Errorf("plan-only runner made %d hosted requests, want zero", after-before)
	}
	out, stderr, code := mf.run(c, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue:%d %s", code, stderr)
	}
	runs := decodeQueueRuns(t, out)
	if len(runs) != 1 || runs[0].Phase != "awaiting-approval" {
		t.Fatalf("expected preserved approval-pending task, got %+v", runs)
	}
	if !strings.Contains(runs[0].Reason, "credits") || !strings.Contains(runs[0].Reason, "approve --run") {
		t.Fatalf("missing credit-spend disclosure: %+v", runs[0])
	}
}

func TestManagedAgentsExplicitApproveDispatchesOnce(t *testing.T) {
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	if _, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "fixture task"); code != 0 {
		t.Fatalf("enqueue:%d %s", code, stderr)
	}
	if _, stderr, code := mf.run(c, "runner", "--budget-runs", "1", "--workers", "1"); code != 0 {
		t.Fatalf("runner:%d %s", code, stderr)
	}
	out, stderr, code := mf.run(c, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue:%d %s", code, stderr)
	}
	runs := decodeQueueRuns(t, out)
	if len(runs) != 1 || runs[0].Phase != "awaiting-approval" {
		t.Fatalf("no pending hosted task: %+v", runs)
	}
	id := runs[0].RunID
	for _, extra := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		_, _, code = c.runEnv(append(append([]string{}, mf.env...), extra...), "approve", "--run", id)
		if code == 0 {
			t.Errorf("approval from unattended/plugin unexpectedly succeeded")
		}
	}
	if _, _, code = mf.run(c, "approve", "--all"); code == 0 {
		t.Error("bulk approval must not spend hosted credits")
	}
	if posts, _, _ := mf.fake.snapshot(); posts != 0 {
		t.Fatalf("refused approvals posted %d sessions", posts)
	}
	out, stderr, code = mf.run(c, "approve", "--run", id)
	if code != 0 {
		t.Fatalf("exact approval:%d out=%s err=%s", code, out, stderr)
	}
	posts, _, body := mf.fake.snapshot()
	if posts != 1 {
		t.Fatalf("exact approval posted %d sessions, want1", posts)
	}
	budget, ok := body["budget"].(map[string]any)
	if !ok {
		t.Fatalf("missing required budget:%#v", body)
	}
	cost, ok := budget["max_list_cost"].(map[string]any)
	if !ok || fmt.Sprint(cost["amount"]) != "350" {
		t.Fatalf("wrong approval budget:%#v", budget)
	}
	if _, _, code = mf.run(c, "approve", "--run", id); code == 0 {
		t.Error("duplicate approval accepted")
	}
	if posts, _, _ = mf.fake.snapshot(); posts != 1 {
		t.Fatalf("duplicate dispatched additional sessions: %d", posts)
	}
}
