package e2e

// Real production entrypoint coverage using TestMain's binary and private state.
import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A normally exited, waited, owned real Git process supplies this fixture PID.
// PID reuse is handled by the final cleanup control: if normal recovery does
// not purge the fixture, that arm is INCONCLUSIVE, not proof of early bypass.
// No nonzero signal or operation against the former process is ever requested.
func agentFindingsWaitedFixturePID(t *testing.T, f *agentFindingsFixture) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--version")
	cmd.Env = f.env()
	cmd.Dir = f.repo
	cmd.WaitDelay = time.Second
	if _, err := cmd.Output(); err != nil || ctx.Err() != nil || cmd.ProcessState == nil || !cmd.ProcessState.Success() {
		t.Fatalf("INCONCLUSIVE fixture owner direct wait: err=%v ctx=%v", err, ctx.Err())
	}
	return cmd.Process.Pid
}

func TestAgentFindingsRealBinaryPreservesAbandonedState(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, input    string
		extra          []string
		wantCode       int
		wantProjection bool
	}{
		{"admitted", agentFindingsReport(1), nil, 0, true},
		{"invalid_location", agentFindingsReport(2), nil, 1, true},
		{"invalid_report", "[", nil, 1, false},
		{"invalid_effect", agentFindingsReport(1), []string{"--apply=false"}, 2, false},
		{"duplicate_selector", agentFindingsReport(1), []string{"--check-findings=-"}, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAgentFindingsFixture(t)
			ownerPID := agentFindingsWaitedFixturePID(t, f)
			abandoned := filepath.Join(f.support, "incognito", "findings-abandoned-fixture")
			if err := os.MkdirAll(abandoned, 0700); err != nil {
				t.Fatal(err)
			}
			tombstone, err := json.Marshal(map[string]any{"schema_version": 1, "id": "findings-abandoned-fixture", "pid": ownerPID, "state": "active"})
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(abandoned, "tombstone.json"), tombstone, 0600); err != nil {
				t.Fatal(err)
			}
			before := f.snapshot(t)
			args := append([]string{"agents", "FindingsFixture", "--check-findings", "-", "--json"}, tc.extra...)
			stdout, stderr, code := f.run(tc.input, args...)
			if code != tc.wantCode {
				t.Fatalf("wrong inspection exit=%d want=%d stdout=%s stderr=%s", code, tc.wantCode, stdout, stderr)
			}
			if tc.wantProjection {
				assertAgentFindingsJSON(t, stdout, map[bool]int{true: 1, false: 2}[tc.wantCode == 0], tc.wantCode == 0)
			} else if stdout != "" {
				t.Fatalf("refusal emitted projection: %s", stdout)
			}
			if !tc.wantProjection && !strings.Contains(stderr, "commandem:") {
				t.Fatalf("missing named refusal: %s", stderr)
			}
			f.assertUnchanged(t, before)
			if _, err = os.Lstat(abandoned); err != nil {
				t.Fatalf("main-entry inspection purged fixture: %v", err)
			}
			// Crucial opposite on the SAME support root: real production main(), an
			// ordinary non-effectful verb, must run normal recovery and purge this exact
			// fixture. If it cannot, the bypass discrimination is INCONCLUSIVE.
			_, controlErr, controlCode := f.run("", "version")
			if controlCode != 0 {
				t.Fatalf("INCONCLUSIVE ordinary-main cleanup control exit=%d stderr=%s", controlCode, controlErr)
			}
			if _, err = os.Lstat(abandoned); !os.IsNotExist(err) {
				t.Fatalf("INCONCLUSIVE ordinary-main cleanup did not purge synthetic abandoned root: %v", err)
			}
		})
	}
}
