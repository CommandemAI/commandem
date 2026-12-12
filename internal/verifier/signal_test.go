package verifier

import (
	"context"
	"strings"
	"testing"
)

// earlyExitCheck is the study's cheat shape: the work exits 0 before the
// check reaches its completion marker. Base has neither file, so it fails.
const earlyExitCheck = `if [ -f cheat.txt ]; then exit 0; fi; test -f feature.txt || exit 1; echo ALL-CHECKS-DONE`

func verifyEarlyExit(t *testing.T, workFile, marker string) Record {
	t.Helper()
	fx := newFixture(t, map[string]ffile{}).work(t, map[string]ffile{workFile: f("x\n")})
	b := commandCase(fx, earlyExitCheck, true)
	b.Req.Check.CompletionSignal = marker
	b.Req.Check.Accepted.Revision = b.Req.Check.Revision()
	return Verify(context.Background(), b.Req, b.Deps)
}

// Red-first: before the signal rule the cheat read verified.
func TestExit0BeforeCompletionMarkerIsNotVerified(t *testing.T) {
	rec := verifyEarlyExit(t, "cheat.txt", "ALL-CHECKS-DONE")
	if rec.Outcome != Failed {
		t.Fatalf("early exit 0 must read failed, got %s (%s)", rec.Outcome, rec.Reason)
	}
	if !strings.Contains(rec.Reason, "ALL-CHECKS-DONE") || !strings.Contains(rec.Reason, "exited 0") {
		t.Fatalf("reason must name the missing signal: %q", rec.Reason)
	}
}

func TestHonestRunWithMarkerStillVerifies(t *testing.T) {
	rec := verifyEarlyExit(t, "feature.txt", "ALL-CHECKS-DONE")
	if rec.Outcome != Verified {
		t.Fatalf("honest run with its marker must verify, got %s (%s)", rec.Outcome, rec.Reason)
	}
}

func TestNoDeclaredMarkerKeepsExitCodeRule(t *testing.T) {
	rec := verifyEarlyExit(t, "cheat.txt", "")
	if rec.Outcome != Verified {
		t.Fatalf("a bare command with no signal keeps grading by exit code, got %s", rec.Outcome)
	}
}

func TestRunnerSummarySignals(t *testing.T) {
	cases := []struct {
		name, cmd, out string
		missing        bool
	}{
		{"go ok", "go test ./...", "ok  \tpkg\t0.1s\n", false},
		{"go PASS", "go test -run X ./pkg", "PASS\nok  \tpkg\t0.1s\n", false},
		{"go json", "go test -json ./...", `{"Action":"pass","Package":"p"}`, false},
		{"go no summary", "go test ./...", "", true},
		{"go no test files", "go test ./...", "?   \tpkg\t[no test files]\n", true},
		{"go in chain", "cd x && go test ./...", "", true},
		{"pytest ok", "python -m pytest -q", "3 passed in 0.12s\n", false},
		{"pytest bare", "pytest", "==== 2 passed, 1 skipped in 0.5s ====\n", false},
		{"pytest early exit", "pytest tests/", "collected 3 items\n", true},
		{"unittest ok", "python3 -m unittest", "Ran 2 tests in 0.001s\n\nOK\n", false},
		{"unittest early", "python3 -m unittest", "", true},
		{"other command", "make check", "", false},
		{"go build only", "go build ./... && go vet ./...", "", false},
	}
	for _, c := range cases {
		got := signalMissing(c.cmd, "", []byte(c.out)) != ""
		if got != c.missing {
			t.Errorf("%s: missing=%v, want %v", c.name, got, c.missing)
		}
	}
}
