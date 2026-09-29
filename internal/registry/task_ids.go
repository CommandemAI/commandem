package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
)

// TaskIDAssignment is a content-free row in an explicit task-id migration
// preview. Indices locate the authored rows for review; TaskID is the durable
// identity that will be persisted. Task text never enters this report.
type TaskIDAssignment struct {
	MissionIndex int    `json:"mission_index"`
	MissionID    string `json:"mission_id"`
	TaskIndex    int    `json:"task_index"`
	TaskID       string `json:"task_id"`
}

// TaskIDBackfillReport binds a dry-run preview to its exact ordered
// assignments. Applying the same roadmap state produces the same digest.
type TaskIDBackfillReport struct {
	MissionCount int                `json:"mission_count"`
	TaskCount    int                `json:"task_count"`
	Assignments  []TaskIDAssignment `json:"assignments"`
	Digest       string             `json:"digest"`
}

// BackfillTaskIDs assigns durable IDs to missing tasks in the selected
// zero-based Mission indices. With no indices it covers the whole roadmap.
// Existing IDs are validated and preserved. The caller chooses whether to
// persist the mutated slice, which keeps dry-run preview side-effect free.
func BackfillTaskIDs(missions []Mission, missionIndexes ...int) (TaskIDBackfillReport, error) {
	used, err := taskIDOwners(missions)
	if err != nil {
		return TaskIDBackfillReport{}, err
	}
	selected := make(map[int]bool)
	if len(missionIndexes) == 0 {
		for i := range missions {
			selected[i] = true
		}
	} else {
		for _, index := range missionIndexes {
			if index < 0 || index >= len(missions) {
				return TaskIDBackfillReport{}, fmt.Errorf("Mission index %d is outside 1..%d", index+1, len(missions))
			}
			selected[index] = true
		}
	}

	report := TaskIDBackfillReport{Assignments: []TaskIDAssignment{}}
	changedMissions := make(map[int]bool)
	for missionIndex := range missions {
		if !selected[missionIndex] {
			continue
		}
		mission := &missions[missionIndex]
		missing := false
		for _, task := range mission.Tasks {
			if task.Id == "" {
				missing = true
				break
			}
		}
		if missing && !validRoadmapID(mission.Id, "m-") {
			return TaskIDBackfillReport{}, fmt.Errorf("Mission %d requires a durable m-xxxxxxxx id before task-id migration", missionIndex+1)
		}

		occurrences := make(map[string]int, len(mission.Tasks))
		for taskIndex := range mission.Tasks {
			task := &mission.Tasks[taskIndex]
			occurrence := occurrences[task.Title]
			occurrences[task.Title]++
			if task.Id != "" {
				continue
			}
			task.Id = deterministicTaskID(mission.Id, task.Title, occurrence, used)
			used[task.Id] = TaskIDAssignment{MissionIndex: missionIndex + 1, MissionID: mission.Id, TaskIndex: taskIndex + 1, TaskID: task.Id}
			assignment := used[task.Id]
			report.Assignments = append(report.Assignments, assignment)
			changedMissions[missionIndex] = true
		}
	}
	report.MissionCount = len(changedMissions)
	report.TaskCount = len(report.Assignments)
	raw, err := json.Marshal(report.Assignments)
	if err != nil {
		return TaskIDBackfillReport{}, fmt.Errorf("encode task-id migration preview: %w", err)
	}
	sum := sha256.Sum256(raw)
	report.Digest = "sha256:" + hex.EncodeToString(sum[:])
	return report, nil
}

// ValidateTaskIDs accepts legacy missing IDs but refuses malformed or duplicate
// persisted identities. It is used at the write boundary so reads of an old
// manifest remain inert while a corrupt new identity cannot be rewritten.
func ValidateTaskIDs(missions []Mission) error {
	_, err := taskIDOwners(missions)
	return err
}

func taskIDOwners(missions []Mission) (map[string]TaskIDAssignment, error) {
	used := make(map[string]TaskIDAssignment)
	for missionIndex, mission := range missions {
		for taskIndex, task := range mission.Tasks {
			if task.Id == "" {
				continue
			}
			if !validRoadmapID(task.Id, "t-") {
				return nil, fmt.Errorf("Mission %d task %d has invalid task id %q (want t-xxxxxxxx)", missionIndex+1, taskIndex+1, task.Id)
			}
			if prior, exists := used[task.Id]; exists {
				return nil, fmt.Errorf("duplicate task id %q on Mission %d task %d and Mission %d task %d", task.Id, prior.MissionIndex, prior.TaskIndex, missionIndex+1, taskIndex+1)
			}
			used[task.Id] = TaskIDAssignment{MissionIndex: missionIndex + 1, MissionID: mission.Id, TaskIndex: taskIndex + 1, TaskID: task.Id}
		}
	}
	return used, nil
}

func deterministicTaskID(missionID, title string, occurrence int, used map[string]TaskIDAssignment) string {
	seed := missionID + "\x00" + title + "\x00" + strconv.Itoa(occurrence)
	for salt := 0; ; salt++ {
		sum := sha256.Sum256([]byte(seed + "\x00" + strconv.Itoa(salt)))
		candidate := "t-" + hex.EncodeToString(sum[:4])
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func validRoadmapID(id, prefix string) bool {
	if len(id) != len(prefix)+8 || len(prefix) != 2 || id[:2] != prefix {
		return false
	}
	for _, r := range id[2:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
