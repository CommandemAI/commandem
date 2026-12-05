//go:build darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

func TestSlotLaunchdReplayDoesNotRunCommand(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	t.Setenv(buildslot.EnvSlotSupportDir, root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("HOME", root)
	t.Setenv("PATH", root) // The test cannot reach the host's launchctl.
	t.Setenv(slotHeldEnv, "1")
	t.Setenv(slotEnvFileEnv, filepath.Join(root, id+".env"))
	t.Setenv(slotLaunchdEnv, "com.commandem.slotjob."+id)

	marker := filepath.Join(root, "unexpected-child")
	if code := slotRun("fixture", "", []string{"/usr/bin/touch", marker}); code == 0 {
		t.Error("a launchd replay with a consumed handoff returned success")
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a launchd replay reached the build command: stat error %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "slots")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a launchd replay reached slot state: stat error %v", err)
	}
}
