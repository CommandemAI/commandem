//go:build windows

package agents

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestWindowsAgentRefusesSpawnWithoutProcessTreeCleanup(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), "cmd.exe", "/c", "exit 0")
	reapProcessGroup(cmd)
	err := cmd.Start()
	if err == nil || !strings.Contains(err.Error(), "not supported on Windows yet") {
		t.Fatalf("Start = %v, want explicit unsupported error", err)
	}
	if cmd.Process != nil {
		t.Fatal("unsafe agent process was spawned")
	}
	if err := cmd.Cancel(); err == nil {
		t.Fatal("process-group kill reported success")
	}
}
