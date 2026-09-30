package receiptstudy

import (
	"fmt"
	"sort"
)

// BalanceReport is the assignment validator's evidence that the frozen schedule
// is genuinely balanced. It reports the observed counts and, per the design
// doc's acceptance criterion, PROVES equal arm/scenario/position counts (or
// names every violation).
type BalanceReport struct {
	Participants int `json:"participants"`
	Scenarios    int `json:"scenarios"`
	Arms         int `json:"arms"`

	// Expected cell counts for a balanced design.
	ExpectedArmTotal          int `json:"expected_arm_total"`           // P*S/A
	ExpectedScenarioPerArm    int `json:"expected_scenario_per_arm"`    // P/A
	ExpectedPositionPerArm    int `json:"expected_position_per_arm"`    // P/A
	ExpectedPerParticipantArm int `json:"expected_per_participant_arm"` // S/A

	// Observed counts.
	ArmTotals        map[Arm]int            `json:"arm_totals"`
	ScenarioByArm    map[string]map[Arm]int `json:"scenario_by_arm"`
	PositionByArm    map[int]map[Arm]int    `json:"position_by_arm"`
	ScenarioByPos    map[string]map[int]int `json:"scenario_by_position"`
	PerParticipant   map[string]map[Arm]int `json:"per_participant_arm"`
	RepeatedScenario []string               `json:"repeated_scenario,omitempty"` // participant:scenario seen >1

	Balanced   bool     `json:"balanced"`
	Violations []string `json:"violations,omitempty"`
}

// ValidateSchedule computes the balance report and its verdict. Balanced is true
// only when every cell hits its expected count, no participant repeats a
// scenario, and every participant sees exactly the full scenario set once.
func ValidateSchedule(sch Schedule) BalanceReport {
	a := len(Arms)
	s := len(sch.ScenarioIDs)
	p := sch.Participants

	rep := BalanceReport{
		Participants:   p,
		Scenarios:      s,
		Arms:           a,
		ArmTotals:      map[Arm]int{},
		ScenarioByArm:  map[string]map[Arm]int{},
		PositionByArm:  map[int]map[Arm]int{},
		ScenarioByPos:  map[string]map[int]int{},
		PerParticipant: map[string]map[Arm]int{},
	}
	for _, id := range sch.ScenarioIDs {
		rep.ScenarioByArm[id] = map[Arm]int{}
		rep.ScenarioByPos[id] = map[int]int{}
	}

	// seen[participant][scenario] counts repeats.
	seen := map[string]map[string]int{}
	for _, as := range sch.Assignments {
		rep.ArmTotals[as.Arm]++
		if rep.ScenarioByArm[as.ScenarioID] == nil {
			rep.ScenarioByArm[as.ScenarioID] = map[Arm]int{}
		}
		rep.ScenarioByArm[as.ScenarioID][as.Arm]++
		if rep.PositionByArm[as.Position] == nil {
			rep.PositionByArm[as.Position] = map[Arm]int{}
		}
		rep.PositionByArm[as.Position][as.Arm]++
		if rep.ScenarioByPos[as.ScenarioID] == nil {
			rep.ScenarioByPos[as.ScenarioID] = map[int]int{}
		}
		rep.ScenarioByPos[as.ScenarioID][as.Position]++
		if rep.PerParticipant[as.Participant] == nil {
			rep.PerParticipant[as.Participant] = map[Arm]int{}
		}
		rep.PerParticipant[as.Participant][as.Arm]++
		if seen[as.Participant] == nil {
			seen[as.Participant] = map[string]int{}
		}
		seen[as.Participant][as.ScenarioID]++
	}

	var viol []string
	// Divisibility preconditions for an exactly balanced design.
	if a == 0 || s == 0 || p == 0 {
		viol = append(viol, "empty schedule")
		rep.Violations = viol
		return rep
	}
	if (p*s)%a != 0 {
		viol = append(viol, fmt.Sprintf("participants*scenarios (%d) not divisible by arms (%d)", p*s, a))
	} else {
		rep.ExpectedArmTotal = p * s / a
	}
	if p%a == 0 {
		rep.ExpectedScenarioPerArm = p / a
		rep.ExpectedPositionPerArm = p / a
	} else {
		viol = append(viol, fmt.Sprintf("participants (%d) not divisible by arms (%d): scenario/position balance impossible", p, a))
	}
	if s%a == 0 {
		rep.ExpectedPerParticipantArm = s / a
	} else {
		viol = append(viol, fmt.Sprintf("scenarios (%d) not divisible by arms (%d): per-participant balance impossible", s, a))
	}

	// Arm totals.
	if rep.ExpectedArmTotal > 0 {
		for _, arm := range Arms {
			if got := rep.ArmTotals[arm]; got != rep.ExpectedArmTotal {
				viol = append(viol, fmt.Sprintf("arm %s total %d != expected %d", arm, got, rep.ExpectedArmTotal))
			}
		}
	}
	// Scenario-by-arm.
	if rep.ExpectedScenarioPerArm > 0 {
		for _, id := range sch.ScenarioIDs {
			for _, arm := range Arms {
				if got := rep.ScenarioByArm[id][arm]; got != rep.ExpectedScenarioPerArm {
					viol = append(viol, fmt.Sprintf("scenario %s in arm %s appears %d != expected %d", id, arm, got, rep.ExpectedScenarioPerArm))
				}
			}
		}
	}
	// Position-by-arm.
	if rep.ExpectedPositionPerArm > 0 {
		for pos := 1; pos <= s; pos++ {
			for _, arm := range Arms {
				if got := rep.PositionByArm[pos][arm]; got != rep.ExpectedPositionPerArm {
					viol = append(viol, fmt.Sprintf("position %d in arm %s appears %d != expected %d", pos, arm, got, rep.ExpectedPositionPerArm))
				}
			}
		}
	}
	// Per-participant arm counts.
	if rep.ExpectedPerParticipantArm > 0 {
		for pi := 0; pi < p; pi++ {
			id := participantID(pi)
			for _, arm := range Arms {
				if got := rep.PerParticipant[id][arm]; got != rep.ExpectedPerParticipantArm {
					viol = append(viol, fmt.Sprintf("participant %s in arm %s sees %d != expected %d", id, arm, got, rep.ExpectedPerParticipantArm))
				}
			}
		}
	}
	// No participant sees a scenario twice, and sees the full set once.
	for pi := 0; pi < p; pi++ {
		id := participantID(pi)
		row := seen[id]
		if len(row) != s {
			viol = append(viol, fmt.Sprintf("participant %s sees %d distinct scenarios != %d", id, len(row), s))
		}
		for _, sid := range sch.ScenarioIDs {
			if row[sid] != 1 {
				rep.RepeatedScenario = append(rep.RepeatedScenario, fmt.Sprintf("%s:%s=%d", id, sid, row[sid]))
			}
		}
	}
	if len(rep.RepeatedScenario) > 0 {
		sort.Strings(rep.RepeatedScenario)
		viol = append(viol, fmt.Sprintf("%d participant-scenario cells are not seen exactly once", len(rep.RepeatedScenario)))
	}

	sort.Strings(viol)
	rep.Violations = viol
	rep.Balanced = len(viol) == 0
	return rep
}
