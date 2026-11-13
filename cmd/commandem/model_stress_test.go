package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// A failed run prints one-line reasons; the per-check evidence behind them is
// written to a file under the run's output directory and the path is named on
// the same stream. With no directory given (a fake-only run) it goes to a new
// temp directory, never the support dir.
func TestStressFailureWritesPerCheckEvidenceAndNamesThePath(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	res := stressResult{Fake: &harnesstest.FakeReport{
		PredictionsMissed: []string{"L4-e predicted RED, got pass"},
		Scenarios: []harnesstest.ScenarioReport{{ID: "L4", Harness: "fail", Checks: []harnesstest.Result{
			{ID: "L4-e", Verdict: "pass", Evidence: "3 requests, terminal result", Pred: "RED"}}}},
	}}
	problems := stressProblems(res)
	when := time.Date(2026, 11, 13, 9, 8, 7, 0, time.UTC)
	check := func(dir string) string {
		t.Helper()
		var errb bytes.Buffer
		path := reportStressFailure(&errb, res, problems, dir, when)
		if path == "" || filepath.Base(path) != "stress-failed-20261113T090807Z.json" {
			t.Fatalf("evidence path = %q", path)
		}
		lines := strings.Split(strings.TrimSpace(errb.String()), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], "prediction missed") || !strings.HasPrefix(lines[1], "commandem: ") || !strings.Contains(lines[1], path) {
			t.Fatalf("stderr = %q", errb.String())
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Failed struct {
				Problems []string     `json:"problems"`
				Result   stressResult `json:"result"`
			} `json:"stress_failed"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("bad JSON: %v\n%s", err, raw)
		}
		if len(got.Failed.Problems) != 1 || got.Failed.Result.Fake == nil || got.Failed.Result.Fake.Scenarios[0].Checks[0].Evidence != "3 requests, terminal result" {
			t.Fatalf("evidence file = %s", raw)
		}
		return path
	}
	out := t.TempDir()
	if p := check(out); filepath.Dir(p) != out {
		t.Fatalf("evidence written outside the given directory: %s", p)
	}
	p := check("")
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(p)) })
	if strings.HasPrefix(p, os.Getenv("COMMANDEM_HOME")) {
		t.Fatalf("a run with no output directory wrote under the support dir: %s", p)
	}
	// A directory that cannot be written still reports the reasons, and says
	// the evidence was not saved.
	blocked := filepath.Join(out, "file")
	_ = os.WriteFile(blocked, nil, 0o600)
	var errb bytes.Buffer
	if got := reportStressFailure(&errb, res, problems, filepath.Join(blocked, "sub"), when); got != "" ||
		!strings.Contains(errb.String(), "prediction missed") || !strings.Contains(errb.String(), "evidence was not saved") {
		t.Fatalf("blocked dir: path=%q stderr=%q", got, errb.String())
	}
}
