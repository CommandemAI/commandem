package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A slow host must produce a self-describing "timed out" outcome, not a bare
// "signal: killed" from the deadline's SIGKILL.
func TestRunningCwdsCheckedNamesATimeout(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lsof"), []byte("#!/bin/sh\nexec /bin/sleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	old := CwdInventoryTimeout
	CwdInventoryTimeout = 200 * time.Millisecond
	defer func() { CwdInventoryTimeout = old }()
	oldLoad := ProbeLoad
	ProbeLoad = func() float64 { return 3.0 }
	defer func() { ProbeLoad = oldLoad }()
	_, err := RunningCwdsChecked(context.Background())
	if err == nil {
		t.Fatal("a timed-out inventory must be an error")
	}
	if !strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("error %q should say the inventory timed out, not signal: killed", err)
	}
	// The timeout reports how long it ran, the limit, the command and the load.
	for _, want := range []string{"limit 200ms", "-d cwd", "host load 3.0"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestWaitForRunningCwdsRefusesCanceledInventory(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "invoked")
	if err := os.WriteFile(filepath.Join(dir, "lsof"), []byte("#!/bin/sh\n/usr/bin/touch \"$FIXTURE_MARKER\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FIXTURE_MARKER", marker)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dirs, err := WaitForRunningCwds(ctx)
	if !errors.Is(err, context.Canceled) || dirs != nil {
		t.Fatalf("canceled inventory must stay unknown: dirs=%v err=%v", dirs, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("canceled inventory started lsof: %v", err)
	}
}
