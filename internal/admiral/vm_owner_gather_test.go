package admiral

import (
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

// Mission m-d881024a task 4: Gather turns the dead-owner VM source into a
// Lookout escalation, and a failing source is listed, not silent.
func TestGatherSurfacesDeadOwnerVMs(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	st := Gather(Sources{
		SupportDir: t.TempDir(),
		Now:        func() time.Time { return now },
		DeadOwnerVMs: func() ([]rules.AdmDeadOwnerVM, error) {
			return []rules.AdmDeadOwnerVM{{VM: "commandem-qa", Label: "swift-test-batch-vm"}}, nil
		},
	})
	found := false
	for _, e := range st.Escalations {
		if e.Trigger == rules.TriggerVMDeadOwner {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %s escalation in %+v", rules.TriggerVMDeadOwner, st.Escalations)
	}

	st = Gather(Sources{
		SupportDir:   t.TempDir(),
		Now:          func() time.Time { return now },
		DeadOwnerVMs: func() ([]rules.AdmDeadOwnerVM, error) { return nil, errors.New("tart list: timeout") },
	})
	for _, e := range st.Escalations {
		if e.Trigger == rules.TriggerVMDeadOwner {
			t.Fatalf("a failed VM listing must not invent an escalation: %+v", e)
		}
	}
	listed := false
	for _, row := range st.Sources {
		if row.Name == "vm_dead_owner" && !row.OK && row.Error != "" {
			listed = true
		}
	}
	if !listed {
		t.Fatalf("a failed VM listing must be listed as a failed source: %+v", st.Sources)
	}
}
