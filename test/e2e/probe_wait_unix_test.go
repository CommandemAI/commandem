//go:build !windows

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EProbesWaitForDelayedFixtureExit(t *testing.T) {
	t.Run("inventory", func(t *testing.T) {
		binary := buildProbeWaitFixture(t, "slow-inventory", "internal/workbench/busy.go",
			"var CwdInventoryTimeout = 20 * time.Second",
			"var CwdInventoryTimeout = 200 * time.Millisecond")
		f := newTakeLeaseFixture(t)
		shims := t.TempDir()
		marker := filepath.Join(shims, "inventory-entered")
		writeProbeShim(t, shims, "lsof", `printf entered > "$FIXTURE_PROBE_MARKER"
exec /bin/sh -c 'sleep 0.5; printf "COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\n"'
`)
		extra := []string{"PATH=" + shims + string(os.PathListSeparator) + os.Getenv("PATH"), "FIXTURE_PROBE_MARKER=" + marker}
		out, stderr, code := f.runBinary(t, binary, f.repo, extra, "workbench", "take", "codex", "lease-fixture", "--json")
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("delayed inventory shim was not entered: %v", err)
		}
		if code != 0 || !strings.Contains(out, "codex-1") {
			t.Fatalf("take did not wait for inventory exit: %d %s%s", code, out, stderr)
		}
	})

	t.Run("common-dir", func(t *testing.T) {
		binary := buildProbeWaitFixture(t, "slow-common-dir", "cmd/commandem/squadronautoclose.go",
			"squadronCloseBase            = squadronCloseBudget\n\tsquadronCloseMemberAllowance = 500 * time.Millisecond",
			"squadronCloseBase = 200 * time.Millisecond\n\tsquadronCloseMemberAllowance = 0 * time.Millisecond")
		f := newSquadronWorkbenchFixture(t)
		addSquadronCloseCommit(t, f)
		runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")
		gitIn(t, f.repo, "merge", "--ff-only", "agent/codex-1")
		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shims := t.TempDir()
		marker := filepath.Join(shims, "common-dir-entered")
		writeProbeShim(t, shims, "git", `for arg in "$@"; do
  if [ "$arg" = --git-common-dir ]; then
    printf entered > "$FIXTURE_PROBE_MARKER"
    sleep 0.5
    break
  fi
done
exec "$FIXTURE_REAL_GIT" "$@"
`)
		extra := []string{"PATH=" + shims + string(os.PathListSeparator) + os.Getenv("PATH"),
			"FIXTURE_PROBE_MARKER=" + marker, "FIXTURE_REAL_GIT=" + realGit}
		out, stderr, code := f.runBinary(t, binary, f.repo, extra, "squadron", "show", f.id, "--json")
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("delayed common-dir shim was not entered: %v", err)
		}
		var result struct {
			Squadron struct {
				Ready bool `json:"auto_close_ready"`
			} `json:"squadron"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &result) != nil || !result.Squadron.Ready {
			t.Fatalf("show did not wait for common-dir exit: %d %s%s", code, out, stderr)
		}
	})
}

func buildProbeWaitFixture(t *testing.T, name, path, old, replacement string) string {
	t.Helper()
	binary, err := buildCLIFixtureOverlay(name, path, func(source string) (string, error) {
		if strings.Count(source, old) != 1 {
			return "", fmt.Errorf("fixture budget seam changed in %s", path)
		}
		return strings.Replace(source, old, replacement, 1), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return binary
}

func writeProbeShim(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
}
