package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/attnfeedback"
)

func TestAttentionFeedbackRecordsPillProvenance(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	code, _, diagnostic := healthOwnerEyeCaptureCLI(t, "attention-feedback", "record",
		"--label", "false_flag", "--turn", "turn-1", "--source-item-kind", "stalled",
		"--rule", "last_ask")
	if code != 0 {
		t.Fatalf("record pill provenance: exit %d, %s", code, diagnostic)
	}
	rows, err := attnfeedback.Load(attnfeedback.Path())
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected one saved verdict, got %d: %v", len(rows), err)
	}
	if rows[0].Rule != "last_ask" || rows[0].SourceItemKind != "stalled" {
		t.Errorf("stored provenance = %q/%q, want stalled/last_ask", rows[0].SourceItemKind, rows[0].Rule)
	}
	code, _, _ = healthOwnerEyeCaptureCLI(t, "attention-feedback", "record",
		"--label", "false_flag", "--turn", "turn-2", "--source-item-kind", "arbitrary-data",
		"--rule", "last_ask")
	rows, err = attnfeedback.Load(attnfeedback.Path())
	if code != 2 || err != nil || len(rows) != 1 {
		t.Fatalf("invalid provenance should not append: exit %d, rows %d, error %v", code, len(rows), err)
	}
}
