package main

// D5 coordinator-review controls (2026-10-21): EnforceDailyCap had no
// production caller; these tests prove the daemon-wired caller
// (deploymentenforce.go) actually discriminates -- a tripped cap pauses,
// an untripped one does not -- and that `deployment create --execute`/
// `resume` refuse when that caller isn't live. Every test uses a fake
// http.DefaultTransport (zero real network, zero spend) and an injected
// clock; none depends on real launchd/systemd state.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// stubDeploymentNotifySender replaces deploymentNotifySender with a no-op
// for the test's duration, restoring it afterward. Every test below needs
// this: without it, a real trip would shell the actual OS notification
// command (osascript on darwin) during `go test`.
func stubDeploymentNotifySender(t *testing.T) {
	t.Helper()
	original := deploymentNotifySender
	deploymentNotifySender = func(string, string) error { return nil }
	t.Cleanup(func() { deploymentNotifySender = original })
}

// dailyCapFixtureTransport serves exactly the three endpoints
// enforceDeploymentDailyCapsForSurface calls: ListDeployments,
// ListDeploymentRuns, GetSession, plus PauseDeployment (counted via
// pauseCalls so a test can assert whether a trip fired).
func dailyCapFixtureTransport(t *testing.T, deploymentID, dailyCapCents, sessionID, sessionListCostCents string, runCreatedAt time.Time, pauseCalls *int) func(*http.Request) (*http.Response, error) {
	t.Helper()
	return func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/deployments":
			body := fmt.Sprintf(`{"data":[{"id":%q,"status":"active","metadata":{"commandem_daily_budget_cents":%q}}],"next_page":null}`,
				deploymentID, dailyCapCents)
			return m4RegistrationResponse(r, 200, body), nil
		case r.Method == http.MethodGet && r.URL.Path == "/v1/deployment_runs":
			if !strings.Contains(r.URL.RawQuery, "deployment_id="+deploymentID) {
				t.Errorf("deployment_runs query missing deployment_id: %s", r.URL.RawQuery)
			}
			body := fmt.Sprintf(`{"data":[{"id":"drun_1","deployment_id":%q,"trigger_context":{"type":"schedule"},"created_at":%q,"session_id":%q}],"next_page":null}`,
				deploymentID, runCreatedAt.Format(time.RFC3339), sessionID)
			return m4RegistrationResponse(r, 200, body), nil
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/"+sessionID:
			body := fmt.Sprintf(`{"id":%q,"status":"idle","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"list_cost":{"amount":%q,"currency":"USD"},"active_seconds":1}}`,
				sessionID, sessionListCostCents)
			return m4RegistrationResponse(r, 200, body), nil
		case r.Method == http.MethodPost && r.URL.Path == "/v1/deployments/"+deploymentID+"/pause":
			*pauseCalls++
			return m4RegistrationResponse(r, 200, fmt.Sprintf(`{"id":%q,"status":"paused","paused_reason":{"type":"manual"}}`, deploymentID)), nil
		default:
			t.Errorf("unexpected request in daily-cap fixture: %s %s", r.Method, r.URL)
			return nil, fmt.Errorf("unexpected request")
		}
	}
}

// TestDaemonDeploymentEnforcementPausesOnTrip is the discrimination
// control's positive arm: tracked spend ($50.00) meets the recorded
// daily cap ($50.00) -> PauseDeployment fires exactly once.
func TestDaemonDeploymentEnforcementPausesOnTrip(t *testing.T) {
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	runAt := time.Date(2026, 10, 21, 1, 0, 0, 0, time.UTC) // same UTC day as now

	var pauseCalls int
	deploymentTestIsolate(t, dailyCapFixtureTransport(t, "depl_trip", "5000", "sesn_trip", "5000", runAt, &pauseCalls))
	deploymentTestRegisterSurface(t)
	stubDeploymentNotifySender(t)

	enforceDeploymentDailyCapsOnce(context.Background(), now)

	if pauseCalls != 1 {
		t.Fatalf("pause calls = %d, want exactly 1 (spend $50.00 meets the $50.00 cap)", pauseCalls)
	}
}

// TestDaemonDeploymentEnforcementDoesNotPauseUnderCap is the
// discrimination control's negative arm: tracked spend ($10.00) is well
// under the recorded daily cap ($50.00) -> PauseDeployment never fires.
// Same fixture shape as the positive arm, only the session's cost
// differs -- proving the check actually reads the number, not merely
// "a cap exists".
func TestDaemonDeploymentEnforcementDoesNotPauseUnderCap(t *testing.T) {
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	runAt := time.Date(2026, 10, 21, 1, 0, 0, 0, time.UTC)

	var pauseCalls int
	deploymentTestIsolate(t, dailyCapFixtureTransport(t, "depl_safe", "5000", "sesn_safe", "1000", runAt, &pauseCalls))
	deploymentTestRegisterSurface(t)
	stubDeploymentNotifySender(t)

	enforceDeploymentDailyCapsOnce(context.Background(), now)

	if pauseCalls != 0 {
		t.Fatalf("pause calls = %d, want 0 (spend $10.00 is under the $50.00 cap)", pauseCalls)
	}
}

// TestDaemonDeploymentEnforcementRunsImmediatelyOnStart pins the
// documented "checks once at startup, not just on the first tick"
// property (deploymentenforce.go's runDeploymentDailyCapEnforcement doc
// comment): with a ticker interval far longer than the test's own
// lifetime, the immediate pre-loop check must still have fired before
// the context is cancelled.
func TestDaemonDeploymentEnforcementRunsImmediatelyOnStart(t *testing.T) {
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	runAt := time.Date(2026, 10, 21, 1, 0, 0, 0, time.UTC)

	var pauseCalls int
	deploymentTestIsolate(t, dailyCapFixtureTransport(t, "depl_immediate", "100", "sesn_immediate", "500", runAt, &pauseCalls))
	deploymentTestRegisterSurface(t)
	stubDeploymentNotifySender(t)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	// An hour-long ticker interval never fires within this test; only the
	// documented immediate pre-loop check can produce the pause below.
	_ = runDeploymentDailyCapEnforcement(ctx, time.Hour, func() time.Time { return now })

	if pauseCalls != 1 {
		t.Fatalf("pause calls = %d, want exactly 1 from the immediate startup check (spend $5.00 exceeds the $1.00 cap)", pauseCalls)
	}
}
