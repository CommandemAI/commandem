package snapshot

import (
	"context"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/links"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestMergeApprovalCounts: a pending approval per project elevates
// PendingApprovals (an attention-bucketing input), and a project with none
// stays zero. Previously 0% covered.
func TestMergeApprovalCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // approvals.Dir() -> temp support dir
	for _, e := range []approvals.Entry{
		{ID: "a1", Project: "API"}, {ID: "a2", Project: "API"}, {ID: "b1", Project: "Web"},
	} {
		if err := approvals.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	projects := []project.Project{{Name: "API"}, {Name: "Web"}, {Name: "Idle"}}
	mergeApprovalCounts(projects)
	if projects[0].PendingApprovals != 2 {
		t.Errorf("API PendingApprovals = %d, want 2", projects[0].PendingApprovals)
	}
	if projects[1].PendingApprovals != 1 {
		t.Errorf("Web PendingApprovals = %d, want 1", projects[1].PendingApprovals)
	}
	if projects[2].PendingApprovals != 0 {
		t.Errorf("Idle PendingApprovals = %d, want 0", projects[2].PendingApprovals)
	}
}

// TestMergeLinksState: a project with a links_check_command surfaces its
// broken-link state; one configured-but-not-run reads clean; one without the
// hook stays nil. Previously 0% covered.
func TestMergeLinksState(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // links.LoadState() -> temp links.json
	if err := links.SaveState(links.State{Projects: map[string]links.ProjectState{
		"Broken": {OK: false, BrokenCount: 3},
	}}); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{
		{Name: "Broken", LinksCheckCommand: "check-links"},
		{Name: "Fresh", LinksCheckCommand: "check-links"}, // configured, not run -> clean
		{Name: "NoLinks"}, // no hook -> nil
	}
	projects := []project.Project{{Name: "Broken"}, {Name: "Fresh"}, {Name: "NoLinks"}}
	mergeLinksState(projects, configs)
	if projects[0].Links == nil || projects[0].Links.OK || projects[0].Links.BrokenCount != 3 {
		t.Errorf("Broken.Links = %+v, want OK=false broken=3", projects[0].Links)
	}
	if projects[1].Links == nil || !projects[1].Links.OK {
		t.Errorf("Fresh.Links = %+v, want OK=true (configured, not run)", projects[1].Links)
	}
	if projects[2].Links != nil {
		t.Errorf("NoLinks.Links = %+v, want nil (no hook configured)", projects[2].Links)
	}
}

// --- latencyFromHistory ---

func TestLatencyFromHistory_Empty(t *testing.T) {
	ps := monitor.ProjectState{
		History: nil,
	}
	got := latencyFromHistory(ps)
	if got != 0 {
		t.Errorf("latencyFromHistory(empty) = %d, want 0", got)
	}
}

func TestLatencyFromHistory_Single(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 42},
		},
	}
	got := latencyFromHistory(ps)
	if got != 42 {
		t.Errorf("latencyFromHistory(single) = %d, want 42", got)
	}
}

func TestLatencyFromHistory_Multiple(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 100},
			{Status: monitor.StatusUp, Latency: 200},
			{Status: monitor.StatusDown, Latency: 350},
		},
	}
	got := latencyFromHistory(ps)
	if got != 350 {
		t.Errorf("latencyFromHistory(multiple) = %d, want 350 (most recent)", got)
	}
}

// B2: the fan-out merge must fold each source's data onto the RIGHT
// project (keyed by working_dir) and leave a project with no data for a
// source degraded (nil/false), never crash or cross-wire. This is the
// load-bearing property of the pipeline's nine consumers.
func TestMergeSourceData(t *testing.T) {
	s := &Snapshot{
		Projects: []project.Project{
			{Name: "A", WorkingDir: "/a"},
			{Name: "B", WorkingDir: "/b"},
			{Name: "C", WorkingDir: "/c"}, // no source data at all
		},
		GitData:    map[string]project.GitStatus{"/a": {Branch: "main"}},
		GHData:     map[string]project.GHStatus{"/b": {AwaitingMyReview: 2}},
		ClaudeData: map[string]project.ClaudeStatus{"/a": {SessionCount: 3}},
		VSCodeData: map[string]bool{"/b": true},
	}
	s.mergeSourceData()

	// A got git + claude (its working_dir), NOT gh/vscode (B's).
	if s.Projects[0].Git == nil || s.Projects[0].Git.Branch != "main" {
		t.Errorf("A.Git not merged: %+v", s.Projects[0].Git)
	}
	if s.Projects[0].Claude == nil || s.Projects[0].Claude.SessionCount != 3 {
		t.Error("A.Claude not merged")
	}
	if s.Projects[0].GH != nil || s.Projects[0].VSCodeOpen {
		t.Error("A picked up B's gh/vscode data (cross-wired by something other than working_dir)")
	}
	// B got gh + vscode, not git/claude.
	if s.Projects[1].GH == nil || s.Projects[1].GH.AwaitingMyReview != 2 {
		t.Error("B.GH not merged")
	}
	if !s.Projects[1].VSCodeOpen {
		t.Error("B.VSCodeOpen not set")
	}
	if s.Projects[1].Git != nil {
		t.Error("B picked up A's git data")
	}
	// C had no data from any source: every source field stays zero --
	// degraded, not a crash.
	c := s.Projects[2]
	if c.Git != nil || c.GH != nil || c.Claude != nil || c.VSCodeOpen {
		t.Errorf("C with no source data should keep nil/false fields: %+v", c)
	}
}

