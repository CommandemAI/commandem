package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// dropOwnershipTranscript writes a minimal, valid session file under
// <configDir>/projects/<encoded workingDir>/<id>.jsonl -- the exact shape
// claude.CheckOwnership / SessionPathAt look for.
func dropOwnershipTranscript(t *testing.T, configDir, workingDir, id string) {
	t.Helper()
	dir := filepath.Join(configDir, "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	ownedID   = "d0000000-0000-4000-8000-000000000001"
	foreignID = "d0000000-0000-4000-8000-000000000002"
	missingID = "d0000000-0000-4000-8000-000000000003"
)

// The ordinary case: a pick that genuinely belongs to this project resumes
// unchanged, with no notice.
func TestVerifyResumeOwnershipAllowsOwnSession(t *testing.T) {
	configDir := t.TempDir()
	repo := t.TempDir()
	dropOwnershipTranscript(t, configDir, repo, ownedID)

	opts := ChatOpts{Project: "mine", WorkingDir: repo, AgentHome: configDir, ResumeID: ownedID}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" {
		t.Fatalf("own session must pass silently, got note=%q cleared=%q", note, cleared)
	}
	if opts.ResumeID != ownedID {
		t.Fatalf("opts.ResumeID mutated: got %q, want unchanged %q", opts.ResumeID, ownedID)
	}
}

// THE INCIDENT, reproduced directly: a pick that belongs to a DIFFERENT
// project's session store must be refused, not passed to --resume. This is
// the exact mechanism behind "Commandem.app resumed Kinemeter's chat into
// mids-capstone's session" (2026-10-13) -- opts.WorkingDir is Kinemeter's,
// the id's real owner is some other project's encoded dir.
func TestVerifyResumeOwnershipRefusesForeignSession(t *testing.T) {
	configDir := t.TempDir()
	kinemeter := t.TempDir()
	midsCapstone := t.TempDir()
	dropOwnershipTranscript(t, configDir, midsCapstone, foreignID)

	opts := ChatOpts{Project: "Kinemeter", WorkingDir: kinemeter, AgentHome: configDir, ResumeID: foreignID}
	note, cleared := verifyResumeOwnership(&opts)
	if note == "" {
		t.Fatal("foreign session must produce a user-facing notice")
	}
	if !strings.Contains(note, "different project") {
		t.Fatalf("notice must say WHY, got %q", note)
	}
	if cleared != foreignID {
		t.Fatalf("cleared id = %q, want %q", cleared, foreignID)
	}
	if opts.ResumeID != "" {
		t.Fatalf("opts.ResumeID must be cleared so it never reaches --resume, got %q", opts.ResumeID)
	}
}

// A session found NOWHERE is UNRESUMABLE, not foreign -- the guard must
// leave opts.ResumeID alone so the EXISTING "No conversation found" peek-
// reject + resumeFellBack fallback (which already has its own, differently
// worded notice) still runs. Duplicating that handling here would produce
// two conflicting notices for one dead pick.
func TestVerifyResumeOwnershipLeavesMissingSessionAlone(t *testing.T) {
	configDir := t.TempDir()
	repo := t.TempDir()

	opts := ChatOpts{Project: "mine", WorkingDir: repo, AgentHome: configDir, ResumeID: missingID}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" {
		t.Fatalf("missing session must not be handled here, got note=%q cleared=%q", note, cleared)
	}
	if opts.ResumeID != missingID {
		t.Fatalf("opts.ResumeID must stay set so claude's own rejection path runs, got %q", opts.ResumeID)
	}
}

// An empty ResumeID (the common @latest / fresh-chat case) is a no-op --
// nothing to check, nothing to clear.
func TestVerifyResumeOwnershipNoOpForEmptyResumeID(t *testing.T) {
	opts := ChatOpts{Project: "mine", WorkingDir: t.TempDir()}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" {
		t.Fatalf("empty ResumeID must no-op, got note=%q cleared=%q", note, cleared)
	}
}

// MUST-HANDLE edge case (coordinator, 2026-10-13): a session that lives only
// under one of the project's own REGISTERED WORKBENCH worktrees -- not the
// base project's own dir -- must still be ALLOWED, not refused as foreign.
// Uses a real git repo + a real `git worktree add -b agent/<x>` so
// workbench.Dirs' `git worktree list` has something real to find.
func TestVerifyResumeOwnershipAllowsWorkbenchSession(t *testing.T) {
	configDir := t.TempDir()
	// EvalSymlinks matches internal/workbench's own test pattern
	// (targetedFixture): on macOS t.TempDir() can live under a symlinked
	// /var -> /private/var, and `git worktree list` reports the RESOLVED
	// path, so comparing against the literal t.TempDir() string would
	// spuriously mismatch and the transcript would be written under a
	// different encoded dir than workbench.Dirs reports.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "base")

	workbenchDir := filepath.Join(root, "repo-claude-resumeguard")
	runGit(t, repo, "worktree", "add", workbenchDir, "-b", "agent/claude-resumeguard")

	const inWorkbench = "d0000000-0000-4000-8000-0000000000aa"
	dropOwnershipTranscript(t, configDir, workbenchDir, inWorkbench)

	// opts.WorkingDir is the BASE repo (not the workbench) -- the case where
	// a resume pick surfaced via the base project's pane names a session
	// that actually lives in one of its own workbenches.
	opts := ChatOpts{Project: "Commandem", WorkingDir: repo, AgentHome: configDir, ResumeID: inWorkbench}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" {
		t.Fatalf("a workbench-owned session must be ALLOWED, got note=%q cleared=%q", note, cleared)
	}
	if opts.ResumeID != inWorkbench {
		t.Fatalf("opts.ResumeID must stay set for a legitimately owned resume, got %q", opts.ResumeID)
	}
}

// CONTROL: a chat invocation that itself targets a workbench (opts.WorkingDir
// IS the workbench dir, the --workbench flag's routing) must still resume its
// own session -- the guard must not require the fan-out for the common case,
// only extend it.
func TestVerifyResumeOwnershipAllowsSessionOwnedByTheWorkbenchItself(t *testing.T) {
	configDir := t.TempDir()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "base")

	workbenchDir := filepath.Join(root, "repo-claude-resumeguard")
	runGit(t, repo, "worktree", "add", workbenchDir, "-b", "agent/claude-resumeguard")

	const inWorkbench = "d0000000-0000-4000-8000-0000000000bb"
	dropOwnershipTranscript(t, configDir, workbenchDir, inWorkbench)

	opts := ChatOpts{Project: "Commandem-claude-resumeguard", WorkingDir: workbenchDir, AgentHome: configDir, ResumeID: inWorkbench}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" {
		t.Fatalf("a workbench resuming its own session must be ALLOWED, got note=%q cleared=%q", note, cleared)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
