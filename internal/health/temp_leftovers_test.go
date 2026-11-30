package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/tempclean"
)

// Every health test runs against an empty temp environment so the real
// $TMPDIR, Chrome clone folder and Go cache of the machine never decide a
// result; the tests below point the check at fixtures.
func init() {
	tempcleanEnv = func() tempclean.Env { return tempclean.Env{} }
}

func fleetTemp(t *testing.T) *Result {
	t.Helper()
	for _, c := range FleetChecks() {
		if c.Name == "temp_leftovers" {
			c := c
			return &c
		}
	}
	return nil
}

func TestFleetChecksWarnWhenTempLeftoversExceedLimits(t *testing.T) {
	tmp, clones := t.TempDir(), t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		if err := os.Mkdir(filepath.Join(clones, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tempcleanEnv = func() tempclean.Env { return tempclean.Env{TmpDir: tmp, CloneDir: clones} }
	tempcleanLimits = tempclean.Thresholds{TmpEntries: 100, Clones: 3, GoBuildBytes: 1 << 40}
	t.Cleanup(func() { tempcleanLimits = tempclean.Default })

	got := fleetTemp(t)
	if got == nil || got.Status != StatusFail {
		t.Fatalf("4 clones over a limit of 3 must fail temp_leftovers, got %+v", got)
	}
	if !strings.Contains(got.Message, "code_sign_clone") || !strings.Contains(got.FixHint, tempclean.CleanCommand) {
		t.Errorf("finding must say what leaked and name the cleanup: %+v", got)
	}

	tempcleanLimits = tempclean.Thresholds{TmpEntries: 100, Clones: 10, GoBuildBytes: 1 << 40}
	if got := fleetTemp(t); got != nil {
		t.Errorf("under every limit the check stays silent, got %+v", got)
	}
}
