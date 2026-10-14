package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/blastradius"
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
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "base")
	// diverge: a branch adds a func...
	run("checkout", "-q", "-b", "feature")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "feature work")
	// ...while base moves on with UNRELATED work.
	run("checkout", "-q", "main")
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("package a\nvar X = 1\n"), 0o644)
	run("add", "-A")
	run("commit", "-qm", "base work")

	// Two-dot input, normalized to three-dot: must show ONLY the feature's
	// change (func F), never base's later b.go.
	got := getRangeDiffForReview(dir, "main..feature")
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

// fakeStructuredProvider implements llm.StructuredProvider: it proves
// queryForStructuredReview prefers QueryStructured over Query when the
// resolved provider offers it (Mission 560).
type fakeStructuredProvider struct {
	structuredOut    string
	structuredErr    error
	structuredCalled bool
	queryCalled      bool
}

func (f *fakeStructuredProvider) Name() string                  { return "fake-structured" }
func (f *fakeStructuredProvider) Available() bool               { return true }
func (f *fakeStructuredProvider) CostPerMillionTokens() float64 { return 0 }
func (f *fakeStructuredProvider) Query(prompt string, maxTokens int) (string, error) {
	f.queryCalled = true
	return "", errors.New("Query should not be called when QueryStructured is available")
}
func (f *fakeStructuredProvider) QueryStructured(prompt string, schema map[string]any, maxTokens int) (string, error) {
	f.structuredCalled = true
	return f.structuredOut, f.structuredErr
}

func TestReviewStructuredUsesStructuredOutputWhenAvailable(t *testing.T) {
	f := &fakeStructuredProvider{structuredOut: `{"groups":[],"contracts":[],"migrations":[],"risks":[]}`}
	out, err := queryForStructuredReview(f, "prompt", 1600)
	if err != nil {
		t.Fatal(err)
	}
	if !f.structuredCalled || f.queryCalled {
		t.Fatalf("expected QueryStructured only: structuredCalled=%v queryCalled=%v", f.structuredCalled, f.queryCalled)
	}
	if out != f.structuredOut {
		t.Fatalf("got %q", out)
	}
	if _, ok := parseStructuredReview(out); !ok {
		t.Fatalf("expected parseStructuredReview to accept structured output")
	}
}

// fakePlainProvider implements only llm.Provider (no QueryStructured), so
// llm.AsStructuredProvider must return ok=false on it and
// queryForStructuredReview must fall back to Query unchanged.
type fakePlainProvider struct {
	out    string
	err    error
	called bool
}

func (f *fakePlainProvider) Name() string                  { return "fake-plain" }
func (f *fakePlainProvider) Available() bool               { return true }
func (f *fakePlainProvider) CostPerMillionTokens() float64 { return 0 }
func (f *fakePlainProvider) Query(prompt string, maxTokens int) (string, error) {
	f.called = true
	return f.out, f.err
}

func TestReviewStructuredFallsBackWithoutRegression(t *testing.T) {
	f := &fakePlainProvider{out: "```json\n{\"groups\":[],\"contracts\":[],\"migrations\":[],\"risks\":[]}\n```"}
	out, err := queryForStructuredReview(f, "prompt", 1600)
	if err != nil {
		t.Fatal(err)
	}
	if !f.called {
		t.Fatal("expected Query to be called (fallback path)")
	}
	if out != f.out {
		t.Fatal("fallback output must be byte-for-byte unchanged from provider.Query")
	}
	if _, ok := parseStructuredReview(out); !ok {
		t.Fatal("expected the existing tolerant bracket-scan parse to still handle fenced JSON unchanged")
	}
}

// TestAttachCallersMatchesGroupFiles: blast-radius callers (mission 631) fold
// onto the intent group whose files match by exact path OR path-segment
// suffix, deduped, and leave a non-matching group's Callers absent (never an
// empty array -- the omitempty "not computed" vs "provably zero" distinction).
func TestAttachCallersMatchesGroupFiles(t *testing.T) {
	byFile := map[string][]blastradius.Reference{
		"internal/foo/bar.go": {
			{File: "cmd/commandem/x.go", Line: "10"},
			{File: "cmd/commandem/x.go", Line: "10"}, // duplicate -> deduped
			{File: "internal/baz/y.go", Line: "3"},
		},
	}
	groups := []IntentGroup{
		{Intent: "exact", Files: []string{"internal/foo/bar.go"}},
		{Intent: "suffix", Files: []string{"bar.go"}}, // suffix match on key
		{Intent: "unrelated", Files: []string{"internal/other/z.go"}},
		{Intent: "nofiles"},
	}
	got := attachCallers(groups, byFile)

	if n := len(got[0].Callers); n != 2 {
		t.Errorf("exact group: want 2 deduped callers, got %d: %+v", n, got[0].Callers)
	}
	if len(got[1].Callers) != 2 {
		t.Errorf("suffix group: want 2 callers via suffix match, got %+v", got[1].Callers)
	}
	if got[2].Callers != nil {
		t.Errorf("unrelated group must have NO callers (absent, not empty), got %+v", got[2].Callers)
	}
	if got[3].Callers != nil {
		t.Errorf("file-less group must have NO callers, got %+v", got[3].Callers)
	}
}

func TestAttachCallersNilMapIsNoop(t *testing.T) {
	groups := []IntentGroup{{Intent: "x", Files: []string{"a.go"}}}
	got := attachCallers(groups, nil)
	if got[0].Callers != nil {
		t.Errorf("nil caller map must leave groups untouched, got %+v", got[0].Callers)
	}
}

// TestBuildCallerNote: empty in yields no prompt injection; a populated map
// yields the honest static-only disclaimer plus the referenced files.
func TestBuildCallerNote(t *testing.T) {
	if got := buildCallerNote(nil); got != "" {
		t.Errorf("empty caller map must produce no note, got %q", got)
	}
	note := buildCallerNote(map[string][]blastradius.Reference{
		"internal/foo/bar.go": {{File: "cmd/x.go", Line: "9"}},
	})
	if !strings.Contains(note, "STATIC/LEXICAL") {
		t.Errorf("note must carry the floor-not-ceiling disclaimer: %q", note)
	}
	if !strings.Contains(note, "internal/foo/bar.go") || !strings.Contains(note, "cmd/x.go:9") {
		t.Errorf("note must name the changed file and its caller: %q", note)
	}
}
