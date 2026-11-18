package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestParseDiffstatLine(t *testing.T) {
	tests := []struct {
		line                string
		wantF, wantI, wantD int
	}{
		{
			" 3 files changed, 45 insertions(+), 12 deletions(-)",
			3, 45, 12,
		},
		{
			" 1 file changed, 10 insertions(+)",
			1, 10, 0,
		},
		{
			" 2 files changed, 5 deletions(-)",
			2, 0, 5,
		},
		{
			" 1 file changed, 1 insertion(+), 1 deletion(-)",
			1, 1, 1,
		},
		{"", 0, 0, 0},
	}
	for _, tt := range tests {
		f, i, d := parseDiffstatLine(tt.line)
		if f != tt.wantF || i != tt.wantI || d != tt.wantD {
			t.Errorf("parseDiffstatLine(%q) = (%d, %d, %d), want (%d, %d, %d)",
				tt.line, f, i, d, tt.wantF, tt.wantI, tt.wantD)
		}
	}
}

func TestParseDiffstatMultiLine(t *testing.T) {
	raw := ` 3 files changed, 45 insertions(+), 12 deletions(-)

 1 file changed, 10 insertions(+)
`
	f, i, d := parseDiffstat(raw)
	if f != 4 || i != 55 || d != 12 {
		t.Errorf("parseDiffstat multi-line = (%d, %d, %d), want (4, 55, 12)", f, i, d)
	}
}

func TestParseDiffstatEmpty(t *testing.T) {
	f, i, d := parseDiffstat("")
	if f != 0 || i != 0 || d != 0 {
		t.Errorf("parseDiffstat empty = (%d, %d, %d), want (0, 0, 0)", f, i, d)
	}
}

// TestParsePeriodReuseFromTime verifies that parsePeriod (defined in
// time.go) works for digest's default period. This is a cross-file
// sanity check (both commands share the same function).
func TestParsePeriodReuseFromTime(t *testing.T) {
	_, err := parsePeriod("7d")
	if err != nil {
		t.Fatalf("parsePeriod(7d) failed: %v", err)
	}
	_, err = parsePeriod("30d")
	if err != nil {
		t.Fatalf("parsePeriod(30d) failed: %v", err)
	}
}

// --- ntfy URL construction ---

func TestNtfyURL(t *testing.T) {
	tests := []struct {
		topic string
		want  string
	}{
		{"my-polaris", "https://ntfy.sh/my-polaris"},
		{"test_topic_123", "https://ntfy.sh/test_topic_123"},
		{"a", "https://ntfy.sh/a"},
	}
	for _, tt := range tests {
		got := ntfyURL(tt.topic)
		if got != tt.want {
			t.Errorf("ntfyURL(%q) = %q, want %q", tt.topic, got, tt.want)
		}
	}
}

// --- email config validation ---

func TestLoadSMTPConfig_AllSet(t *testing.T) {
	t.Setenv("COMMANDEM_SMTP_HOST", "smtp.example.com")
	t.Setenv("COMMANDEM_SMTP_PORT", "587")
	t.Setenv("COMMANDEM_SMTP_USER", "user@example.com")
	t.Setenv("COMMANDEM_SMTP_PASS", "secret")
	t.Setenv("COMMANDEM_SMTP_TO", "dest@example.com")

	cfg, err := loadSMTPConfig()
	if err != nil {
		t.Fatalf("loadSMTPConfig() error: %v", err)
	}
	if cfg.Host != "smtp.example.com" {
		t.Errorf("Host = %q, want smtp.example.com", cfg.Host)
	}
	if cfg.Port != "587" {
		t.Errorf("Port = %q, want 587", cfg.Port)
	}
	if cfg.User != "user@example.com" {
		t.Errorf("User = %q, want user@example.com", cfg.User)
	}
	if cfg.Pass != "secret" {
		t.Errorf("Pass = %q, want secret", cfg.Pass)
	}
	if cfg.To != "dest@example.com" {
		t.Errorf("To = %q, want dest@example.com", cfg.To)
	}
}

