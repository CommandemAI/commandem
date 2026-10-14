package silentfail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lineOf locates the 1-based source line containing substr, so assertions
// below pin behavior to fixture content rather than brittle literal line
// numbers.
func lineOf(t *testing.T, src, substr string) int {
	t.Helper()
	idx := strings.Index(src, substr)
	if idx < 0 {
		t.Fatalf("fixture missing %q", substr)
	}
	return strings.Count(src[:idx], "\n") + 1
}

func candidateAt(cands []Candidate, line int) *Candidate {
	for i := range cands {
		if cands[i].Line == line {
			return &cands[i]
		}
	}
	return nil
}

// TestScanGoSourceFlagsSwallowedErrorNotHandled is the Mission-842
// acceptance test: a bare `_ = err` discard must be flagged, and an
// ordinary `if err != nil { return err }` next to it must NOT be --
// the deterministic pre-pass distinguishes a silent failure from a
// handled one by construction, not by vibes.
func TestScanGoSourceFlagsSwallowedErrorNotHandled(t *testing.T) {
	src := `package demo

func doWork() error {
	_, err := risky()
	_ = err
	return nil
}

func doOtherWork() error {
	_, err := risky()
	if err != nil {
		return err
	}
	return nil
}

func risky() (int, error) { return 0, nil }
`
	swallowedLine := lineOf(t, src, "_ = err")
	handledLine := lineOf(t, src, "if err != nil {\n\t\treturn err")

	cands, err := ScanGoSource("demo.go", []byte(src), nil)
	if err != nil {
		t.Fatalf("ScanGoSource: %v", err)
	}

	if c := candidateAt(cands, swallowedLine); c == nil || c.Pattern != "swallowed_error" {
		t.Errorf("swallowed `_ = err` at line %d not flagged: %+v", swallowedLine, cands)
	}
	if c := candidateAt(cands, handledLine); c != nil {
		t.Errorf("handled `if err != nil { return err }` at line %d wrongly flagged: %+v", handledLine, c)
	}
}

// TestScanGoSourceFlagsEmptyCatchNotLoggedCatch is Mission 842's second
// labelled fixture: an empty `if err != nil {}` body is CRITICAL; a
// catch that logs and returns the error is not flagged at all.
func TestScanGoSourceFlagsEmptyCatchNotLoggedCatch(t *testing.T) {
	src := `package demo

import "fmt"

func a() error {
	_, err := risky()
	if err != nil {
	}
	return nil
}

func b() error {
	_, err := risky()
	if err != nil {
		fmt.Println("risky failed:", err)
		return err
	}
	return nil
}

func risky() (int, error) { return 0, nil }
`
	emptyCatchLine := lineOf(t, src, "if err != nil {\n\t}")
	loggedCatchLine := lineOf(t, src, "if err != nil {\n\t\tfmt.Println")

	cands, err := ScanGoSource("demo.go", []byte(src), nil)
	if err != nil {
		t.Fatalf("ScanGoSource: %v", err)
	}

	c := candidateAt(cands, emptyCatchLine)
	if c == nil {
		t.Fatalf("empty catch at line %d not flagged: %+v", emptyCatchLine, cands)
	}
	if c.Pattern != "empty_catch" || c.Severity != SeverityCritical {
		t.Errorf("empty catch = %+v, want pattern=empty_catch severity=CRITICAL", c)
	}
	if c := candidateAt(cands, loggedCatchLine); c != nil {
		t.Errorf("logged, handled catch at line %d wrongly flagged: %+v", loggedCatchLine, c)
	}
}

func TestScanGoSourceFlagsFallbackMockComment(t *testing.T) {
	src := `package demo

func defaultName() string {
	return "anonymous" // fallback mock value until the real lookup lands
}
`
	line := lineOf(t, src, "// fallback mock value")
	cands, err := ScanGoSource("demo.go", []byte(src), nil)
	if err != nil {
		t.Fatalf("ScanGoSource: %v", err)
	}
	c := candidateAt(cands, line)
	if c == nil || c.Pattern != "fallback_mock" || c.Severity != SeverityMedium {
		t.Errorf("fallback/mock comment not flagged correctly: %+v (all: %+v)", c, cands)
	}
}

