package collabsync

import (
	"strings"
	"testing"
)

func TestCollaborationScopeStaysBoundedToCodingObjects(t *testing.T) {
	for _, kind := range []TargetKind{TargetProject, TargetCampaign, TargetMission} {
		if !validTargetKind(kind) {
			t.Fatalf("documented coding-object target %q was rejected", kind)
		}
	}

	source := testCommentSource()
	for _, kind := range []TargetKind{
		"assignee",
		"task",
		"calendar",
		"hosted_system_of_record",
	} {
		t.Run(string(kind), func(t *testing.T) {
			candidate := source
			candidate.Target.Kind = kind
			_, err := PreviewProjection(candidate, testBinding(ArtifactComment), testCapabilities(), OperationCreate)
			if err == nil || !strings.Contains(err.Error(), "projects, Campaigns, or Missions") {
				t.Fatalf("out-of-scope target %q was not rejected at the projection boundary: %v", kind, err)
			}
		})
	}
}
