package worktree

import (
	"errors"
	"testing"

	"github.com/CommandemAI/commandem/internal/runcapture"
)

func TestCaptureAdmissionRefusesWithoutSandboxBeforeAnyWork(t *testing.T) {
	old := sandboxAvailable
	sandboxAvailable = func() bool { return false }
	defer func() { sandboxAvailable = old }()
	t.Setenv("COMMANDEM_UNCONFINED_CAPTURE", "")
	repo := initRepo(t)
	if w, err := CreateForRun(repo, "adm", "1"); !errors.Is(err, runcapture.ErrCannotConfine) || w != nil {
		t.Fatalf("CreateForRun without a sandbox = (%v, %v), want ErrCannotConfine and no worktree", w, err)
	}
	if branchExists(repo, "polaris/adm-1") {
		t.Fatal("a branch was created before admission refused")
	}
	// The owner opt-in admits it; an unattended agent run never gets the opt-in.
	t.Setenv("COMMANDEM_UNCONFINED_CAPTURE", "1")
	if err := CaptureAdmission(); err != nil {
		t.Fatalf("opt-in should admit: %v", err)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if err := CaptureAdmission(); !errors.Is(err, runcapture.ErrCannotConfine) {
		t.Fatalf("opt-in inside an agent run must be refused, got %v", err)
	}
}

func TestResumeAtRefusesAnAnchorThatIsNotTheRecordedRepository(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "anch", "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("x"); err != nil && !errors.Is(err, runcapture.ErrCannotConfine) {
		t.Fatal(err)
	}
	branch := w.Branch
	good, ok := RecordedAnchor(branch)
	if !ok {
		t.Fatal("no anchor recorded at create")
	}
	_ = w.Remove()
	bad := good
	bad.Ino++ // a different directory now sits at the recorded path
	if _, err := ResumeAt(repo, branch, "", bad); !errors.Is(err, ErrTampered) {
		t.Fatalf("resume with a wrong inode = %v, want ErrTampered", err)
	}
	r, err := ResumeAt(repo, branch, "", good)
	if err != nil {
		t.Fatalf("resume with the recorded anchor: %v", err)
	}
	_ = r.Remove()
}
