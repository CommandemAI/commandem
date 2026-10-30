//go:build !darwin && !linux

package cliupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMaintenanceUnsupportedPlatformCreatesNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	if lease, err := AcquireLaunch(root, "grok"); !errors.Is(err, ErrMaintenanceUnsupported) || lease != nil {
		t.Fatal("unsupported launch admitted")
	}
	if lease, err := AcquireUpdate(root, "grok"); !errors.Is(err, ErrMaintenanceUnsupported) || lease != nil {
		t.Fatal("unsupported updater admitted")
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsupported platform changed root")
	}
}

func TestBeginAgentUseUnsupportedPlatformPreservesExistingLaunch(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	t.Setenv("COMMANDEM_HOME", root)
	release, err := BeginAgentUse("codex")
	if err != nil || release == nil {
		t.Fatal("unsupported updater disabled preexisting CLI launch")
	}
	release()
	if release, err := BeginAgentUse("Codex"); release != nil || !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("unsupported platform bypassed canonical identity validation")
	}
	if _, err := PrepareMaintenanceRoot(root); !errors.Is(err, ErrMaintenanceUnsupported) {
		t.Fatal("unsupported update preparation became available")
	}
	if lease, err := AcquireUpdate(root, "codex"); lease != nil || !errors.Is(err, ErrMaintenanceUnsupported) {
		t.Fatal("unsupported updater became available")
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsupported launch touched support state")
	}
}