// A missing source map (one source returned nothing -- the partial-fan-out
// case) must merge cleanly as "no data", never panic on a nil map read.
func TestMergeSourceDataNilMaps(t *testing.T) {
	s := &Snapshot{
		Projects: []project.Project{{Name: "A", WorkingDir: "/a"}},
		// All source maps nil (every augmentation source failed/empty).
	}
	s.mergeSourceData() // must not panic
	if s.Projects[0].Git != nil || s.Projects[0].VSCodeOpen {
		t.Error("nil source maps should leave fields zero")
	}
}

// --- sourceMapsFromProjects (cache-read reconstruction) ---

func TestSourceMapsFromProjects(t *testing.T) {
	projects := []project.Project{
		{Name: "a", WorkingDir: "/a",
			Git: &project.GitStatus{Branch: "main", Dirty: true},
			GH:  &project.GHStatus{OpenPRs: 2}},
		{Name: "b", WorkingDir: "/b", Git: &project.GitStatus{Branch: "dev"}}, // git only
		{Name: "c", WorkingDir: "/c"},                                         // neither pointer set
	}
	gitData, ghData := sourceMapsFromProjects(projects)

	if len(gitData) != 2 {
		t.Errorf("gitData len = %d, want 2", len(gitData))
	}
	if gitData["/a"].Branch != "main" || !gitData["/a"].Dirty {
		t.Errorf("git /a = %+v", gitData["/a"])
	}
	if gitData["/b"].Branch != "dev" {
		t.Errorf("git /b = %+v", gitData["/b"])
	}
	if _, ok := gitData["/c"]; ok {
		t.Error("/c has no Git pointer; must be absent from gitData")
	}
	if len(ghData) != 1 || ghData["/a"].OpenPRs != 2 {
		t.Errorf("ghData = %+v, want only /a with 2 open PRs", ghData)
	}
}

// --- mergeMonitorState (populated / unknown / nil branches) ---

