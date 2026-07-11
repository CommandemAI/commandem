package project

import (
	"encoding/json"
	"testing"
	"time"
)

func boolp(b bool) *bool { return &b }
func intp(i int) *int    { return &i }

// TestProjectJSONRoundTrip verifies that a fully-populated Project
// survives marshal -> unmarshal with all fields intact. This pins the
// JSON wire shape that commandem stream, the menubar, and --json output
// all depend on.
func TestProjectJSONRoundTrip(t *testing.T) {
	now := time.Date(2026, 5, 22, 10, 0, 0, 0, time.UTC)
	p := Project{
		Name:           "polaris",
		WorkingDir:     "/Users/me/Code/polaris",
		IsPeriodic:     true,
		CheckOK:        boolp(true),
		CheckResults:   []CheckResult{{Name: "build", OK: true}, {Name: "lint", OK: false}},
		Error:          "",
		RunningPID:     intp(42),
		RunningElapsed: "3m12s",
		ProgressDone:   intp(7),
		ProgressTotal:  intp(10),
		LastCompletion: "run-2026-05-22.log",
		LogGlob:        "logs/*.log",
		Git:            &GitStatus{Branch: "main", Dirty: true, Ahead: 2, Behind: 1, FetchedAt: now},
		GH:             &GHStatus{OpenPRs: 5, MyOpenPRs: 2, AwaitingMyReview: 1, FetchedAt: now},
		Claude:         &ClaudeStatus{SessionCount: 3, LastActivity: now},
		Agent:          &AgentStatus{Task: "refactor", Phase: "planned", UpdatedAt: now, RunID: "run-abc"},
		VSCodeOpen:     true,
	}

	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got Project
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// Scalar fields.
	if got.Name != p.Name {
		t.Errorf("Name = %q, want %q", got.Name, p.Name)
	}
	if got.WorkingDir != p.WorkingDir {
		t.Errorf("WorkingDir = %q, want %q", got.WorkingDir, p.WorkingDir)
	}
	if got.IsPeriodic != p.IsPeriodic {
		t.Errorf("IsPeriodic = %v, want %v", got.IsPeriodic, p.IsPeriodic)
	}
	if got.CheckOK == nil || *got.CheckOK != *p.CheckOK {
		t.Errorf("CheckOK = %v, want %v", got.CheckOK, p.CheckOK)
	}
	if got.RunningPID == nil || *got.RunningPID != *p.RunningPID {
		t.Errorf("RunningPID = %v, want %v", got.RunningPID, p.RunningPID)
	}
	if got.RunningElapsed != p.RunningElapsed {
		t.Errorf("RunningElapsed = %q, want %q", got.RunningElapsed, p.RunningElapsed)
	}
	if got.ProgressDone == nil || *got.ProgressDone != *p.ProgressDone {
		t.Errorf("ProgressDone = %v, want %v", got.ProgressDone, p.ProgressDone)
	}
	if got.ProgressTotal == nil || *got.ProgressTotal != *p.ProgressTotal {
		t.Errorf("ProgressTotal = %v, want %v", got.ProgressTotal, p.ProgressTotal)
	}
	if got.LastCompletion != p.LastCompletion {
		t.Errorf("LastCompletion = %q, want %q", got.LastCompletion, p.LastCompletion)
	}
	if got.LogGlob != p.LogGlob {
		t.Errorf("LogGlob = %q, want %q", got.LogGlob, p.LogGlob)
	}
	if got.VSCodeOpen != p.VSCodeOpen {
		t.Errorf("VSCodeOpen = %v, want %v", got.VSCodeOpen, p.VSCodeOpen)
	}

	// CheckResults.
	if len(got.CheckResults) != 2 {
		t.Fatalf("CheckResults len = %d, want 2", len(got.CheckResults))
	}
	if got.CheckResults[0].Name != "build" || got.CheckResults[0].OK != true {
		t.Errorf("CheckResults[0] = %+v", got.CheckResults[0])
	}
	if got.CheckResults[1].Name != "lint" || got.CheckResults[1].OK != false {
		t.Errorf("CheckResults[1] = %+v", got.CheckResults[1])
	}

	// Augmentation types.
	if got.Git == nil {
		t.Fatal("Git nil after round-trip")
	}
	if got.Git.Branch != "main" || !got.Git.Dirty || got.Git.Ahead != 2 || got.Git.Behind != 1 {
		t.Errorf("Git = %+v", got.Git)
	}
	if !got.Git.FetchedAt.Equal(now) {
		t.Errorf("Git.FetchedAt = %v, want %v", got.Git.FetchedAt, now)
	}

	if got.GH == nil {
		t.Fatal("GH nil after round-trip")
	}
	if got.GH.OpenPRs != 5 || got.GH.MyOpenPRs != 2 || got.GH.AwaitingMyReview != 1 {
		t.Errorf("GH = %+v", got.GH)
	}

	if got.Claude == nil {
		t.Fatal("Claude nil after round-trip")
	}
	if got.Claude.SessionCount != 3 || !got.Claude.LastActivity.Equal(now) {
		t.Errorf("Claude = %+v", got.Claude)
	}

	if got.Agent == nil {
		t.Fatal("Agent nil after round-trip")
	}
	if got.Agent.Task != "refactor" || got.Agent.Phase != "planned" || got.Agent.RunID != "run-abc" {
		t.Errorf("Agent = %+v", got.Agent)
	}
	if !got.Agent.UpdatedAt.Equal(now) {
		t.Errorf("Agent.UpdatedAt = %v, want %v", got.Agent.UpdatedAt, now)
	}
}

