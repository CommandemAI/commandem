package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func TestCLITrackingVersionRespectsMaintenanceLease(t *testing.T) {
	base := filepath.Join(t.TempDir(), "support")
	t.Setenv("COMMANDEM_HOME", base)
	root, err := cliupdate.PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "called")
	binary := filepath.Join(t.TempDir(), "codex")
	t.Setenv("CLI_PROBE_FENCE_MARKER", marker)
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf called > \"$CLI_PROBE_FENCE_MARKER\"\nprintf 'codex-cli 1.2.3\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	lease, err := cliupdate.AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	target, _ := clitracking.Lookup("codex")
	got := defaultCLITrackingDependencies().Version(context.Background(), target, binary)
	if _, err := os.Stat(marker); !os.IsNotExist(err) || got.State == "ok" {
		t.Fatalf("tracking probe bypassed update fence: state=%q", got.State)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	got = defaultCLITrackingDependencies().Version(context.Background(), target, binary)
	if got.State != "ok" || got.Version != "1.2.3" {
		t.Fatalf("healthy tracking probe refused: %+v", got)
	}
}
