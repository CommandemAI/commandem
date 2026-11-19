package rules

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// An unaccepted instruction-file alert (agent run, dependency install or a
// third-party clone) needs attention, right after broken links in urgency.
func TestInstructionAlertsRaiseAttention(t *testing.T) {
	p := project.Project{Name: "pathem", InstructionAlerts: 2}
	if Bucket(p) != BucketAttention {
		t.Fatalf("bucket = %q, want attention", Bucket(p))
	}
	if AttentionReason(p) != ReasonInstructions {
		t.Fatalf("reason = %q", AttentionReason(p))
	}
	links := project.Project{Name: "x", Links: &project.LinksInfo{OK: false, BrokenCount: 1}}
	if !(Urgency(p) < Urgency(links) && Urgency(p) > 72) {
		t.Fatalf("urgency %d must sit just below links %d", Urgency(p), Urgency(links))
	}
	if s := Suggest(p); !strings.Contains(s, "instructions") || !strings.Contains(s, "pathem") {
		t.Fatalf("suggest = %q", s)
	}
	if a := SuggestAction(p); a.Ref != "pathem" || a.Kind == "" || a.Kind == SuggestActionNone {
		t.Fatalf("action = %+v", a)
	}
	// Control: no alerts, no attention from this rule.
	if q := (project.Project{Name: "pathem"}); Bucket(q) == BucketAttention {
		t.Fatalf("control must not need attention")
	}
}
