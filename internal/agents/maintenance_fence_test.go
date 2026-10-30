//go:build darwin || linux

package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cliupdate"
)

type maintenanceFenceAgent struct {
	fakeTurnAgent
	factoryCalls int
	marker       string
}

func (agent *maintenanceFenceAgent) Command(ctx context.Context, dir, resume, prompt, model, mode, effort string) *exec.Cmd {
	agent.factoryCalls++
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `printf started > "$1"; printf '%s\n' '{"T":"result","Sid":"maintenance-fixture"}'`, "maintenance-owned", agent.marker)
	cmd.Dir = dir
	return cmd
}

func TestManagedAgentMaintenanceFenceBlocksBeforeFakeFactoryAndAllowsAfterRelease(t *testing.T) {
	base := t.TempDir()
	t.Setenv("COMMANDEM_HOME", base)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	root, err := cliupdate.PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatalf("INVALID private maintenance fixture: %v", err)
	}
	update, err := cliupdate.AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatalf("INVALID actual updater lease: %v", err)
	}
	defer update.Close()
	dir := t.TempDir()
	marker := filepath.Join(dir, "fake-provider-started")
	agent := &maintenanceFenceAgent{fakeTurnAgent: fakeTurnAgent{name: "codex"}, marker: marker}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "maintenance-fixture", WorkingDir: dir, Mode: "default"}
	_, blockedErr := runAgentTurnPreflighted(ctx, agent, opts, "", "synthetic fixture prompt", func(ChatEvent) {})
	_, markerErr := os.Stat(marker)
	if agent.factoryCalls != 0 || !errors.Is(markerErr, os.ErrNotExist) || !errors.Is(blockedErr, cliupdate.ErrMaintenanceBusy) {
		t.Errorf("MAINTENANCE_FENCE_MISSING: factory_calls=%d actual_child_marker=%v busy_error=%v", agent.factoryCalls, markerErr == nil, errors.Is(blockedErr, cliupdate.ErrMaintenanceBusy))
	}
	if err := update.Close(); err != nil {
		t.Fatalf("INVALID update release: %v", err)
	}
	agent.factoryCalls = 0
	if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	sid, healthyErr := runAgentTurnPreflighted(ctx, agent, opts, "", "synthetic fixture prompt", func(ChatEvent) {})
	if healthyErr != nil || sid != "maintenance-fixture" || agent.factoryCalls != 1 {
		t.Fatalf("HEALTHY_OPPOSITE: session=%q factory_calls=%d err=%v", sid, agent.factoryCalls, healthyErr)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "started" {
		t.Fatalf("HEALTHY_ACTUAL_CHILD_NOT_DELIVERED: %v", err)
	}
	lease, err := cliupdate.AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatalf("MANAGED_LEASE_NOT_RELEASED: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

// The actual test process group is a read-only present witness: no test signal
// is sent to it. The launched fake provider is an owned private child.
func TestManagedAgentUnresolvedMaintenanceHistoryBlocksBeforeFakeFactory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("COMMANDEM_HOME", base)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	root, err := cliupdate.PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	pgid, err := syscall.Getpgid(os.Getpid())
	if err != nil || pgid <= 1 {
		t.Fatalf("INVALID actual present-group witness: %v", err)
	}
	if err := syscall.Kill(-pgid, 0); err != nil {
		t.Fatalf("INVALID actual present-group observation: %v", err)
	}
	record := func(group int, closed bool) []byte {
		return []byte(fmt.Sprintf(`{"plan":{"name":"codex","prior_version":"1.0.0","target_version":"1.0.1"},"state":"failed","reason":"update_process_group_unresolved","started_at":"2026-10-30T00:00:00Z","ended_at":"2026-10-30T00:00:01Z","process_group":%d,"closure_verified":%t}`, group, closed))
	}
	if err := cliupdate.WriteMaintenanceRecord(root, "codex", record(pgid, false)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "private-provider-started")
	agent := &maintenanceFenceAgent{fakeTurnAgent: fakeTurnAgent{name: "codex"}, marker: marker}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "maintenance-history-fixture", WorkingDir: dir, Mode: "default"}
	_, blockedErr := runAgentTurnPreflighted(ctx, agent, opts, "", "synthetic fixture prompt", func(ChatEvent) {})
	_, markerErr := os.Stat(marker)
	if agent.factoryCalls != 0 || !errors.Is(markerErr, os.ErrNotExist) || blockedErr == nil {
		t.Errorf("UNRESOLVED_WRITER_FENCE_MISSING: factory_calls=%d actual_child_marker=%v refused=%v", agent.factoryCalls, markerErr == nil, blockedErr != nil)
	}
	// A terminal failure whose process closure is known does not prevent owner use.
	healthy := []byte(`{"plan":{"name":"codex","prior_version":"1.0.0","target_version":"1.0.1"},"state":"failed","reason":"update_process_failed","started_at":"2026-10-30T00:00:00Z","ended_at":"2026-10-30T00:00:01Z","process_group":0,"closure_verified":true}`)
	if err := cliupdate.WriteMaintenanceRecord(root, "codex", healthy); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	agent.factoryCalls = 0
	sid, healthyErr := runAgentTurnPreflighted(ctx, agent, opts, "", "synthetic fixture prompt", func(ChatEvent) {})
	if healthyErr != nil || sid != "maintenance-fixture" || agent.factoryCalls != 1 {
		t.Fatalf("HEALTHY_CLOSED_HISTORY: sid=%q calls=%d err=%v", sid, agent.factoryCalls, healthyErr)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "started" {
		t.Fatalf("HEALTHY_ACTUAL_CHILD_NOT_DELIVERED: %v", err)
	}
}
