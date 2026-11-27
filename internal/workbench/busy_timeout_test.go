package workbench

import (
	"context"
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
	_, err := RunningCwdsChecked(context.Background())
	if err == nil {
		t.Fatal("a timed-out inventory must be an error")
	}
	if !strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "signal: killed") {
		t.Fatalf("error %q should say the inventory timed out, not signal: killed", err)
	}
}
