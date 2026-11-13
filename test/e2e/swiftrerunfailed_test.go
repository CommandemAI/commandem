package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const swiftRerunFixtureLog = `Test Case '-[CommandemMenuBarTests.GoodTests testFine]' passed (0.001 seconds).
/x/Tests/CursorImportReviewTests.swift:715: error: -[CommandemMenuBarTests.CursorImportReviewTests testRetained] : XCTAssertFalse failed - fixture
/x/Tests/CursorImportReviewTests.swift:715: error: -[CommandemMenuBarTests.CursorImportReviewTests testRetained] : XCTAssertEqual failed
Test Case '-[CommandemMenuBarTests.CursorImportReviewTests testRetained]' failed (1.208 seconds).
Test Case '-[CommandemMenuBarTests.SidebarHoverCardControllerTests testOldOwner]' failed (0.4 seconds).
Test Case '-[CommandemMenuBarTests.SidebarHoverCardControllerTests testOther]' failed (0.4 seconds).
	 Executed 6906 tests, with 187 tests skipped and 3 failures (0 unexpected) in 954.816 (955.389) seconds
`

func runSwiftRerun(t *testing.T, args ...string) (string, int) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "swift-rerun-failed.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "COMMANDEM_SWIFT_RERUN_DRYRUN=1"}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v", err)
	}
	return string(out), code
}

// The rerun takes ONLY the classes that failed in the previous full run,
// once each, and names a filter for them. A log with nothing to rerun must
// not look like success.
func TestSwiftRerunFailedSelectsOnlyFailedClasses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := filepath.Join(dir, "full.log")
	writeF(t, log, swiftRerunFixtureLog)

	out, code := runSwiftRerun(t, log)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, want := range []string{"CursorImportReviewTests", "SidebarHoverCardControllerTests"} {
		if !strings.Contains(out, want) {
			t.Errorf("failed class %s missing from filter: %s", want, out)
		}
	}
	if strings.Contains(out, "GoodTests") {
		t.Errorf("a passing class must not be rerun: %s", out)
	}
	if n := strings.Count(out, "CursorImportReviewTests"); n != 1 {
		t.Errorf("class must appear once in the filter, appeared %d times: %s", n, out)
	}

	clean := filepath.Join(dir, "clean.log")
	writeF(t, clean, "Test Case '-[CommandemMenuBarTests.GoodTests testFine]' passed (0.001 seconds).\n")
	if out, code := runSwiftRerun(t, clean); code == 0 {
		t.Fatalf("a log with no failed class must not report success: %s", out)
	}
	if _, code := runSwiftRerun(t, filepath.Join(dir, "missing.log")); code == 0 {
		t.Fatal("a missing log must fail")
	}
}
