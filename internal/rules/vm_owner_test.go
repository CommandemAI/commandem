package rules

import (
	"strings"
	"testing"
	"time"
)

// Mission m-d881024a task 4: every VM run records its owner (6cb139e41), and
// a running VM whose every recorded owner is gone must surface to the
// Lookout, one escalation per VM, stable across ticks.
func TestDeadOwnerVMFiresOncePerVM(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	got := DeadOwnerVMTriggers(now, []AdmDeadOwnerVM{
		{VM: "commandem-qa", Label: "swift-test-batch-vm"},
		{VM: "commandem-qa-2"},
	})
	if len(got) != 2 {
		t.Fatalf("want 2 escalations, got %+v", got)
	}
	first := got[0]
	if first.Trigger != TriggerVMDeadOwner || !strings.HasPrefix(first.ID, TriggerVMDeadOwner+":") {
		t.Fatalf("trigger/id: %+v", first)
	}
	for _, want := range []string{"commandem-qa", "swift-test-batch-vm", "tart stop commandem-qa"} {
		if !strings.Contains(first.Subject+" "+first.Evidence, want) {
			t.Fatalf("escalation lacks %q: %+v", want, first)
		}
	}
	again := DeadOwnerVMTriggers(now.Add(time.Hour), []AdmDeadOwnerVM{{VM: "commandem-qa", Label: "other"}})
	if again[0].ID != first.ID {
		t.Fatalf("ID must be stable per VM so the watch dedups: %q vs %q", again[0].ID, first.ID)
	}
	if got[1].ID == first.ID {
		t.Fatal("two VMs share one escalation ID")
	}
	// Control: no dead-owner VM, no escalation; a blank name is ignored.
	if out := DeadOwnerVMTriggers(now, nil); len(out) != 0 {
		t.Fatalf("no VMs fired: %+v", out)
	}
	if out := DeadOwnerVMTriggers(now, []AdmDeadOwnerVM{{VM: "  "}}); len(out) != 0 {
		t.Fatalf("blank VM name fired: %+v", out)
	}
}
