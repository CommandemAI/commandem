package missionstep

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --- hermetic temp-repo helpers, matching internal/pushaudit's pattern. ---

func landRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func newLandRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	landRunGit(t, dir, "init", "-q", "-b", "main")
	landRunGit(t, dir, "config", "user.email", "t@e.com")
	landRunGit(t, dir, "config", "user.name", "t")
	return dir
}

func landCommit(t *testing.T, dir, name, content, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	landRunGit(t, dir, "add", "-A")
	landRunGit(t, dir, "commit", "-q", "-m", msg)
	return strings.TrimSpace(landRunGit(t, dir, "rev-parse", "HEAD"))
}

func TestLandEvidenceSetFindsTrailerOnDefaultBranch(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "chore: unrelated")
	wantSHA := landCommit(t, dir, "b.txt", "2", "feat: do the thing\n\nbody text\n\nMission: m-aaaaaaaa")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if got := set["m-aaaaaaaa"]; got != wantSHA {
		t.Fatalf("got sha %q, want %q", got, wantSHA)
	}
	if _, ok := set["m-bbbbbbbb"]; ok {
		t.Fatalf("unrelated Mission ID should not appear")
	}
}

func TestLandEvidenceSetRecordsEarliestCommit(t *testing.T) {
	dir := newLandRepo(t)
	first := landCommit(t, dir, "a.txt", "1", "feat: first pass\n\nMission: m-cccccccc")
	landCommit(t, dir, "a.txt", "2", "feat: follow-up\n\nMission: m-cccccccc")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if got := set["m-cccccccc"]; got != first {
		t.Fatalf("got sha %q, want the EARLIEST commit %q", got, first)
	}
}

func TestLandEvidenceSetIgnoresNonTrailerMentions(t *testing.T) {
	dir := newLandRepo(t)
	// "Mission: m-dddddddd" appears mid-sentence, not on its own line -- must
	// not match (the convention is a dedicated trailer line).
	landCommit(t, dir, "a.txt", "1", "docs: mention Mission: m-dddddddd in prose")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if _, ok := set["m-dddddddd"]; ok {
		t.Fatalf("a mid-line mention must not count as a trailer")
	}
}

func TestLandEvidenceSetEmptyRepoNoCommits(t *testing.T) {
	dir := newLandRepo(t)
	// No commits at all: `git log main` errors ("unknown revision"). Honest
	// behavior is an error here (not a silent empty map) -- the caller
	// (DeriveAll) is the one that degrades this gracefully.
	if _, err := LandEvidenceSet(dir, "main"); err == nil {
		t.Fatalf("expected an error probing a branch with no commits")
	}
}

func TestLandEvidenceSingleMissionMatchesSet(t *testing.T) {
	dir := newLandRepo(t)
	sha := landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-eeeeeeee")

	landed, gotSHA, err := LandEvidence(dir, "m-eeeeeeee", "main")
	if err != nil {
		t.Fatalf("LandEvidence: %v", err)
	}
	if !landed || gotSHA != sha {
		t.Fatalf("got landed=%v sha=%q, want true/%q", landed, gotSHA, sha)
	}

	landed, _, err = LandEvidence(dir, "m-ffffffff", "main")
	if err != nil {
		t.Fatalf("LandEvidence: %v", err)
	}
	if landed {
		t.Fatalf("unrelated Mission ID should not be landed")
	}
}

func TestLandEvidenceSetDefaultsBranchWhenEmpty(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-11111111")

	set, err := LandEvidenceSet(dir, "") // "" -> DefaultBranch ("main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if _, ok := set["m-11111111"]; !ok {
		t.Fatalf("expected the default-branch probe to find the trailer")
	}
}

func TestLandEvidenceSetDoesNotCrossBranches(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "chore: base")
	landRunGit(t, dir, "checkout", "-q", "-b", "side")
	landCommit(t, dir, "b.txt", "2", "feat: side-only\n\nMission: m-22222222")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if _, ok := set["m-22222222"]; ok {
		t.Fatalf("a commit only on a side branch must not count as Land evidence on main")
	}
}
