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
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeManagedAPI is a minimal, stateful double of the Managed Agents API
// surface M3/M3c drive: list/create/get sessions, interrupt and tool-confirm
// (both events POSTs), archive, and create agents. It records call order and
// counts so a test can assert "no POST at all" (enqueue), "interrupt before
// archive" (kill), and "exactly one confirmation POST" (M3c approve) against
// REAL commandem subprocess behavior, not mocked Go calls.
type fakeManagedAPI struct {
	mu            sync.Mutex
	sessions      map[string]map[string]any
	sessionEvents map[string][]map[string]any
	nextEvent     int
	nextID        int
	requests      int // all requests, including reads
	postCount     int // every POST /v1/sessions (session creation)
	callOrder     []string
	// M3c additions below: tool-confirmation answering (GET one session,
	// POST .../events carrying user.tool_confirmation) and agent creation
	// (POST /v1/agents, the `agents --deploy --execute` path).
	eventsPostCount  int              // every POST .../events request, of ANY event type(s)
	confirmEvents    []map[string]any // every user.tool_confirmation event body seen, across all requests
	agentPostCount   int              // every POST /v1/agents (agent creation)
	lastAgentCreated map[string]any   // last POST /v1/agents request body
	lastCreated      map[string]any   // last POST /v1/sessions request body
}

func newFakeManagedAPI() *fakeManagedAPI {
	return &fakeManagedAPI{
		sessions:      map[string]map[string]any{},
		sessionEvents: map[string][]map[string]any{},
	}
}

// resourceLocked snapshots resource fields while f.mu is held. Stop reasons
// belong only to lifecycle events, never list/GET resource responses.
func (f *fakeManagedAPI) resourceLocked(id string) (map[string]any, bool) {
	source, ok := f.sessions[id]
	if !ok {
		return nil, false
	}
	result := make(map[string]any, len(source))
	for key, value := range source {
		if key != "stop_reason" {
			result[key] = value
		}
	}
	return result, true
}

