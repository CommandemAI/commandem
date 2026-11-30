package rules

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const TriggerDoneWithoutReceipt = "done_without_test_receipt"

// AdmDoneGap is one done/READY handoff whose branch changed code that no
// passing slot-run test receipt from its worktree covers.
type AdmDoneGap struct {
	Project, Branch, Head, Worktree string
	Missing                         []string
	At                              time.Time
}

// DoneReceiptTriggers turns recorded gaps into one stable Lookout episode per
// handoff head. It grants and blocks nothing: the handoff already went out.
func DoneReceiptTriggers(rows []AdmDoneGap) []AdmiralEscalation {
	var out []AdmiralEscalation
	for _, r := range rows {
		if len(r.Missing) == 0 {
			continue
		}
		ref := "done:" + r.Branch + "@" + r.Head
		out = append(out, AdmiralEscalation{
			ID:      TriggerDoneWithoutReceipt + ":" + r.Worktree + ":" + r.Head,
			Trigger: TriggerDoneWithoutReceipt, Level: 1, Project: r.Project, Subject: r.Branch,
			Evidence: fmt.Sprintf("Branch %s at %s was reported done, but no passing slot-run test receipt from %s covers: %s. Ask the lane to run the tests through `commandem slot run`, or say what was skipped.",
				r.Branch, r.Head, r.Worktree, strings.Join(r.Missing, ", ")),
			Since: r.At.UTC(), SourceRef: ref,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