func TestLoadSMTPConfig_MissingVars(t *testing.T) {
	// Clear all SMTP env vars.
	t.Setenv("COMMANDEM_SMTP_HOST", "")
	t.Setenv("COMMANDEM_SMTP_PORT", "587")
	t.Setenv("COMMANDEM_SMTP_USER", "")
	t.Setenv("COMMANDEM_SMTP_PASS", "secret")
	t.Setenv("COMMANDEM_SMTP_TO", "")

	_, err := loadSMTPConfig()
	if err == nil {
		t.Fatal("loadSMTPConfig() should error when vars are missing")
	}
	// The error should list the missing vars.
	errMsg := err.Error()
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_HOST") {
		t.Errorf("error should mention COMMANDEM_SMTP_HOST, got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_USER") {
		t.Errorf("error should mention COMMANDEM_SMTP_USER, got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "COMMANDEM_SMTP_TO") {
		t.Errorf("error should mention COMMANDEM_SMTP_TO, got: %s", errMsg)
	}
	// Present vars should NOT be listed.
	if strings.Contains(errMsg, "COMMANDEM_SMTP_PORT") {
		t.Errorf("error should NOT mention COMMANDEM_SMTP_PORT (it was set), got: %s", errMsg)
	}
}

func TestLoadSMTPConfig_AllMissing(t *testing.T) {
	t.Setenv("COMMANDEM_SMTP_HOST", "")
	t.Setenv("COMMANDEM_SMTP_PORT", "")
	t.Setenv("COMMANDEM_SMTP_USER", "")
	t.Setenv("COMMANDEM_SMTP_PASS", "")
	t.Setenv("COMMANDEM_SMTP_TO", "")

	_, err := loadSMTPConfig()
	if err == nil {
		t.Fatal("loadSMTPConfig() should error when all vars are missing")
	}
	errMsg := err.Error()
	// All five should be listed.
	for _, name := range []string{"COMMANDEM_SMTP_HOST", "COMMANDEM_SMTP_PORT", "COMMANDEM_SMTP_USER", "COMMANDEM_SMTP_PASS", "COMMANDEM_SMTP_TO"} {
		if !strings.Contains(errMsg, name) {
			t.Errorf("error should mention %s, got: %s", name, errMsg)
		}
	}
}

// --- renderDigestText ---

func TestRenderDigestText(t *testing.T) {
	now := time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 5, 23, 12, 0, 0, 0, time.UTC)
	rep := digestReport{
		Period: "7d",
		Since:  since,
		Until:  now,
		Projects: []digestProject{
			{Name: "polaris", Commits: 5, EstimatedH: 3.2, LatestMessage: "feat: cool", FilesChanged: 10, Insertions: 200, Deletions: 50, Branch: "master"},
			{Name: "idle-proj", Commits: 0},
		},
		IdleCount: 1,
	}

	text := renderDigestText(rep, since, now)
	if !strings.Contains(text, "Commandem Digest:") {
		t.Error("output should contain header")
	}
	if !strings.Contains(text, "polaris (5 commits") {
		t.Error("output should contain project summary")
	}
	if !strings.Contains(text, "1 project(s) idle") {
		t.Error("output should contain idle count")
	}
	// Idle project should NOT appear as a line item.
	if strings.Contains(text, "idle-proj") {
		t.Error("idle project should not appear in body (only in count)")
	}
}

// --- week digest summary aggregation (gatherDigestJSON) ---

