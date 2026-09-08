package main

import (
	"testing"
	"time"
)

// TestInboxRiskOrdersWithinTierOnly is the load-bearing contract: risk must
// reorder items INSIDE an urgency tier and never across tiers. The tier chain
// mirrors rules.Urgency, so a risky finished run must never outrank a blocking
// approval -- it just leads the other runs.
func TestInboxRiskOrdersWithinTierOnly(t *testing.T) {
	base := time.Now()
	items := []inboxItem{
		{Kind: "run", Urgency: urgencyFinished, Project: "b", Risk: 0, Created: base},
		{Kind: "approval", Urgency: urgencyApproval, Project: "a", Risk: 0, Created: base.Add(-time.Hour)},
		{Kind: "run", Urgency: urgencyFinished, Project: "c", Risk: 20, Created: base.Add(-time.Hour)},
	}
	sortInboxItems(items)
	if items[0].Kind != "approval" {
		t.Fatalf("risk crossed a tier boundary: %s outranked the approval", items[0].Kind)
	}
	if items[1].Project != "c" {
		t.Errorf("risky run did not lead its tier: got %s", items[1].Project)
	}
	// And risk beats recency within the tier (c is OLDER than b but riskier).
	if items[2].Project != "b" {
		t.Errorf("expected the unrisky newer run last, got %s", items[2].Project)
	}
}
