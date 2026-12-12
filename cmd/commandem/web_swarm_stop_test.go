package main

// Swarms S11 follow-up: the phone/web emergency brake for a swarm.
// the swarms workspace design note (internal) section 8 says "Stop rides the existing
// --allow-dispatch gate" -- so, following the kill-is-a-brake doctrine
// (never gated by unattended-run refusal, must never block), this is a
// `--swarm` carve-out on the SAME /api/dispatch "kill" action every other
// kill shape (by project, --run, --all) already uses, not a new route.
// See webDispatchArgv's killBySwarm branch in web.go and the doc comment at
// the top of web_swarms.go.

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// ---- argv shape + validation (pure, no HTTP) ----

func TestWebDispatchSwarmStopArgv(t *testing.T) {
	cases := []struct {
		name string
		req  webDispatchRequest
		want []string
	}{
		{"by id",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"swarm": "sw-1751500000-a1b2c3d4e5f6"}},
			[]string{"kill", "--swarm", "sw-1751500000-a1b2c3d4e5f6"}},
		{"by name with spaces",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"swarm": "nightly dep audit"}},
			[]string{"kill", "--swarm", "nightly dep audit"}},
		{"swarm wins over all",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"swarm": "nightly", "all": "true"}},
			[]string{"kill", "--swarm", "nightly"}},
		{"run wins over swarm",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"run": "1-a", "swarm": "nightly"}},
			[]string{"kill", "--run", "1-a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			argv, errMsg := webDispatchArgv(c.req)
			if errMsg != "" {
				t.Fatalf("unexpected error %q", errMsg)
			}
			if strings.Join(argv, " ") != strings.Join(c.want, " ") {
				t.Errorf("argv = %v, want %v", argv, c.want)
			}
		})
	}
}

// A swarm reference is interpolated into argv, so (unlike a run id) it must
// never be able to smuggle a leading-"-" option, and must stay bounded.
// Unlike webRunIDRe, a swarm NAME can legitimately contain spaces/punctuation
// (free text: --name, or derived from the goal), so those are accepted here.
func TestWebDispatchSwarmStopRefValidation(t *testing.T) {
	for _, ref := range []string{"--all-injection", "-r", "", strings.Repeat("a", webSwarmRefMaxLen+1)} {
		_, errMsg := webDispatchArgv(webDispatchRequest{
			Action: "kill", Flags: map[string]string{"swarm": ref},
		})
		if ref == "" {
			// Empty is simply "not swarm-targeted" (killBySwarm requires a
			// non-empty value), so it falls through to the ordinary
			// project-required rule rather than "invalid swarm reference" --
			// still a rejection either way.
			if errMsg == "" {
				t.Errorf("empty swarm ref: accepted, want rejection")
			}
			continue
		}
		if errMsg == "" {
			t.Errorf("swarm ref %q: accepted, want rejection", ref)
		}
	}
	for _, ref := range []string{"a", strings.Repeat("a", webSwarmRefMaxLen)} {
		if !validWebSwarmRef(ref) {
			t.Errorf("swarm ref %q: rejected, want accepted", ref)
		}
	}
	// And over HTTP: a flag-like swarm ref is a 400, never an argv.
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"kill","flags":{"swarm":"--all-injection"}}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (invalid swarm reference)", w.Code)
	}
}

// The project-optional carve-out covers --swarm too: a kill naming only a
// swarm needs no project.
func TestWebDispatchSwarmStopNeedsNoProject(t *testing.T) {
	if _, errMsg := webDispatchArgv(webDispatchRequest{
		Action: "kill", Flags: map[string]string{"swarm": "nightly"},
	}); errMsg != "" {
		t.Errorf("swarm-targeted kill without project: rejected (%q), want accepted", errMsg)
	}
}

// ---- HTTP: gating, scope, success, bad id ----

