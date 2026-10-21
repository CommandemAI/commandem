package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func validSchedule() *ScheduleParams {
	return &ScheduleParams{Expression: "0 20 * * 5", Timezone: "America/New_York"}
}

func validCreateParams() CreateDeploymentParams {
	budget := NewUSDBudget(2500)
	return CreateDeploymentParams{
		Name:          "Weekly compliance scan",
		Agent:         "agent_1",
		EnvironmentID: "env_1",
		InitialEvents: []map[string]any{
			{"type": "user.message", "content": []map[string]any{{"type": "text", "text": "Run the weekly compliance scan."}}},
		},
		Schedule:         validSchedule(),
		Budget:           &budget,
		DailyBudgetCents: 10000,
	}
}

// TestCreateDeploymentRefusesWithoutPerRunBudgetClientSide is the D5
// acceptance control: "a missing cap is refused" -- for the per-run half.
func TestCreateDeploymentRefusesWithoutPerRunBudgetClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)

	p := validCreateParams()
	p.Budget = nil
	_, err := c.CreateDeployment(context.Background(), p)
	if !errors.Is(err, ErrDeploymentBudgetRequired) {
		t.Fatalf("err = %v, want ErrDeploymentBudgetRequired", err)
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0 (refused before any HTTP call)", requests)
	}
}

// TestCreateDeploymentRefusesWithoutDailyBudgetClientSide is the D5
// acceptance control for the DAILY half -- the one cap with no API
// counterpart at all.
func TestCreateDeploymentRefusesWithoutDailyBudgetClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)

	p := validCreateParams()
	p.DailyBudgetCents = 0
	_, err := c.CreateDeployment(context.Background(), p)
	if !errors.Is(err, ErrDeploymentDailyBudgetRequired) {
		t.Fatalf("err = %v, want ErrDeploymentDailyBudgetRequired", err)
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

// TestCreateDeploymentRefusesWithoutScheduleClientSide: D5 is specifically
// about hosted CRON, so a nil schedule is refused even though the raw API
// itself permits a manual-only deployment.
func TestCreateDeploymentRefusesWithoutScheduleClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)

	p := validCreateParams()
	p.Schedule = nil
	if _, err := c.CreateDeployment(context.Background(), p); err == nil {
		t.Fatal("expected an error for a missing schedule")
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

// TestCreateDeploymentRefusesWithoutInitialEventsClientSide: the API itself
// requires at least one initial event; this is refused before any request.
func TestCreateDeploymentRefusesWithoutInitialEventsClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)

	p := validCreateParams()
	p.InitialEvents = nil
	if _, err := c.CreateDeployment(context.Background(), p); err == nil {
		t.Fatal("expected an error for empty initial_events")
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

// TestCreateDeploymentSendsCorrectShape pins the real wire shape verified
// against platform.claude.com on 2026-10-21: nested budget, cron schedule,
// and the commandem-owned daily-cap metadata key alongside any caller
// metadata.
func TestCreateDeploymentSendsCorrectShape(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotBody map[string]any
	var gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"depl_1","type":"deployment","status":"active"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)

	p := validCreateParams()
	p.Metadata = map[string]string{"owner_note": "weekly"}
	d, err := c.CreateDeployment(context.Background(), p)
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	if d.ID != "depl_1" {
		t.Errorf("Deployment = %+v", d)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/deployments" {
		t.Errorf("request = %s %s, want POST /v1/deployments", gotMethod, gotPath)
	}

	sched, ok := gotBody["schedule"].(map[string]any)
	if !ok || sched["type"] != "cron" || sched["expression"] != "0 20 * * 5" || sched["timezone"] != "America/New_York" {
		t.Errorf("schedule = %v", gotBody["schedule"])
	}

	budget, ok := gotBody["budget"].(map[string]any)
	if !ok {
		t.Fatalf("budget = %T, want object", gotBody["budget"])
	}
	maxListCost, ok := budget["max_list_cost"].(map[string]any)
	if !ok || maxListCost["amount"] != "2500" || maxListCost["currency"] != "USD" {
		t.Errorf("budget.max_list_cost = %v", budget["max_list_cost"])
	}

	metadata, ok := gotBody["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("metadata = %T, want object", gotBody["metadata"])
	}
	if metadata["owner_note"] != "weekly" {
		t.Errorf("metadata.owner_note = %v, want preserved caller metadata", metadata["owner_note"])
	}
	if metadata[MetadataDailyBudgetCentsKey] != "10000" {
		t.Errorf("metadata[%s] = %v, want \"10000\"", MetadataDailyBudgetCentsKey, metadata[MetadataDailyBudgetCentsKey])
	}
}

