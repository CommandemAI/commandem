package agentpolicy

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Mission m-9f0d252a YO-4: the behavior table for a live YOLO grant.
func TestYOLODecisionTable(t *testing.T) {
	wipe := Hit{Entry: policy.EntryApprovalWipe, Tier: policy.TierApproval}
	crit := Hit{Entry: "critical-rm", Tier: policy.TierFloor}
	pub := []PublishHit{{Class: PublishPackage, Name: "npm publish"}}
	lifted := func(names ...string) func(string) bool {
		return func(e string) bool {
			for _, n := range names {
				if n == e {
					return true
				}
			}
			return false
		}
	}
	for _, tc := range []struct {
		name  string
		in    YOLOInput
		want  string
		cause string
	}{
		{"ordinary", YOLOInput{}, YOLOAllow, "yolo"},
		{"owner deny beats yolo", YOLOInput{OwnerDenied: true, Hits: []Hit{crit}}, YOLORefuse, "deny"},
		{"owner ask allows and logs", YOLOInput{OwnerAsk: true}, YOLOAllow, "yolo"},
		{"floor entry allows and logs", YOLOInput{Hits: []Hit{crit}}, YOLOAllow, "yolo"},
		{"approval list cards", YOLOInput{Hits: []Hit{wipe}}, YOLOCard, "approval_list"},
		{"approval list cards with publishing opt-in", YOLOInput{Hits: []Hit{wipe}, PublishingOptIn: true}, YOLOCard, "approval_list"},
		{"lifted approval entry allows", YOLOInput{Hits: []Hit{wipe}, Lifted: lifted(policy.EntryApprovalWipe)}, YOLOAllow, "floor_lift"},
		{"lifting critical-rm does not lift wipe", YOLOInput{Hits: []Hit{wipe, crit}, Lifted: lifted("critical-rm")}, YOLOCard, "approval_list"},
		{"publishing refused", YOLOInput{Publishing: pub}, YOLORefuse, "publishing"},
		{"publishing beats a floor allow", YOLOInput{Publishing: pub, Hits: []Hit{crit}}, YOLORefuse, "publishing"},
		{"publishing opt-in allows", YOLOInput{Publishing: pub, PublishingOptIn: true}, YOLOAllow, "yolo_publishing"},
		{"approval list before publishing", YOLOInput{Publishing: pub, Hits: []Hit{wipe}}, YOLOCard, "approval_list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := YOLODecision(tc.in)
			if got.Verdict != tc.want || got.Cause != tc.cause {
				t.Fatalf("YOLO_DECISION_WRONG: got %+v, want %s/%s", got, tc.want, tc.cause)
			}
		})
	}
}