func TestScanGoSourceSkipsUnparseableFile(t *testing.T) {
	if _, err := ScanGoSource("broken.go", []byte("not valid go {{{"), nil); err == nil {
		t.Error("an unparseable file must return an error, never fabricate candidates")
	}
}

func TestChangedLinesParsesAddedLines(t *testing.T) {
	diff := `diff --git a/demo.go b/demo.go
index 1111111..2222222 100644
--- a/demo.go
+++ b/demo.go
@@ -1,4 +1,6 @@
 package demo

 func doWork() error {
+	_, err := risky()
+	_ = err
 	return nil
 }
`
	changed := ChangedLines(diff)
	lines, ok := changed["demo.go"]
	if !ok {
		t.Fatalf("ChangedLines missing demo.go: %+v", changed)
	}
	// The hunk's new side starts at line 1; the two added lines land at 4
	// and 5 (after "package demo", blank, "func doWork() error {").
	if !lines[4] || !lines[5] {
		t.Errorf("changed lines = %v, want {4,5} set", lines)
	}
	if lines[1] || lines[6] {
		t.Errorf("unrelated lines must not be marked changed: %v", lines)
	}
}

// TestScanDiffNarrowsToChangedLines proves the diff-scoping actually
// matters: a file with a PRE-EXISTING swallowed error (untouched by the
// diff) and a NEWLY added one must report only the new one -- the lens
// should react to what this change introduced, not every historical
// instance in the file.
func TestScanDiffNarrowsToChangedLines(t *testing.T) {
	dir := t.TempDir()
	// Line numbers below are pinned to this exact literal (verified against
	// the hand-written diff hunk that follows): 1 package, 2 blank,
	// 3-7 old(), 8 blank, 9-13 new_(), 14 blank, 15 risky().
	finalSrc := `package demo

func old() error {
	_, err := risky()
	_ = err // pre-existing, not part of this diff
	return nil
}

func new_() error {
	_, err := risky()
	_ = err
	return nil
}

func risky() (int, error) { return 0, nil }
`
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(finalSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	oldLine := lineOf(t, finalSrc, "_ = err // pre-existing")
	newLine := lineOf(t, finalSrc, "_ = err\n\treturn nil\n}\n\nfunc risky")
	if oldLine != 5 || newLine != 11 {
		t.Fatalf("fixture drifted: oldLine=%d newLine=%d (want 5, 11)", oldLine, newLine)
	}

	// Hand-written hunk: the diff added lines 8-14 (blank, func new_()'s
	// five lines, trailing blank) after old()'s closing brace at line 7.
	diff := `diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -7,0 +8,7 @@
+
+func new_() error {
+	_, err := risky()
+	_ = err
+	return nil
+}
+
`
	cands := ScanDiff(dir, diff)
	if candidateAt(cands, oldLine) != nil {
		t.Errorf("pre-existing (untouched) swallowed error must not be reported: %+v", cands)
	}
	found := false
	for _, c := range cands {
		if c.Line == newLine {
			found = true
		}
	}
	if !found {
		t.Errorf("newly added swallowed error at line %d not reported: %+v", newLine, cands)
	}
}

func TestLensPromptIncludesCandidatesAndTaxonomy(t *testing.T) {
	cands := []Candidate{{File: "a.go", Line: 10, Pattern: "swallowed_error", Severity: SeverityHigh, Snippet: "_ = err"}}
	p := LensPrompt("diff content here", cands)
	for _, want := range []string{"CRITICAL", "HIGH", "MEDIUM", "SILENT FAILURE", "a.go:10", "swallowed_error", "diff content here"} {
		if !strings.Contains(p, want) {
			t.Errorf("lens prompt missing %q:\n%s", want, p)
		}
	}
}

func TestLensPromptWithNoCandidatesOmitsVerifySection(t *testing.T) {
	p := LensPrompt("diff", nil)
	if strings.Contains(p, "mechanically-certain candidates") {
		t.Errorf("prompt should not reference the pre-pass when there are no candidates:\n%s", p)
	}
}
