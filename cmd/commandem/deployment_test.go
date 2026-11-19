package main

// D5 CLI acceptance controls (`commandem deployment`, task t-cfd386c6):
// every test here isolates HOME/COMMANDEM_HOME and replaces
// http.DefaultTransport with a fixture that fails the test on any
// unexpected request -- so a test that expects ZERO network calls
// (every self-gate / validation-refusal case) genuinely proves it, the
// same discrimination managed_registration_m4_test.go's own fixture
// provides for M4. No real API call is ever made.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/fleet"
)

type deploymentTestTransport func(*http.Request) (*http.Response, error)

func (f deploymentTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// deploymentTestIsolate gives a test its own registry/fleet state and
// replaces the process-wide http.DefaultTransport (which is what
// managedagents.Client's default *http.Client ultimately dials through)
// with roundTrip. A nil roundTrip means "fail the test if anything tries
// to make a request at all" -- the shape every self-gate/validation test
// below needs.
func deploymentTestIsolate(t *testing.T, roundTrip func(*http.Request) (*http.Response, error)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(managedAgentsBaseURLEnv, "https://deployment-fixture.invalid")
	t.Setenv("DEPLOYMENT_TEST_SYNTHETIC_KEY", "synthetic-deployment-key")
	original := http.DefaultTransport
	http.DefaultTransport = deploymentTestTransport(func(r *http.Request) (*http.Response, error) {
		if roundTrip == nil {
			t.Errorf("unexpected HTTP request %s %s -- this case must make ZERO network calls", r.Method, r.URL)
			return nil, fmt.Errorf("unexpected HTTP request in a zero-network test")
		}
		return roundTrip(r)
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

func deploymentTestRegisterSurface(t *testing.T) {
	t.Helper()
	if err := fleet.Add(fleet.Node{
		Name:          "hosted",
		Kind:          fleet.KindManaged,
		CredentialRef: "DEPLOYMENT_TEST_SYNTHETIC_KEY",
		EnvironmentID: "env_fixture",
		AgentID:       "agent_fixture",
		MaxBudgetUSD:  2,
		AddedAt:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("register fixture surface: %v", err)
	}
}

// TestCmdDeploymentCreateSelfGateRefusesExecute is the D5 acceptance
// control "the self-gate refuses unattended or plugin callers" -- for
// BOTH env markers, and WITHOUT any registered fleet surface at all, to
// prove the gate fires before any fleet/network resolution, not merely
// before the final POST.
func TestCmdDeploymentCreateSelfGateRefusesExecute(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			deploymentTestIsolate(t, nil) // zero network calls allowed
			t.Setenv(env, "1")
			code, out := execVerb(t, "deployment", "create",
				"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC",
				"--budget-usd", "5", "--daily-budget-usd", "20", "--execute", "--yes")
			if code != 1 {
				t.Fatalf("create --execute under %s = exit %d, want 1: %s", env, code, out)
			}
		})
	}
}

// TestCmdDeploymentCreatePreviewNotGated proves the gate is --execute-only
// (the audit-shaped-verb convention, "a bare preview makes no network call
// and mints nothing"): under COMMANDEM_AGENT_RUN=1, a plain `create` (no
// --execute) still runs to completion and produces its JSON preview, with
// ZERO HTTP calls, even though a surface IS registered.
func TestCmdDeploymentCreatePreviewNotGated(t *testing.T) {
	deploymentTestIsolate(t, nil) // zero network calls allowed, even though a surface is registered
	deploymentTestRegisterSurface(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")

	code, out := execVerb(t, "deployment", "create",
		"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC",
		"--budget-usd", "5", "--daily-budget-usd", "20", "--json")
	if code != 0 {
		t.Fatalf("create preview = exit %d: %s", code, out)
	}
	if !strings.Contains(out, `"dry_run": true`) {
		t.Errorf("preview output = %s, want a dry_run:true JSON object", out)
	}
}

// TestCmdDeploymentCreateRequiresBothBudgetCaps is the D5 acceptance
// control "a missing cap is refused", at the CLI layer -- for each cap
// independently, with zero network calls and no fleet surface needed
// (flag validation happens first).
func TestCmdDeploymentCreateRequiresBothBudgetCaps(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"missing per-run", []string{"--daily-budget-usd", "20"}},
		{"missing daily", []string{"--budget-usd", "5"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deploymentTestIsolate(t, nil)
			args := append([]string{"deployment", "create",
				"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC"}, tc.args...)
			code, out := execVerb(t, args...)
			if code != 2 {
				t.Fatalf("create with %s = exit %d, want 2: %s", tc.name, code, out)
			}
		})
	}
}

// TestCmdDeploymentPauseResumeRmSelfGate is the D5 acceptance control for
// the three remaining mutating subcommands: refused unconditionally
// (no --execute carve-out -- there is nothing to preview), with zero
// network calls, under either env marker.
func TestCmdDeploymentPauseResumeRmSelfGate(t *testing.T) {
	for _, sub := range []string{"pause", "resume", "rm"} {
		for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
			t.Run(sub+"/"+env, func(t *testing.T) {
				deploymentTestIsolate(t, nil)
				t.Setenv(env, "1")
				code, out := execVerb(t, "deployment", sub, "depl_fixture", "--yes")
				if code != 1 {
					t.Fatalf("%s under %s = exit %d, want 1: %s", sub, env, code, out)
				}
			})
		}
	}
}

