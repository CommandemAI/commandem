package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
)

func TestGeneratedBriefSyncIsNotCapturedAsLesson(t *testing.T) {
	for _, subject := range []string{
		"docs(brief): sync current mission history",
		"  DOCS(BRIEF): SYNC managed guides  ",
	} {
		if !isGeneratedBriefSync(subject) {
			t.Errorf("isGeneratedBriefSync(%q) = false, want true", subject)
		}
	}
	if isGeneratedBriefSync("docs(brief): explain the managed contract") {
		t.Error("ordinary brief documentation must remain eligible for capture")
	}
}

// TestCaptureCommitLessonSkipsBriefOnlyCommits pins the fix for the
// self-referential "brief keeps reporting the 3 managed files changed right
// after an apply" instability: committing the result of `brief --apply`
// under the project's OWN Commit-conventions scope for CLAUDE.md ("claude",
// e.g. "docs(claude): resync the managed directive block ...") is not
// matched by isGeneratedBriefSync's narrower "docs(brief): sync " prefix, so
// it was captured as a new memory lesson. The next brief compose picks that
// freshest lesson up as the top-1 "Lessons from your own history" entry,
// changing the composed CLAUDE.md/AGENTS.md/GEMINI.md content again -- so
// `brief` (dry-run) reports the managed block changed on the very next
// invocation, even though no standing directive actually changed. A commit
// that touches ONLY the brief's own managed target files IS a directive
// sync regardless of its subject wording; that file-set signal must gate
// capture independent of the message prefix.
func TestCaptureCommitLessonSkipsBriefOnlyCommits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := initPostCommitFixtureRepo(t)
	sha := commitFile(t, dir, "CLAUDE.md", "# project\n\nstanding directives\n",
		"docs(claude): resync the managed directive block under the Commandem name")

	seen := map[string]bool{}
	if err := captureCommitLesson(dir, "briefloop-proj", sha, seen); err != nil {
		t.Fatalf("capture: %v", err)
	}
	all, err := memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all); n != 0 {
		t.Fatalf("after a CLAUDE.md-only directive-sync commit (non-\"docs(brief): sync \" subject): "+
			"%d memory entries, want 0 (must not re-seed the self-referential loop)", n)
	}

	// A commit that touches CLAUDE.md ALONGSIDE real source changes is NOT a
	// pure directive sync and must remain eligible for capture.
	sha2 := commitFile(t, dir, "CLAUDE.md", "# project\n\nstanding directives v2\n",
		"docs(claude): mention the new verb")
	if err := os.WriteFile(filepath.Join(dir, "real_change.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "--amend", "-q", "-m", "feat: add a verb and document it"); err != nil {
		t.Fatal(err)
	}
	sha2 = strings.TrimSpace(mustRunGit(t, dir, "rev-parse", "HEAD"))
	if err := captureCommitLesson(dir, "briefloop-proj", sha2, seen); err != nil {
		t.Fatalf("capture mixed commit: %v", err)
	}
	all, err = memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all); n != 1 {
		t.Fatalf("after a mixed CLAUDE.md+source commit: %d memory entries, want 1 (must still be captured)", n)
	}
}

