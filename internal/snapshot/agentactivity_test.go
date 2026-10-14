package snapshot

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/project"
)

// TestMergeAgentActivity_CodexSessionMatchesProject is the regression case
// for the 2026-10-13 owner report: a project (Project7) showed "last action 10
// days ago" while a codex session for it was being written THAT SAME DAY.
// mergeLastAction only knows about git commits + finished agent runs, and
// claude.LastActivity only knows about claude -- nothing merged codex/gemini
// session activity at all. This asserts the new AgentActivity field picks up
// a codex rollout whose cwd matches the project, stamped with that file's
// mtime, newer than a simulated stale last-commit time.
func TestMergeAgentActivity_CodexSessionMatchesProject(t *testing.T) {
	resetAgentActivityCachesForTest()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")

	wd := filepath.Join(home, "Code", "Project7")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}

	// A codex rollout living under an OLD date directory (2026/09/27) but
	// appended to TODAY -- exactly the real-world shape found on the owner's
	// machine (a long-lived codex session's directory name reflects when it
	// STARTED, not its freshest write).
	dir := filepath.Join(home, ".codex", "sessions", "2026", "09", "27")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rollout := filepath.Join(dir, "rollout-2026-09-27T18-02-20-x.jsonl")
	content := `{"timestamp":"2026-09-27T18:02:20Z","type":"session_meta","payload":{"id":"x","cwd":"` + wd + `"}}` + "\n"
	if err := os.WriteFile(rollout, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	recentWrite := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(rollout, recentWrite, recentWrite); err != nil {
		t.Fatal(err)
	}

	staleCommit := time.Now().AddDate(0, 0, -10) // "10 days ago" -- the stale signal from the report
	projects := []project.Project{{
		Name:       "Project7",
		WorkingDir: wd,
		Git:        &project.GitStatus{LastCommitTime: staleCommit, LastCommitSubject: "old work"},
	}}

	mergeAgentActivity(projects)

	got := projects[0].AgentActivity
	if got == nil {
		t.Fatal("AgentActivity is nil, want the codex rollout's mtime")
	}
	if !got.Equal(recentWrite) {
		t.Errorf("AgentActivity = %v, want %v (the rollout's mtime)", got, recentWrite)
	}
	if !got.After(staleCommit) {
		t.Errorf("AgentActivity (%v) should be AFTER the stale last-commit time (%v) -- this is the bug the owner reported", got, staleCommit)
	}
}

// TestMergeAgentActivity_NoMatchLeavesZero: a project with no codex/gemini
// session anywhere must keep a nil AgentActivity (the omitempty contract --
// a *time.Time so a zero value is genuinely OMITTED from the wire, not
// rendered as the "0001-01-01T00:00:00Z" sentinel), never a false match.
func TestMergeAgentActivity_NoMatchLeavesZero(t *testing.T) {
	resetAgentActivityCachesForTest()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")

	projects := []project.Project{{Name: "Idle", WorkingDir: filepath.Join(home, "Code", "Idle")}}
	mergeAgentActivity(projects)
	if projects[0].AgentActivity != nil {
		t.Errorf("AgentActivity = %v, want nil (no session anywhere)", projects[0].AgentActivity)
	}
}

// TestMergeAgentActivity_WithPendingApprovals is the owner's exact combined
// report: a project waiting on an approval gate AND a project with fresh
// non-claude session activity are two INDEPENDENT signals feeding the same
// sidebar sort. Asserts mergeAgentActivity and mergeApprovalCounts don't
// clobber each other when run over the same project list, each populating
// its own field correctly.
func TestMergeAgentActivity_WithPendingApprovals(t *testing.T) {
	resetAgentActivityCachesForTest()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")

	wd := filepath.Join(home, "Code", "Blocked")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".codex", "sessions", "2026", "10", "13")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rollout := filepath.Join(dir, "rollout-x.jsonl")
	content := `{"timestamp":"2026-10-13T12:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + wd + `"}}` + "\n"
	if err := os.WriteFile(rollout, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := approvals.Write(approvals.Entry{ID: "a1", Project: "Blocked"}); err != nil {
		t.Fatal(err)
	}

	projects := []project.Project{{Name: "Blocked", WorkingDir: wd}}
	mergeApprovalCounts(projects)
	mergeAgentActivity(projects)

	if projects[0].PendingApprovals != 1 {
		t.Errorf("PendingApprovals = %d, want 1", projects[0].PendingApprovals)
	}
	if projects[0].AgentActivity == nil {
		t.Error("AgentActivity is nil, want the codex rollout's mtime")
	}
}