// stubDeploymentDaemonStatus replaces deploymentDaemonStatus (the seam
// over launchd.Status) so a test can simulate "daemon absent"/"daemon
// live" deterministically, independent of whatever is actually installed
// on the machine running the test.
func stubDeploymentDaemonStatus(t *testing.T, loaded bool, pid int) {
	t.Helper()
	original := deploymentDaemonStatus
	deploymentDaemonStatus = func() (bool, int, error) { return loaded, pid, nil }
	t.Cleanup(func() { deploymentDaemonStatus = original })
}

// TestCmdDeploymentCreateRefusesWhenDaemonAbsent is the coordinator's
// required control: `create --execute` refuses outright when the daemon
// isn't live, with ZERO network calls (the check runs before any fleet
// resolution, same ordering as the self-gate). No surface needs to be
// registered for this to hold.
func TestCmdDeploymentCreateRefusesWhenDaemonAbsent(t *testing.T) {
	deploymentTestIsolate(t, nil)
	stubDeploymentDaemonStatus(t, false, 0)

	code, out := execVerb(t, "deployment", "create",
		"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC",
		"--budget-usd", "5", "--daily-budget-usd", "20", "--execute", "--yes")
	if code != 1 {
		t.Fatalf("create --execute with no live daemon = exit %d, want 1: %s", code, out)
	}
	if !strings.Contains(out, "commandem daemon --install") {
		t.Errorf("refusal must name the exact fix command: %s", out)
	}
}

// TestCmdDeploymentCreateLoadedButNotRunningIsNotLive pins the "running",
// not merely "loaded", requirement: a job loaded but between KeepAlive
// respawns (pid 0) must still refuse, the one way this check is
// deliberately stricter than automations.go's cosmetic "service-armed"
// label (that one only checks loaded).
func TestCmdDeploymentCreateLoadedButNotRunningIsNotLive(t *testing.T) {
	deploymentTestIsolate(t, nil)
	stubDeploymentDaemonStatus(t, true, 0) // loaded, but pid 0 -- not currently running

	code, out := execVerb(t, "deployment", "create",
		"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC",
		"--budget-usd", "5", "--daily-budget-usd", "20", "--execute", "--yes")
	if code != 1 {
		t.Fatalf("create --execute with loaded-but-not-running daemon = exit %d, want 1: %s", code, out)
	}
}

