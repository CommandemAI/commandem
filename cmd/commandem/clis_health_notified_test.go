package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
)

var cliHealthIsolatedFor *testing.T

// isolateCLIHealthState points the state file at a temp dir, once per test.
func isolateCLIHealthState(t *testing.T) string {
	t.Helper()
	if cliHealthIsolatedFor == t {
		return cliHealthStatePath()
	}
	cliHealthIsolatedFor = t
	path := filepath.Join(t.TempDir(), "cli_health_notified.json")
	old := cliHealthStatePath
	cliHealthStatePath = func() string { return path }
	t.Cleanup(func() { cliHealthStatePath = old; cliHealthIsolatedFor = nil })
	return path
}

// runHealthNotify runs the notify workflow once with the given latest version
// and returns how many notifications were submitted.
func runHealthNotify(t *testing.T, latest string) (int, string) {
	t.Helper()
	cmd, out, _ := cliWorkflowCommand(t, "json", "notify")
	tracking := workflowTracking()
	tracking.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{Version: latest, SourceURL: "https://official.invalid/latest"}, nil
	}
	n := 0
	runCLITrackingAndUpdates(cmd, []string{"codex"}, tracking, func(bool) cliUpdateDependencies {
		_, d, _ := updateEngineFake(t)
		return d
	}, func() (cliupdate.AutoUpdatePolicy, error) { return cliupdate.AutoUpdatePolicy{}, nil },
		func() map[string]cliUpdateHistoryStatus { return nil },
		func(string, string) error { n++; return nil })
	doc := requireOneCLIJSONObject(t, out)
	return n, string(doc["notification_status"])
}

func TestCLIHealthNotifiesOncePerChange(t *testing.T) {
	path := isolateCLIHealthState(t)
	// Same drift twice: one notification.
	if n, _ := runHealthNotify(t, "9.9.9"); n != 1 {
		t.Fatalf("first run sent %d", n)
	}
	n, status := runHealthNotify(t, "9.9.9")
	if n != 0 || status != `"unchanged_since_last_notification"` {
		t.Fatalf("repeat sent %d status %s", n, status)
	}
	// A newer version appearing is a new item: one more.
	if n, _ := runHealthNotify(t, "9.9.10"); n != 1 {
		t.Fatalf("new version sent %d", n)
	}
	// Resolved (up to date): quiet, and the set is forgotten.
	if n, _ := runHealthNotify(t, "1.2.3"); n != 0 {
		t.Fatalf("resolution notified %d", n)
	}
	// Recurrence after resolution notifies again.
	if n, _ := runHealthNotify(t, "9.9.10"); n != 1 {
		t.Fatalf("recurrence sent %d", n)
	}
	_ = path
}

func TestCLIHealthCorruptStateQuarantinedAndNotifiesOnce(t *testing.T) {
	path := isolateCLIHealthState(t)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, _ := runHealthNotify(t, "9.9.9"); n != 1 {
		t.Fatalf("corrupt state: sent %d", n)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("not quarantined: %v", err)
	}
	if n, _ := runHealthNotify(t, "9.9.9"); n != 0 {
		t.Fatalf("repeat after heal sent %d", n)
	}
}