func TestMergeMonitorState(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // redirect support.Dir() -> monitor.json fixture
	now := time.Now().UTC().Truncate(time.Second)
	if err := monitor.SaveState(monitor.MonitorState{
		SchemaVersion: 1,
		Projects: map[string]monitor.ProjectState{
			"api": {
				CurrentStatus:   monitor.StatusDown,
				LastChecked:     now,
				ConsecutiveDown: 3,
				History:         []monitor.HistoryEntry{{Status: monitor.StatusDown, Latency: 250}},
			},
		},
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	projects := []project.Project{
		{Name: "api", WorkingDir: "/api"}, // health_url + state -> populated
		{Name: "web", WorkingDir: "/web"}, // health_url, no state -> unknown
		{Name: "cli", WorkingDir: "/cli"}, // no health_url -> nil
	}
	configs := []registry.ProjectConfig{
		{Name: "api", HealthURL: "http://api/health"},
		{Name: "web", HealthURL: "http://web/health"},
		{Name: "cli"}, // no health_url
	}
	mergeMonitorState(projects, configs)

	m := projects[0].Monitor
	if m == nil || m.Status != "down" || m.Latency != 250 || m.ConsecutiveDown != 3 {
		t.Errorf("api monitor = %+v (want down/250/3)", m)
	}
	if m != nil && m.LastChecked == "" {
		t.Error("api monitor.LastChecked should be set")
	}
	if w := projects[1].Monitor; w == nil || w.Status != "unknown" {
		t.Errorf("web monitor = %+v (want unknown)", w)
	}
	if projects[2].Monitor != nil {
		t.Errorf("cli monitor = %+v (want nil; no health_url)", projects[2].Monitor)
	}
}

// mergeMonitorState short-circuits when no project has a health_url.
func TestMergeMonitorStateNoHealthURLs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	projects := []project.Project{{Name: "a", WorkingDir: "/a"}}
	mergeMonitorState(projects, []registry.ProjectConfig{{Name: "a"}})
	if projects[0].Monitor != nil {
		t.Errorf("no health_url anywhere -> Monitor must stay nil, got %+v", projects[0].Monitor)
	}
}

// TestMergeMonitorState_Environments pins "attention names the
// environment" (CLAUDE.md phase 4): a project declaring [[environment]]
// blocks has NO top-level health_url, so the legacy branch finds nothing --
// mergeMonitorState must instead check each declared environment's own
// checks and surface the WORST one (any DOWN wins, naming itself), the
// same "first failing check wins" aggregation CheckProject already uses
// one level up.
func TestMergeMonitorState_Environments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := monitor.SaveState(monitor.MonitorState{
		SchemaVersion: monitor.CurrentSchemaVersion,
		Projects: map[string]monitor.ProjectState{
			"multi:staging":    {CurrentStatus: monitor.StatusDown, ConsecutiveDown: 3},
			"multi:production": {CurrentStatus: monitor.StatusUp},
		},
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	configs := []registry.ProjectConfig{{
		Name: "multi",
		Environments: []registry.Environment{
			{Name: "staging", HealthURL: "https://staging"},
			{Name: "production", HealthURL: "https://prod"},
		},
	}}
	projects := []project.Project{{Name: "multi", WorkingDir: "/multi"}}
	mergeMonitorState(projects, configs)

	m := projects[0].Monitor
	if m == nil || m.Status != "down" || m.Environment != "staging" || m.ConsecutiveDown != 3 {
		t.Errorf("multi monitor = %+v, want down/staging/3 (staging is down, names itself)", m)
	}

	// All environments up -> the FIRST declared one names itself (no down
	// to prioritize), status up.
	if err := monitor.SaveState(monitor.MonitorState{
		SchemaVersion: monitor.CurrentSchemaVersion,
		Projects: map[string]monitor.ProjectState{
			"multi:staging":    {CurrentStatus: monitor.StatusUp},
			"multi:production": {CurrentStatus: monitor.StatusUp},
		},
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	projects = []project.Project{{Name: "multi", WorkingDir: "/multi"}}
	mergeMonitorState(projects, configs)
	m = projects[0].Monitor
	if m == nil || m.Status != "up" || m.Environment != "staging" {
		t.Errorf("multi monitor (all up) = %+v, want up/staging", m)
	}

	// No monitor.json entries at all yet for either environment -> unknown,
	// naming the first declared environment (configured, never checked).
	if err := monitor.SaveState(monitor.MonitorState{SchemaVersion: monitor.CurrentSchemaVersion, Projects: map[string]monitor.ProjectState{}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	projects = []project.Project{{Name: "multi", WorkingDir: "/multi"}}
	mergeMonitorState(projects, configs)
	m = projects[0].Monitor
	if m == nil || m.Status != "unknown" || m.Environment != "staging" {
		t.Errorf("multi monitor (never checked) = %+v, want unknown/staging", m)
	}
}

// --- MergeMonitorStateForProject (registry-backed single-project path) ---

func TestMergeMonitorStateForProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := registry.Register(registry.ProjectConfig{
		Name: "svc", WorkingDir: "/svc", CheckCommand: "true",
		HealthURL: "http://svc/health",
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := monitor.SaveState(monitor.MonitorState{
		SchemaVersion: 1,
		Projects: map[string]monitor.ProjectState{
			"svc": {CurrentStatus: monitor.StatusUp,
				History: []monitor.HistoryEntry{{Status: monitor.StatusUp, Latency: 12}}},
		},
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	p := project.Project{Name: "svc", WorkingDir: "/svc"}
	MergeMonitorStateForProject(&p)
	if p.Monitor == nil || p.Monitor.Status != "up" || p.Monitor.Latency != 12 {
		t.Errorf("svc monitor = %+v (want up/12)", p.Monitor)
	}

	// A project the registry doesn't list (or with no health_url) is left
	// alone -- Monitor stays nil.
	q := project.Project{Name: "nope", WorkingDir: "/nope"}
	MergeMonitorStateForProject(&q)
	if q.Monitor != nil {
		t.Errorf("no registered health_url -> Monitor nil, got %+v", q.Monitor)
	}
}

// --- Fetch cache-hit path ---

func TestFetchServesCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // redirect support.Dir() -> fresh cache file
	want := []project.Project{
		{Name: "x", WorkingDir: "/x",
			Git: &project.GitStatus{Branch: "main"},
			GH:  &project.GHStatus{OpenPRs: 1}},
	}
	if err := cache.Write(&cache.Entry{Projects: want}); err != nil {
		t.Fatalf("cache.Write: %v", err)
	}

	snap, err := Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Name != "x" {
		t.Fatalf("Fetch projects = %+v, want the cached [x]", snap.Projects)
	}
	// The git/gh maps the --json/MCP path needs are reconstructed from the
	// cached merged pointers, not re-fetched.
	if snap.GitData["/x"].Branch != "main" {
		t.Errorf("GitData not reconstructed from cache: %+v", snap.GitData)
	}
	if snap.GHData["/x"].OpenPRs != 1 {
		t.Errorf("GHData not reconstructed from cache: %+v", snap.GHData)
	}
}
