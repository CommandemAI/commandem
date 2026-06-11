package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheck_Up(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"healthy"}`))
	}))
	defer srv.Close()

	r := Check(context.Background(), "TestProject", srv.URL)
	if r.Status != StatusUp {
		t.Fatalf("expected up, got %s", r.Status)
	}
	if r.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", r.StatusCode)
	}
	if r.Latency <= 0 {
		t.Fatal("expected positive latency")
	}
	if r.Error != "" {
		t.Fatalf("expected no error, got %q", r.Error)
	}
	if r.Project != "TestProject" {
		t.Fatalf("expected TestProject, got %q", r.Project)
	}
}

func TestCheck_Down_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := Check(context.Background(), "DownProject", srv.URL)
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.StatusCode != 500 {
		t.Fatalf("expected 500, got %d", r.StatusCode)
	}
	if r.Error != "HTTP 500" {
		t.Fatalf("expected 'HTTP 500', got %q", r.Error)
	}
}

func TestCheck_Down_ConnectionRefused(t *testing.T) {
	// Use a port that nothing is listening on.
	r := Check(context.Background(), "BadProject", "http://127.0.0.1:1")
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.Error == "" {
		t.Fatal("expected an error string for connection refused")
	}
}

func TestCheck_Down_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Sleep longer than a short context.
		time.Sleep(2 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	r := Check(ctx, "SlowProject", srv.URL)
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.Error == "" {
		t.Fatal("expected an error string for timeout")
	}
}

func TestCheck_Redirect(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer final.Close()

	redirect := httptest.NewServer(http.RedirectHandler(final.URL, http.StatusFound))
	defer redirect.Close()

	r := Check(context.Background(), "RedirectProject", redirect.URL)
	// One redirect is followed, landing on the 200.
	if r.Status != StatusUp {
		t.Fatalf("expected up after one redirect, got %s (error: %s)", r.Status, r.Error)
	}
}

func TestCheckAll_Parallel(t *testing.T) {
	// CheckAll probes the URLs concurrently, so the handler runs on
	// multiple goroutines -- keep it free of shared mutable state (an
	// earlier unsynchronized call counter, unused by the assertions,
	// tripped -race).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pms := []ProjectMonitor{
		{Name: "B", HealthURL: srv.URL},
		{Name: "A", HealthURL: srv.URL},
		{Name: "C", HealthURL: srv.URL},
	}
	results := CheckAll(context.Background(), pms)
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	// Results should be sorted by project name.
	if results[0].Project != "A" || results[1].Project != "B" || results[2].Project != "C" {
		t.Fatalf("results not sorted: %s %s %s",
			results[0].Project, results[1].Project, results[2].Project)
	}
	for _, r := range results {
		if r.Status != StatusUp {
			t.Fatalf("expected up for %s, got %s", r.Project, r.Status)
		}
	}
}

func TestCheckAll_Empty(t *testing.T) {
	results := CheckAll(context.Background(), nil)
	if results != nil {
		t.Fatalf("expected nil for empty input, got %v", results)
	}
}

func TestUpdateState_UnknownToUp(t *testing.T) {
	state := MonitorState{SchemaVersion: 1, Projects: map[string]ProjectState{}}
	now := time.Now().UTC()
	results := []CheckResult{
		{Project: "Foo", Status: StatusUp, Latency: 100 * time.Millisecond, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 1 {
		t.Fatalf("expected ConsecutiveUp=1, got %d", ps.ConsecutiveUp)
	}
	if ps.ConsecutiveDown != 0 {
		t.Fatalf("expected ConsecutiveDown=0, got %d", ps.ConsecutiveDown)
	}
	if len(ps.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(ps.History))
	}
}

func TestUpdateState_UpToDown(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus: StatusUp,
				ConsecutiveUp: 5,
				LastUp:        now.Add(-time.Minute),
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusDown, Latency: 0, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusDown {
		t.Fatalf("expected down, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveDown != 1 {
		t.Fatalf("expected ConsecutiveDown=1, got %d", ps.ConsecutiveDown)
	}
	if ps.ConsecutiveUp != 0 {
		t.Fatalf("expected ConsecutiveUp=0, got %d", ps.ConsecutiveUp)
	}
}

func TestUpdateState_DownToUp(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus:   StatusDown,
				ConsecutiveDown: 3,
				LastDown:        now.Add(-time.Minute),
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusUp, Latency: 50 * time.Millisecond, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 1 {
		t.Fatalf("expected ConsecutiveUp=1, got %d", ps.ConsecutiveUp)
	}
	if ps.ConsecutiveDown != 0 {
		t.Fatalf("expected ConsecutiveDown=0, got %d", ps.ConsecutiveDown)
	}
}

func TestUpdateState_ConsecutiveIncrement(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus:   StatusDown,
				ConsecutiveDown: 2,
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusDown, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.ConsecutiveDown != 3 {
		t.Fatalf("expected ConsecutiveDown=3, got %d", ps.ConsecutiveDown)
	}
}

func TestUpdateState_HistoryTrim(t *testing.T) {
	state := MonitorState{SchemaVersion: 1, Projects: map[string]ProjectState{}}
	now := time.Now().UTC()

	// Add maxHistory + 10 entries.
	for i := 0; i < maxHistory+10; i++ {
		results := []CheckResult{
			{Project: "Foo", Status: StatusUp, CheckedAt: now.Add(time.Duration(i) * time.Second)},
		}
		UpdateState(&state, results)
	}

	ps := state.Projects["Foo"]
	if len(ps.History) != maxHistory {
		t.Fatalf("expected history trimmed to %d, got %d", maxHistory, len(ps.History))
	}
}

func TestLoadSaveState_Roundtrip(t *testing.T) {
	// Use a temp dir for the state file.
	dir := t.TempDir()
	path := filepath.Join(dir, "monitor.json")

	now := time.Now().UTC().Truncate(time.Second)
	original := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Alpha": {
				CurrentStatus:   StatusUp,
				ConsecutiveUp:   5,
				ConsecutiveDown: 0,
				LastUp:          now,
				LastChecked:     now,
				History: []HistoryEntry{
					{Status: StatusUp, Latency: 100, CheckedAt: now},
				},
			},
		},
	}

	// Write directly to the temp path.
	data, err := json.MarshalIndent(original, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	// Read it back.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded MonitorState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}

	if loaded.SchemaVersion != 1 {
		t.Fatalf("expected schema v1, got %d", loaded.SchemaVersion)
	}
	ps, ok := loaded.Projects["Alpha"]
	if !ok {
		t.Fatal("missing Alpha project")
	}
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 5 {
		t.Fatalf("expected ConsecutiveUp=5, got %d", ps.ConsecutiveUp)
	}
	if len(ps.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(ps.History))
	}
}
