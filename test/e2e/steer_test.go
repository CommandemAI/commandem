package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `commandem steer <project> "<note>"` stages an operator note for the
// project's running autopilot (phase 381). The blackbox contract: resolves
// the project, writes exactly one record under <support>/steer/, says so on
// stdout, and enforces its usage/argument errors. Delivery itself is covered
// by the autopilot package's loop tests (TestSteerNotesRideEveryContinuation).
func TestSteerStagesANote(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("steerable")

	out, errb, code := c.run("steer", "steerable", "focus on the parser first")
	if code != 0 {
		t.Fatalf("steer exited %d\nstderr: %s", code, errb)
	}
	if !strings.Contains(out, "staged for steerable") {
		t.Errorf("stdout does not confirm staging:\n%s", out)
	}
	// Exactly one record on disk, carrying the raw note (the [operator]
	// marker is applied at DELIVERY, not by the stager -- the announce
	// contract, shared).
	dir := filepath.Join(c.home, "Library", "Application Support", "commandem", "steer")
	des, err := os.ReadDir(dir)
	if err != nil || len(des) != 1 {
		t.Fatalf("steer dir: %v entries, err %v", len(des), err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, des[0].Name()))
	if !strings.Contains(string(b), "focus on the parser first") {
		t.Errorf("record missing the note: %s", b)
	}
	if strings.Contains(string(b), "[operator]") {
		t.Errorf("stager must not pre-mark the note (delivery marks provenance): %s", b)
	}

	// Contract errors: no args -> usage (2); empty note -> 2; unknown project -> nonzero.
	if _, _, code := c.run("steer"); code != 2 {
		t.Errorf("bare steer exited %d, want 2", code)
	}
	if _, _, code := c.run("steer", "steerable", "   "); code != 2 {
		t.Errorf("empty note exited %d, want 2", code)
	}
	if _, _, code := c.run("steer", "no-such-project", "x"); code == 0 {
		t.Errorf("unknown project exited 0")
	}
}

// Phase 381.5: run-scoped addressing contract on the real binary.
func TestSteerRunScopedContract(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("steerproj2")

	// Unknown run id -> clean error, exit 1, nothing staged.
	_, errb, code := c.run("steer", "--run", "no-such-run", "focus on the parser")
	if code != 1 || !strings.Contains(errb, "no run") {
		t.Errorf("unknown run: exit=%d stderr=%q, want 1 + 'no run'", code, errb)
	}
	// --run with no message -> usage, exit 2.
	if _, _, code := c.run("steer", "--run", "some-id"); code != 2 {
		t.Errorf("--run with no note exited %d, want 2", code)
	}
}