// appendEventLocked appends a chronological, immutable fixture event. It
// copies the request so server IDs/timestamps never alter captured POSTs.
func (f *fakeManagedAPI) appendEventLocked(id string, source map[string]any) {
	event := make(map[string]any, len(source)+2)
	for key, value := range source {
		event[key] = value
	}
	f.nextEvent++
	if event["id"] == nil {
		event["id"] = fmt.Sprintf("sevt_fixture_%d", f.nextEvent)
	}
	event["processed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	f.sessionEvents[id] = append(f.sessionEvents[id], event)
}

// eventPage applies the documented list filters and order before pagination.
// Returning a lifecycle resource's page for every GET would hide wire drift.
func (f *fakeManagedAPI) eventPage(w http.ResponseWriter, r *http.Request, id string) {
	f.mu.Lock()
	_, exists := f.sessions[id]
	history := append([]map[string]any(nil), f.sessionEvents[id]...)
	f.mu.Unlock()
	if !exists {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("beta") != "true" {
		http.Error(w, "events require beta=true", http.StatusBadRequest)
		return
	}
	types := r.URL.Query()["types[]"]
	data := []map[string]any{}
	for _, event := range history {
		include := len(types) == 0
		for _, kind := range types {
			include = include || event["type"] == kind
		}
		if include {
			data = append(data, event)
		}
	}
	order := r.URL.Query().Get("order")
	if order != "" && order != "asc" && order != "desc" {
		http.Error(w, "invalid event order", http.StatusBadRequest)
		return
	}
	if order == "desc" {
		for left, right := 0, len(data)-1; left < right; left, right = left+1, right-1 {
			data[left], data[right] = data[right], data[left]
		}
	}
	start := 0
	if page := r.URL.Query().Get("page"); page != "" {
		var err error
		start, err = strconv.Atoi(strings.TrimPrefix(page, "fixture-"))
		if !strings.HasPrefix(page, "fixture-") || err != nil || start < 0 || start > len(data) {
			http.Error(w, "invalid event page", http.StatusBadRequest)
			return
		}
	}
	end := len(data)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 {
			http.Error(w, "invalid event limit", http.StatusBadRequest)
			return
		}
		if limit < end-start {
			end = start + limit
		}
	}
	var next any
	if end < len(data) {
		next = fmt.Sprintf("fixture-%d", end)
	}
	f.writeJSON(w, map[string]any{"data": data[start:end], "next_page": next})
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
			for id := range f.sessions {
				resource, _ := f.resourceLocked(id)
				data = append(data, resource)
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
			f.appendEventLocked(id, map[string]any{"type": "session.status_running"})
			resource, _ := f.resourceLocked(id)
			f.mu.Unlock()
			f.writeJSON(w, resource)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/sessions/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
		parts := strings.SplitN(rest, "/", 2)
		id := parts[0]
		if len(parts) == 1 {
			// Plain resource GET carries status/metadata/usage but no stop_reason.
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			f.mu.Lock()
			sess, ok := f.resourceLocked(id)
			f.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			f.writeJSON(w, sess)
			return
		}
		action := parts[1]
		switch action {
		case "events":
			if r.Method == http.MethodGet {
				f.eventPage(w, r, id)
				return
			}
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				Events []map[string]any `json:"events"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.eventsPostCount++
			resumed := false
			for _, ev := range body.Events {
				f.appendEventLocked(id, ev)
				switch ev["type"] {
				case "user.interrupt":
					f.callOrder = append(f.callOrder, "interrupt:"+id)
					if s, ok := f.sessions[id]; ok {
						s["status"] = "idle"
						f.appendEventLocked(id, map[string]any{"type": "session.status_idle", "stop_reason": map[string]any{"type": "end_turn"}})
					}
				case "user.tool_confirmation":
					f.callOrder = append(f.callOrder, "confirm:"+id)
					f.confirmEvents = append(f.confirmEvents, ev)
					// A real session resumes once every blocking call is
					// answered (events-and-streaming.md "Once all blocking
					// events are resolved, the session transitions back to
					// running"). This double simplifies that to "any
					// confirmation answered" rather than tracking exactly
					// which event ids remain outstanding, which is enough
					// to prove the inbox item clears after `approve`.
					if s, ok := f.sessions[id]; ok {
						s["status"] = "running"
						resumed = true
					}
				}
			}
			if resumed {
				f.appendEventLocked(id, map[string]any{"type": "session.status_running"})
			}
			f.mu.Unlock()
			f.writeJSON(w, map[string]any{})
		case "archive":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			f.mu.Lock()
			f.callOrder = append(f.callOrder, "archive:"+id)
			if s, ok := f.sessions[id]; ok {
				s["status"] = "terminated"
				f.appendEventLocked(id, map[string]any{"type": "session.status_terminated"})
			}
			f.mu.Unlock()
			f.writeJSON(w, map[string]any{"id": id, "status": "terminated"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	mux.HandleFunc("/v1/agents", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.agentPostCount++
		f.lastAgentCreated = body
		id := fmt.Sprintf("agent_%d", f.agentPostCount)
		f.mu.Unlock()
		agent := map[string]any{"id": id, "type": "agent", "version": 1}
		for k, v := range body {
			agent[k] = v
		}
		f.writeJSON(w, agent)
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

// setRequiresAction mutates a stored session to idle/requires_action with
// the given blocking event ids, simulating a live session that has paused
// for a tool confirmation (session-operations.md / events-and-streaming.md
// "Respond to confirmation requests").
func (f *fakeManagedAPI) setRequiresAction(id string, eventIDs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setIdleLocked(id, "requires_action", eventIDs)
}

// setIdleLocked requires f.mu. Tests that seed resources directly can retain
// their existing lock and attach the lifecycle evidence separately.
func (f *fakeManagedAPI) setIdleLocked(id, stop string, eventIDs []string) {
	s, ok := f.sessions[id]
	if !ok {
		s = map[string]any{"id": id}
		f.sessions[id] = s
	}
	s["status"] = "idle"
	delete(s, "stop_reason")
	for index, eventID := range eventIDs {
		kind := "agent.tool_use"
		if index%2 == 1 {
			kind = "agent.mcp_tool_use"
		}
		f.appendEventLocked(id, map[string]any{
			"id": eventID, "type": kind, "name": "fixture_tool",
			"input": map[string]any{}, "evaluated_permission": "ask",
		})
	}
	f.appendEventLocked(id, map[string]any{
		"type":        "session.status_idle",
		"stop_reason": map[string]any{"type": stop, "event_ids": append([]string(nil), eventIDs...)},
	})
}

func (f *fakeManagedAPI) snapshot() (postCount int, order []string, lastCreated map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.postCount, append([]string(nil), f.callOrder...), f.lastCreated
}

// confirmSnapshot reports the M3c tool-confirmation state: how many POST
// .../events requests were made (of any event type -- "exactly one
// approval request" means this, not the number of individual confirmation
// events inside it, since several can ride one request) and every
// user.tool_confirmation event body seen across all of them.
func (f *fakeManagedAPI) confirmSnapshot() (eventsPostCount int, confirmations []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.eventsPostCount, append([]map[string]any(nil), f.confirmEvents...)
}

// agentSnapshot reports the M3b/M3c deploy state: how many POST /v1/agents
// requests were made, and the last request body.
func (f *fakeManagedAPI) agentSnapshot() (postCount int, lastCreated map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.agentPostCount, f.lastAgentCreated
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// liveManagedRun dispatches a session (enqueue + an auto-execute runner
// pass) and returns the LIVE namespaced run id (e.g. "anthropic:sess_1") --
// the distinct case from TestManagedAgentsExplicitApproveDispatchesOnce's
// `id`, which names the LOCAL pre-session-creation staged run. The tests
// below exercise what happens AFTER a session exists and the hosted agent
// itself pauses mid-run for a tool confirmation; that is never a locally
// staged run (ManagedSurface.Runs is ephemeral, never persisted -- see its
// doc comment), so it needs this distinct helper rather than the
// queue-scraping `id` pattern above.
func liveManagedRun(t *testing.T, c *cli, mf *managedFixture) string {
	t.Helper()
	if _, stderr, code := mf.run(c, "enqueue", "anthropic:demo-project", "fixture task"); code != 0 {
		t.Fatalf("enqueue:%d %s", code, stderr)
	}
	if _, stderr, code := mf.run(c, "runner", "--auto-execute", "--budget-runs", "1", "--workers", "1"); code != 0 {
		t.Fatalf("runner:%d %s", code, stderr)
	}
	out, stderr, code := mf.run(c, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue:%d %s", code, stderr)
	}
	runs := decodeQueueRuns(t, out)
	for _, r := range runs {
		if r.Node == "anthropic" && strings.HasPrefix(r.RunID, "anthropic:sess_") {
			return r.RunID
		}
	}
	t.Fatalf("no live managed session in queue: %+v", runs)
	return ""
}

// TestManagedAgentsApproveAnswersToolConfirmation is M3c's core acceptance:
// a Managed session already running (session creation happened; this is
// NOT the pre-creation local-approval case TestManagedAgentsExplicit
// ApproveDispatchesOnce covers) that the hosted agent itself parks at
// idle/requires_action must be answerable via `approve --run
// <surface>:<session-id>`, and the inbox item must clear (the run leaves
// awaiting-approval) once answered -- reusing design-agent-builder.md
// section 5.2's own table (idle+requires_action -> awaiting-approval).
//
// Seen RED before the fix: cmdApprove's only namespaced-run handling was
// none at all -- `approve --run anthropic:sess_1` fell into approveRuns'
// store.GetRun(runID), which can never find a live (never-persisted)
// ManagedSurface session, so it printed "no run \"anthropic:sess_1\"" and
// exited 1 with zero HTTP calls.
func TestManagedAgentsApproveAnswersToolConfirmation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	runID := liveManagedRun(t, c, mf)
	sessionID := strings.TrimPrefix(runID, "anthropic:")
	mf.fake.setRequiresAction(sessionID, []string{"toolu_1"})

	// Confirm the item actually shows up as awaiting-approval before
	// answering it (the "inbox item" this approve clears).
	out, stderr, code := mf.run(c, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue:%d %s", code, stderr)
	}
	runs := decodeQueueRuns(t, out)
	found := false
	for _, r := range runs {
		if r.RunID == runID {
			found = true
			if r.Phase != "awaiting-approval" {
				t.Fatalf("expected %s to read awaiting-approval before answering, got %q", runID, r.Phase)
			}
		}
	}
	if !found {
		t.Fatalf("live session %s not in queue before answering: %+v", runID, runs)
	}

	out, stderr, code = mf.run(c, "approve", "--run", runID)
	if code != 0 {
		t.Fatalf("approve --run %s exited %d: out=%s err=%s", runID, code, out, stderr)
	}

	eventsPosts, confirms := mf.fake.confirmSnapshot()
	if eventsPosts != 1 {
		t.Fatalf("expected exactly 1 POST to .../events, got %d", eventsPosts)
	}
	if len(confirms) != 1 {
		t.Fatalf("expected exactly 1 user.tool_confirmation event, got %d: %+v", len(confirms), confirms)
	}
	if confirms[0]["tool_use_id"] != "toolu_1" || confirms[0]["result"] != "allow" {
		t.Fatalf("unexpected confirmation event: %+v", confirms[0])
	}
	// Nothing else was sent: no archive, no second session creation.
	postCount, order, _ := mf.fake.snapshot()
	if postCount != 1 { // the one session-creation POST from liveManagedRun's runner pass
		t.Fatalf("approve must create no NEW session, got %d POST /v1/sessions total", postCount)
	}
	for _, call := range order {
		if strings.HasPrefix(call, "archive:") {
			t.Fatalf("approve must never archive the session, got call order %v", order)
		}
	}

	// The fake server flips a confirmed session back to running -- the
	// inbox item must clear (no longer awaiting-approval) on the next read.
	out, stderr, code = mf.run(c, "queue", "--json")
	if code != 0 {
		t.Fatalf("queue after approve:%d %s", code, stderr)
	}
	for _, r := range decodeQueueRuns(t, out) {
		if r.RunID == runID && r.Phase == "awaiting-approval" {
			t.Fatalf("inbox item did not clear after approve: %+v", r)
		}
	}
}

// TestManagedAgentsApproveSendsExactlyOneRequestForSeveralCalls proves the
// "several confirmations in a single events request" contract
// (permission-policies.md "Respond to confirmation requests": "You can
// send several confirmations in a single events request") -- when a
// session pauses on MULTIPLE blocking tool calls at once, one `approve
// --run` answers all of them in exactly ONE POST, never one request per
// call.
func TestManagedAgentsApproveSendsExactlyOneRequestForSeveralCalls(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	runID := liveManagedRun(t, c, mf)
	sessionID := strings.TrimPrefix(runID, "anthropic:")
	mf.fake.setRequiresAction(sessionID, []string{"toolu_1", "toolu_2", "toolu_3"})

	if _, stderr, code := mf.run(c, "approve", "--run", runID); code != 0 {
		t.Fatalf("approve: %d %s", code, stderr)
	}
	eventsPosts, confirms := mf.fake.confirmSnapshot()
	if eventsPosts != 1 {
		t.Fatalf("expected exactly 1 POST to .../events for 3 pending calls, got %d", eventsPosts)
	}
	if len(confirms) != 3 {
		t.Fatalf("expected 3 confirmation events in that one request, got %d: %+v", len(confirms), confirms)
	}
	got := map[string]bool{}
	for _, ev := range confirms {
		id, _ := ev["tool_use_id"].(string)
		got[id] = true
		if ev["result"] != "allow" {
			t.Fatalf("expected result allow, got %+v", ev)
		}
	}
	for _, want := range []string{"toolu_1", "toolu_2", "toolu_3"} {
		if !got[want] {
			t.Fatalf("missing confirmation for %s: %+v", want, confirms)
		}
	}
}

// TestManagedAgentsApproveDenySendsDenyMessage is the deny half: `approve
// --run <surface>:<id> --deny --reason "..."` must send result:"deny" plus
// deny_message (events-and-streaming.md "Confirm a tool call": "Use
// deny_message... to explain a denial").
func TestManagedAgentsApproveDenySendsDenyMessage(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	runID := liveManagedRun(t, c, mf)
	sessionID := strings.TrimPrefix(runID, "anthropic:")
	mf.fake.setRequiresAction(sessionID, []string{"toolu_1"})

	out, stderr, code := mf.run(c, "approve", "--run", runID, "--deny", "--reason", "do not touch production")
	if code != 0 {
		t.Fatalf("approve --deny: %d out=%s err=%s", code, out, stderr)
	}
	_, confirms := mf.fake.confirmSnapshot()
	if len(confirms) != 1 {
		t.Fatalf("expected exactly 1 confirmation event, got %d", len(confirms))
	}
	if confirms[0]["result"] != "deny" {
		t.Fatalf("expected result deny, got %+v", confirms[0])
	}
	if confirms[0]["deny_message"] != "do not touch production" {
		t.Fatalf("expected deny_message to carry --reason, got %+v", confirms[0])
	}
}

// TestManagedAgentsApproveToolConfirmationGated proves a Managed tool
// confirmation is NEVER answered automatically (design-agent-builder.md
// section 5.2: "This is never automatic: an unattended loop never answers
// a hosted confirmation") -- an unattended run or a plugin invocation must
// be refused before any HTTP call, exactly like the pre-creation local
// approval case TestManagedAgentsExplicitApproveDispatchesOnce already
// pins.
func TestManagedAgentsApproveToolConfirmationGated(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	runID := liveManagedRun(t, c, mf)
	sessionID := strings.TrimPrefix(runID, "anthropic:")
	mf.fake.setRequiresAction(sessionID, []string{"toolu_1"})

	for _, extra := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		_, _, code := c.runEnv(append(append([]string{}, mf.env...), extra...), "approve", "--run", runID)
		if code == 0 {
			t.Errorf("approval from unattended/plugin unexpectedly succeeded (env=%v)", extra)
		}
	}
	if eventsPosts, _ := mf.fake.confirmSnapshot(); eventsPosts != 0 {
		t.Fatalf("refused approvals sent %d .../events requests, want 0", eventsPosts)
	}
}

// TestManagedAgentsApproveRefusesWhenNotAwaitingConfirmation guards against
// answering a confirmation that doesn't exist: a live session that is still
// running (never paused) must be refused, not silently POST an empty or
// stale confirmation.
func TestManagedAgentsApproveRefusesWhenNotAwaitingConfirmation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	runID := liveManagedRun(t, c, mf) // still "running"; never parked at requires_action

	if _, _, code := mf.run(c, "approve", "--run", runID); code == 0 {
		t.Fatalf("expected approve to refuse a session that is not awaiting a tool confirmation")
	}
	if eventsPosts, _ := mf.fake.confirmSnapshot(); eventsPosts != 0 {
		t.Fatalf("refused approval sent %d .../events requests, want 0", eventsPosts)
	}
}