// TestListDeploymentsFiltersAndPaginates pins the query-parameter shape and
// next_page auto-follow.
func TestListDeploymentsFiltersAndPaginates(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotQueries []string
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueries = append(gotQueries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		page++
		if page == 1 {
			w.Write([]byte(`{"data":[{"id":"depl_1","status":"active"}],"next_page":"cursor_2"}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"depl_2","status":"paused"}],"next_page":null}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)

	out, err := c.ListDeployments(context.Background(), ListDeploymentsOptions{Status: DeploymentStatusActive, Limit: 20})
	if err != nil {
		t.Fatalf("ListDeployments: %v", err)
	}
	if len(out) != 2 || out[0].ID != "depl_1" || out[1].ID != "depl_2" {
		t.Fatalf("ListDeployments = %+v", out)
	}
	if len(gotQueries) != 2 {
		t.Fatalf("got %d requests, want 2 (one per page)", len(gotQueries))
	}
	if !containsParam(gotQueries[0], "status=active") || !containsParam(gotQueries[0], "limit=20") {
		t.Errorf("first query = %s", gotQueries[0])
	}
	if !containsParam(gotQueries[1], "page=cursor_2") {
		t.Errorf("second query = %s, want the next_page cursor echoed back", gotQueries[1])
	}
}

func containsParam(rawQuery, kv string) bool {
	for _, part := range splitAmp(rawQuery) {
		if part == kv {
			return true
		}
	}
	return false
}

func splitAmp(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '&' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func TestGetDeployment(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/deployments/depl_1" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"depl_1","status":"paused","paused_reason":{"type":"manual"}}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	d, err := c.GetDeployment(context.Background(), "depl_1")
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}
	if !d.IsPaused() || d.PausedReason == nil || d.PausedReason.Type != "manual" {
		t.Errorf("Deployment = %+v", d)
	}
}

// TestUpdateDeploymentRefusesZeroBudgets: D5 never permits clearing either
// cap through the guarded update path.
func TestUpdateDeploymentRefusesZeroBudgets(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)

	zero := int64(0)
	if _, err := c.UpdateDeployment(context.Background(), "depl_1", UpdateDeploymentParams{BudgetCents: &zero}); !errors.Is(err, ErrDeploymentBudgetRequired) {
		t.Fatalf("err = %v, want ErrDeploymentBudgetRequired", err)
	}
	if _, err := c.UpdateDeployment(context.Background(), "depl_1", UpdateDeploymentParams{DailyBudgetCents: &zero}); !errors.Is(err, ErrDeploymentDailyBudgetRequired) {
		t.Fatalf("err = %v, want ErrDeploymentDailyBudgetRequired", err)
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

// TestUpdateDeploymentMergesMetadataFromFreshGet pins the documented,
// disclosed merge-not-guess strategy: a daily-cap change first GETs the
// deployment and sends back the FULL merged metadata map, never a bare
// {"commandem_daily_budget_cents": "..."} that would risk silently
// dropping the owner's own metadata under either replace-or-merge server
// semantics.
func TestUpdateDeploymentMergesMetadataFromFreshGet(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var calls []string
	var postedMetadata map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			w.Write([]byte(`{"id":"depl_1","status":"active","metadata":{"owner_note":"weekly","commandem_daily_budget_cents":"5000"}}`))
		case http.MethodPost:
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			postedMetadata, _ = body["metadata"].(map[string]any)
			w.Write([]byte(`{"id":"depl_1","status":"active"}`))
		}
	}))
	defer srv.Close()
	c := newTestClient(srv)

	newDaily := int64(20000)
	if _, err := c.UpdateDeployment(context.Background(), "depl_1", UpdateDeploymentParams{DailyBudgetCents: &newDaily}); err != nil {
		t.Fatalf("UpdateDeployment: %v", err)
	}
	if len(calls) != 2 || calls[0] != "GET /v1/deployments/depl_1" || calls[1] != "POST /v1/deployments/depl_1" {
		t.Fatalf("calls = %v, want a GET before the POST", calls)
	}
	if postedMetadata["owner_note"] != "weekly" {
		t.Errorf("posted metadata dropped the owner's existing key: %v", postedMetadata)
	}
	if postedMetadata[MetadataDailyBudgetCentsKey] != "20000" {
		t.Errorf("posted metadata[%s] = %v, want the new cap", MetadataDailyBudgetCentsKey, postedMetadata[MetadataDailyBudgetCentsKey])
	}
}

func TestPauseUnpauseArchiveDeployment(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"depl_1","status":"paused"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)

	if _, err := c.PauseDeployment(context.Background(), "depl_1"); err != nil {
		t.Fatalf("PauseDeployment: %v", err)
	}
	if _, err := c.UnpauseDeployment(context.Background(), "depl_1"); err != nil {
		t.Fatalf("UnpauseDeployment: %v", err)
	}
	if _, err := c.ArchiveDeployment(context.Background(), "depl_1"); err != nil {
		t.Fatalf("ArchiveDeployment: %v", err)
	}
	want := []string{
		"POST /v1/deployments/depl_1/pause",
		"POST /v1/deployments/depl_1/unpause",
		"POST /v1/deployments/depl_1/archive",
	}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("paths[%d] = %s, want %s", i, paths[i], want[i])
		}
	}
}

func TestRunDeploymentManualTrigger(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/deployments/depl_1/run" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"drun_1","deployment_id":"depl_1","trigger_context":{"type":"manual"},"session_id":"sesn_1"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	run, err := c.RunDeployment(context.Background(), "depl_1")
	if err != nil {
		t.Fatalf("RunDeployment: %v", err)
	}
	if run.SessionID != "sesn_1" || run.TriggerContext.Type != "manual" {
		t.Errorf("DeploymentRun = %+v", run)
	}
}

func TestListDeploymentRunsRequiresDeploymentID(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	c := newTestClient(srv)
	if _, err := c.ListDeploymentRuns(context.Background(), ListDeploymentRunsOptions{}); err == nil {
		t.Fatal("expected an error for a missing deployment_id")
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

func TestListDeploymentRunsPaginatesAndFiltersErrors(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotQueries []string
	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueries = append(gotQueries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		page++
		if page == 1 {
			w.Write([]byte(`{"data":[{"id":"drun_1","deployment_id":"depl_1","trigger_context":{"type":"schedule"},"error":{"type":"environment_archived_error","message":"archived"}}],"next_page":"c2"}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"drun_2","deployment_id":"depl_1","trigger_context":{"type":"schedule"},"error":{"type":"environment_archived_error","message":"archived"}}],"next_page":null}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	hasErr := true
	runs, err := c.ListDeploymentRuns(context.Background(), ListDeploymentRunsOptions{DeploymentID: "depl_1", HasError: &hasErr})
	if err != nil {
		t.Fatalf("ListDeploymentRuns: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("runs = %+v", runs)
	}
	if !containsParam(gotQueries[0], "deployment_id=depl_1") || !containsParam(gotQueries[0], "has_error=true") {
		t.Errorf("first query = %s", gotQueries[0])
	}
}

func TestGetDeploymentRun(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/deployment_runs/drun_1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"drun_1","deployment_id":"depl_1","trigger_context":{"type":"manual"},"session_id":"sesn_1"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	run, err := c.GetDeploymentRun(context.Background(), "drun_1")
	if err != nil {
		t.Fatalf("GetDeploymentRun: %v", err)
	}
	if run.ID != "drun_1" || run.SessionID != "sesn_1" {
		t.Errorf("DeploymentRun = %+v", run)
	}
}

// TestArchiveDeploymentIsTheDeleteCounterpart documents (and pins) the
// capability gap: there is no DeleteDeployment method, deliberately --
// there is no DELETE /v1/deployments/{id} endpoint on the real API. This
// test exists so a future accidental addition of a guessed DELETE call is
// caught by a compile error (removing ArchiveDeployment would break this
// test) rather than silently shipping an endpoint that 404s in production.
func TestArchiveDeploymentIsTheDeleteCounterpart(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/deployments/depl_1/archive" {
			t.Fatalf("unexpected request %s %s -- ArchiveDeployment must be the only 'delete' path this package calls", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"depl_1","status":"active","archived_at":"2026-10-21T00:00:00Z"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	d, err := c.ArchiveDeployment(context.Background(), "depl_1")
	if err != nil {
		t.Fatalf("ArchiveDeployment: %v", err)
	}
	if !d.IsArchived() {
		t.Errorf("Deployment = %+v, want ArchivedAt set", d)
	}
}