// TestProjectJSONNilOptionals verifies that nil pointer fields and
// empty slices produce clean JSON (omitempty where tagged) and
// unmarshal back to the zero value.
func TestProjectJSONNilOptionals(t *testing.T) {
	p := Project{Name: "bare", WorkingDir: "/tmp/bare"}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	// Nil augmentation fields must be omitted (omitempty).
	raw := string(data)
	for _, absent := range []string{`"git"`, `"gh"`, `"claude"`, `"agent"`, `"log_glob"`, `"vscode_open"`} {
		if contains(raw, absent) {
			t.Errorf("expected %s to be omitted from JSON, got: %s", absent, raw)
		}
	}

	// Nil pointer fields (check_ok, running_pid, etc.) serialize as
	// null and roundtrip as nil.
	var got Project
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil", got.CheckOK)
	}
	if got.RunningPID != nil {
		t.Errorf("RunningPID = %v, want nil", got.RunningPID)
	}
	if got.ProgressDone != nil {
		t.Errorf("ProgressDone = %v, want nil", got.ProgressDone)
	}
	if got.ProgressTotal != nil {
		t.Errorf("ProgressTotal = %v, want nil", got.ProgressTotal)
	}
	if got.Git != nil {
		t.Errorf("Git = %v, want nil", got.Git)
	}
	if got.GH != nil {
		t.Errorf("GH = %v, want nil", got.GH)
	}
	if got.Claude != nil {
		t.Errorf("Claude = %v, want nil", got.Claude)
	}
	if got.Agent != nil {
		t.Errorf("Agent = %v, want nil", got.Agent)
	}
}

// TestProjectJSONEmptyStrings verifies that empty-string fields are
// preserved (they are NOT omitempty in the struct tags for the
// beacon-sourced fields).
func TestProjectJSONEmptyStrings(t *testing.T) {
	p := Project{Name: "", WorkingDir: "", Error: "", LastCompletion: ""}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got Project
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Name != "" {
		t.Errorf("Name = %q, want empty", got.Name)
	}
	if got.Error != "" {
		t.Errorf("Error = %q, want empty", got.Error)
	}
}

// TestCheckResultRoundTrip pins the CheckResult wire format.
func TestCheckResultRoundTrip(t *testing.T) {
	crs := []CheckResult{
		{Name: "build", OK: true},
		{Name: "lint", OK: false},
		{Name: "", OK: false},
	}
	data, err := json.Marshal(crs)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got []CheckResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i, cr := range crs {
		if got[i].Name != cr.Name || got[i].OK != cr.OK {
			t.Errorf("[%d] = %+v, want %+v", i, got[i], cr)
		}
	}
}

