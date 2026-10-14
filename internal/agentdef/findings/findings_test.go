package findings

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseValid(t *testing.T) {
	data := []byte(`[
		{"file": "internal/foo/bar.go", "line": 42, "grade": "confirmed", "detail": "reproduced with go test"},
		{"file": "internal/foo/baz.go", "line": 7, "grade": "plausible", "detail": "looks wrong, could not reproduce"}
	]`)
	fs, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(fs) != 2 {
		t.Fatalf("got %d findings, want 2", len(fs))
	}
	if fs[0].File != "internal/foo/bar.go" || fs[0].Line != 42 || fs[0].Grade != GradeConfirmed {
		t.Fatalf("finding 0 = %+v", fs[0])
	}
}

// TestParseRejectsEachStructuralDefect mirrors the exact structural checks
// bug-hunter-auditor.toml's own gate check script runs (templates_test.go's
// TestBugHunterAuditorGateControls), so a malformed report is caught the
// same way whether it reaches the gate's shell script or this package.
func TestParseRejectsEachStructuralDefect(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"not an array", `{"file": "a.go", "line": 1, "grade": "confirmed", "detail": "x"}`},
		{"empty array", `[]`},
		{"missing file", `[{"line": 1, "grade": "confirmed", "detail": "x"}]`},
		{"empty file", `[{"file": "", "line": 1, "grade": "confirmed", "detail": "x"}]`},
		{"zero line", `[{"file": "a.go", "line": 0, "grade": "confirmed", "detail": "x"}]`},
		{"negative line", `[{"file": "a.go", "line": -3, "grade": "confirmed", "detail": "x"}]`},
		{"missing grade", `[{"file": "a.go", "line": 1, "detail": "x"}]`},
		{"invalid grade", `[{"file": "a.go", "line": 1, "grade": "certain", "detail": "x"}]`},
		{"missing detail", `[{"file": "a.go", "line": 1, "grade": "confirmed"}]`},
		{"empty detail", `[{"file": "a.go", "line": 1, "grade": "confirmed", "detail": ""}]`},
		{"not json", `not json at all`},
		{"unknown field", `[{"file": "a.go", "line": 1, "grade": "confirmed", "detail": "x", "confidence": 99}]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Parse([]byte(c.data)); err == nil {
				t.Fatalf("Parse(%q) succeeded, want a rejection", c.data)
			}
		})
	}
}

// buildTestRepo creates a real git repo at a temp dir with one committed
// file of a known line count, so ValidateAtHEAD reads HEAD through a real
// `git show`, nothing stubbed. Returns the repo dir and the committed
// file's relative path.
func buildTestRepo(t *testing.T) (dir, file string, lineCount int) {
	t.Helper()
	dir = t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")

	file = filepath.Join("internal", "foo", "bar.go")
	if err := os.MkdirAll(filepath.Join(dir, "internal", "foo"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 10 lines, ending in a trailing newline (the common case for a real
	// source file).
	content := strings.Repeat("line\n", 10)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "seed")
	return dir, filepath.ToSlash(file), 10
}

func TestValidateAtHEADAcceptsARealFileAndLine(t *testing.T) {
	dir, file, lineCount := buildTestRepo(t)
	fs := []Finding{
		{File: file, Line: 1, Grade: GradeConfirmed, Detail: "first line"},
		{File: file, Line: lineCount, Grade: GradeConfirmed, Detail: "last line"},
	}
	results, err := ValidateAtHEAD(context.Background(), dir, fs)
	if err != nil {
		t.Fatalf("ValidateAtHEAD: %v", err)
	}
	for i, r := range results {
		if !r.Valid {
			t.Fatalf("result %d invalid: %+v", i, r)
		}
	}
	if !AllValid(results) {
		t.Fatal("AllValid = false, want true")
	}
}

// TestValidateAtHEADRejectsANonexistentFile is the negative control for the
// "file" half of the check: a finding citing a file that was never
// committed (e.g. a line that was already deleted, or never existed) must
// be caught, not silently accepted.
//
// Red-before (done by hand, not left in the suite): short-circuiting the
// existence branch in ValidateAtHEAD (`if false && state.err != nil`) made
// this test FAIL -- it went on to report the file as merely "beyond 0
// lines" rather than missing, tripping the Reason assertion below -- then
// reverting the source made it PASS again. The sibling line-bound test
// stayed green throughout, confirming the two negative controls catch
// distinct regressions rather than one lucky assertion.
func TestValidateAtHEADRejectsANonexistentFile(t *testing.T) {
	dir, _, _ := buildTestRepo(t)
	fs := []Finding{
		{File: "internal/foo/does-not-exist.go", Line: 1, Grade: GradeConfirmed, Detail: "a hunch"},
	}
	results, err := ValidateAtHEAD(context.Background(), dir, fs)
	if err != nil {
		t.Fatalf("ValidateAtHEAD: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if results[0].Valid {
		t.Fatalf("result valid, want invalid: %+v", results[0])
	}
	if !strings.Contains(results[0].Reason, "does not exist at HEAD") {
		t.Fatalf("reason = %q, want it to name the missing file", results[0].Reason)
	}
	if AllValid(results) {
		t.Fatal("AllValid = true, want false (one invalid result)")
	}
}

// TestValidateAtHEADRejectsALineBeyondTheFile is the negative control for
// the "line" half: a finding citing a real file but a line number past its
// length at HEAD (e.g. a stale citation against an already-shortened file).
func TestValidateAtHEADRejectsALineBeyondTheFile(t *testing.T) {
	dir, file, lineCount := buildTestRepo(t)
	fs := []Finding{
		{File: file, Line: lineCount + 100, Grade: GradeConfirmed, Detail: "a hunch"},
	}
	results, err := ValidateAtHEAD(context.Background(), dir, fs)
	if err != nil {
		t.Fatalf("ValidateAtHEAD: %v", err)
	}
	if results[0].Valid {
		t.Fatalf("result valid, want invalid: %+v", results[0])
	}
	if !strings.Contains(results[0].Reason, "beyond") {
		t.Fatalf("reason = %q, want it to name the line as beyond the file", results[0].Reason)
	}
}

// TestValidateAtHEADIgnoresTheWorkingTree proves the check reads HEAD, not
// the working tree: an UNCOMMITTED edit that shrinks the file (so the cited
// line would be out of range in the working copy) must not flip a finding
// that is still valid at HEAD, and an uncommitted file that does not exist
// at HEAD must still be rejected even though it is present on disk.
func TestValidateAtHEADIgnoresTheWorkingTree(t *testing.T) {
	dir, file, lineCount := buildTestRepo(t)

	// Shrink the committed file in the working tree only (no commit): the
	// cited last-line finding would be out of range against the WORKING
	// TREE, but must still be valid against HEAD, which this check reads.
	if err := os.WriteFile(filepath.Join(dir, file), []byte("one line only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Add an uncommitted new file on disk; a finding citing it must still be
	// rejected, since it does not exist at HEAD.
	uncommitted := filepath.Join("internal", "foo", "new.go")
	if err := os.WriteFile(filepath.Join(dir, uncommitted), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := []Finding{
		{File: file, Line: lineCount, Grade: GradeConfirmed, Detail: "last line, still true at HEAD"},
		{File: filepath.ToSlash(uncommitted), Line: 1, Grade: GradeConfirmed, Detail: "a file that only exists uncommitted"},
	}
	results, err := ValidateAtHEAD(context.Background(), dir, fs)
	if err != nil {
		t.Fatalf("ValidateAtHEAD: %v", err)
	}
	if !results[0].Valid {
		t.Fatalf("result 0 (unaffected at HEAD) invalid: %+v", results[0])
	}
	if results[1].Valid {
		t.Fatalf("result 1 (uncommitted-only file) valid, want invalid: %+v", results[1])
	}
}

func TestValidateAtHEADRequiresAGitRepo(t *testing.T) {
	dir := t.TempDir() // no `git init`
	_, err := ValidateAtHEAD(context.Background(), dir, []Finding{{File: "a.go", Line: 1, Grade: GradeConfirmed, Detail: "x"}})
	if err == nil {
		t.Fatal("ValidateAtHEAD succeeded against a non-git directory, want an error")
	}
}
