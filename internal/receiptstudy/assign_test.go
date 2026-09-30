package receiptstudy

import "testing"

// TestFrozenScheduleIsBalanced is the assignment validator's acceptance
// evidence: the frozen 18-participant schedule has equal arm/scenario/position
// counts, every participant sees the full scenario set once, and no participant
// repeats a scenario.
func TestFrozenScheduleIsBalanced(t *testing.T) {
	inst, err := Freeze()
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	sch, err := GenerateSchedule(inst)
	if err != nil {
		t.Fatalf("GenerateSchedule: %v", err)
	}
	rep := ValidateSchedule(sch)
	if !rep.Balanced {
		t.Fatalf("frozen schedule not balanced: %v", rep.Violations)
	}
	if rep.ExpectedScenarioPerArm != 6 || rep.ExpectedPositionPerArm != 6 || rep.ExpectedPerParticipantArm != 3 {
		t.Errorf("unexpected expected counts: scenario/arm=%d position/arm=%d participant/arm=%d",
			rep.ExpectedScenarioPerArm, rep.ExpectedPositionPerArm, rep.ExpectedPerParticipantArm)
	}
	if len(sch.Assignments) != 18*9 {
		t.Errorf("expected %d assignments, got %d", 18*9, len(sch.Assignments))
	}
}

// TestBalanceAtMultiplesOfNine proves the construction is balanced for any
// participant count that is a multiple of the scenario count.
func TestBalanceAtMultiplesOfNine(t *testing.T) {
	ids := []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8", "s9"}
	for _, p := range []int{9, 18, 27, 36} {
		sch, err := GenerateScheduleFor(p, ids)
		if err != nil {
			t.Fatalf("GenerateScheduleFor(%d): %v", p, err)
		}
		if rep := ValidateSchedule(sch); !rep.Balanced {
			t.Errorf("participants=%d should be balanced, violations: %v", p, rep.Violations)
		}
	}
}

// TestValidatorRejectsImbalance proves the validator does not rubber-stamp: a
// participant count not divisible by the arm count cannot be balanced.
func TestValidatorRejectsImbalance(t *testing.T) {
	ids := []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8", "s9"}
	sch, err := GenerateScheduleFor(10, ids) // 10 % 3 != 0
	if err != nil {
		t.Fatalf("GenerateScheduleFor: %v", err)
	}
	if rep := ValidateSchedule(sch); rep.Balanced {
		t.Error("participants=10 must NOT validate as balanced (not divisible by arm count)")
	}
}

// TestEveryParticipantSeesFullSetOnce is the no-carryover property.
func TestEveryParticipantSeesFullSetOnce(t *testing.T) {
	inst, _ := Freeze()
	sch, _ := GenerateSchedule(inst)
	perParticipant := map[string]map[string]int{}
	for _, a := range sch.Assignments {
		if perParticipant[a.Participant] == nil {
			perParticipant[a.Participant] = map[string]int{}
		}
		perParticipant[a.Participant][a.ScenarioID]++
	}
	for pid, seen := range perParticipant {
		if len(seen) != 9 {
			t.Errorf("participant %s saw %d distinct scenarios, want 9", pid, len(seen))
		}
		for sid, n := range seen {
			if n != 1 {
				t.Errorf("participant %s saw %s %d times, want 1", pid, sid, n)
			}
		}
	}
}

// TestScenarioCountMustDivideArms rejects a scenario set the block construction
// cannot balance.
func TestScenarioCountMustDivideArms(t *testing.T) {
	if _, err := GenerateScheduleFor(9, []string{"s1", "s2", "s3", "s4"}); err == nil {
		t.Error("a 4-scenario set (not a multiple of 3) must be rejected")
	}
}