// TestGitStatusRoundTrip pins the GitStatus wire format in isolation.
func TestGitStatusRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	gs := GitStatus{Branch: "feature/x", Dirty: true, Ahead: 5, Behind: 0, FetchedAt: now}
	data, err := json.Marshal(gs)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got GitStatus
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Branch != gs.Branch || got.Dirty != gs.Dirty ||
		got.Ahead != gs.Ahead || got.Behind != gs.Behind {
		t.Errorf("got %+v, want %+v", got, gs)
	}
	if !got.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want %v", got.FetchedAt, now)
	}
}

// TestGHStatusRoundTrip pins the GHStatus wire format.
func TestGHStatusRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	gh := GHStatus{OpenPRs: 10, MyOpenPRs: 3, AwaitingMyReview: 2, FetchedAt: now}
	data, err := json.Marshal(gh)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got GHStatus
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.OpenPRs != 10 || got.MyOpenPRs != 3 || got.AwaitingMyReview != 2 {
		t.Errorf("got %+v, want %+v", got, gh)
	}
}

// TestClaudeStatusRoundTrip pins the ClaudeStatus wire format.
func TestClaudeStatusRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	cs := ClaudeStatus{SessionCount: 7, LastActivity: now}
	data, err := json.Marshal(cs)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got ClaudeStatus
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.SessionCount != 7 {
		t.Errorf("SessionCount = %d, want 7", got.SessionCount)
	}
	if !got.LastActivity.Equal(now) {
		t.Errorf("LastActivity = %v, want %v", got.LastActivity, now)
	}
}

// TestAgentStatusRoundTrip pins AgentStatus including the optional RunID.
func TestAgentStatusRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	as := AgentStatus{Task: "deploy", Phase: "executing", UpdatedAt: now, RunID: "run-123"}
	data, err := json.Marshal(as)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got AgentStatus
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Task != "deploy" || got.Phase != "executing" || got.RunID != "run-123" {
		t.Errorf("got %+v, want %+v", got, as)
	}

	// Empty RunID must be omitted.
	as.RunID = ""
	data2, _ := json.Marshal(as)
	if contains(string(data2), `"run_id"`) {
		t.Errorf("empty RunID should be omitted: %s", data2)
	}
}

// TestAgentStatusZeroRunID verifies that RunID is omitted from JSON
// when empty (the omitempty tag on the field).
func TestAgentStatusZeroRunID(t *testing.T) {
	as := AgentStatus{Task: "t", Phase: "planned"}
	data, _ := json.Marshal(as)
	if contains(string(data), `"run_id"`) {
		t.Errorf("zero RunID should be omitted: %s", data)
	}
}

// TestProjectUnmarshalUnknownFields verifies that unknown JSON fields
// do not cause an unmarshal error (forward-compat: a newer commandem may
// emit fields an older consumer doesn't know about).
func TestProjectUnmarshalUnknownFields(t *testing.T) {
	raw := `{"name":"x","working_dir":"/tmp","extra_field":"surprise","nested":{"a":1}}`
	var p Project
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("Unmarshal with unknown fields: %v", err)
	}
	if p.Name != "x" {
		t.Errorf("Name = %q, want x", p.Name)
	}
}

// TestProjectZeroValue verifies the zero value marshals cleanly.
func TestProjectZeroValue(t *testing.T) {
	var p Project
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("Marshal zero Project: %v", err)
	}
	var got Project
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal zero Project: %v", err)
	}
	if got.Name != "" || got.WorkingDir != "" || got.IsPeriodic || got.VSCodeOpen {
		t.Errorf("zero value changed after round-trip: %+v", got)
	}
}

// contains is a simple substring check (strings.Contains is fine, but
// keeping imports minimal for a test-only helper).
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
