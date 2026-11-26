package registry

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/ownerask/stepnote"
)

// validateNewOwnerStepNotes guards every roadmap writer that can add or edit
// an owner step. Existing note bytes may be retained so an older unsafe note
// never blocks closing its task or changing an unrelated part of the roadmap.
func validateNewOwnerStepNotes(before, after []Mission) error {
	priorMissions := make(map[string][]MissionTask, len(before))
	for _, mission := range before {
		if mission.Id != "" {
			priorMissions[mission.Id] = mission.Tasks
		}
	}
	for mi, mission := range after {
		prior := priorMissions[mission.Id]
		if mi < len(before) && before[mi].Id == "" && before[mi].Title == mission.Title {
			// Pre-ID missions have only their title and roadmap position.
			prior = before[mi].Tasks
		}
		priorByID := make(map[string]MissionTask, len(prior))
		for _, task := range prior {
			if task.Id != "" {
				priorByID[task.Id] = task
			}
		}
		for ti, task := range mission.Tasks {
			if task.Note == "" {
				continue
			}
			previous, found := priorByID[task.Id]
			if !found && ti < len(prior) && prior[ti].Id == "" && prior[ti].Title == task.Title {
				previous = prior[ti]
			}
			if !needsOwnerNoteCheck(previous, task) {
				continue
			}
			if _, err := stepnote.Parse(task.Note); err != nil {
				return fmt.Errorf("Mission %d task %d: %w", mi+1, ti+1, err)
			}
		}
	}
	return nil
}

func needsOwnerNoteCheck(prior, next MissionTask) bool {
	wasAsked := prior.TaskState() == TaskStateAsk
	willAsk := next.TaskState() == TaskStateAsk
	if !wasAsked && !willAsk && prior.Asked == "" && next.Asked == "" {
		return false
	}
	return prior.Note != next.Note || (!wasAsked && willAsk)
}
