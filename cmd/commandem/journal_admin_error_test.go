package main

import (
	"context"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/journal"
)

// Explicit fake command-boundary result: package/admin persistence is not being
// qualified and no production dependency is installed.
type journalPartialAdmin struct{ journalCommandWriter }

func (w *journalPartialAdmin) Repair(context.Context, bool) (journal.RepairResult, error) {
	return journal.RepairResult{Changed: true, ManualRequired: true, Actions: []journal.RepairAction{{Source: "synthetic", Applied: true}}}, journal.ErrRepairMayApplied
}
func (w *journalPartialAdmin) RestoreBirth(ctx context.Context, dry bool) (journal.RepairResult, error) {
	return w.Repair(ctx, dry)
}

func TestJournalCurrentAdminErrorKeepsStdoutClean(t *testing.T) {
	for _, flag := range []string{"--repair", "--restore-birth"} {
		t.Run(flag, func(t *testing.T) {
			journalCLIFixture(t)
			journalFakeBindings(t, nil)
			original := journalCommandWrites.NewWriter
			journalCommandWrites.NewWriter = func(admit journal.SubjectAdmission) journalCommandWriter {
				return &journalPartialAdmin{journalCommandWriter: original(admit)}
			}
			code, out, diag := journalCapture(t, "verify", flag, "--yes", "--json")
			if code != 1 || out != "" {
				t.Fatalf("failed admin emitted success-shaped stdout: exit=%d stdout=%q", code, out)
			}
			for _, want := range []string{"after a source change", "changed=true", "actions=1", "applied=1", "manual_required=true", "inspect artifacts"} {
				if !strings.Contains(diag, want) {
					t.Errorf("stderr lost cause/uncertainty %q: %s", want, diag)
				}
			}
			journalAssertAbsent(t)
		})
	}
}
