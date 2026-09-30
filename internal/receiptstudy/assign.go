package receiptstudy

import "fmt"

// assign.go generates the frozen, balanced Latin-square assignment schedule.
//
// The balance the design doc requires (Participants and assignment):
//   - each participant sees all nine scenarios exactly once, three per arm;
//   - every scenario appears equally often in every arm across participants;
//   - each arm appears equally often in each ordinal position.
//
// Construction (deterministic -- a preregistered schedule needs no RNG):
//   - scenario order is a cyclic Latin square: participant p sees scenario
//     index (i + p) mod S at position i, so each scenario also lands at each
//     ordinal position equally often (a clean carryover balance, not required
//     but free).
//   - the arm is (block(scenario) + (p mod 3)) mod 3, where block groups the S
//     scenarios into 3 equal blocks. Per participant that is exactly S/3
//     scenarios per arm; the (p mod 3) rotation splits each scenario's arm
//     evenly across participants; and because the arm at a position reduces to
//     a fixed constant-shifted distribution of block(scenario), each position
//     is arm-balanced too. All three properties are PROVEN by ValidateSchedule,
//     not assumed.
//
// Exact balance requires the participant count to be a multiple of the scenario
// count (the frozen study uses 18 participants over 9 scenarios). GenerateSchedule
// still emits a schedule for any positive count; ValidateSchedule reports whether
// it is exactly balanced.

// Assignment is one (participant, position) cell: the scenario shown and the arm
// it is rendered in.
type Assignment struct {
	Participant string `json:"participant"`
	Position    int    `json:"position"` // 1-based ordinal
	ScenarioID  string `json:"scenario_id"`
	Arm         Arm    `json:"arm"`
}

// Schedule is the frozen allocation for the main study.
type Schedule struct {
	Participants int          `json:"participants"`
	ScenarioIDs  []string     `json:"scenario_ids"` // ordered, index 0..S-1
	Assignments  []Assignment `json:"assignments"`
}

// participantID returns the stable id for a 0-based participant index.
func participantID(p int) string { return fmt.Sprintf("P%d", p+1) }

// GenerateSchedule builds the balanced schedule from the frozen instrument.
func GenerateSchedule(inst Instrument) (Schedule, error) {
	ids := make([]string, len(inst.Scenarios))
	for i, s := range inst.Scenarios {
		ids[i] = s.ID
	}
	return GenerateScheduleFor(inst.Config.Participants, ids)
}

// GenerateScheduleFor builds a schedule for a participant count and an ordered
// scenario id list. The scenario count must be a positive multiple of the arm
// count (3), or the block construction cannot balance.
func GenerateScheduleFor(participants int, scenarioIDs []string) (Schedule, error) {
	s := len(scenarioIDs)
	if s == 0 {
		return Schedule{}, fmt.Errorf("no scenarios")
	}
	if s%len(Arms) != 0 {
		return Schedule{}, fmt.Errorf("scenario count %d is not a multiple of the arm count %d", s, len(Arms))
	}
	if participants <= 0 {
		return Schedule{}, fmt.Errorf("participant count must be positive, got %d", participants)
	}
	blockSize := s / len(Arms)
	assignments := make([]Assignment, 0, participants*s)
	for p := 0; p < participants; p++ {
		rotation := p % len(Arms)
		for i := 0; i < s; i++ {
			scenarioIdx := (i + p) % s
			block := scenarioIdx / blockSize
			armIdx := (block + rotation) % len(Arms)
			assignments = append(assignments, Assignment{
				Participant: participantID(p),
				Position:    i + 1,
				ScenarioID:  scenarioIDs[scenarioIdx],
				Arm:         Arms[armIdx],
			})
		}
	}
	return Schedule{
		Participants: participants,
		ScenarioIDs:  append([]string(nil), scenarioIDs...),
		Assignments:  assignments,
	}, nil
}
