package managedagents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDailyBudgetCentsOfMissingOrInvalid(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]string
	}{
		{"absent", nil},
		{"empty", map[string]string{MetadataDailyBudgetCentsKey: ""}},
		{"non-numeric", map[string]string{MetadataDailyBudgetCentsKey: "abc"}},
		{"zero", map[string]string{MetadataDailyBudgetCentsKey: "0"}},
		{"negative", map[string]string{MetadataDailyBudgetCentsKey: "-5"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := DailyBudgetCentsOf(Deployment{Metadata: tc.meta})
			if ok {
				t.Errorf("DailyBudgetCentsOf(%v) ok = true, want false", tc.meta)
			}
		})
	}

	cents, ok := DailyBudgetCentsOf(Deployment{Metadata: map[string]string{MetadataDailyBudgetCentsKey: "12345"}})
	if !ok || cents != 12345 {
		t.Errorf("DailyBudgetCentsOf = (%d, %v), want (12345, true)", cents, ok)
	}
}

// fakeDeploymentRunsAndSessions builds an httptest server serving a fixed
// set of deployment_runs for one deployment plus the sessions those runs
// reference -- the shared fixture used by DailySpentCents/DailyCapStatus/
// EnforceDailyCap tests.
type fakeSession struct {
	id        string
	listCents string // the raw usage.list_cost.amount string; empty = no usage yet
}

func fakeDeploymentRunsAndSessions(t *testing.T, deploymentID string, runs []DeploymentRun, sessions map[string]fakeSession) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(deploymentRunsAndSessionsHandler(t, deploymentID, runs, sessions)))
}