// initPostCommitFixtureRepo creates a throwaway git repo with one commit
// (a Go file, so later commits have a parent to diff against).
func initPostCommitFixtureRepo(t *testing.T) string {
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
	if err := os.MkdirAll(filepath.Join(dir, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "-q", "-m", "base"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func commitFile(t *testing.T, dir, rel, content, subject string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "-q", "-m", subject); err != nil {
		t.Fatal(err)
	}
	sha, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(sha)
}

// TestCommitsToCaptureDefaultsToHead pins the plain-commit case (no
// COMMANDEM_HOOK_RANGE): capture considers only HEAD, as before this change.
func TestCommitsToCaptureDefaultsToHead(t *testing.T) {
	dir := initPostCommitFixtureRepo(t)
	got := commitsToCapture(dir)
	if len(got) != 1 || got[0] != "HEAD" {
		t.Fatalf("commitsToCapture() = %v, want [HEAD]", got)
	}
}

// TestCommitsToCaptureRange pins the fix for "a 5-commit land records one":
// under COMMANDEM_HOOK_RANGE (what post-merge sets after `commandem
// workbench land`'s fast-forward), capture must walk every commit in the
// range, oldest first -- not just the merge's own HEAD.
func TestCommitsToCaptureRange(t *testing.T) {
	dir := initPostCommitFixtureRepo(t)
	base := strings.TrimSpace(mustRunGit(t, dir, "rev-parse", "HEAD"))
	sha1 := commitFile(t, dir, "a.txt", "a\n", "commit a")
	sha2 := commitFile(t, dir, "b.txt", "b\n", "commit b")

	t.Setenv("COMMANDEM_HOOK_RANGE", base+"..HEAD")
	got := commitsToCapture(dir)
	if len(got) != 2 || got[0] != sha1 || got[1] != sha2 {
		t.Fatalf("commitsToCapture() = %v, want [%s %s] (oldest first)", got, sha1, sha2)
	}
}

func mustRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// TestGitPatchIDStableAcrossRewrittenMetadata pins the primitive the dedup
// fix depends on: git patch-id hashes the diff, not the commit, so amending
// only the message (exactly what a rebase replay does to an unconflicted
// commit -- same tree, new SHA, new parent) must not change it.
func TestGitPatchIDStableAcrossRewrittenMetadata(t *testing.T) {
	dir := initPostCommitFixtureRepo(t)
	sha1 := commitFile(t, dir, "a.txt", "a\n", "original subject")
	id1, err := gitPatchID(dir, sha1)
	if err != nil || id1 == "" {
		t.Fatalf("gitPatchID(sha1) = %q, %v", id1, err)
	}

	if _, err := runGit(dir, "commit", "--amend", "-q", "-m", "landed subject"); err != nil {
		t.Fatal(err)
	}
	sha2 := strings.TrimSpace(mustRunGit(t, dir, "rev-parse", "HEAD"))
	if sha2 == sha1 {
		t.Fatal("amend should have produced a new sha")
	}
	id2, err := gitPatchID(dir, sha2)
	if err != nil || id2 == "" {
		t.Fatalf("gitPatchID(sha2) = %q, %v", id2, err)
	}
	if id1 != id2 {
		t.Fatalf("patch-id changed across a metadata-only rewrite: %s != %s", id1, id2)
	}
}

// TestCaptureCommitLessonDedupesByPatchID pins the end-to-end fix: a commit
// captured once in a workbench, then replayed onto main at land time under a
// new SHA (simulated here with --amend, same mechanism as the patch-id test
// above), must not produce a second memory entry.
func TestCaptureCommitLessonDedupesByPatchID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := initPostCommitFixtureRepo(t)
	sha1 := commitFile(t, dir, "a.txt", "a\n", "workbench commit subject")

	seen := map[string]bool{}
	if err := captureCommitLesson(dir, "hookfix-proj", sha1, seen); err != nil {
		t.Fatalf("first capture: %v", err)
	}
	all, err := memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all); n != 1 {
		t.Fatalf("after first capture: %d memory entries, want 1", n)
	}

	if _, err := runGit(dir, "commit", "--amend", "-q", "-m", "landed commit subject"); err != nil {
		t.Fatal(err)
	}
	sha2 := strings.TrimSpace(mustRunGit(t, dir, "rev-parse", "HEAD"))
	if sha2 == sha1 {
		t.Fatal("amend should have produced a new sha")
	}

	// A fresh capture call (as post-merge's land-range pass would make) with
	// its OWN freshly-loaded seen set, exactly like capturedPatchIDs(project)
	// would build it from memory.jsonl.
	seen2 := capturedPatchIDs("hookfix-proj")
	if len(seen2) != 1 {
		t.Fatalf("capturedPatchIDs = %v, want exactly 1 tag carried over from the first capture", seen2)
	}
	if err := captureCommitLesson(dir, "hookfix-proj", sha2, seen2); err != nil {
		t.Fatalf("second capture (same patch, new sha): %v", err)
	}
	all, err = memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all); n != 1 {
		t.Fatalf("after re-capturing the same patch under a new sha: %d memory entries, want 1 (deduped)", n)
	}
	if all[0].Source != "commit:"+sha1[:7] && !strings.HasPrefix(all[0].Source, "commit:") {
		t.Fatalf("unexpected surviving entry source: %s", all[0].Source)
	}

	// A genuinely DIFFERENT change must still be captured -- dedup must not
	// over-match.
	sha3 := commitFile(t, dir, "b.txt", "different change\n", "unrelated commit")
	if err := captureCommitLesson(dir, "hookfix-proj", sha3, seen2); err != nil {
		t.Fatalf("third capture (different patch): %v", err)
	}
	all, err = memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all); n != 2 {
		t.Fatalf("after capturing an unrelated change: %d memory entries, want 2", n)
	}
}