// TestCmdDeploymentCreateProceedsWhenDaemonLive is the discrimination
// control's positive arm for the same gate: with the daemon reported
// loaded AND running, `create --execute` proceeds past the gate and
// reaches the (fake) API, succeeding.
func TestCmdDeploymentCreateProceedsWhenDaemonLive(t *testing.T) {
	deploymentTestIsolate(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/deployments" {
			return m4RegistrationResponse(r, 200, `{"id":"depl_new","status":"active"}`), nil
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		return nil, fmt.Errorf("unexpected request")
	})
	deploymentTestRegisterSurface(t)
	stubDeploymentDaemonStatus(t, true, 4242)

	code, out := execVerb(t, "deployment", "create",
		"--name", "Weekly scan", "--message", "go", "--cron", "0 20 * * 5", "--timezone", "UTC",
		"--budget-usd", "5", "--daily-budget-usd", "20", "--execute", "--yes")
	if code != 0 {
		t.Fatalf("create --execute with a live daemon = exit %d, want 0: %s", code, out)
	}
	if !strings.Contains(out, "depl_new") {
		t.Errorf("output = %s, want the created deployment id", out)
	}
}

// TestCmdDeploymentResumeRefusesWhenDaemonAbsent is the resume half of
// the same coordinator-required control.
func TestCmdDeploymentResumeRefusesWhenDaemonAbsent(t *testing.T) {
	deploymentTestIsolate(t, nil)
	stubDeploymentDaemonStatus(t, false, 0)

	code, out := execVerb(t, "deployment", "resume", "depl_fixture", "--yes")
	if code != 1 {
		t.Fatalf("resume with no live daemon = exit %d, want 1: %s", code, out)
	}
	if !strings.Contains(out, "commandem daemon --install") {
		t.Errorf("refusal must name the exact fix command: %s", out)
	}
}

// TestCmdDeploymentResumeProceedsWhenDaemonLive is resume's discrimination
// control positive arm.
func TestCmdDeploymentResumeProceedsWhenDaemonLive(t *testing.T) {
	deploymentTestIsolate(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/deployments/depl_fixture/unpause" {
			return m4RegistrationResponse(r, 200, `{"id":"depl_fixture","status":"active"}`), nil
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		return nil, fmt.Errorf("unexpected request")
	})
	deploymentTestRegisterSurface(t)
	stubDeploymentDaemonStatus(t, true, 4242)

	code, out := execVerb(t, "deployment", "resume", "depl_fixture", "--yes")
	if code != 0 {
		t.Fatalf("resume with a live daemon = exit %d, want 0: %s", code, out)
	}
}

// TestCmdDeploymentPauseNotGatedByDaemonLiveness proves the liveness gate
// is resume-only: `pause` succeeds even with the daemon reported absent,
// since pausing only removes exposure, it never (re-)creates it.
func TestCmdDeploymentPauseNotGatedByDaemonLiveness(t *testing.T) {
	deploymentTestIsolate(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/deployments/depl_fixture/pause" {
			return m4RegistrationResponse(r, 200, `{"id":"depl_fixture","status":"paused"}`), nil
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		return nil, fmt.Errorf("unexpected request")
	})
	deploymentTestRegisterSurface(t)
	stubDeploymentDaemonStatus(t, false, 0)

	code, out := execVerb(t, "deployment", "pause", "depl_fixture", "--yes")
	if code != 0 {
		t.Fatalf("pause with no live daemon = exit %d, want 0 (pause is never gated by enforcement liveness): %s", code, out)
	}
}

// TestCmdDeploymentLsNotSelfGated proves the self-gate's scope is exactly
// the mutating subcommands: `ls` (read-only) still runs under
// COMMANDEM_AGENT_RUN=1, reaching (and succeeding against) the fixture
// transport.
func TestCmdDeploymentLsNotSelfGated(t *testing.T) {
	deploymentTestIsolate(t, func(r *http.Request) (*http.Response, error) {
		return m4RegistrationResponse(r, 200, `{"data":[],"next_page":null}`), nil
	})
	deploymentTestRegisterSurface(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")

	code, out := execVerb(t, "deployment", "ls", "--json")
	if code != 0 {
		t.Fatalf("deployment ls under COMMANDEM_AGENT_RUN = exit %d, want 0 (read-only, never gated): %s", code, out)
	}
}
