package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The structured-review parser must tolerate the ways models actually wrap
// JSON (fences, prose) and refuse to fabricate on garbage -- the raw text is
// kept and flagged instead (the honesty contract of the review card).
func TestParseStructuredReviewTolerance(t *testing.T) {
	clean := `{"groups":[{"intent":"fix race","files":["a.go"],"summary":"locks the map"}],"contracts":["Store API"],"migrations":[],"risks":["touchy concurrency"]}`
	for name, in := range map[string]string{
		"clean":  clean,
		"fenced": "```json\n" + clean + "\n```",
		"prose":  "Here is the analysis you asked for:\n" + clean + "\nHope this helps!",
	} {
		sr, ok := parseStructuredReview(in)
		if !ok {
			t.Fatalf("%s: parse failed", name)
		}
		if len(sr.Groups) != 1 || sr.Groups[0].Intent != "fix race" {
			t.Errorf("%s: groups = %+v", name, sr.Groups)
		}
		if len(sr.Risks) != 1 || sr.Contracts[0] != "Store API" {
			t.Errorf("%s: sections = %+v", name, sr)
		}
	}
	if _, ok := parseStructuredReview("the model rambled with no JSON at all"); ok {
		t.Error("garbage parsed as structured output; must refuse, never fabricate")
	}
}

// The cache key is the spend-once identity: stable for an identical change
// set, different when EITHER the head moves or the uncommitted diff changes
// (a diff mutates under an unmoved HEAD, so sha alone would under-key).
func TestStructuredCacheKey(t *testing.T) {
	a := structuredCacheKey("sha1", "diff-a")
	if a != structuredCacheKey("sha1", "diff-a") {
		t.Error("identical change set must key identically")
	}
	if a == structuredCacheKey("sha2", "diff-a") {
		t.Error("a moved HEAD must re-key")
	}
	if a == structuredCacheKey("sha1", "diff-b") {
		t.Error("a changed diff under the same HEAD must re-key")
	}
	if len(a) != 16 || strings.ContainsAny(a, "/\\.") {
		t.Errorf("key %q must be a short, path-safe hex token", a)
	}
}

// TestGetRangeDiffForReviewNormalizesToThreeDot: a branch review must show the
// branch's changes since divergence (base...branch), not every commit that
// landed on base afterward. The helper normalizes "a..b" to "a...b" so a
// two-dot input from a caller still gets merge-base semantics.
func TestGetRangeDiffForReviewNormalizesToThreeDot(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=x", "GIT_AUTHOR_EMAIL=x@x", "GIT_AUTHOR_DATE=2026-01-01T00:00:00",
			"GIT_COMMITTER_NAME=x", "GIT_COMMITTER_EMAIL=x@x", "GIT_COMMITTER_DATE=2026-01-01T00:00:00")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "base")
	// diverge: a branch adds a func...
	run("checkout", "-q", "-b", "feature")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "feature work")
	// ...while base moves on with UNRELATED work.
	run("checkout", "-q", "master")
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("package a\nvar X = 1\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "base work")

	// Two-dot input, normalized to three-dot: must show ONLY the feature's
	// change (func F), never base's later b.go.
	got := getRangeDiffForReview(dir, "master..feature")
	if !strings.Contains(got, "func F") {
		t.Errorf("range diff missing the branch's own change:\n%s", got)
	}
	if strings.Contains(got, "b.go") || strings.Contains(got, "var X") {
		t.Errorf("range diff leaked base's later commit (two-dot semantics):\n%s", got)
	}
}

// TestGetRangeDiffForReviewEmptyForSameRef: an empty range yields an empty
// diff, which the handler reports as "no changes in range" rather than
// fabricating a review.
func TestGetRangeDiffForReviewEmptyForSameRef(t *testing.T) {
	dir := t.TempDir()
	c := exec.Command("git", "-C", dir, "init", "-q")
	c.Run()
	exec.Command("git", "-C", dir, "commit", "--allow-empty", "-qm", "x",
		"-c", "user.email=x@x", "-c", "user.name=x").Run()
	if d := getRangeDiffForReview(dir, "HEAD..HEAD"); strings.TrimSpace(d) != "" {
		t.Errorf("same-ref range should be empty, got: %q", d)
	}
}
