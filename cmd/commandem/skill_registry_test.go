package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/recipehub"
)

// The re-measure cadence (phase 296c): an aged verdict flags itself stale --
// naming the measured month + model -- while a fresh one stays clean and the
// verdict itself is never dropped.
func TestSkillVerdictLabelStaleness(t *testing.T) {
	if got := skillVerdictLabel(nil); got != "unmeasured" {
		t.Errorf("nil verdict = %q", got)
	}

	fresh := &recipehub.SkillVerdict{
		Verdict: "HELPS", Delta: 40, Model: "claude",
		MeasuredAt: time.Now().Add(-24 * time.Hour),
	}
	if got := skillVerdictLabel(fresh); strings.Contains(got, "stale") {
		t.Errorf("fresh verdict must not flag stale: %q", got)
	}

	stale := &recipehub.SkillVerdict{
		Verdict: "HELPS", Delta: 40, Model: "claude",
		MeasuredAt: time.Now().Add(-skillVerdictStaleAfter - 24*time.Hour),
	}
	got := skillVerdictLabel(stale)
	if !strings.Contains(got, "stale") || !strings.Contains(got, "claude") ||
		!strings.Contains(got, "re-measure") {
		t.Errorf("aged verdict must self-describe (stale + model + re-measure): %q", got)
	}
	if !strings.Contains(got, "HELPS +40pt") {
		t.Errorf("staleness must not drop the verdict itself: %q", got)
	}

	// A legacy verdict with no timestamp can't be aged -- never flagged.
	legacy := &recipehub.SkillVerdict{Verdict: "INERT"}
	if got := skillVerdictLabel(legacy); strings.Contains(got, "stale") {
		t.Errorf("zero MeasuredAt must not flag stale: %q", got)
	}
}
