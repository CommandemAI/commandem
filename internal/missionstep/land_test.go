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

// --- real-world trailer forms (2026-10-21 coordinator real-output review):
// a repo-wide survey of this project's own history found several Mission:
// trailer shapes a strict single-exact-id-per-line regex silently dropped.
// extractMissionIDs/scanLand must accept all of them.

// TestExtractMissionIDsCodexSemicolonTaskSuffix is the exact form found in
// a real commit (17802bb5): "Mission: m-cbf4e861; task: t-af239b39" -- the
// Codex dispatch convention appends a `; task: ...` fragment on the same
// line. The id must still be found.
func TestExtractMissionIDsCodexSemicolonTaskSuffix(t *testing.T) {
	dir := newLandRepo(t)
	sha := landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-cbf4e861; task: t-af239b39")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if got := set["m-cbf4e861"]; got != sha {
		t.Fatalf("got sha %q, want %q -- the id must be found despite the trailing '; task: ...' fragment", got, sha)
	}
}

// TestExtractMissionIDsOrdinalWithParentheticalID is the exact form found
// in a real commit: "Mission: 772 (m-7aaf3a41)" -- a legacy ordinal
// immediately followed by the durable id in parens. The id must be found
// (the ordinal itself is not resolved -- see scanLand's doc comment).
func TestExtractMissionIDsOrdinalWithParentheticalID(t *testing.T) {
	dir := newLandRepo(t)
	sha := landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: 772 (m-7aaf3a41)")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if got := set["m-7aaf3a41"]; got != sha {
		t.Fatalf("got sha %q, want %q", got, sha)
	}
}

// TestExtractMissionIDsFreeTextSuffix: an id followed by unstructured
// prose on the same line (not a `;`/`,` separated fragment at all).
func TestExtractMissionIDsFreeTextSuffix(t *testing.T) {
	dir := newLandRepo(t)
	sha := landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-a83c107e (comment added via the claude-flakyperf workbench session)")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	if got := set["m-a83c107e"]; got != sha {
		t.Fatalf("got sha %q, want %q", got, sha)
	}
}

// TestExtractMissionIDsMultipleOnOneLine: `,`/`;`/whitespace-separated
// multi-id lines all yield every id present.
func TestExtractMissionIDsMultipleOnOneLine(t *testing.T) {
	dir := newLandRepo(t)
	sha := landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-11111111, m-22222222; m-33333333")

	set, err := LandEvidenceSet(dir, "main")
	if err != nil {
		t.Fatalf("LandEvidenceSet: %v", err)
	}
	for _, id := range []string{"m-11111111", "m-22222222", "m-33333333"} {
		if got := set[id]; got != sha {
			t.Fatalf("id %s: got sha %q, want %q", id, got, sha)
		}
	}
}

// TestExtractMissionIDsBareOrdinalYieldsNoIDs: "Mission: 697" (by far the
// dominant historical form on this repo -- 624 of 808 trailer commits)
// must yield NO ids -- scanLand deliberately does not resolve ordinals
// (see its doc comment on why that mapping is not safe), so such a commit
// contributes no Land entry and does not count toward EarliestTrailerAt.
func TestExtractMissionIDsBareOrdinalYieldsNoIDs(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: 697")
	landCommit(t, dir, "b.txt", "2", "feat: y\n\nMission: 415, 801")

	scan, err := scanLand(dir, "main")
	if err != nil {
		t.Fatalf("scanLand: %v", err)
	}
	if len(scan.Land) != 0 {
		t.Fatalf("expected zero Land entries from ordinal-only trailers, got %+v", scan.Land)
	}
	if !scan.EarliestTrailerAt.IsZero() {
		t.Fatalf("expected a zero EarliestTrailerAt (no commit carried a durable id), got %v", scan.EarliestTrailerAt)
	}
}

// TestScanLandEarliestTrailerAtIgnoresOrdinalOnlyCommits: an ordinal-only
// commit BEFORE the first real id-bearing commit must not be mistaken for
// the cutoff.
func TestScanLandEarliestTrailerAtIgnoresOrdinalOnlyCommits(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: old style\n\nMission: 42")
	landCommit(t, dir, "b.txt", "2", "feat: new style\n\nMission: m-44444444")

	scan, err := scanLand(dir, "main")
	if err != nil {
		t.Fatalf("scanLand: %v", err)
	}
	if scan.EarliestTrailerAt.IsZero() {
		t.Fatalf("expected a non-zero EarliestTrailerAt from the id-bearing commit")
	}
	if _, ok := scan.Land["42"]; ok {
		t.Fatalf("the ordinal must never appear as a Land key")
	}
}