// deploymentRunsAndSessionsHandler is the handler function underlying
// fakeDeploymentRunsAndSessions, exposed separately so a test that needs
// to layer one extra route (TestEnforceDailyCapPausesOnTrip's pause
// endpoint) can compose it directly instead of proxying across two
// httptest servers.
func deploymentRunsAndSessionsHandler(t *testing.T, deploymentID string, runs []DeploymentRun, sessions map[string]fakeSession) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/deployment_runs":
			var sb strings.Builder
			sb.WriteString(`{"data":[`)
			for i, run := range runs {
				if i > 0 {
					sb.WriteString(",")
				}
				sb.WriteString(`{"id":"` + run.ID + `","deployment_id":"` + deploymentID + `","trigger_context":{"type":"schedule"},"created_at":"` + run.CreatedAt.Format(time.RFC3339) + `"`)
				if run.SessionID != "" {
					sb.WriteString(`,"session_id":"` + run.SessionID + `"`)
				}
				sb.WriteString(`}`)
			}
			sb.WriteString(`],"next_page":null}`)
			w.Write([]byte(sb.String()))
		case strings.HasPrefix(r.URL.Path, "/v1/sessions/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
			sess, ok := sessions[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"type":"error","error":{"type":"not_found_error","message":"no such session"}}`))
				return
			}
			if sess.listCents == "" {
				w.Write([]byte(`{"id":"` + id + `","status":"running"}`))
				return
			}
			w.Write([]byte(`{"id":"` + id + `","status":"idle","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"list_cost":{"amount":"` + sess.listCents + `","currency":"USD"},"active_seconds":1}}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}
}

// TestDailySpentCentsSumsOnlyTodaysSessionsWithSessionID covers: a run with
// no session_id contributes nothing; a run outside the window contributes
// nothing; a run with no usage yet (still running) contributes nothing;
// real within-window sessions are summed.
func TestDailySpentCentsSumsOnlyTodaysSessionsWithSessionID(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	start := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	runs := []DeploymentRun{
		{ID: "drun_in_window_1", CreatedAt: start.Add(2 * time.Hour), SessionID: "sesn_1"},
		{ID: "drun_in_window_2", CreatedAt: start.Add(10 * time.Hour), SessionID: "sesn_2"},
		{ID: "drun_no_session", CreatedAt: start.Add(3 * time.Hour)}, // failed trigger, no session_id
		{ID: "drun_still_running", CreatedAt: start.Add(4 * time.Hour), SessionID: "sesn_running"},
		{ID: "drun_yesterday", CreatedAt: start.Add(-1 * time.Hour), SessionID: "sesn_yesterday"},
		{ID: "drun_tomorrow", CreatedAt: end.Add(1 * time.Hour), SessionID: "sesn_tomorrow"},
	}
	sessions := map[string]fakeSession{
		"sesn_1":         {id: "sesn_1", listCents: "500"},
		"sesn_2":         {id: "sesn_2", listCents: "750"},
		"sesn_running":   {id: "sesn_running"}, // no usage yet
		"sesn_yesterday": {id: "sesn_yesterday", listCents: "99999"},
		"sesn_tomorrow":  {id: "sesn_tomorrow", listCents: "99999"},
	}
	srv := fakeDeploymentRunsAndSessions(t, "depl_1", runs, sessions)
	defer srv.Close()
	c := newTestClient(srv)

	total, err := c.DailySpentCents(context.Background(), "depl_1", start, end)
	if err != nil {
		t.Fatalf("DailySpentCents: %v", err)
	}
	if total != 1250 {
		t.Errorf("DailySpentCents = %d, want 1250 (500+750, excluding no-session/still-running/out-of-window runs)", total)
	}
}

func TestDailyCapStatusErrorsWithoutRecordedCap(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("no network call should happen when the cap is unknown: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	c := newTestClient(srv)

	_, _, _, err := c.DailyCapStatus(context.Background(), Deployment{ID: "depl_1"}, time.Now())
	if !errors.Is(err, ErrDeploymentDailyBudgetRequired) {
		t.Fatalf("err = %v, want ErrDeploymentDailyBudgetRequired", err)
	}
}

func TestDailyCapStatusTrippedAndNotTripped(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	start := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)

	runs := []DeploymentRun{{ID: "drun_1", CreatedAt: start.Add(time.Hour), SessionID: "sesn_1"}}
	sessions := map[string]fakeSession{"sesn_1": {id: "sesn_1", listCents: "5000"}}
	srv := fakeDeploymentRunsAndSessions(t, "depl_1", runs, sessions)
	defer srv.Close()
	c := newTestClient(srv)

	d := Deployment{ID: "depl_1", Metadata: map[string]string{MetadataDailyBudgetCentsKey: "5000"}}
	spent, cap_, tripped, err := c.DailyCapStatus(context.Background(), d, now)
	if err != nil {
		t.Fatalf("DailyCapStatus: %v", err)
	}
	if spent != 5000 || cap_ != 5000 || !tripped {
		t.Errorf("DailyCapStatus = (%d, %d, %v), want (5000, 5000, true) -- at-cap must trip", spent, cap_, tripped)
	}

	d2 := Deployment{ID: "depl_1", Metadata: map[string]string{MetadataDailyBudgetCentsKey: "5001"}}
	spent2, cap2, tripped2, err := c.DailyCapStatus(context.Background(), d2, now)
	if err != nil {
		t.Fatalf("DailyCapStatus: %v", err)
	}
	if spent2 != 5000 || cap2 != 5001 || tripped2 {
		t.Errorf("DailyCapStatus = (%d, %d, %v), want (5000, 5001, false)", spent2, cap2, tripped2)
	}
}

// TestEnforceDailyCapPausesOnTrip is the D5 acceptance control for "hitting
// the daily cap PAUSES the schedule".
func TestEnforceDailyCapPausesOnTrip(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	start := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	runs := []DeploymentRun{{ID: "drun_1", CreatedAt: start.Add(time.Hour), SessionID: "sesn_1"}}
	sessions := map[string]fakeSession{"sesn_1": {id: "sesn_1", listCents: "9000"}}

	var pauseCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/deployments/depl_1/pause" && r.Method == http.MethodPost {
			pauseCalls++
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"id":"depl_1","status":"paused","paused_reason":{"type":"manual"}}`))
			return
		}
		deploymentRunsAndSessionsHandler(t, "depl_1", runs, sessions)(w, r)
	}))
	defer srv.Close()
	c := newTestClient(srv)

	d := Deployment{ID: "depl_1", Status: DeploymentStatusActive, Metadata: map[string]string{MetadataDailyBudgetCentsKey: "5000"}}
	paused, spent, capCents, err := c.EnforceDailyCap(context.Background(), d, now)
	if err != nil {
		t.Fatalf("EnforceDailyCap: %v", err)
	}
	if !paused {
		t.Errorf("paused = false, want true (spent %d >= cap %d)", spent, capCents)
	}
	if pauseCalls != 1 {
		t.Errorf("pause calls = %d, want exactly 1", pauseCalls)
	}
}

// TestEnforceDailyCapNoopsWhenAlreadyPausedOrArchivedOrUnderCap pins three
// no-write paths: already paused, already archived, and under the cap --
// none of them should touch the network for a pause/unpause call.
func TestEnforceDailyCapNoopsWhenAlreadyPausedOrArchivedOrUnderCap(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)

	var writeCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writeCalls++
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[],"next_page":null}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)

	archivedAt := now.Add(-time.Hour)
	cases := []Deployment{
		{ID: "depl_paused", Status: DeploymentStatusPaused, Metadata: map[string]string{MetadataDailyBudgetCentsKey: "1"}},
		{ID: "depl_archived", Status: DeploymentStatusActive, ArchivedAt: &archivedAt, Metadata: map[string]string{MetadataDailyBudgetCentsKey: "1"}},
	}
	for _, d := range cases {
		paused, _, _, err := c.EnforceDailyCap(context.Background(), d, now)
		if err != nil {
			t.Fatalf("EnforceDailyCap(%s): %v", d.ID, err)
		}
		if paused {
			t.Errorf("EnforceDailyCap(%s) paused = true, want false (already paused/archived)", d.ID)
		}
	}
	if writeCalls != 0 {
		t.Errorf("writeCalls = %d, want 0 -- an already-paused/archived deployment must never be written to", writeCalls)
	}

	// Under the cap: real spend (0, since the fixed server above lists no
	// runs) is below a nonzero cap -- never pauses.
	under := Deployment{ID: "depl_under", Status: DeploymentStatusActive, Metadata: map[string]string{MetadataDailyBudgetCentsKey: "100"}}
	paused, spent, capCents, err := c.EnforceDailyCap(context.Background(), under, now)
	if err != nil {
		t.Fatalf("EnforceDailyCap(depl_under): %v", err)
	}
	if paused || spent != 0 || capCents != 100 {
		t.Errorf("EnforceDailyCap(depl_under) = (%v, %d, %d), want (false, 0, 100)", paused, spent, capCents)
	}
	if writeCalls != 0 {
		t.Errorf("writeCalls = %d, want 0 -- under-cap must never pause", writeCalls)
	}
}

// The D5 "never unpauses" guarantee (deploymentguard.go's EnforceDailyCap
// doc comment, point 4) is a property of the source, not something a unit
// test can usefully probe beyond what is already covered above: there is
// no UnpauseDeployment call anywhere in EnforceDailyCap's body to begin
// with (read the function), and
// TestEnforceDailyCapNoopsWhenAlreadyPausedOrArchivedOrUnderCap already
// pins that an already-paused deployment is left exactly as it is -- a
// test that only re-asserts "this method exists" would be vacuous and is
// deliberately not included.
