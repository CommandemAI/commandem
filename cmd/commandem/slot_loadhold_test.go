package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// (c) a nested run inside a held slot is never load-held; (d) the receipt
// lands in the slot dir even with the caller's env overridden.
func TestSlotRunNestedNotHeldAndReceiptInSlotDir(t *testing.T) {
	slotRoot := t.TempDir()
	other := t.TempDir()
	t.Setenv(buildslot.EnvSlotSupportDir, slotRoot)
	t.Setenv("COMMANDEM_SUPPORT_DIR", other)
	t.Setenv("COMMANDEM_HOME", other)
	t.Setenv(slotHeldEnv, "1")
	t.Setenv("COMMANDEM_SLOT_CONTROL", "")   // see TestHeldSlotRunLeavesReceipt
	t.Setenv(buildslot.EnvMaxLoad, "0.0001") // every load is above the threshold
	if code := slotRun("nest", "", []string{"true"}); code != 0 {
		t.Fatalf("nested run exit %d", code)
	}
	b, err := os.ReadFile(filepath.Join(slotRoot, "slots", "runs.jsonl"))
	if err != nil || !strings.Contains(string(b), `"lane":"nested"`) {
		t.Fatalf("receipt missing in slot dir: %v %s", err, b)
	}
	if _, err := os.Stat(filepath.Join(other, "slots")); err == nil {
		t.Fatal("slot state written into the caller's overridden dir")
	}
}

func TestQueuedSlotJobShowsResourceHoldAndRequester(t *testing.T) {
	now := time.Now()
	job := buildslot.Job{State: buildslot.JobQueued, QueuedAt: now, ResourceHold: "memory pressure critical"}
	if line := slotJobLine(job, now); !strings.Contains(line, "held: memory pressure critical") ||
		!strings.Contains(line, `requester: "unknown"`) {
		t.Fatalf("status = %s", line)
	}
	job.NotifyAddress = "codex:fixture-lane"
	if line := slotJobLine(job, now); !strings.Contains(line, `requester: "codex:fixture-lane"`) {
		t.Fatalf("status = %s", line)
	}
}

func TestSlotRunRefusesRelativeSlotDir(t *testing.T) {
	t.Setenv(buildslot.EnvSlotSupportDir, "relative/dir")
	if code := slotRun("x", "", []string{"true"}); code == 0 {
		t.Fatal("relative slot dir accepted")
	}
}