// gatherDigestTestRepo creates a throwaway git repo with one commit made
// just now (so it falls inside any "Nd" lookback window) and registers it
// under the given project name. Mirrors initPostCommitFixtureRepo's git
// setup (hooks_test.go) but returns the dir directly, since the caller also
// needs it for registry.Register.
func gatherDigestTestRepo(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.invalid"},
		{"config", "user.name", "t"},
	} {
		if _, err := runGit(dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "-q", "-m", "feat: seed"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestGatherDigestJSONAggregatesMatchListedProjects pins the demo-readiness
// audit's Finding 1: `commandem week --json`'s digest.total_commits /
// digest.active_count stayed 0 while digest.projects held real per-project
// commit counts, because gatherDigestJSON built the per-project rows and
// never ran the aggregation step cmdDigest's own loop performs (RED before
// accumulateDigestTotals existed: TotalCommits/ActiveCount were always 0
// here regardless of how many projects had commits). GREEN requires the
// report's header totals to equal the sum over the rows it actually lists --
// never looser than that, since those are the exact numbers rendered
// side-by-side in WeekView.swift.
func TestGatherDigestJSONAggregatesMatchListedProjects(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}

	gatherDigestTestRepo(t, "digest-agg-one")
	gatherDigestTestRepo(t, "digest-agg-two")

	raw := gatherDigestJSON("7d")
	if raw == nil {
		t.Fatal("gatherDigestJSON returned nil")
	}
	var rep digestReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("unmarshal digest JSON: %v", err)
	}

	if len(rep.Projects) != 2 {
		t.Fatalf("digest.projects = %d rows, want 2 (got %+v)", len(rep.Projects), rep.Projects)
	}

	var wantCommits, wantDeploys int
	for _, p := range rep.Projects {
		if p.Commits == 0 {
			t.Errorf("listed project %q has 0 commits, want >0 (it should not have been listed)", p.Name)
		}
		wantCommits += p.Commits
		wantDeploys += p.Deploys
	}

	if rep.TotalCommits != wantCommits {
		t.Errorf("digest.total_commits = %d, want %d (sum of listed projects' commits)", rep.TotalCommits, wantCommits)
	}
	if rep.ActiveCount != len(rep.Projects) {
		t.Errorf("digest.active_count = %d, want %d (every listed project has commits)", rep.ActiveCount, len(rep.Projects))
	}
	if rep.TotalDeploys != wantDeploys {
		t.Errorf("digest.total_deploys = %d, want %d (sum of listed projects' deploys)", rep.TotalDeploys, wantDeploys)
	}
	// The exact bug: both were unconditionally 0 before the fix, even though
	// two real commits existed and were already listed under .digest.projects.
	if rep.TotalCommits == 0 {
		t.Error("digest.total_commits is 0 despite listed projects with real commits -- the Finding-1 regression")
	}
	if rep.ActiveCount == 0 {
		t.Error("digest.active_count is 0 despite listed active projects -- the Finding-1 regression")
	}
}

// --- digestSend dispatch ---

func TestDigestSend_UnknownMethod(t *testing.T) {
	err := digestSend("carrier-pigeon", "body", time.Now(), time.Now())
	if err == nil {
		t.Fatal("digestSend should error on unknown method")
	}
	if !strings.Contains(err.Error(), "carrier-pigeon") {
		t.Errorf("error should mention the bad method, got: %v", err)
	}
}

// --- roadmap progress (digest enrichment) ---

func TestRoadmapProgress(t *testing.T) {
	dir := t.TempDir()
	manifest := `name = "x"
working_dir = "~/x"

[[phase]]
title = "A"
status = "done"

[[phase]]
title = "B"
status = "done"

[[phase]]
title = "Ship it"
status = "now"

[[phase]]
title = "C"
status = "next"
`
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	now, done, total := roadmap.Progress(dir)
	if now != "Ship it" || done != 2 || total != 4 {
		t.Errorf("roadmapProgress = (%q, %d, %d), want (Ship it, 2, 4)", now, done, total)
	}

	// No manifest -> zero values, no error.
	if n, d, tot := roadmap.Progress(t.TempDir()); n != "" || d != 0 || tot != 0 {
		t.Errorf("no-manifest roadmapProgress = (%q, %d, %d), want empty", n, d, tot)
	}
}
