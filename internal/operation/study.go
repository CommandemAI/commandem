package operation

import (
	"fmt"
	"strings"
)

// StudyIntent preserves only the explicit study reference and execution phase
// reviewed in this plan. Lifecycle metadata remains in project declarations.
// It is not a runtime account/model/route binding or a financial reservation.
type StudyIntent struct {
	Ref   string `json:"ref"`
	Phase string `json:"phase"`
}

func validateStudyIntents(lane Lane) error {
	if len(lane.StudyIntents) > 256 {
		return fmt.Errorf("lane %s has too many study intents", lane.ID)
	}
	seen := map[string]bool{}
	for _, intent := range lane.StudyIntents {
		prefix := lane.Project + "::"
		if len(intent.Ref) > 1024 || !strings.HasPrefix(intent.Ref, prefix) || strings.TrimSpace(strings.TrimPrefix(intent.Ref, prefix)) == "" {
			return fmt.Errorf("lane %s has invalid study reference", lane.ID)
		}
		if lane.MissionRef == "" {
			return fmt.Errorf("lane %s has study intent without MissionRef", lane.ID)
		}
		if intent.Phase != "sample" && intent.Phase != "full" {
			return fmt.Errorf("lane %s has invalid study phase", lane.ID)
		}
		if seen[intent.Ref] {
			return fmt.Errorf("lane %s has duplicate study reference", lane.ID)
		}
		seen[intent.Ref] = true
	}
	return nil
}