// TestWebSwarmStopNeedsAllowDispatch: the 403 fires before any argv is
// built, same as every other kill shape (TestWebDispatchGated's run/all
// cases) -- the default LAN surface is status-only.
func TestWebSwarmStopNeedsAllowDispatch(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"kill","flags":{"swarm":"nightly"}}`)
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 (dispatch disabled)", w.Code)
	}
}

// A read-scoped paired device is 403'd on a swarm-targeted kill, same as
// every other mutating dispatch shape -- the per-device scope gate
// (deviceScopeBlocksMutation) runs on the ROUTE (POST /api/dispatch, any
// body) before webDispatchArgv ever sees the request, so this is generically
// covered by TestWebDispatchScopeCoversEveryMutatingRoute too; this test
// pins the swarm-specific shape explicitly.
func TestWebSwarmStopDeniedForReadScopedDevice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t) // AllowDispatch: true, so only scope decides
	readToken, _, err := mintDeviceTokenWithScope("read-only-phone", deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, "POST", "/api/dispatch", readToken,
		`{"action":"kill","flags":{"swarm":"nightly"}}`)
	if !webRouteBlockedByScope(w) {
		t.Errorf("read-scoped device: status=%d body=%s, want 403 scope-denied", w.Code, w.Body.String())
	}
	// A dispatch-scoped device is not blocked by scope (AllowDispatch +
	// BinPath=/usr/bin/true still let it through to a 200).
	dispatchToken, _, err := mintDeviceTokenWithScope("dispatch-phone", deviceScopeDispatch)
	if err != nil {
		t.Fatal(err)
	}
	w = webReq(t, s, "POST", "/api/dispatch", dispatchToken,
		`{"action":"kill","flags":{"swarm":"nightly"}}`)
	if w.Code != http.StatusOK {
		t.Errorf("dispatch-scoped device: status = %d, want 200", w.Code)
	}
}

// TestWebSwarmStopSuccessPath seeds a real swarm record with one fake,
// in-flight worker (an AgentRun keyed to THIS test process's own pid, never
// a spawned agent) and proves the web layer builds the exact argv that, run
// through the real CLI, performs the real `kill --swarm` brake: the swarm's
// stop is requested and the fake worker's run is marked Killed. No logic is
// duplicated -- webDispatchArgv only builds argv; killSwarmMembers (the same
// function `commandem kill --swarm` and `commandem swarm stop` both call) is
// exercised here through the real command tree (execVerb), not re-written.
func TestWebSwarmStopSuccessPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")

	now := time.Now()
	s := swarm.New(swarm.OriginConduct, "phone brake check", now)
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	s.Workers = append(s.Workers, swarm.Worker{
		ID: "w1", Project: "fixture", Surface: "local", Task: "task",
		State: swarm.WorkerLaunched, RunID: "stop-r1",
	})
	// ProcStarted must match the real (test) process's own start time: the
	// web dispatch argv resolves to `kill --swarm`, and unlike `swarm stop`,
	// cmdKill's --swarm branch runs agents.ReconcileStaleRuns first. Without
	// a matching ProcStarted that reconcile treats an in-flight run with no
	// recognized live owner as stale and marks it Failed before
	// killSwarmMembers ever sees it -- this is NOT a spawned agent, just the
	// bookkeeping a real fleet worker would also carry.
	if err := st.PutRun(&agents.AgentRun{
		RunID: "stop-r1", Project: "fixture", Phase: agents.Executing,
		PID: os.Getpid(), ProcStarted: agents.ProcLstart(os.Getpid()),
		SwarmID: s.ID, SwarmWorker: "w1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}

	// 1. The web layer resolves this exact seeded swarm's id into the
	// correct argv (proven here against real fixture data, not a synthetic
	// id, so the two halves of this test are tied together).
	argv, errMsg := webDispatchArgv(webDispatchRequest{
		Action: "kill", Flags: map[string]string{"swarm": s.ID},
	})
	if errMsg != "" {
		t.Fatalf("unexpected error %q", errMsg)
	}
	want := []string{"kill", "--swarm", s.ID}
	if strings.Join(argv, " ") != strings.Join(want, " ") {
		t.Fatalf("argv = %v, want %v", argv, want)
	}

	// 2. Running that exact argv through the real command tree performs the
	// real brake -- this is what the web route's subprocess spawn does in
	// production (exec.CommandContext(ctx, s.cfg.BinPath, argv...)); running
	// it in-process via execVerb avoids a real subprocess spawn while still
	// exercising the unmodified cmdKill -> killSwarmMembers path.
	code, out := execVerb(t, argv...)
	if code != 0 {
		t.Fatalf("kill --swarm exited %d: %s", code, out)
	}

	sw, err := swarm.Open().Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sw.StopRequested == nil {
		t.Error("swarm record: stop was not requested")
	}
	st2, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	rec := st2.GetRun("stop-r1")
	if rec == nil {
		t.Fatal("run stop-r1 vanished")
	}
	if rec.Phase != agents.Killed {
		t.Errorf("run phase = %q, want %q", rec.Phase, agents.Killed)
	}

	// Over HTTP (BinPath=/usr/bin/true, so no second real kill is attempted
	// -- this is the SAME "the route reaches a clean 200" shape every other
	// kill carve-out's HTTP test already asserts, e.g. TestWebDispatchKillHTTP).
	s2 := newTestWebServer(t)
	w := webReq(t, s2, "POST", "/api/dispatch", "test-web-token",
		`{"action":"kill","flags":{"swarm":"`+sw.ID+`"}}`)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

// A malformed swarm reference never reaches the subprocess: 400, not 200
// with a subprocess error, and not a silent fall-through to a different
// kill shape.
func TestWebSwarmStopBadRefIsBadRequest(t *testing.T) {
	s := newTestWebServer(t)
	for _, body := range []string{
		`{"action":"kill","flags":{"swarm":"--rm -rf /"}}`,
		`{"action":"kill","flags":{"swarm":"-x"}}`,
	} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, w.Code)
		}
	}
}
