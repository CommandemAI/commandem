package activity

import (
	"os/exec"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func boolPtr(b bool) *bool { return &b }

// TestClassifySignificance is the classification table Mission m-5289c6cc's
// shared significance field is graded against: every (kind, title, ok)
// combination the owner's spec names, plus the "leave it unknown" floor for
// an event the classifier genuinely can't place.
func TestClassifySignificance(t *testing.T) {
	cases := []struct {
		name  string
		kind  string
		title string
		ok    *bool
		want  string
	}{
		{"commit_feat", KindCommit, "feat: add --foo", nil, SignificanceFeature},
		{"commit_fix", KindCommit, "fix: stop the leak", nil, SignificanceFeature},
		{"commit_perf", KindCommit, "perf: cache the thing", nil, SignificanceFeature},
		{"commit_feat_scoped", KindCommit, "feat(cli): add --foo", nil, SignificanceFeature},
		{"commit_breaking_feat", KindCommit, "feat!: drop the old flag", nil, SignificanceFeature},
		{"commit_breaking_refactor", KindCommit, "refactor!: rename X to Y", nil, SignificanceFeature},
		{"commit_breaking_unknown_type", KindCommit, "oops!: breaking surprise", nil, SignificanceFeature},
		{"commit_docs", KindCommit, "docs: fix a typo", nil, SignificanceMaintenance},
		{"commit_test", KindCommit, "test: cover the edge case", nil, SignificanceMaintenance},
		{"commit_chore", KindCommit, "chore: bump a dep", nil, SignificanceMaintenance},
		{"commit_style", KindCommit, "style: reformat", nil, SignificanceMaintenance},
		{"commit_refactor", KindCommit, "refactor: extract a helper", nil, SignificanceMaintenance},
		{"commit_ci", KindCommit, "ci: add a workflow", nil, SignificanceMaintenance},
		{"commit_build", KindCommit, "build: bump go.mod", nil, SignificanceMaintenance},
		{"commit_nonconventional", KindCommit, "quick wip before lunch", nil, SignificanceNone},
		{"commit_unknown_type_no_breaking", KindCommit, "wip: still exploring", nil, SignificanceNone},
		{"check_failed", KindCheck, "check failed", boolPtr(false), SignificanceAttention},
		{"check_recovered", KindCheck, "check recovered", boolPtr(true), SignificanceNone},
		{"check_down_title_no_ok", KindCheck, "monitor down", nil, SignificanceAttention},
		{"check_nil_ok", KindCheck, "started", nil, SignificanceNone},
		{"run_done", KindRun, "autopilot done", boolPtr(true), SignificanceFeature},
		{"run_killed", KindRun, "autopilot killed", boolPtr(false), SignificanceAttention},
		{"run_failed", KindRun, "autopilot error", boolPtr(false), SignificanceAttention},
		{"run_nil_ok", KindRun, "autopilot budget", nil, SignificanceNone},
		{"deploy_ok", KindDeploy, "deployed v1.2.3", boolPtr(true), SignificanceFeature},
		{"deploy_failed", KindDeploy, "deploy failed v1.2.3", boolPtr(false), SignificanceAttention},
		{"directive_sync_unrelated_kind", KindDirectiveSync, "directive sync applied to A, B", boolPtr(true), SignificanceNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifySignificance(tc.kind, tc.title, tc.ok)
			if got != tc.want {
				t.Errorf("ClassifySignificance(%q, %q, ok=%v) = %q, want %q", tc.kind, tc.title, derefBool(tc.ok), got, tc.want)
			}
		})
	}
}

func derefBool(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}

// TestGatherStampsSignificance proves the classification is wired into the
// real cross-project Gather path (not just unit-tested on the classifier in
// isolation) -- a commit event built from a real git repo gets a real
// significance value, and an unrecognized-prefix commit stays unknown.
func TestGatherStampsSignificance(t *testing.T) {
	// Isolate the support dir: Gather also reads runs/checks/deploys from
	// the real support dir (support.Path), and this test only wants to
	// assert on the commit events it seeded. Mirrors project_scope_test.go's
	// isolation.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@e.com")
	run("config", "user.name", "t")
	run("commit", "--allow-empty", "-q", "-m", "feat: add a thing")
	run("commit", "--allow-empty", "-q", "-m", "wip not conventional")

	cfg := registry.ProjectConfig{Name: "demo", WorkingDir: dir}
	events := Gather([]registry.ProjectConfig{cfg}, 10)
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(events), events)
	}
	got := map[string]string{}
	for _, e := range events {
		got[e.Title] = e.Significance
	}
	if got["feat: add a thing"] != SignificanceFeature {
		t.Errorf("feat commit significance = %q, want %q", got["feat: add a thing"], SignificanceFeature)
	}
	if got["wip not conventional"] != SignificanceNone {
		t.Errorf("non-conventional commit significance = %q, want unknown", got["wip not conventional"])
	}
}

// TestDedupeDuplicateCommitsFoldsAlsoIn is the direct unit test for the
// dedup pass Gather applies to commit events: the same commit (same short
// hash + exact timestamp) surfacing under multiple visible projects (e.g. a
// workbench lane left visible via --include-workbenches, or two registered
// dirs on the same repo) collapses to one row that names the other
// projects, rather than either keeping N duplicate rows or silently
// dropping which projects hold the commit.
func TestDedupeDuplicateCommitsFoldsAlsoIn(t *testing.T) {
	ts := mustParseRFC3339(t, "2026-10-20T10:00:00Z")
	events := []Event{
		{ID: "commit:Base:abc12345", Kind: KindCommit, Project: "Base", TS: ts, Title: "feat: shared", Detail: "abc12345"},
		{ID: "commit:Lane-b:abc12345", Kind: KindCommit, Project: "Lane-b", TS: ts, Title: "feat: shared", Detail: "abc12345"},
		{ID: "commit:Lane-a:abc12345", Kind: KindCommit, Project: "Lane-a", TS: ts, Title: "feat: shared", Detail: "abc12345"},
		{ID: "commit:Other:deadbeef", Kind: KindCommit, Project: "Other", TS: ts, Title: "fix: unrelated", Detail: "deadbeef"},
		{ID: "run:Base:x", Kind: KindRun, Project: "Base", TS: ts, Title: "autopilot done"},
	}
	out := dedupeDuplicateCommits(events)
	if len(out) != 3 {
		t.Fatalf("expected 3 rows (2 folded commit groups + 1 run), got %d: %+v", len(out), out)
	}
	var shared, unrelated *Event
	for i := range out {
		switch out[i].Detail {
		case "abc12345":
			shared = &out[i]
		case "deadbeef":
			unrelated = &out[i]
		}
	}
	if shared == nil || unrelated == nil {
		t.Fatalf("missing expected rows: %+v", out)
	}
	// The surviving row is the alphabetically-first project name among the
	// duplicates, independent of input order.
	if shared.Project != "Base" {
		t.Errorf("surviving project = %q, want Base", shared.Project)
	}
	if want := []string{"Lane-a", "Lane-b"}; !equalStrings(shared.AlsoIn, want) {
		t.Errorf("AlsoIn = %v, want %v", shared.AlsoIn, want)
	}
	if len(unrelated.AlsoIn) != 0 {
		t.Errorf("non-duplicate commit got AlsoIn = %v, want none", unrelated.AlsoIn)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mustParseRFC3339(t *testing.T, s string) time.Time {
	t.Helper()
	ts, ok := parseTS(s)
	if !ok {
		t.Fatalf("parse %q failed", s)
	}
	return ts
}
