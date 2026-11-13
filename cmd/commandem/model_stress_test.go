package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/harnesstest"
)

// A missed prediction, a fake-arm INFRA, a real-arm harness FAIL or INFRA make
// the run fail; a clean run and a run whose only red checks were predicted do not.
func TestStressProblemsDecideTheExit(t *testing.T) {
	clean := stressResult{Fake: &harnesstest.FakeReport{PredictionsHeld: 40}}
	if p := stressProblems(clean); len(p) != 0 {
		t.Fatalf("clean run reported %v", p)
	}
	missed := stressResult{Fake: &harnesstest.FakeReport{PredictionsMissed: []string{"L4-e predicted RED, got pass"}}}
	if p := stressProblems(missed); len(p) != 1 || !strings.Contains(p[0], "prediction missed") {
		t.Fatalf("missed prediction: %v", p)
	}
	infra := stressResult{Fake: &harnesstest.FakeReport{Harness: harnesstest.Tally{Infra: 2}}}
	if p := stressProblems(infra); len(p) != 1 || !strings.Contains(p[0], "INFRA") {
		t.Fatalf("infra: %v", p)
	}
	real := stressResult{Fake: &harnesstest.FakeReport{}, Real: []*harnesstest.RealReport{{Facts: harnesstest.ServerFacts{Model: "m"}, Harness: harnesstest.Tally{Fail: 1}, StudyDir: "/x"}}}
	if p := stressProblems(real); len(p) != 1 || !strings.Contains(p[0], "harness FAIL") {
		t.Fatalf("real fail: %v", p)
	}
}
